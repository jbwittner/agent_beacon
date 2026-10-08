package claude

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

var t0 = time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)

// Réponse inspirée de celle rapportée par JB (#14), avec des clés en plus.
const usageBody = `{
	"five_hour": {"utilization": 3.0, "resets_at": "2026-10-08T14:59:59.943648+00:00"},
	"seven_day": {"utilization": 6.0, "resets_at": "2026-10-13T09:00:00+02:00"},
	"seven_day_opus": {"utilization": 40.0, "resets_at": null},
	"extra_usage": {"is_enabled": false},
	"seven_day_breakdown": {"as_of": "2020-01-01T00:00:00Z"}
}`

// testClient vise un serveur de test en TLS, avec son certificat.
func testClient(server *httptest.Server) *Client {
	c := NewClient(server.Client().Transport)
	c.URL = server.URL + "/api/oauth/usage"
	return c
}

func TestFetchSendsExpectedRequest(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/oauth/usage" {
			t.Errorf("requête %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer "+fakeToken {
			t.Errorf("Authorization mal formé")
		}
		if got := r.Header.Get("anthropic-beta"); got != BetaHeader {
			t.Errorf("anthropic-beta = %q", got)
		}
		w.Write([]byte(usageBody))
	}))
	defer server.Close()

	body, err := testClient(server).Fetch(context.Background(), fakeToken)
	if err != nil || string(body) != usageBody {
		t.Fatalf("Fetch : %v, %q", err, body)
	}
}

func TestFetchErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		header map[string]string
		check  func(error) bool
	}{
		{"401", 401, nil, func(err error) bool { return errors.Is(err, ErrUnauthorized) }},
		{"403", 403, nil, func(err error) bool { return errors.Is(err, ErrForbidden) }},
		{"429 Retry-After", 429, map[string]string{"Retry-After": "120"}, func(err error) bool {
			var limited *quota.RateLimitError
			return errors.As(err, &limited) && limited.RetryAfter == 2*time.Minute
		}},
		{"429 sans Retry-After", 429, nil, func(err error) bool {
			var limited *quota.RateLimitError
			return errors.As(err, &limited) && limited.RetryAfter == 0
		}},
		{"503", 503, nil, func(err error) bool {
			var status *StatusError
			return errors.As(err, &status) && status.Code == 503
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				for k, v := range c.header {
					w.Header().Set(k, v)
				}
				w.WriteHeader(c.status)
				w.Write([]byte(`{"error":"jeton ` + fakeToken + `"}`))
			}))
			defer server.Close()
			_, err := testClient(server).Fetch(context.Background(), fakeToken)
			if !c.check(err) {
				t.Fatalf("erreur inattendue : %v", err)
			}
			if strings.Contains(err.Error(), "FAUX") {
				t.Errorf("l'erreur cite le secret : %v", err)
			}
		})
	}
}

func TestFetchTimeoutIsNotAnAuthError(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	defer server.Close()
	defer close(release)
	client := testClient(server)
	client.HTTP.Timeout = 50 * time.Millisecond
	_, err := client.Fetch(context.Background(), fakeToken)
	if err == nil || errors.Is(err, ErrUnauthorized) || strings.Contains(err.Error(), "FAUX") {
		t.Errorf("délai dépassé : %v", err)
	}
}

func TestFetchBodyIsLimited(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(strings.Repeat(" ", maxBodyBytes+1)))
	}))
	defer server.Close()
	if _, err := testClient(server).Fetch(context.Background(), fakeToken); err == nil {
		t.Error("corps trop grand accepté")
	}
}

func TestFetchRefusesInvalidCertificate(t *testing.T) {
	var reached atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Store(true) }))
	defer server.Close()
	client := NewClient(nil) // transport par défaut : le certificat de test n'est pas reconnu
	client.URL = server.URL
	if _, err := client.Fetch(context.Background(), fakeToken); err == nil {
		t.Error("certificat invalide accepté")
	}
	if reached.Load() {
		t.Error("requête (et jeton) envoyée malgré le certificat invalide")
	}
}

func TestFetchRefusesRedirect(t *testing.T) {
	var leaked atomic.Bool
	elsewhere := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked.Store(true)
		w.Write([]byte(usageBody))
	}))
	defer elsewhere.Close()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL, http.StatusFound)
	}))
	defer server.Close()

	if _, err := testClient(server).Fetch(context.Background(), fakeToken); err == nil {
		t.Error("redirection suivie")
	}
	if leaked.Load() {
		t.Error("le jeton est parti vers la cible de la redirection")
	}
}

func TestRetryAfter(t *testing.T) {
	if d := retryAfter("30", t0); d != 30*time.Second {
		t.Errorf("secondes : %s", d)
	}
	if d := retryAfter(t0.Add(time.Minute).Format(http.TimeFormat), t0); d != time.Minute {
		t.Errorf("date HTTP : %s", d)
	}
	for _, v := range []string{"", "-5", "bientôt", t0.Add(-time.Minute).Format(http.TimeFormat)} {
		if d := retryAfter(v, t0); d != 0 {
			t.Errorf("%q : %s", v, d)
		}
	}
}

