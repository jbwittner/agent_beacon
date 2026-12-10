package quotas

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// t0 : heure de l'horloge factice des tests.
var t0 = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

// fakeToken : secret factice ; il ne doit apparaître dans aucune erreur,
// aucun avertissement, aucun texte formaté.
const fakeToken = "sk-ant-oat01-FAUX-SECRET"

func testdata(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// --- Serveur HTTP scénarisé (commun aux deux fournisseurs) ----------------------

type httpReply struct {
	status int
	header map[string]string
	body   string
}

// scripted rend les réponses prévues dans l'ordre (la dernière se répète)
// et garde les en-têtes de chaque requête reçue.
type scripted struct {
	*httptest.Server
	mu       sync.Mutex
	replies  []httpReply
	requests []*http.Request
}

func newScripted(t *testing.T, replies ...httpReply) *scripted {
	t.Helper()
	s := &scripted{replies: replies}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.requests = append(s.requests, r.Clone(context.Background()))
		reply := s.replies[min(len(s.requests), len(s.replies))-1]
		s.mu.Unlock()
		for k, v := range reply.header {
			w.Header().Set(k, v)
		}
		w.WriteHeader(reply.status)
		fmt.Fprint(w, reply.body)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *scripted) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.requests)
}

// authorizations : en-têtes Authorization reçus, dans l'ordre.
func (s *scripted) authorizations() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, r := range s.requests {
		out = append(out, r.Header.Get("Authorization"))
	}
	return out
}

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

func statusOf(err error) core.QuotaStatus {
	var unavailable *Unavailable
	if errors.As(err, &unavailable) {
		return unavailable.Status
	}
	return ""
}

func isRateLimited(err error) bool {
	var limited *RateLimited
	return errors.As(err, &limited)
}

func retryAfterOf(err error) time.Duration {
	var limited *RateLimited
	if errors.As(err, &limited) {
		return limited.RetryAfter
	}
	return -1
}

// --- Magasin factice Claude -------------------------------------------------------

// fakeClaudeStore rend les identifiants prévus, un par lecture (le dernier
// se répète), et compte les appels.
type fakeClaudeStore struct {
	creds    []ClaudeCreds
	warnings []string
	err      error
	reads    int
	presents int
}

func (s *fakeClaudeStore) Read(context.Context) (ClaudeCreds, []string, error) {
	s.reads++
	if s.err != nil {
		return ClaudeCreds{}, s.warnings, s.err
	}
	return s.creds[min(s.reads, len(s.creds))-1], s.warnings, nil
}

func (s *fakeClaudeStore) Present(context.Context) (bool, error) {
	s.presents++
	return s.err == nil, nil
}

func (s *fakeClaudeStore) Describe() string { return "faux magasin" }

func validClaude(token string) ClaudeCreds {
	return ClaudeCreds{AccessToken: token, ExpiresAt: t0.Add(8 * time.Hour)}
}

const claudeOK = `{"five_hour":{"utilization":3.0,"resets_at":"2026-12-09T15:00:00Z"},"seven_day":{"utilization":62.0,"resets_at":"2026-12-13T07:00:00Z"}}`

func newTestClaude(store ClaudeStore, srv *scripted, clk *clock) *ClaudeMeter {
	m := NewClaudeMeter("test")
	m.Store = store
	m.URL = srv.URL + "/api/oauth/usage"
	m.HTTP = srv.Client()
	m.Now = clk.Now
	return m
}

// --- Requête ----------------------------------------------------------------------

func TestClaudeRequestHeaders(t *testing.T) {
	var got *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Clone(context.Background())
		fmt.Fprint(w, claudeOK)
	}))
	defer srv.Close()
	m := NewClaudeMeter("test")
	m.Store = &fakeClaudeStore{creds: []ClaudeCreds{validClaude("tok")}}
	m.URL = srv.URL + "/api/oauth/usage"
	m.Now = (&clock{t0}).Now

	if _, err := m.Measure(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got.Method != http.MethodGet || got.URL.Path != "/api/oauth/usage" {
		t.Errorf("requête %s %s", got.Method, got.URL.Path)
	}
	for k, want := range map[string]string{
		"Authorization":  "Bearer tok",
		"anthropic-beta": "oauth-2025-04-20",
		"Accept":         "application/json",
		"User-Agent":     "agent-beacon/test",
	} {
		if v := got.Header.Get(k); v != want {
			t.Errorf("%s = %q, attendu %q", k, v, want)
		}
	}
}

func TestClaudeDefaults(t *testing.T) {
	m := NewClaudeMeter("1.2.3")
	if m.URL != ClaudeUsageURL || m.UserAgent != "agent-beacon/1.2.3" || m.HTTP == nil || m.HTTP.Timeout != RequestTimeout {
		t.Errorf("mesureur %+v", m)
	}
	if ClaudeUsageURL != "https://api.anthropic.com/api/oauth/usage" || ClaudeBeta != "oauth-2025-04-20" ||
		KeychainService != "Claude Code-credentials" || TokenMargin != time.Minute || RequestTimeout != 10*time.Second {
		t.Error("constantes modifiées")
	}
	_, keychain := m.Store.(*Keychain)
	_, file := m.Store.(*ClaudeFile)
	if runtime.GOOS == "darwin" && !keychain || runtime.GOOS != "darwin" && !file {
		t.Errorf("magasin %T sous %s", m.Store, runtime.GOOS)
	}
	if m.Describe() != m.Store.Describe() {
		t.Errorf("Describe %q", m.Describe())
	}
}

