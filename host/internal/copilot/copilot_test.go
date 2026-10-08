package copilot

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

var t0 = time.Date(2026, 10, 8, 8, 38, 7, 0, time.UTC)

// Réponse observée sur un compte Business (champs sans rapport retirés).
const businessBody = `{
  "copilot_plan": "business",
  "login": "quelquun",
  "quota_reset_date": "2026-11-01",
  "quota_reset_date_utc": "2026-11-01T00:00:00.000Z",
  "quota_snapshots": {
    "chat": {"unlimited": true, "entitlement": 0, "remaining": 0, "percent_remaining": 100.0},
    "completions": {"unlimited": true, "entitlement": 0, "remaining": 0, "percent_remaining": 100.0},
    "premium_interactions": {
      "overage_count": 0, "overage_permitted": true, "percent_remaining": 60.4,
      "quota_id": "premium_interactions", "quota_remaining": 3629.0, "unlimited": false,
      "timestamp_utc": "2026-10-08T08:38:07.789Z", "has_quota": true, "quota_reset_at": 0,
      "token_based_billing": true, "credits_used": 2371, "overage_entitlement": 0,
      "remaining": 3629, "entitlement": 6000
    }
  }
}`

// --- Réponse -------------------------------------------------------------------

func TestParseBusinessUser(t *testing.T) {
	snap, warnings, err := ParseUser([]byte(businessBody), t0)
	if err != nil || len(warnings) != 0 {
		t.Fatalf("err=%v warnings=%v", err, warnings)
	}
	m := snap.Month
	if snap.Provider != quota.Copilot || snap.Test || !snap.AcquiredAt.Equal(t0) || m == nil {
		t.Fatalf("instantané %+v", snap)
	}
	if *m.Count != (quota.Count{Used: 2371, Limit: 6000}) || m.Used != 2371.0/6000 {
		t.Errorf("crédits %+v, part %g", *m.Count, m.Used)
	}
	if !m.ResetsAt.Equal(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("reset %v", m.ResetsAt)
	}
	if snap.FiveHour != nil || snap.SevenDay != nil {
		t.Error("fenêtres de Claude inventées")
	}
}

func TestOverageCountsAboveTheLimit(t *testing.T) {
	body := `{"quota_reset_date":"2026-11-01","quota_snapshots":{"premium_interactions":{"entitlement":300,"remaining":0,"overage_count":24}}}`
	snap, _, _ := ParseUser([]byte(body), t0)
	if *snap.Month.Count != (quota.Count{Used: 324, Limit: 300}) || snap.Month.Used != 1.08 {
		t.Errorf("dépassement : %+v, %g", *snap.Month.Count, snap.Month.Used)
	}
	if !snap.Month.ResetsAt.Equal(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("date seule : minuit UTC attendu, %v", snap.Month.ResetsAt)
	}
}

func TestMissingOrUnusablePremiumQuota(t *testing.T) {
	for name, body := range map[string]string{
		"absent":    `{"quota_snapshots":{"chat":{"unlimited":true}}}`,
		"illimité":  `{"quota_snapshots":{"premium_interactions":{"unlimited":true,"entitlement":0}}}`,
		"sans rien": `{"quota_snapshots":{"premium_interactions":{"unlimited":false}}}`,
		"pas objet": `{"quota_snapshots":{"premium_interactions":3}}`,
	} {
		snap, warnings, err := ParseUser([]byte(body), t0)
		if err != nil || snap.Month != nil || len(warnings) == 0 {
			t.Errorf("%s : fenêtre absente avec avertissement attendue (%+v, %v, %v)", name, snap.Month, warnings, err)
		}
	}
}

func TestPercentOnlyHasNoCount(t *testing.T) {
	body := `{"quota_reset_date_utc":"2026-11-01T00:00:00.000Z","quota_snapshots":{"premium_interactions":{"percent_remaining":75}}}`
	snap, warnings, _ := ParseUser([]byte(body), t0)
	if snap.Month == nil || snap.Month.Used != 0.25 || snap.Month.Count != nil || len(warnings) != 1 {
		t.Errorf("pourcentage seul : %+v %v", snap.Month, warnings)
	}
}

func TestUnreadableResetIsUnknown(t *testing.T) {
	body := `{"quota_reset_date":"bientôt","quota_snapshots":{"premium_interactions":{"entitlement":300,"remaining":100}}}`
	snap, warnings, _ := ParseUser([]byte(body), t0)
	if snap.Month == nil || snap.Month.ResetKnown() || len(warnings) != 1 {
		t.Errorf("reset illisible : %+v %v", snap.Month, warnings)
	}
}

func TestParseUserRejectsNonObject(t *testing.T) {
	if _, _, err := ParseUser([]byte("<html>"), t0); err == nil {
		t.Error("erreur attendue")
	}
}

// --- Client --------------------------------------------------------------------

