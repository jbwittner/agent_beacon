package dashboard

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/feed"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/link"
)

func get(s *Server, url string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
	return rec
}

func newServer() *Server {
	return &Server{Latest: &feed.Latest{}, Monitor: &link.Monitor{}, Now: func() time.Time { return t0 }}
}

func TestIndexIsServedWithPolicy(t *testing.T) {
	rec := get(newServer(), "http://127.0.0.1:7342/")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "/v1/state") {
		t.Fatalf("code %d : %.80s", rec.Code, rec.Body.String())
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") {
		t.Errorf("CSP : %q", csp)
	}
	if rec := get(newServer(), "http://127.0.0.1:7342/autre"); rec.Code != http.StatusNotFound {
		t.Errorf("chemin inconnu : %d", rec.Code)
	}
}

func TestStateBeforeFirstRefresh(t *testing.T) {
	rec := get(newServer(), "http://localhost:7342/v1/state")
	var page Page
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("code %d, %v : %s", rec.Code, err, rec.Body.String())
	}
	if page.Providers == nil || len(page.Providers) != 0 || page.Link.Connected {
		t.Errorf("page vide attendue : %+v", page)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control : %q", rec.Header().Get("Cache-Control"))
	}
}

func TestForeignHostRefused(t *testing.T) {
	// DNS rebinding : un nom de domaine qui pointe vers 127.0.0.1.
	for _, url := range []string{"http://attacker.example:7342/", "http://attacker.example:7342/v1/state"} {
		if rec := get(newServer(), url); rec.Code != http.StatusForbidden {
			t.Errorf("%s : %d", url, rec.Code)
		}
	}
}
