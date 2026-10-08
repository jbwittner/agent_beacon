package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/link"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

var t0 = time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)

func newServer() (*Server, *bytes.Buffer) {
	var logs bytes.Buffer
	return &Server{
		Stores:  NewStores(),
		Monitor: &link.Monitor{},
		MaxAge:  5 * time.Minute,
		Log:     log.New(&logs, "", 0),
		Now:     func() time.Time { return t0 },
	}, &logs
}

func call(t *testing.T, s *Server, method, path, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(method, "http://127.0.0.1:7341"+path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	data, _ := io.ReadAll(rec.Result().Body)
	return rec.Code, string(data)
}

func TestPutQuotaGoesToTheStoreAsTestData(t *testing.T) {
	s, _ := newServer()
	code, body := call(t, s, http.MethodPut, "/v1/quota",
		`{"provider":"claude","five_hour":{"used":0.62,"reset_in_s":5400},"seven_day":null}`)
	if code != http.StatusOK {
		t.Fatalf("code %d : %s", code, body)
	}
	var resp QuotaResponse
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatal(err)
	}
	want := `{"quota":{"provider":"claude","test":true,"age_s":0,"five_hour":{"used":0.62,"reset_in_s":5400},"seven_day":null}}`
	if resp.Line != want || resp.State != "fresh" || len(resp.Warnings) != 0 {
		t.Errorf("réponse %+v, ligne attendue %s", resp, want)
	}

	changed, _, _ := s.Stores[quota.Claude].Refresh(t0)
	if !changed || s.Stores[quota.Claude].Current() == nil || !s.Stores[quota.Claude].Current().Test {
		t.Errorf("instantané non déposé comme donnée de test : changed=%v %+v", changed, s.Stores[quota.Claude].Current())
	}
	if changed, _, _ := s.Stores[quota.Claude].Refresh(t0); changed {
		t.Error("un dépôt ne doit être signalé qu'une fois")
	}
}

func TestPutQuotaReportsWarnings(t *testing.T) {
	s, logs := newServer()
	code, body := call(t, s, http.MethodPut, "/v1/quota", `{"provider":"claude","five_hour":{"used":-1}}`)
	if code != http.StatusOK || !strings.Contains(body, "five_hour.used invalide") {
		t.Errorf("code %d : %s", code, body)
	}
	if !strings.Contains(logs.String(), "five_hour.used invalide") {
		t.Errorf("avertissement non journalisé : %q", logs.String())
	}
}

func TestPutQuotaStaleIsSaid(t *testing.T) {
	s, _ := newServer()
	_, body := call(t, s, http.MethodPut, "/v1/quota",
		`{"provider":"claude","acquired_at":"2026-01-01T00:00:00Z","five_hour":{"used":0.5}}`)
	if !strings.Contains(body, `"state": "stale"`) || !strings.Contains(body, `\"five_hour\":null`) {
		t.Errorf("mesure ancienne : %s", body)
	}
}

func TestPutQuotaRejectsUnusableBodies(t *testing.T) {
	for name, body := range map[string]string{
		"JSON illisible":    `{"provider":`,
		"autre fournisseur": `{"provider":"openai"}`,
		"vide":              ``,
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := newServer()
			code, resp := call(t, s, http.MethodPut, "/v1/quota", body)
			if code != http.StatusBadRequest || !strings.Contains(resp, `"error"`) {
				t.Errorf("code %d : %s", code, resp)
			}
			if s.Stores[quota.Claude].Current() != nil {
				t.Error("rien ne doit être déposé")
			}
		})
	}
}

func TestPutQuotaRejectsLargeBodies(t *testing.T) {
	s, _ := newServer()
	code, _ := call(t, s, http.MethodPut, "/v1/quota", `{"provider":"claude","x":"`+strings.Repeat("a", maxBodyBytes)+`"}`)
	if code != http.StatusRequestEntityTooLarge {
		t.Errorf("code %d, attendu 413", code)
	}
}

func TestOnlyDeclaredRoutes(t *testing.T) {
	s, _ := newServer()
	if code, _ := call(t, s, http.MethodPost, "/v1/quota", `{"provider":"claude"}`); code != http.StatusMethodNotAllowed {
		t.Errorf("POST : code %d, attendu 405", code)
	}
	if code, _ := call(t, s, http.MethodGet, "/v1/autre", ""); code != http.StatusNotFound {
		t.Errorf("route inconnue : code %d, attendu 404", code)
	}
}

func TestStatus(t *testing.T) {
	s, _ := newServer()
	code, body := call(t, s, http.MethodGet, "/v1/status", "")
	if code != http.StatusOK || !strings.Contains(body, `"state": "none"`) || !strings.Contains(body, `"next_line": "{\"provider\":\"claude\"}"`) {
		t.Errorf("sans instantané : %d %s", code, body)
	}

	call(t, s, http.MethodPut, "/v1/quota", `{"provider":"claude","five_hour":{"used":0.5}}`)
	s.Now = func() time.Time { return t0.Add(42 * time.Second) }
	_, body = call(t, s, http.MethodGet, "/v1/status", "")
	var resp StatusResponse
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Quotas[quota.Claude].State != "fresh" || resp.Quotas[quota.Claude].AgeS == nil || *resp.Quotas[quota.Claude].AgeS != 42 {
		t.Errorf("état %+v", resp.Quotas)
	}
	// L'instantané est rendu dans le format d'entrée (heures absolues).
	if !strings.Contains(body, `"five_hour": {`) || !strings.Contains(body, `"used": 0.5`) ||
		!strings.Contains(body, `"acquired_at": "2026-10-08T12:00:00Z"`) {
		t.Errorf("instantané absent de l'état : %s", body)
	}
	if resp.Link.Connected {
		t.Error("aucune liaison ouverte dans ce test")
	}
}

func TestRefusesNonLocalHost(t *testing.T) {
	s, _ := newServer()
	req := httptest.NewRequest(http.MethodGet, "http://attaquant.example:7341/v1/status", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("Host non local : code %d, attendu 403", rec.Code)
	}
	for _, host := range []string{"localhost", "127.0.0.1", "::1"} {
		if !IsLoopback(host) {
			t.Errorf("%s doit être local", host)
		}
	}
	if IsLoopback("0.0.0.0") || IsLoopback("192.168.1.10") {
		t.Error("adresse non locale acceptée")
	}
}

func TestPutCopilotGoesToItsOwnStore(t *testing.T) {
	s, _ := newServer()
	code, body := call(t, s, http.MethodPut, "/v1/quota",
		`{"provider":"copilot","month":{"used":0.3952,"reset_in_s":2073600,"count":2371,"limit":6000}}`)
	if code != http.StatusOK {
		t.Fatalf("code %d : %s", code, body)
	}
	var resp QuotaResponse
	json.Unmarshal([]byte(body), &resp)
	want := `{"quota":{"provider":"copilot","test":true,"age_s":0,"month":{"used":0.3952,"reset_in_s":2073600,"count":2371,"limit":6000}}}`
	if resp.Line != want {
		t.Errorf("ligne %s\nattendu %s", resp.Line, want)
	}
	if s.Stores[quota.Claude].Current() != nil || s.Stores[quota.Copilot].Current() == nil {
		t.Error("instantané déposé chez le mauvais fournisseur")
	}

	_, body = call(t, s, http.MethodGet, "/v1/status", "")
	if !strings.Contains(body, `"copilot": {`) || !strings.Contains(body, `"count": 2371`) {
		t.Errorf("état sans Copilot : %s", body)
	}
}