func TestClaudeStatuses(t *testing.T) {
	unauthorized := httpReply{status: 401, body: `{"error":"jeton ` + fakeToken + `"}`}
	ok := httpReply{status: 200, body: claudeOK}
	cases := []struct {
		name     string
		replies  []httpReply
		redirect bool
		reads    int
		requests int
		check    func(t *testing.T, res Result, err error)
	}{
		{"401 puis 200 après relecture", []httpReply{unauthorized, ok}, false, 2, 2, func(t *testing.T, res Result, err error) {
			if err != nil || len(res.Windows) != 2 || !res.Windows[0].Known {
				t.Errorf("mesure attendue : %v %+v", err, res.Windows)
			}
		}},
		{"401 deux fois", []httpReply{unauthorized}, false, 2, 2, func(t *testing.T, res Result, err error) {
			if statusOf(err) != core.QuotaAuthRefused || !strings.Contains(err.Error(), "reconnecte Claude Code") {
				t.Errorf("auth_refused attendu : %v", err)
			}
		}},
		{"403", []httpReply{{status: 403, body: fakeToken}}, false, 1, 1, func(t *testing.T, res Result, err error) {
			if statusOf(err) != core.QuotaAuthRefused {
				t.Errorf("auth_refused attendu : %v", err)
			}
		}},
		{"429 Retry-After secondes", []httpReply{{status: 429, header: map[string]string{"Retry-After": "120"}}}, false, 1, 1, func(t *testing.T, res Result, err error) {
			if retryAfterOf(err) != 2*time.Minute {
				t.Errorf("RateLimited{2m} attendu : %v", err)
			}
		}},
		{"429 Retry-After date", []httpReply{{status: 429, header: map[string]string{"Retry-After": t0.Add(3 * time.Minute).Format(http.TimeFormat)}}}, false, 1, 1, func(t *testing.T, res Result, err error) {
			if retryAfterOf(err) != 3*time.Minute {
				t.Errorf("RateLimited{3m} attendu : %v", err)
			}
		}},
		{"429 Retry-After énorme", []httpReply{{status: 429, header: map[string]string{"Retry-After": "99999999999999"}}}, false, 1, 1, func(t *testing.T, res Result, err error) {
			if retryAfterOf(err) != 24*time.Hour {
				t.Errorf("RateLimited{24h} attendu : %v", err)
			}
		}},
		{"429 Retry-After 0", []httpReply{{status: 429, header: map[string]string{"Retry-After": "0"}}}, false, 1, 1, func(t *testing.T, res Result, err error) {
			if retryAfterOf(err) != 0 {
				t.Errorf("RateLimited{0} attendu : %v", err)
			}
		}},
		{"429 sans Retry-After", []httpReply{{status: 429}}, false, 1, 1, func(t *testing.T, res Result, err error) {
			if retryAfterOf(err) != 0 {
				t.Errorf("RateLimited{0} attendu : %v", err)
			}
		}},
		{"500", []httpReply{{status: 500, body: fakeToken}}, false, 1, 1, func(t *testing.T, res Result, err error) {
			if err == nil || statusOf(err) != "" || isRateLimited(err) || !strings.Contains(err.Error(), "500") {
				t.Errorf("erreur passagère attendue : %v", err)
			}
		}},
		{"redirection", []httpReply{{status: 302}}, true, 1, 1, func(t *testing.T, res Result, err error) {
			if err == nil || statusOf(err) != "" || isRateLimited(err) {
				t.Errorf("redirection suivie : %v", err)
			}
		}},
		{"corps de 64 Kio + 1", []httpReply{{status: 200, body: claudeOK + strings.Repeat(" ", 64<<10+1-len(claudeOK))}}, false, 1, 1, func(t *testing.T, res Result, err error) {
			if err == nil || res.Windows != nil {
				t.Errorf("corps trop grand accepté : %v", err)
			}
		}},
		{"corps de 64 Kio tout juste", []httpReply{{status: 200, body: claudeOK + strings.Repeat(" ", 64<<10-len(claudeOK))}}, false, 1, 1, func(t *testing.T, res Result, err error) {
			if err != nil || len(res.Windows) != 2 {
				t.Errorf("corps à la limite refusé : %v", err)
			}
		}},
		{"corps non objet", []httpReply{{status: 200, body: "<html>" + fakeToken}}, false, 1, 1, func(t *testing.T, res Result, err error) {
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
				fmt.Fprint(w, claudeOK)
			}))
			defer target.Close()
			if c.redirect {
				c.replies[0].header = map[string]string{"Location": target.URL}
			}
			srv := newScripted(t, c.replies...)
			store := &fakeClaudeStore{creds: []ClaudeCreds{validClaude(fakeToken), validClaude(fakeToken)}}
			res, err := newTestClaude(store, srv, &clock{t0}).Measure(context.Background())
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

func TestClaudeTimeoutIsTransient(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)
	m := NewClaudeMeter("test")
	m.Store = &fakeClaudeStore{creds: []ClaudeCreds{validClaude(fakeToken)}}
	m.URL = srv.URL
	m.HTTP = &http.Client{Timeout: 50 * time.Millisecond}
	m.Now = (&clock{t0}).Now
	res, err := m.Measure(context.Background())
	if err == nil || statusOf(err) != "" || isRateLimited(err) || !res.Requested || strings.Contains(err.Error(), "FAUX") {
		t.Errorf("délai dépassé : %v (requested %v)", err, res.Requested)
	}
}