func TestParseUsageNominal(t *testing.T) {
	snap, warnings, err := ParseUsage([]byte(usageBody), t0)
	if err != nil || len(warnings) != 0 {
		t.Fatalf("%v, avertissements %v", err, warnings)
	}
	if snap.Provider != "claude" || snap.Test || !snap.AcquiredAt.Equal(t0) {
		t.Errorf("instantané %+v", snap)
	}
	if snap.FiveHour.Used != 0.03 || snap.SevenDay.Used != 0.06 {
		t.Errorf("pourcentages : %v / %v", snap.FiveHour.Used, snap.SevenDay.Used)
	}
	if want := time.Date(2026, 10, 8, 14, 59, 59, 943648000, time.UTC); !snap.FiveHour.ResetsAt.Equal(want) {
		t.Errorf("reset 5 h %v, attendu %v", snap.FiveHour.ResetsAt, want)
	}
	if want := time.Date(2026, 10, 13, 7, 0, 0, 0, time.UTC); !snap.SevenDay.ResetsAt.Equal(want) {
		t.Errorf("reset 7 j %v, attendu %v", snap.SevenDay.ResetsAt, want)
	}
}

func TestParseUsageMeasuredZeroAndOverflow(t *testing.T) {
	snap, _, _ := ParseUsage([]byte(`{"five_hour":{"utilization":0,"resets_at":null},"seven_day":{"utilization":108.5}}`), t0)
	if snap.FiveHour == nil || snap.FiveHour.Used != 0 || snap.FiveHour.ResetKnown() {
		t.Errorf("zéro mesuré à garder, reset inconnu : %+v", snap.FiveHour)
	}
	if snap.SevenDay == nil || snap.SevenDay.Used != 1.085 {
		t.Errorf("dépassement à garder : %+v", snap.SevenDay)
	}
}

func TestParseUsageMissingWindows(t *testing.T) {
	snap, warnings, err := ParseUsage([]byte(`{"five_hour":null}`), t0)
	if err != nil {
		t.Fatal(err)
	}
	if snap.FiveHour != nil || snap.SevenDay != nil {
		t.Errorf("fenêtres absentes attendues : %+v", snap)
	}
	// null : Anthropic ne la fournit pas ; clé absente : à signaler (#14).
	if len(warnings) != 1 || !strings.HasPrefix(warnings[0], "seven_day absente") {
		t.Errorf("avertissements %v", warnings)
	}
}

func TestParseUsageInvalidWindowKeepsTheOther(t *testing.T) {
	for name, window := range map[string]string{
		"sans utilization":    `{"resets_at":"2026-10-08T15:00:00Z"}`,
		"utilization null":    `{"utilization":null}`,
		"utilization texte":   `{"utilization":"3.0"}`,
		"utilization négatif": `{"utilization":-1}`,
		"pas un objet":        `3.0`,
	} {
		t.Run(name, func(t *testing.T) {
			snap, warnings, err := ParseUsage([]byte(`{"five_hour":`+window+`,"seven_day":{"utilization":6.0}}`), t0)
			if err != nil {
				t.Fatal(err)
			}
			if snap.FiveHour != nil {
				t.Errorf("fenêtre invalide gardée : %+v", snap.FiveHour)
			}
			if snap.SevenDay == nil || snap.SevenDay.Used != 0.06 {
				t.Errorf("l'autre fenêtre doit rester : %+v", snap.SevenDay)
			}
			if len(warnings) != 1 || !strings.HasPrefix(warnings[0], "five_hour") {
				t.Errorf("un avertissement five_hour attendu : %v", warnings)
			}
		})
	}
}

func TestParseUsageInvalidResetKeepsValue(t *testing.T) {
	for name, reset := range map[string]string{"texte": `"demain"`, "nombre": `1791460800`} {
		t.Run(name, func(t *testing.T) {
			snap, warnings, _ := ParseUsage([]byte(`{"five_hour":{"utilization":3.0,"resets_at":`+reset+`},"seven_day":null}`), t0)
			if snap.FiveHour == nil || snap.FiveHour.Used != 0.03 || snap.FiveHour.ResetKnown() {
				t.Errorf("valeur gardée, reset inconnu attendus : %+v", snap.FiveHour)
			}
			if len(warnings) != 1 {
				t.Errorf("un avertissement attendu : %v", warnings)
			}
		})
	}
}

func TestParseUsageUnusable(t *testing.T) {
	for _, body := range []string{``, `[1]`, `"texte"`, `{"five_hour":`} {
		if _, _, err := ParseUsage([]byte(body), t0); err == nil {
			t.Errorf("%q accepté", body)
		}
	}
}