func TestClientSendsTokenAndMapsStatuses(t *testing.T) {
	var got http.Header
	status, headers := http.StatusOK, map[string]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		w.WriteHeader(status)
		fmt.Fprint(w, businessBody)
	}))
	defer server.Close()
	client := NewClient(nil)
	client.URL = server.URL

	body, err := client.Fetch(context.Background(), "gho_secret")
	if err != nil || !strings.Contains(string(body), "premium_interactions") {
		t.Fatalf("200 : %v", err)
	}
	if got.Get("Authorization") != "token gho_secret" || got.Get("User-Agent") != "beacon-host (agent_beacon)" {
		t.Errorf("en-têtes %v", got)
	}

	for _, c := range []struct {
		status  int
		headers map[string]string
		check   func(error) bool
	}{
		{401, nil, func(err error) bool { return errors.Is(err, ErrUnauthorized) }},
		{403, nil, func(err error) bool { return errors.Is(err, ErrForbidden) }},
		{404, nil, func(err error) bool { return errors.Is(err, ErrNoCopilot) }},
		{429, map[string]string{"Retry-After": "120"}, func(err error) bool {
			var limited *quota.RateLimitError
			return errors.As(err, &limited) && limited.RetryAfter == 2*time.Minute
		}},
		{403, map[string]string{"X-RateLimit-Remaining": "0"}, func(err error) bool {
			var limited *quota.RateLimitError
			return errors.As(err, &limited)
		}},
		{502, nil, func(err error) bool {
			var status *StatusError
			return errors.As(err, &status) && status.Code == 502
		}},
	} {
		status, headers = c.status, c.headers
		_, err := client.Fetch(context.Background(), "gho_secret")
		if !c.check(err) || strings.Contains(fmt.Sprint(err), "gho_secret") {
			t.Errorf("%d %v : %v", c.status, c.headers, err)
		}
	}
}

func TestClientRefusesRedirects(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("le jeton a suivi une redirection")
	}))
	defer target.Close()
	server := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusFound))
	defer server.Close()
	client := NewClient(nil)
	client.URL = server.URL
	if _, err := client.Fetch(context.Background(), "gho_secret"); err == nil {
		t.Error("redirection acceptée")
	}
}

// --- Identifiants ----------------------------------------------------------------

func TestReadOpenCodeAuth(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	os.WriteFile(path, []byte(`{"github-copilot":{"type":"oauth","refresh":"gho_abc","access":"tid=xyz","expires":0},"anthropic":{"type":"api","key":"sk"}}`), 0o600)
	creds, warnings, err := (&File{Path: path}).Read(context.Background())
	if err != nil || creds.Token != "gho_abc" || len(warnings) != 0 {
		t.Fatalf("%v %v %v", creds.Token == "gho_abc", warnings, err)
	}
	if strings.Contains(fmt.Sprintf("%v %#v", creds, creds), "gho_abc") {
		t.Error("jeton affiché")
	}
}

func TestOpenCodeAuthErrors(t *testing.T) {
	dir := t.TempDir()
	for name, c := range map[string]struct {
		content string
		want    error
	}{
		"absent":        {"", ErrNoCredentials},
		"sans copilot":  {`{"anthropic":{"type":"api"}}`, ErrNoCredentials},
		"sans jeton":    {`{"github-copilot":{"type":"oauth"}}`, ErrCredentialsCorrupt},
		"json invalide": {`{"github-copilot":{"refresh":"gho_abc"`, ErrCredentialsCorrupt},
	} {
		path := filepath.Join(dir, name+".json")
		if c.content != "" {
			os.WriteFile(path, []byte(c.content), 0o600)
		}
		_, _, err := (&File{Path: path}).Read(context.Background())
		if !errors.Is(err, c.want) || strings.Contains(fmt.Sprint(err), "gho_abc") {
			t.Errorf("%s : %v", name, err)
		}
	}
}

func TestLoosePermissionsWarn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	os.WriteFile(path, []byte(`{"github-copilot":{"refresh":"gho_abc"}}`), 0o644)
	if _, warnings, err := (&File{Path: path}).Read(context.Background()); err != nil || len(warnings) != 1 {
		t.Errorf("avertissement attendu : %v %v", warnings, err)
	}
}

// --- Mesure ----------------------------------------------------------------------

type fakeStore struct {
	creds Credentials
	err   error
	reads int
}

func (s *fakeStore) Read(context.Context) (Credentials, []string, error) {
	s.reads++
	return s.creds, nil, s.err
}

func (s *fakeStore) Describe() string                      { return "faux stockage" }
func (s *fakeStore) Present(context.Context) (bool, error) { return s.err == nil, nil }

// fakeFetcher rend les réponses prévues dans l'ordre (la dernière se répète).
type fakeFetcher struct {
	errs   []error
	tokens []string
}

func (f *fakeFetcher) Fetch(_ context.Context, token string) ([]byte, error) {
	f.tokens = append(f.tokens, token)
	if err := f.errs[min(len(f.tokens), len(f.errs))-1]; err != nil {
		return nil, err
	}
	return []byte(businessBody), nil
}