func TestClaudeRefusesInvalidCertificate(t *testing.T) {
	var reached atomic.Bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Store(true) }))
	defer srv.Close()
	m := NewClaudeMeter("test") // client par défaut : le certificat de test n'est pas reconnu
	m.Store = &fakeClaudeStore{creds: []ClaudeCreds{validClaude(fakeToken)}}
	m.URL = srv.URL
	m.Now = (&clock{t0}).Now
	if _, err := m.Measure(context.Background()); err == nil || strings.Contains(err.Error(), "FAUX") {
		t.Errorf("certificat invalide accepté : %v", err)
	}
	if reached.Load() {
		t.Error("requête (et jeton) envoyée malgré le certificat invalide")
	}
}

func TestRetryAfter(t *testing.T) {
	for value, want := range map[string]time.Duration{
		"30":      30 * time.Second,
		"0":       0,
		"":        0,
		"-5":      0,
		"bientôt": 0,
		t0.Add(time.Minute).Format(http.TimeFormat):  time.Minute,
		t0.Add(-time.Minute).Format(http.TimeFormat): 0,
		"99999999999999":          24 * time.Hour,
		"99999999999999999999999": 24 * time.Hour,
		t0.Add(24*time.Hour + time.Second).Format(http.TimeFormat): 24 * time.Hour,
		"Fri, 31 Dec 9999 23:59:59 GMT":                            24 * time.Hour,
	} {
		if got := retryAfter(value, t0); got != want {
			t.Errorf("%q : %s, attendu %s", value, got, want)
		}
	}
}

func TestRateLimitedText(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0:                "trop de requêtes (429)",
		45 * time.Second: "trop de requêtes (429), nouvel essai demandé dans 45 s",
		2 * time.Minute:  "trop de requêtes (429), nouvel essai demandé dans 2 min",
		90 * time.Second: "trop de requêtes (429), nouvel essai demandé dans 2 min",
	} {
		if got := (&RateLimited{RetryAfter: d}).Error(); got != want {
			t.Errorf("%s : %q, attendu %q", d, got, want)
		}
	}
	u := &Unavailable{Status: core.QuotaAuthRefused, Err: errClaudeForbidden}
	if u.Error() != errClaudeForbidden.Error() || !errors.Is(u, errClaudeForbidden) {
		t.Errorf("Unavailable : %q", u.Error())
	}
}

// --- Cycle du jeton ----------------------------------------------------------------

func TestClaudeTokenLifecycle(t *testing.T) {
	t.Run("jeton valide lu une fois", func(t *testing.T) {
		srv := newScripted(t, httpReply{status: 200, body: claudeOK})
		store := &fakeClaudeStore{creds: []ClaudeCreds{validClaude("a")}}
		clk := &clock{t0.Add(500 * time.Millisecond)}
		m := newTestClaude(store, srv, clk)
		for range 2 {
			res, err := m.Measure(context.Background())
			if err != nil || !res.Requested {
				t.Fatalf("mesure : %v", err)
			}
			if !res.MeasuredAt.Equal(clk.now) {
				t.Errorf("mesurée à %v", res.MeasuredAt)
			}
		}
		if store.reads != 1 || !slices.Equal(srv.authorizations(), []string{"Bearer a", "Bearer a"}) {
			t.Errorf("%d lectures, jetons %v", store.reads, srv.authorizations())
		}
	})

	for name, c := range map[string]struct {
		remaining time.Duration
		rereads   bool
	}{
		"expire dans 61 s": {61 * time.Second, false},
		"expire dans 60 s": {60 * time.Second, false},
		"expire dans 59 s": {59 * time.Second, true},
		"expire dans 30 s": {30 * time.Second, true},
	} {
		t.Run(name, func(t *testing.T) {
			srv := newScripted(t, httpReply{status: 200, body: claudeOK})
			first := ClaudeCreds{AccessToken: "a", ExpiresAt: t0.Add(time.Hour)}
			store := &fakeClaudeStore{creds: []ClaudeCreds{first, validClaude("b").withExpiry(t0.Add(9 * time.Hour))}}
			clk := &clock{t0}
			m := newTestClaude(store, srv, clk)
			if _, err := m.Measure(context.Background()); err != nil {
				t.Fatal(err)
			}
			clk.now = first.ExpiresAt.Add(-c.remaining)
			if _, err := m.Measure(context.Background()); err != nil {
				t.Fatal(err)
			}
			if rereads := store.reads == 2; rereads != c.rereads {
				t.Errorf("relecture %v, attendu %v", rereads, c.rereads)
			}
			want := "Bearer a"
			if c.rereads {
				want = "Bearer b" // le jeton neuf relu sert à l'appel
			}
			if got := srv.authorizations()[1]; got != want {
				t.Errorf("appel avec %q, attendu %q", got, want)
			}
		})
	}

	t.Run("relu déjà expiré : aucune requête", func(t *testing.T) {
		srv := newScripted(t, httpReply{status: 200, body: claudeOK})
		store := &fakeClaudeStore{creds: []ClaudeCreds{{AccessToken: "a", ExpiresAt: t0.Add(-time.Minute)}}}
		res, err := newTestClaude(store, srv, &clock{t0}).Measure(context.Background())
		if statusOf(err) != core.QuotaTokenExpired || res.Requested || srv.count() != 0 {
			t.Errorf("token_expired sans requête attendu : %v, requested %v, %d requêtes", err, res.Requested, srv.count())
		}
		if !strings.Contains(err.Error(), "lance claude dans un terminal") {
			t.Errorf("le message doit dire quoi faire : %v", err)
		}
	})

	t.Run("reprise quand Claude Code a renouvelé", func(t *testing.T) {
		srv := newScripted(t, httpReply{status: 200, body: claudeOK})
		expired := ClaudeCreds{AccessToken: "a", ExpiresAt: t0.Add(-time.Minute)}
		store := &fakeClaudeStore{creds: []ClaudeCreds{expired, expired, validClaude("b")}}
		clk := &clock{t0}
		m := newTestClaude(store, srv, clk)
		for range 2 {
			if _, err := m.Measure(context.Background()); statusOf(err) != core.QuotaTokenExpired {
				t.Fatalf("toujours expiré attendu : %v", err)
			}
			clk.now = clk.now.Add(time.Minute)
		}
		res, err := m.Measure(context.Background())
		if err != nil || !res.Requested || store.reads != 3 || !slices.Equal(srv.authorizations(), []string{"Bearer b"}) {
			t.Errorf("reprise : %v, %d lectures, jetons %v", err, store.reads, srv.authorizations())
		}
	})

	t.Run("401 puis jeton relu expiré", func(t *testing.T) {
		srv := newScripted(t, httpReply{status: 401})
		store := &fakeClaudeStore{creds: []ClaudeCreds{{AccessToken: "a"}, {AccessToken: "a", ExpiresAt: t0.Add(-time.Second)}}}
		res, err := newTestClaude(store, srv, &clock{t0}).Measure(context.Background())
		if statusOf(err) != core.QuotaTokenExpired || !res.Requested || srv.count() != 1 {
			t.Errorf("token_expired après une requête attendu : %v, requested %v, %d requêtes", err, res.Requested, srv.count())
		}
	})

	t.Run("401 puis magasin vide", func(t *testing.T) {
		srv := newScripted(t, httpReply{status: 401})
		store := &fakeClaudeStore{creds: []ClaudeCreds{validClaude("a")}}
		m := newTestClaude(store, srv, &clock{t0})
		m.Store = &failAfterFirst{fakeClaudeStore: store}
		res, err := m.Measure(context.Background())
		if statusOf(err) != core.QuotaNoCredentials || !res.Requested || srv.count() != 1 {
			t.Errorf("no_credentials après une requête attendu : %v, requested %v", err, res.Requested)
		}
	})

	for _, storeErr := range []error{errClaudeMissing, errClaudeDenied, errClaudeCorrupt} {
		t.Run("magasin en erreur : "+storeErr.Error(), func(t *testing.T) {
			srv := newScripted(t, httpReply{status: 200, body: claudeOK})
			store := &fakeClaudeStore{err: storeErr, warnings: []string{"avertissement du magasin"}}
			res, err := newTestClaude(store, srv, &clock{t0}).Measure(context.Background())
			if statusOf(err) != core.QuotaNoCredentials || !errors.Is(err, storeErr) || res.Requested || srv.count() != 0 {
				t.Errorf("no_credentials sans requête attendu : %v, requested %v", err, res.Requested)
			}
			if !slices.Equal(res.Warnings, []string{"avertissement du magasin"}) {
				t.Errorf("avertissements perdus : %v", res.Warnings)
			}
		})
	}

	t.Run("avertissements du magasin et de la réponse", func(t *testing.T) {
		srv := newScripted(t, httpReply{status: 200, body: `{"five_hour":{"utilization":3.0}}`})
		store := &fakeClaudeStore{creds: []ClaudeCreds{validClaude("a")}, warnings: []string{"fichier trop ouvert"}}
		res, err := newTestClaude(store, srv, &clock{t0}).Measure(context.Background())
		if err != nil || len(res.Warnings) != 2 || res.Warnings[0] != "fichier trop ouvert" || !strings.HasPrefix(res.Warnings[1], "seven_day") {
			t.Errorf("avertissements %v (%v)", res.Warnings, err)
		}
	})
}

