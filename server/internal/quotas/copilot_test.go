package quotas

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// --- Magasin factice Copilot --------------------------------------------------------

// fakeCopilotStore rend les jetons prévus, un par lecture (le dernier se
// répète), et compte les appels.
type fakeCopilotStore struct {
	tokens   []string
	err      error
	reads    int
	presents int
}

func (s *fakeCopilotStore) Read(context.Context) (CopilotCreds, []string, error) {
	s.reads++
	if s.err != nil {
		return CopilotCreds{}, nil, s.err
	}
	return CopilotCreds{Token: s.tokens[min(s.reads, len(s.tokens))-1]}, nil, nil
}

func (s *fakeCopilotStore) Present(context.Context) (bool, error) {
	s.presents++
	return s.err == nil, nil
}

func (s *fakeCopilotStore) Describe() string { return "faux magasin" }

func newTestCopilot(store CopilotStore, srv *scripted) *CopilotMeter {
	m := NewCopilotMeter("test")
	m.Store = store
	m.URL = srv.URL + "/copilot_internal/user"
	m.HTTP = srv.Client()
	m.Now = (&clock{t0}).Now
	return m
}

const copilotOK = `{"quota_reset_date_utc":"2027-01-01T00:00:00.000Z","quota_snapshots":{"premium_interactions":{"entitlement":300,"quota_remaining":200}}}`

// --- Requête ----------------------------------------------------------------------

func TestCopilotRequestHeaders(t *testing.T) {
	var got *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Clone(context.Background())
		fmt.Fprint(w, copilotOK)
	}))
	defer srv.Close()
	m := NewCopilotMeter("test")
	m.Store = &fakeCopilotStore{tokens: []string{"tok"}}
	m.URL = srv.URL + "/copilot_internal/user"
	m.Now = (&clock{t0}).Now

	res, err := m.Measure(context.Background())
	if err != nil || !res.Requested || len(res.Windows) != 1 || !res.MeasuredAt.Equal(t0) {
		t.Fatalf("mesure : %v %+v", err, res)
	}
	if got.Method != http.MethodGet || got.URL.Path != "/copilot_internal/user" {
		t.Errorf("requête %s %s", got.Method, got.URL.Path)
	}
	for k, want := range map[string]string{
		"Authorization": "token tok",
		"Accept":        "application/json",
		"User-Agent":    "agent-beacon/test",
	} {
		if v := got.Header.Get(k); v != want {
			t.Errorf("%s = %q, attendu %q", k, v, want)
		}
	}
}

func TestCopilotDefaults(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", filepath.Join("x", "data"))
	m := NewCopilotMeter("1.2.3")
	if m.URL != CopilotUserURL || CopilotUserURL != "https://api.github.com/copilot_internal/user" ||
		m.UserAgent != "agent-beacon/1.2.3" || m.HTTP == nil || m.HTTP.Timeout != RequestTimeout {
		t.Errorf("mesureur %+v", m)
	}
	file, ok := m.Store.(*CopilotFile)
	if !ok || file.Path != filepath.Join("x", "data", "opencode", "auth.json") {
		t.Errorf("magasin %#v", m.Store)
	}
	if m.Describe() != "fichier "+file.Path {
		t.Errorf("Describe %q", m.Describe())
	}
	t.Setenv("XDG_DATA_HOME", "")
	home, _ := os.UserHomeDir()
	if got := copilotAuthPath(); got != filepath.Join(home, ".local", "share", "opencode", "auth.json") {
		t.Errorf("chemin par défaut %q", got)
	}
}