func status(err error) quota.Status {
	var unavailable *quota.UnavailableError
	if errors.As(err, &unavailable) {
		return unavailable.Status
	}
	return ""
}

func newMeter(store *fakeStore, fetcher *fakeFetcher) *Meter {
	return &Meter{Store: store, Client: fetcher, Now: func() time.Time { return t0 }}
}

func TestTokenIsReadOnceAndUsed(t *testing.T) {
	store := &fakeStore{creds: Credentials{Token: "a"}}
	fetcher := &fakeFetcher{errs: []error{nil}}
	m := newMeter(store, fetcher)
	for range 2 {
		snap, _, requested, err := m.Measure(context.Background())
		if err != nil || !requested || snap.Month == nil {
			t.Fatalf("mesure : %v", err)
		}
	}
	if store.reads != 1 || !slices.Equal(fetcher.tokens, []string{"a", "a"}) {
		t.Errorf("lectures %d, jetons %v", store.reads, fetcher.tokens)
	}
}

func TestMissingTokenMakesNoRequest(t *testing.T) {
	fetcher := &fakeFetcher{errs: []error{nil}}
	m := newMeter(&fakeStore{err: ErrNoCredentials}, fetcher)
	_, _, requested, err := m.Measure(context.Background())
	if requested || status(err) != quota.NoCredentials || len(fetcher.tokens) != 0 {
		t.Errorf("requested=%v err=%v", requested, err)
	}
}

func Test401RereadsOnceThenRefuses(t *testing.T) {
	store := &fakeStore{creds: Credentials{Token: "a"}}
	fetcher := &fakeFetcher{errs: []error{ErrUnauthorized}}
	m := newMeter(store, fetcher)
	_, _, _, err := m.Measure(context.Background())
	if status(err) != quota.AuthRefused || len(fetcher.tokens) != 2 || store.reads != 2 {
		t.Errorf("%v, %d appels, %d lectures", err, len(fetcher.tokens), store.reads)
	}

	// OpenCode s'est reconnecté : le jeton est relu à la mesure suivante.
	store.creds = Credentials{Token: "b"}
	fetcher.errs = []error{nil}
	if _, _, _, err := m.Measure(context.Background()); err != nil || fetcher.tokens[len(fetcher.tokens)-1] != "b" {
		t.Errorf("reprise : %v %v", err, fetcher.tokens)
	}
}

func TestNoCopilotAccessIsRefused(t *testing.T) {
	for _, httpErr := range []error{ErrForbidden, ErrNoCopilot} {
		m := newMeter(&fakeStore{creds: Credentials{Token: "a"}}, &fakeFetcher{errs: []error{httpErr}})
		if _, _, _, err := m.Measure(context.Background()); status(err) != quota.AuthRefused {
			t.Errorf("%v : %v", httpErr, err)
		}
	}
}

func TestTransientErrorIsNotABlock(t *testing.T) {
	m := newMeter(&fakeStore{creds: Credentials{Token: "a"}}, &fakeFetcher{errs: []error{&StatusError{Code: 503}}})
	if _, _, requested, err := m.Measure(context.Background()); err == nil || status(err) != "" || !requested {
		t.Errorf("503 : %v", err)
	}
}

func TestFractionalRemainingCountsLikeGitHub(t *testing.T) {
	// Réponse observée : credits_used 2400 pour quota_remaining 3599.7.
	body := `{"quota_reset_date_utc":"2026-11-01T00:00:00.000Z","quota_snapshots":{"premium_interactions":` +
		`{"entitlement":6000,"remaining":3599,"quota_remaining":3599.7,"credits_used":2400,"overage_count":0}}}`
	snap, _, _ := ParseUser([]byte(body), t0)
	if *snap.Month.Count != (quota.Count{Used: 2400, Limit: 6000}) {
		t.Errorf("crédits %+v, attendu 2400 comme credits_used", *snap.Month.Count)
	}
	if want := (6000 - 3599.7) / 6000; snap.Month.Used != want {
		t.Errorf("part %g, attendu %g", snap.Month.Used, want)
	}
}

func TestPresentLooksForCopilotOnly(t *testing.T) {
	dir := t.TempDir()
	for name, c := range map[string]struct {
		content string
		want    bool
		wantErr error
	}{
		"connecté":      {`{"github-copilot":{"refresh":"gho_abc"}}`, true, nil},
		"absent":        {"", false, nil},
		"sans copilot":  {`{"anthropic":{"type":"api"}}`, false, nil},
		"json invalide": {`{"github-copilot":{"refresh":"gho_abc"`, false, ErrCredentialsCorrupt},
	} {
		path := filepath.Join(dir, name+".json")
		if c.content != "" {
			os.WriteFile(path, []byte(c.content), 0o600)
		}
		ok, err := (&File{Path: path}).Present(context.Background())
		if ok != c.want || !errors.Is(err, c.wantErr) || strings.Contains(fmt.Sprint(err), "gho_abc") {
			t.Errorf("%s : %v, %v", name, ok, err)
		}
	}
}