func (c ClaudeCreds) withExpiry(at time.Time) ClaudeCreds { c.ExpiresAt = at; return c }

// failAfterFirst : la première lecture réussit, les suivantes échouent
// (Claude Code s'est déconnecté entre-temps).
type failAfterFirst struct{ *fakeClaudeStore }

func (s *failAfterFirst) Read(ctx context.Context) (ClaudeCreds, []string, error) {
	if s.reads >= 1 {
		s.reads++
		return ClaudeCreds{}, nil, errClaudeMissing
	}
	return s.fakeClaudeStore.Read(ctx)
}

// --- Lecture de la réponse -------------------------------------------------------------

func TestParseClaudeUsage(t *testing.T) {
	known := func(name string, used float64, reset time.Time) core.QuotaWindow {
		return core.QuotaWindow{Name: name, Known: true, Used: used, ResetAt: reset}
	}
	absent := func(name string) core.QuotaWindow { return core.QuotaWindow{Name: name} }
	reset5h := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)
	sevenDay := known(core.WindowSevenDay, 0.06, time.Time{})
	cases := []struct {
		name     string
		body     string
		want     []core.QuotaWindow
		warnings []string // préfixes attendus, dans l'ordre
	}{
		{"réponse réelle", string(testdata(t, "claude_usage.json")), []core.QuotaWindow{
			known(core.WindowFiveHour, 0.03, time.Date(2026, 12, 9, 14, 59, 59, 943648000, time.UTC)),
			known(core.WindowSevenDay, 0.62, time.Date(2026, 12, 13, 7, 0, 0, 0, time.UTC)),
		}, nil},
		{"zéro mesuré et dépassement", `{"five_hour":{"utilization":0,"resets_at":null},"seven_day":{"utilization":108.5}}`,
			[]core.QuotaWindow{known(core.WindowFiveHour, 0, time.Time{}), known(core.WindowSevenDay, 1.085, time.Time{})}, nil},
		{"null et absente", `{"five_hour":null}`, []core.QuotaWindow{absent(core.WindowFiveHour), absent(core.WindowSevenDay)},
			[]string{"seven_day absente"}},
		{"sans utilization", `{"five_hour":{"resets_at":"2026-12-09T15:00:00Z"},"seven_day":{"utilization":6.0}}`,
			[]core.QuotaWindow{absent(core.WindowFiveHour), sevenDay}, []string{"five_hour"}},
		{"utilization null", `{"five_hour":{"utilization":null},"seven_day":{"utilization":6.0}}`,
			[]core.QuotaWindow{absent(core.WindowFiveHour), sevenDay}, []string{"five_hour"}},
		{"utilization texte", `{"five_hour":{"utilization":"3.0"},"seven_day":{"utilization":6.0}}`,
			[]core.QuotaWindow{absent(core.WindowFiveHour), sevenDay}, []string{"five_hour"}},
		{"utilization négative", `{"five_hour":{"utilization":-1},"seven_day":{"utilization":6.0}}`,
			[]core.QuotaWindow{absent(core.WindowFiveHour), sevenDay}, []string{"five_hour"}},
		{"fenêtre pas objet", `{"five_hour":3.0,"seven_day":{"utilization":6.0}}`,
			[]core.QuotaWindow{absent(core.WindowFiveHour), sevenDay}, []string{"five_hour"}},
		{"resets_at texte illisible", `{"five_hour":{"utilization":3.0,"resets_at":"demain"},"seven_day":null}`,
			[]core.QuotaWindow{known(core.WindowFiveHour, 0.03, time.Time{}), absent(core.WindowSevenDay)}, []string{"five_hour.resets_at"}},
		{"resets_at nombre", `{"five_hour":{"utilization":3.0,"resets_at":1796817600},"seven_day":null}`,
			[]core.QuotaWindow{known(core.WindowFiveHour, 0.03, time.Time{}), absent(core.WindowSevenDay)}, []string{"five_hour.resets_at"}},
		{"62 %", `{"five_hour":{"utilization":62,"resets_at":"2026-12-09T15:00:00Z"},"seven_day":null}`,
			[]core.QuotaWindow{known(core.WindowFiveHour, 0.62, reset5h), absent(core.WindowSevenDay)}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			windows, warnings, err := ParseClaudeUsage([]byte(c.body), t0)
			if err != nil {
				t.Fatal(err)
			}
			if len(windows) != len(c.want) {
				t.Fatalf("fenêtres %+v", windows)
			}
			for i := range c.want {
				if w := windows[i]; w.Name != c.want[i].Name || w.Known != c.want[i].Known || w.Used != c.want[i].Used ||
					!w.ResetAt.Equal(c.want[i].ResetAt) || w.Count != 0 || w.Limit != 0 {
					t.Errorf("fenêtre %d : %+v, attendu %+v", i, w, c.want[i])
				}
			}
			if len(warnings) != len(c.warnings) {
				t.Fatalf("avertissements %q, attendu %q", warnings, c.warnings)
			}
			for i, prefix := range c.warnings {
				if !strings.HasPrefix(warnings[i], prefix) {
					t.Errorf("avertissement %q, attendu %q…", warnings[i], prefix)
				}
			}
		})
	}
	for _, body := range []string{``, `[1]`, `"texte"`, `{"five_hour":`, `null`} {
		if _, _, err := ParseClaudeUsage([]byte(body), t0); err == nil {
			t.Errorf("%q accepté", body)
		}
	}
}