func TestCopilotStatuses(t *testing.T) {
	unauthorized := httpReply{status: 401, body: fakeToken}
	ok := httpReply{status: 200, body: copilotOK}
	reset := strconv.FormatInt(t0.Add(5*time.Minute).Unix(), 10)
	refused := func(t *testing.T, res Result, err error) {
		if statusOf(err) != core.QuotaAuthRefused || !strings.Contains(err.Error(), "reconnecte Copilot dans opencode") {
			t.Errorf("auth_refused attendu : %v", err)
		}
	}
	limitedFor := func(d time.Duration) func(*testing.T, Result, error) {
		return func(t *testing.T, res Result, err error) {
			if retryAfterOf(err) != d {
				t.Errorf("RateLimited{%s} attendu : %v", d, err)
			}
		}
	}
	cases := []struct {
		name     string
		replies  []httpReply
		redirect bool
		reads    int
		requests int
		check    func(t *testing.T, res Result, err error)
	}{
		{"200", []httpReply{ok}, false, 1, 1, func(t *testing.T, res Result, err error) {
			if err != nil || len(res.Windows) != 1 || res.Windows[0].Count != 100 || res.Windows[0].Limit != 300 {
				t.Errorf("mesure attendue : %v %+v", err, res.Windows)
			}
		}},
		{"401 puis 200 après relecture", []httpReply{unauthorized, ok}, false, 2, 2, func(t *testing.T, res Result, err error) {
			if err != nil || len(res.Windows) != 1 {
				t.Errorf("mesure attendue : %v", err)
			}
		}},
		{"401 deux fois", []httpReply{unauthorized}, false, 2, 2, refused},
		{"404 : pas de Copilot", []httpReply{{status: 404, body: fakeToken}}, false, 1, 1, refused},
		{"403 sans en-tête", []httpReply{{status: 403, body: fakeToken}}, false, 1, 1, refused},
		{"403 limite épuisée", []httpReply{{status: 403, header: map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": reset}}}, false, 1, 1, limitedFor(5 * time.Minute)},
		{"403 Retry-After", []httpReply{{status: 403, header: map[string]string{"Retry-After": "60"}}}, false, 1, 1, limitedFor(time.Minute)},
		{"429 Retry-After", []httpReply{{status: 429, header: map[string]string{"Retry-After": "120"}}}, false, 1, 1, limitedFor(2 * time.Minute)},
		{"429 X-RateLimit-Reset", []httpReply{{status: 429, header: map[string]string{"X-RateLimit-Reset": reset}}}, false, 1, 1, limitedFor(5 * time.Minute)},
		{"429 X-RateLimit-Reset lointain", []httpReply{{status: 429, header: map[string]string{"X-RateLimit-Reset": "9223372036854775807"}}}, false, 1, 1, limitedFor(24 * time.Hour)},
		{"429 Retry-After énorme", []httpReply{{status: 429, header: map[string]string{"Retry-After": "99999999999999"}}}, false, 1, 1, limitedFor(24 * time.Hour)},
		{"429 sans en-tête", []httpReply{{status: 429}}, false, 1, 1, limitedFor(0)},
		{"502", []httpReply{{status: 502, body: fakeToken}}, false, 1, 1, func(t *testing.T, res Result, err error) {
			if err == nil || statusOf(err) != "" || isRateLimited(err) || !strings.Contains(err.Error(), "502") {
				t.Errorf("erreur passagère attendue : %v", err)
			}
		}},
		{"redirection", []httpReply{{status: 302}}, true, 1, 1, func(t *testing.T, res Result, err error) {
			if err == nil || statusOf(err) != "" || isRateLimited(err) {
				t.Errorf("redirection suivie : %v", err)
			}
		}},
		{"corps de 256 Kio + 1", []httpReply{{status: 200, body: copilotOK + strings.Repeat(" ", 256<<10+1-len(copilotOK))}}, false, 1, 1, func(t *testing.T, res Result, err error) {
			if err == nil || res.Windows != nil {
				t.Errorf("corps trop grand accepté : %v", err)
			}
		}},
		{"corps de 256 Kio tout juste", []httpReply{{status: 200, body: copilotOK + strings.Repeat(" ", 256<<10-len(copilotOK))}}, false, 1, 1, func(t *testing.T, res Result, err error) {
			if err != nil || len(res.Windows) != 1 {
				t.Errorf("corps à la limite refusé : %v", err)
			}
		}},
		{"corps non objet", []httpReply{{status: 200, body: "<html>"}}, false, 1, 1, func(t *testing.T, res Result, err error) {
			if err == nil || statusOf(err) != "" || res.Windows != nil {
				t.Errorf("corps illisible accepté : %v", err)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var reached atomic.Bool
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reached.Store(true)
				fmt.Fprint(w, copilotOK)
			}))
			defer target.Close()
			if c.redirect {
				c.replies[0].header = map[string]string{"Location": target.URL}
			}
			srv := newScripted(t, c.replies...)
			store := &fakeCopilotStore{tokens: []string{fakeToken}}
			res, err := newTestCopilot(store, srv).Measure(context.Background())
			c.check(t, res, err)
			if !res.Requested {
				t.Error("Requested faux après une requête")
			}
			if store.reads != c.reads || srv.count() != c.requests {
				t.Errorf("%d lectures, %d requêtes : attendu %d et %d", store.reads, srv.count(), c.reads, c.requests)
			}
			if reached.Load() {
				t.Error("le jeton est parti vers la cible de la redirection")
			}
			if err != nil && strings.Contains(err.Error(), "FAUX") {
				t.Errorf("l'erreur cite le secret ou le corps : %v", err)
			}
		})
	}
}

// --- Cycle du jeton ----------------------------------------------------------------

func TestCopilotTokenLifecycle(t *testing.T) {
	t.Run("lu une fois et réutilisé", func(t *testing.T) {
		srv := newScripted(t, httpReply{status: 200, body: copilotOK})
		store := &fakeCopilotStore{tokens: []string{"a"}}
		m := newTestCopilot(store, srv)
		for range 2 {
			if res, err := m.Measure(context.Background()); err != nil || !res.Requested {
				t.Fatalf("mesure : %v", err)
			}
		}
		if store.reads != 1 || !slices.Equal(srv.authorizations(), []string{"token a", "token a"}) {
			t.Errorf("%d lectures, jetons %v", store.reads, srv.authorizations())
		}
	})

	t.Run("jeton absent : aucune requête, relu ensuite", func(t *testing.T) {
		srv := newScripted(t, httpReply{status: 200, body: copilotOK})
		store := &fakeCopilotStore{err: errCopilotMissing}
		m := newTestCopilot(store, srv)
		res, err := m.Measure(context.Background())
		if statusOf(err) != core.QuotaNoCredentials || !errors.Is(err, errCopilotMissing) || res.Requested || srv.count() != 0 {
			t.Errorf("no_credentials sans requête attendu : %v, requested %v", err, res.Requested)
		}
		if !strings.Contains(err.Error(), "reconnecte Copilot dans opencode") {
			t.Errorf("le message doit dire quoi faire : %v", err)
		}
		store.err, store.tokens = nil, []string{"b"}
		if _, err := m.Measure(context.Background()); err != nil || store.reads != 2 {
			t.Errorf("relecture tant qu'il manque : %v, %d lectures", err, store.reads)
		}
	})

	t.Run("401 deux fois puis reconnexion dans opencode", func(t *testing.T) {
		srv := newScripted(t, httpReply{status: 401}, httpReply{status: 401}, httpReply{status: 200, body: copilotOK})
		store := &fakeCopilotStore{tokens: []string{"a", "a", "b"}}
		m := newTestCopilot(store, srv)
		if _, err := m.Measure(context.Background()); statusOf(err) != core.QuotaAuthRefused || store.reads != 2 || srv.count() != 2 {
			t.Fatalf("auth_refused attendu : %v, %d lectures, %d requêtes", err, store.reads, srv.count())
		}
		if _, err := m.Measure(context.Background()); err != nil || srv.authorizations()[2] != "token b" {
			t.Errorf("reprise : %v %v", err, srv.authorizations())
		}
	})

	for _, status := range []int{403, 404} {
		t.Run(fmt.Sprintf("%d : relu à la mesure suivante", status), func(t *testing.T) {
			srv := newScripted(t, httpReply{status: status}, httpReply{status: 200, body: copilotOK})
			store := &fakeCopilotStore{tokens: []string{"a", "b"}}
			m := newTestCopilot(store, srv)
			if _, err := m.Measure(context.Background()); statusOf(err) != core.QuotaAuthRefused {
				t.Fatalf("auth_refused attendu : %v", err)
			}
			if _, err := m.Measure(context.Background()); err != nil || store.reads != 2 || srv.authorizations()[1] != "token b" {
				t.Errorf("relecture : %v, %d lectures, %v", err, store.reads, srv.authorizations())
			}
		})
	}

	t.Run("erreur passagère : jeton gardé", func(t *testing.T) {
		srv := newScripted(t, httpReply{status: 503}, httpReply{status: 200, body: copilotOK})
		store := &fakeCopilotStore{tokens: []string{"a"}}
		m := newTestCopilot(store, srv)
		if res, err := m.Measure(context.Background()); err == nil || statusOf(err) != "" || !res.Requested {
			t.Fatalf("503 : %v", err)
		}
		if _, err := m.Measure(context.Background()); err != nil || store.reads != 1 {
			t.Errorf("jeton relu sans raison : %v, %d lectures", err, store.reads)
		}
	})

	t.Run("401 puis magasin vide", func(t *testing.T) {
		srv := newScripted(t, httpReply{status: 401})
		store := &failCopilotAfterFirst{fakeCopilotStore: &fakeCopilotStore{tokens: []string{"a"}}}
		res, err := newTestCopilot(store, srv).Measure(context.Background())
		if statusOf(err) != core.QuotaNoCredentials || !res.Requested || srv.count() != 1 {
			t.Errorf("no_credentials après une requête attendu : %v, requested %v", err, res.Requested)
		}
	})
}

type failCopilotAfterFirst struct{ *fakeCopilotStore }

func (s *failCopilotAfterFirst) Read(ctx context.Context) (CopilotCreds, []string, error) {
	if s.reads >= 1 {
		s.reads++
		return CopilotCreds{}, nil, errCopilotMissing
	}
	return s.fakeCopilotStore.Read(ctx)
}

// --- Lecture de la réponse -------------------------------------------------------------

func TestParseCopilotUser(t *testing.T) {
	newYear := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name     string
		body     string
		known    bool
		used     float64
		count    int
		limit    int
		reset    time.Time
		warnings int
	}{
		{"réponse Business", string(testdata(t, "copilot_user.json")), true, (6000 - 3628.7) / 6000, 2371, 6000, newYear, 0},
		{"quota_remaining préféré à remaining", `{"quota_reset_date_utc":"2027-01-01T00:00:00.000Z","quota_snapshots":{"premium_interactions":` +
			`{"entitlement":6000,"remaining":3599,"quota_remaining":3599.7,"credits_used":2400,"overage_count":0}}}`,
			true, (6000 - 3599.7) / 6000, 2400, 6000, newYear, 0},
		{"remaining seul", `{"quota_reset_date_utc":"2027-01-01T00:00:00Z","quota_snapshots":{"premium_interactions":{"entitlement":300,"remaining":100}}}`,
			true, 200.0 / 300, 200, 300, newYear, 0},
		{"dépassement ajouté", `{"quota_reset_date":"2027-01-01","quota_snapshots":{"premium_interactions":{"entitlement":300,"remaining":0,"overage_count":24}}}`,
			true, 1.08, 324, 300, newYear, 0},
		{"inclus arrondi", `{"quota_reset_date":"2027-01-01","quota_snapshots":{"premium_interactions":{"entitlement":299.6,"quota_remaining":0.5}}}`,
			true, 299.1 / 299.6, 299, 300, newYear, 0},
		{"pourcentage seul", `{"quota_reset_date_utc":"2027-01-01T00:00:00.000Z","quota_snapshots":{"premium_interactions":{"percent_remaining":75}}}`,
			true, 0.25, 0, 0, newYear, 1},
		{"reset UTC préféré", `{"quota_reset_date_utc":"2026-12-31T23:00:00Z","quota_reset_date":"2027-01-01","quota_snapshots":{"premium_interactions":{"entitlement":300,"remaining":100}}}`,
			true, 200.0 / 300, 200, 300, time.Date(2026, 12, 31, 23, 0, 0, 0, time.UTC), 0},
		{"reset UTC illisible, date seule : minuit UTC", `{"quota_reset_date_utc":"bientôt","quota_reset_date":"2027-01-01","quota_snapshots":{"premium_interactions":{"entitlement":300,"remaining":100}}}`,
			true, 200.0 / 300, 200, 300, newYear, 0},
		{"reset illisible", `{"quota_reset_date":"bientôt","quota_snapshots":{"premium_interactions":{"entitlement":300,"remaining":100}}}`,
			true, 200.0 / 300, 200, 300, time.Time{}, 1},
		{"absent", `{"quota_snapshots":{"chat":{"unlimited":true}}}`, false, 0, 0, 0, time.Time{}, 1},
		{"null", `{"quota_snapshots":{"premium_interactions":null}}`, false, 0, 0, 0, time.Time{}, 1},
		{"illimité", `{"quota_snapshots":{"premium_interactions":{"unlimited":true,"entitlement":0}}}`, false, 0, 0, 0, time.Time{}, 1},
		{"sans rien", `{"quota_snapshots":{"premium_interactions":{"unlimited":false}}}`, false, 0, 0, 0, time.Time{}, 1},
		{"pas objet", `{"quota_snapshots":{"premium_interactions":3}}`, false, 0, 0, 0, time.Time{}, 1},
		{"pourcentage hors bornes", `{"quota_snapshots":{"premium_interactions":{"percent_remaining":120}}}`, false, 0, 0, 0, time.Time{}, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			windows, warnings, err := ParseCopilotUser([]byte(c.body), t0)
			if err != nil {
				t.Fatal(err)
			}
			if len(windows) != 1 {
				t.Fatalf("fenêtres %+v", windows)
			}
			w := windows[0]
			if w.Name != core.WindowMonth || w.Known != c.known || math.Abs(w.Used-c.used) > 1e-12 || w.Count != c.count || w.Limit != c.limit || !w.ResetAt.Equal(c.reset) {
				t.Errorf("fenêtre %+v, attendu known=%v used=%g %d/%d reset %v", w, c.known, c.used, c.count, c.limit, c.reset)
			}
			if len(warnings) != c.warnings {
				t.Errorf("avertissements %q, attendu %d", warnings, c.warnings)
			}
		})
	}
	windows, _, _ := ParseCopilotUser(testdata(t, "copilot_user.json"), t0)
	if math.Abs(windows[0].Used-0.39522) > 1e-5 {
		t.Errorf("part %g, attendu ≈ 0,39522", windows[0].Used)
	}
	for _, body := range []string{``, `<html>`, `[1]`, `null`} {
		if _, _, err := ParseCopilotUser([]byte(body), t0); err == nil {
			t.Errorf("%q accepté", body)
		}
	}
}