// --- Identifiants ----------------------------------------------------------------------

func claudeCredentialsJSON(token string, expiresAt any) string {
	return fmt.Sprintf(`{"claudeAiOauth":{"accessToken":%q,"refreshToken":"sk-ant-ort01-FAUX-REFRESH","expiresAt":%v,"scopes":["user:inference"]}}`, token, expiresAt)
}

func TestParseClaudeCredentials(t *testing.T) {
	creds, err := parseClaudeCreds(testdata(t, "claude_credentials.json"))
	if err != nil || creds.AccessToken != fakeToken || !creds.ExpiresAt.Equal(t0.Add(8*time.Hour)) {
		t.Errorf("millisecondes : %v, expiration %v", err, creds.ExpiresAt)
	}
	creds, err = parseClaudeCreds([]byte(claudeCredentialsJSON(fakeToken, t0.Unix())))
	if err != nil || !creds.ExpiresAt.Equal(t0) {
		t.Errorf("secondes : %v, expiration %v", err, creds.ExpiresAt)
	}
	for name, expiresAt := range map[string]any{"absente": "null", "texte": `"demain"`, "zéro": 0} {
		creds, err := parseClaudeCreds([]byte(claudeCredentialsJSON(fakeToken, expiresAt)))
		if err != nil || !creds.ExpiresAt.IsZero() || creds.AccessToken != fakeToken {
			t.Errorf("expiration %s : %v, %v", name, err, creds.ExpiresAt)
		}
	}
	for name, data := range map[string]string{
		"JSON tronqué":       `{"claudeAiOauth":{"accessToken":"` + fakeToken,
		"pas un objet":       `"` + fakeToken + `"`,
		"sans claudeAiOauth": `{"autre":{"accessToken":"` + fakeToken + `"}}`,
		"sans accessToken":   `{"claudeAiOauth":{"refreshToken":"` + fakeToken + `"}}`,
		"accessToken vide":   `{"claudeAiOauth":{"accessToken":""}}`,
		"accessToken nombre": `{"claudeAiOauth":{"accessToken":12}}`,
		"vide":               ``,
	} {
		_, err := parseClaudeCreds([]byte(data))
		if !errors.Is(err, errClaudeCorrupt) || strings.Contains(err.Error(), "FAUX") {
			t.Errorf("%s : identifiants illisibles sans secret attendu : %v", name, err)
		}
	}
}