// --- Identifiants ----------------------------------------------------------------------

func TestCopilotFile(t *testing.T) {
	t.Run("lecture de refresh seulement", func(t *testing.T) {
		path := writeFile(t, "auth.json", testdata(t, "opencode_auth.json"), 0o600)
		creds, warnings, err := (&CopilotFile{Path: path}).Read(context.Background())
		if err != nil || creds.Token != "gho_FAUX-SECRET" || len(warnings) != 0 {
			t.Fatalf("lecture : %v, avertissements %v", err, warnings)
		}
	})

	t.Run("erreurs", func(t *testing.T) {
		dir := t.TempDir()
		for name, c := range map[string]struct {
			content string
			want    error
		}{
			"absent":        {"", errCopilotMissing},
			"sans copilot":  {`{"anthropic":{"type":"api"}}`, errCopilotMissing},
			"sans jeton":    {`{"github-copilot":{"type":"oauth","access":"` + fakeToken + `"}}`, errCopilotCorrupt},
			"jeton vide":    {`{"github-copilot":{"refresh":""}}`, errCopilotCorrupt},
			"json invalide": {`{"github-copilot":{"refresh":"` + fakeToken + `"`, errCopilotCorrupt},
		} {
			path := filepath.Join(dir, name+".json")
			if c.content != "" {
				os.WriteFile(path, []byte(c.content), 0o600)
			}
			_, _, err := (&CopilotFile{Path: path}).Read(context.Background())
			if !errors.Is(err, c.want) || strings.Contains(err.Error(), "FAUX") {
				t.Errorf("%s : %v", name, err)
			}
		}
		if _, _, err := (&CopilotFile{}).Read(context.Background()); !errors.Is(err, errCopilotMissing) {
			t.Errorf("chemin inconnu : %v", err)
		}
		if os.Geteuid() != 0 {
			path := writeFile(t, "auth.json", testdata(t, "opencode_auth.json"), 0o000)
			if _, _, err := (&CopilotFile{Path: path}).Read(context.Background()); !errors.Is(err, errCopilotDenied) {
				t.Errorf("fichier illisible : %v", err)
			}
		}
	})

	t.Run("lisible par d'autres", func(t *testing.T) {
		path := writeFile(t, "auth.json", testdata(t, "opencode_auth.json"), 0o644)
		_, warnings, err := (&CopilotFile{Path: path}).Read(context.Background())
		if err != nil || len(warnings) != 1 || !strings.Contains(warnings[0], "lisible par d'autres comptes") || !strings.Contains(warnings[0], "0644") {
			t.Errorf("avertissement attendu : %v (%v)", warnings, err)
		}
	})

	t.Run("Present", func(t *testing.T) {
		dir := t.TempDir()
		for name, c := range map[string]struct {
			content string
			want    bool
			wantErr error
		}{
			"connecté":      {`{"github-copilot":{"refresh":"` + fakeToken + `"}}`, true, nil},
			"absent":        {"", false, nil},
			"sans copilot":  {`{"anthropic":{"type":"api"}}`, false, nil},
			"json invalide": {`{"github-copilot":{"refresh":"` + fakeToken + `"`, false, errCopilotCorrupt},
		} {
			path := filepath.Join(dir, name+".json")
			if c.content != "" {
				os.WriteFile(path, []byte(c.content), 0o600)
			}
			ok, err := (&CopilotFile{Path: path}).Present(context.Background())
			if ok != c.want || !errors.Is(err, c.wantErr) || strings.Contains(fmt.Sprint(err), "FAUX") {
				t.Errorf("%s : %v, %v", name, ok, err)
			}
		}
	})
}

func TestMetersPresentNeverRead(t *testing.T) {
	cs, gs := &fakeClaudeStore{creds: []ClaudeCreds{validClaude("a")}}, &fakeCopilotStore{tokens: []string{"a"}}
	cm, gm := NewClaudeMeter("test"), NewCopilotMeter("test")
	cm.Store, gm.Store = cs, gs
	if ok, err := cm.Present(context.Background()); !ok || err != nil {
		t.Errorf("Claude : %v %v", ok, err)
	}
	if ok, err := gm.Present(context.Background()); !ok || err != nil {
		t.Errorf("Copilot : %v %v", ok, err)
	}
	if cs.reads != 0 || gs.reads != 0 || cs.presents != 1 || gs.presents != 1 {
		t.Errorf("lectures %d/%d, présences %d/%d", cs.reads, gs.reads, cs.presents, gs.presents)
	}
	if cm.Describe() != "faux magasin" || gm.Describe() != "faux magasin" {
		t.Error("Describe ne vient pas du magasin")
	}
}