func TestClaudeCredsExpired(t *testing.T) {
	if (ClaudeCreds{}).expired(t0) {
		t.Error("expiration inconnue : jeton à essayer")
	}
	if !(ClaudeCreds{ExpiresAt: t0}).expired(t0) {
		t.Error("expiré à l'échéance")
	}
	if (ClaudeCreds{ExpiresAt: t0.Add(time.Second)}).expired(t0) {
		t.Error("pas encore expiré")
	}
}

func TestKeychain(t *testing.T) {
	t.Run("lecture seule, délai 30 s", func(t *testing.T) {
		var calls [][]string
		var deadline time.Duration
		k := &Keychain{Service: KeychainService, Run: func(ctx context.Context, args ...string) ([]byte, int, error) {
			calls = append(calls, args)
			if d, ok := ctx.Deadline(); ok {
				deadline = time.Until(d)
			}
			return []byte(claudeCredentialsJSON(fakeToken, 1796846400000) + "\n"), 0, nil
		}}
		creds, warnings, err := k.Read(context.Background())
		if err != nil || creds.AccessToken != fakeToken || len(warnings) != 0 {
			t.Fatalf("lecture : %v %v", err, warnings)
		}
		if want := []string{"find-generic-password", "-s", "Claude Code-credentials", "-w"}; len(calls) != 1 || !slices.Equal(calls[0], want) {
			t.Errorf("security appelé avec %v, attendu %v", calls, want)
		}
		if deadline <= 25*time.Second || deadline > 30*time.Second {
			t.Errorf("délai %s, attendu 30 s", deadline)
		}
	})

	t.Run("élément absent (44) : no_credentials", func(t *testing.T) {
		k := &Keychain{Service: KeychainService, Run: func(context.Context, ...string) ([]byte, int, error) {
			return nil, 44, errors.New("exit status 44")
		}}
		_, _, err := k.Read(context.Background())
		if !errors.Is(err, errClaudeMissing) {
			t.Errorf("identifiants absents attendu : %v", err)
		}
		srv := newScripted(t, httpReply{status: 200, body: claudeOK})
		res, err := newTestClaude(k, srv, &clock{t0}).Measure(context.Background())
		if statusOf(err) != core.QuotaNoCredentials || res.Requested || srv.count() != 0 {
			t.Errorf("mesure : %v, requested %v", err, res.Requested)
		}
	})

	for name, code := range map[string]int{"accès refusé": 51, "annulé": 128, "délai ou security introuvable": -1} {
		t.Run(name, func(t *testing.T) {
			k := &Keychain{Service: KeychainService, Run: func(context.Context, ...string) ([]byte, int, error) {
				// Même si une sortie existe, elle ne doit jamais remonter.
				return []byte(fakeToken), code, errors.New("security: " + fakeToken)
			}}
			_, _, err := k.Read(context.Background())
			if !errors.Is(err, errKeychainDenied) || strings.Contains(err.Error(), "FAUX") || !strings.Contains(err.Error(), fmt.Sprint(code)) {
				t.Errorf("refus sans la sortie attendu : %v", err)
			}
		})
	}

	t.Run("sortie illisible", func(t *testing.T) {
		k := &Keychain{Service: KeychainService, Run: func(context.Context, ...string) ([]byte, int, error) {
			return []byte("pas du json " + fakeToken), 0, nil
		}}
		if _, _, err := k.Read(context.Background()); !errors.Is(err, errClaudeCorrupt) || strings.Contains(err.Error(), "FAUX") {
			t.Errorf("identifiants illisibles sans secret attendu : %v", err)
		}
	})

	for name, c := range map[string]struct {
		code    int
		want    bool
		wantErr error
	}{
		"présent":      {0, true, nil},
		"absent":       {44, false, nil},
		"inaccessible": {51, false, errClaudeDenied},
	} {
		t.Run("Present "+name, func(t *testing.T) {
			var calls [][]string
			var deadline time.Duration
			k := &Keychain{Service: KeychainService, Run: func(ctx context.Context, args ...string) ([]byte, int, error) {
				calls = append(calls, args)
				if d, ok := ctx.Deadline(); ok {
					deadline = time.Until(d)
				}
				var err error
				if c.code != 0 {
					err = errors.New("security")
				}
				return nil, c.code, err
			}}
			ok, err := k.Present(context.Background())
			if ok != c.want || !errors.Is(err, c.wantErr) {
				t.Errorf("%v, %v", ok, err)
			}
			if want := []string{"find-generic-password", "-s", "Claude Code-credentials"}; len(calls) != 1 || !slices.Equal(calls[0], want) {
				t.Errorf("security appelé avec %v, attendu %v (sans -w)", calls, want)
			}
			if deadline <= 0 || deadline > 5*time.Second {
				t.Errorf("délai %s, attendu 5 s", deadline)
			}
		})
	}

	if got := (&Keychain{Service: KeychainService}).Describe(); got != "trousseau macOS (« Claude Code-credentials »)" {
		t.Errorf("Describe %q", got)
	}
}

// writeFile écrit un fichier d'identifiants avec ce mode exact (l'umask a
// pu le restreindre).
func writeFile(t *testing.T, name string, data []byte, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestClaudeFile(t *testing.T) {
	t.Run("lecture sans modification", func(t *testing.T) {
		path := writeFile(t, ".credentials.json", testdata(t, "claude_credentials.json"), 0o600)
		before, _ := os.Stat(path)
		content, _ := os.ReadFile(path)
		creds, warnings, err := (&ClaudeFile{Path: path}).Read(context.Background())
		if err != nil || creds.AccessToken != fakeToken || len(warnings) != 0 {
			t.Fatalf("lecture : %v, avertissements %v", err, warnings)
		}
		after, _ := os.Stat(path)
		again, _ := os.ReadFile(path)
		if !after.ModTime().Equal(before.ModTime()) || after.Mode() != before.Mode() || string(again) != string(content) {
			t.Error("le fichier de Claude Code a été modifié")
		}
	})

	t.Run("lisible par d'autres", func(t *testing.T) {
		path := writeFile(t, ".credentials.json", testdata(t, "claude_credentials.json"), 0o644)
		_, warnings, err := (&ClaudeFile{Path: path}).Read(context.Background())
		if err != nil || len(warnings) != 1 || !strings.Contains(warnings[0], "lisible par d'autres comptes") || !strings.Contains(warnings[0], "0644") {
			t.Errorf("permissions trop larges non signalées : %v (%v)", warnings, err)
		}
	})

	t.Run("erreurs", func(t *testing.T) {
		if _, _, err := (&ClaudeFile{Path: filepath.Join(t.TempDir(), "absent.json")}).Read(context.Background()); !errors.Is(err, errClaudeMissing) {
			t.Errorf("fichier absent : %v", err)
		}
		if _, _, err := (&ClaudeFile{}).Read(context.Background()); !errors.Is(err, errClaudeMissing) {
			t.Errorf("chemin inconnu : %v", err)
		}
		if os.Geteuid() != 0 {
			path := writeFile(t, ".credentials.json", testdata(t, "claude_credentials.json"), 0o000)
			if _, _, err := (&ClaudeFile{Path: path}).Read(context.Background()); !errors.Is(err, errClaudeDenied) {
				t.Errorf("fichier illisible : %v", err)
			}
		}
		path := writeFile(t, ".credentials.json", []byte("{"+fakeToken), 0o600)
		if _, _, err := (&ClaudeFile{Path: path}).Read(context.Background()); !errors.Is(err, errClaudeCorrupt) || strings.Contains(err.Error(), "FAUX") {
			t.Errorf("fichier corrompu : %v", err)
		}
	})

	t.Run("Present", func(t *testing.T) {
		path := writeFile(t, ".credentials.json", testdata(t, "claude_credentials.json"), 0o600)
		if ok, err := (&ClaudeFile{Path: path}).Present(context.Background()); !ok || err != nil {
			t.Errorf("fichier présent : %v, %v", ok, err)
		}
		if ok, err := (&ClaudeFile{Path: filepath.Join(t.TempDir(), ".credentials.json")}).Present(context.Background()); ok || err != nil {
			t.Errorf("fichier absent : %v, %v", ok, err)
		}
	})

	t.Run("chemin", func(t *testing.T) {
		t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join("x", "config"))
		if got := claudeCredentialsPath(); got != filepath.Join("x", "config", ".credentials.json") {
			t.Errorf("chemin %q", got)
		}
		t.Setenv("CLAUDE_CONFIG_DIR", "")
		home, _ := os.UserHomeDir()
		if got := claudeCredentialsPath(); got != filepath.Join(home, ".claude", ".credentials.json") {
			t.Errorf("chemin par défaut %q", got)
		}
		if got := (&ClaudeFile{Path: "/a/b.json"}).Describe(); got != "fichier /a/b.json" {
			t.Errorf("Describe %q", got)
		}
	})
}

// --- Aucune fuite du jeton ------------------------------------------------------------

func TestCredentialsNeverLeak(t *testing.T) {
	ctx := context.Background()
	var texts []string
	collect := func(warnings []string, err error) {
		texts = append(texts, warnings...)
		if err != nil {
			texts = append(texts, err.Error(), fmt.Sprintf("%v %+v %#v", err, err, err))
		}
	}

	// JSON cassé : trousseau, fichier Claude, fichier opencode.
	broken := `{"claudeAiOauth":{"accessToken":"` + fakeToken
	_, w, err := (&Keychain{Service: KeychainService, Run: func(context.Context, ...string) ([]byte, int, error) {
		return []byte(broken), 0, nil
	}}).Read(ctx)
	collect(w, err)
	_, w, err = (&ClaudeFile{Path: writeFile(t, "a.json", []byte(broken), 0o600)}).Read(ctx)
	collect(w, err)
	_, w, err = (&CopilotFile{Path: writeFile(t, "b.json", []byte(`{"github-copilot":{"refresh":"`+fakeToken), 0o600)}).Read(ctx)
	collect(w, err)
	_, err = (&CopilotFile{Path: writeFile(t, "c.json", []byte(`{"github-copilot":{"refresh":"`+fakeToken), 0o600)}).Present(ctx)
	collect(nil, err)

	// Fichiers 0644 : avertissement, sans le jeton.
	claudeOpen := writeFile(t, "d.json", []byte(claudeCredentialsJSON(fakeToken, 0)), 0o644)
	_, w, err = (&ClaudeFile{Path: claudeOpen}).Read(ctx)
	if len(w) != 1 || !strings.Contains(w[0], "lisible par d'autres comptes") {
		t.Errorf("avertissement Claude attendu : %v", w)
	}
	collect(w, err)
	copilotOpen := writeFile(t, "e.json", []byte(`{"github-copilot":{"refresh":"`+fakeToken+`"}}`), 0o644)
	_, w, err = (&CopilotFile{Path: copilotOpen}).Read(ctx)
	if len(w) != 1 || !strings.Contains(w[0], "lisible par d'autres comptes") {
		t.Errorf("avertissement Copilot attendu : %v", w)
	}
	collect(w, err)

	// Réponses qui citent le jeton, à travers les mesureurs complets.
	for _, status := range []int{401, 403, 404, 429, 500} {
		srv := newScripted(t, httpReply{status: status, header: map[string]string{"X-Echo": fakeToken}, body: `{"message":"` + fakeToken + `"}`})
		cm := NewClaudeMeter("test")
		cm.Store, cm.URL, cm.Now = &ClaudeFile{Path: claudeOpen}, srv.URL, (&clock{t0}).Now
		res, err := cm.Measure(ctx)
		collect(res.Warnings, err)
		gm := NewCopilotMeter("test")
		gm.Store, gm.URL, gm.Now = &CopilotFile{Path: copilotOpen}, srv.URL, (&clock{t0}).Now
		res, err = gm.Measure(ctx)
		collect(res.Warnings, err)
	}

	// Identifiants formatés.
	cc, gc := ClaudeCreds{AccessToken: fakeToken, ExpiresAt: t0}, CopilotCreds{Token: fakeToken}
	texts = append(texts,
		fmt.Sprintf("%v %+v %#v %s", cc, cc, cc, cc), fmt.Sprintf("%v %+v %#v", &cc, &cc, &cc),
		fmt.Sprintf("%v %+v %#v %s", gc, gc, gc, gc), fmt.Sprintf("%v %+v %#v", &gc, &gc, &gc),
		fmt.Sprintf("%v %+v", []ClaudeCreds{cc}, struct{ C CopilotCreds }{gc}),
	)

	// Mesureurs formatés après une mesure réussie (jeton en mémoire).
	cs := &fakeClaudeStore{creds: []ClaudeCreds{validClaude(fakeToken)}}
	cm := newTestClaude(cs, newScripted(t, httpReply{status: 200, body: claudeOK}), &clock{t0})
	gm := newTestCopilot(&fakeCopilotStore{tokens: []string{fakeToken}}, newScripted(t, httpReply{status: 200, body: copilotOK}))
	if _, err := cm.Measure(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := gm.Measure(ctx); err != nil {
		t.Fatal(err)
	}
	var meters []Meter = []Meter{cm, gm}
	texts = append(texts,
		fmt.Sprintf("%v %+v %#v %s", cm, cm, cm, cm), fmt.Sprintf("%v %+v %#v %s", *cm, *cm, *cm, *cm),
		fmt.Sprintf("%v %+v %#v %s", gm, gm, gm, gm), fmt.Sprintf("%v %+v %#v %s", *gm, *gm, *gm, *gm),
		fmt.Sprintf("%v %+v %#v", meters, meters, meters),
		fmt.Sprintf("%v %+v %#v", struct{ M ClaudeMeter }{*cm}, struct{ M CopilotMeter }{*gm}, struct{ M *ClaudeMeter }{cm}),
	)

	if len(texts) < 20 {
		t.Fatalf("trop peu de textes vérifiés : %d", len(texts))
	}
	for _, text := range texts {
		if strings.Contains(text, "FAUX-SECRET") {
			t.Errorf("le jeton apparaît : %s", text)
		}
	}
}

// Trousseau refusé ou sans réponse : macOS ne retient pas le refus et
// redemanderait à chaque lecture ; la lecture suivante attend donc au moins
// l'intervalle (30 min au moins), une seule lecture par attente. L'élément
// absent (44) ne fait aucune demande : réessai à la minute.
func TestKeychainDeniedWaits(t *testing.T) {
	for _, tc := range []struct {
		name     string
		interval time.Duration
		code     int
		err      error
		want     time.Duration
		status   core.QuotaStatus
	}{
		{"refusé (51)", 0, 51, errors.New("exit status 51"), KeychainRecheck, core.QuotaKeychainDenied},
		{"sans réponse (délai)", 0, -1, context.DeadlineExceeded, KeychainRecheck, core.QuotaKeychainDenied},
		{"intervalle plus long", 40 * time.Minute, 51, errors.New("exit status 51"), 40 * time.Minute, core.QuotaKeychainDenied},
		{"élément absent (44)", 0, 44, errors.New("exit status 44"), Recheck, core.QuotaNoCredentials},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reads := 0
			k := &Keychain{Service: KeychainService, Run: func(context.Context, ...string) ([]byte, int, error) {
				reads++
				return nil, tc.code, tc.err
			}}
			srv := newScripted(t, httpReply{status: 200, body: claudeOK})
			clk := &syncClock{now: t0}
			pub := &recorder{}
			p := &Poller{Provider: Claude, Meter: newTestClaude(k, srv, &clock{t0}), Publish: pub.publish, Now: clk.Now,
				Jitter: func(d time.Duration) time.Duration { return d }}
			if tc.interval > 0 {
				p.Configure(tc.interval, 0)
			}
			for i := range 3 {
				if wait := p.Poll(context.Background()); wait != tc.want {
					t.Fatalf("mesure %d : attente %s, attendu %s", i, wait, tc.want)
				}
				if reads != i+1 {
					t.Fatalf("mesure %d : %d lectures du trousseau", i, reads)
				}
				clk.Add(tc.want)
			}
			if srv.count() != 0 {
				t.Errorf("%d requêtes sans jeton", srv.count())
			}
			if q := pub.last(t); q.Status != tc.status {
				t.Errorf("statut %q, attendu %q", q.Status, tc.status)
			}
			inc := p.Details().Incident
			if tc.status == core.QuotaKeychainDenied && (inc == nil || !strings.Contains(inc.Text, "autorise agent-beacon dans la fenêtre de macOS, ou désactive quotas.claude.enabled")) {
				t.Errorf("incident %+v", inc)
			}
			if d := p.Details(); d.Status != tc.status {
				t.Errorf("Details.Status %q, attendu %q", d.Status, tc.status)
			}
		})
	}
}
