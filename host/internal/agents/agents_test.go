package agents

import (
	"bytes"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

var t0 = time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)

const password = "mot-de-passe-du-service"

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// fakeOpenCode : service OpenCode qui rend `active` pour les sessions en
// cours et `sessions[id]` pour chacune (absente : 404), aux requêtes
// authentifiées.
type fakeOpenCode struct {
	active   string
	sessions map[string]string
}

func (f *fakeOpenCode) serve(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "opencode" || pass != password {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/api/session/active" {
			fmt.Fprint(w, f.active)
			return
		}
		body, found := f.sessions[strings.TrimPrefix(r.URL.Path, "/api/session/")]
		if !found {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		fmt.Fprint(w, body)
	}))
	t.Cleanup(server.Close)
	return server
}

// session : réponse de GET /api/session/<id>.
func session(provider, parent string) string {
	return fmt.Sprintf(`{"data":{"id":"x","parentID":%q,"title":"t","model":{"id":"m","providerID":%q}}}`, parent, provider)
}

// serviceFile écrit le fichier du service pointant sur `url`.
func serviceFile(t *testing.T, url string, pid int) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "service.json", fmt.Sprintf(`{"id":"x","version":"2.0.19","url":%q,"pid":%d,"password":%q}`, url, pid, password))
	return filepath.Join(dir, "service.json")
}

// newCounter : dossier Claude temporaire, processus 1 à 99 vivants, sans
// OpenCode.
func newCounter(t *testing.T) (*Counter, string) {
	dir := t.TempDir()
	return &Counter{ClaudeDir: dir, Alive: func(pid int) bool { return pid < 100 }}, dir
}

func TestCountsBusyClaudeCodeSessions(t *testing.T) {
	c, dir := newCounter(t)
	write(t, dir, "10.json", `{"pid":10,"sessionId":"a","status":"busy"}`)
	write(t, dir, "11.json", `{"pid":11,"sessionId":"b","status":"idle"}`)
	write(t, dir, "12.json", `{"pid":12,"sessionId":"c","status":"busy"}`)
	write(t, dir, "12.abc.key", `{"peerToken":"secret"}`)    // jamais lu
	write(t, dir, "500.json", `{"pid":500,"status":"busy"}`) // processus mort
	write(t, dir, "13.json", `pas du json`)
	write(t, dir, "14.json", `{"status":"busy"}`) // sans pid

	if !c.Refresh(t0) {
		t.Error("premier compte non signalé")
	}
	if got, want := c.Counts(), (Counts{Claude: 2}); got != want {
		t.Errorf("compte %v, attendu %v", got, want)
	}
	if c.Busy(quota.Claude) != 2 || c.Busy(quota.Copilot) != 0 {
		t.Errorf("par fournisseur : Claude %d, Copilot %d", c.Busy(quota.Claude), c.Busy(quota.Copilot))
	}
}

func TestMissingClaudeDirectoryCountsZero(t *testing.T) {
	c := &Counter{ClaudeDir: filepath.Join(t.TempDir(), "absent")}
	if c.Refresh(t0) || c.Counts() != (Counts{}) {
		t.Errorf("compte %v, attendu zéro sans changement", c.Counts())
	}
}

func TestRescansAtMostEveryInterval(t *testing.T) {
	c, dir := newCounter(t)
	c.Refresh(t0)
	write(t, dir, "10.json", `{"pid":10,"status":"busy"}`)

	if c.Refresh(t0.Add(time.Second)) {
		t.Error("relu avant l'intervalle")
	}
	if !c.Refresh(t0.Add(DefaultEvery)) || c.Counts().Claude != 1 {
		t.Errorf("nouvel agent non vu : %v", c.Counts())
	}

	// Fin du travail : le compte retombe, c'est un changement.
	write(t, dir, "10.json", `{"pid":10,"status":"idle"}`)
	if !c.Refresh(t0.Add(2*DefaultEvery)) || c.Counts().Claude != 0 {
		t.Errorf("fin du travail non vue : %v", c.Counts())
	}

	// Horloge reculée (réglage de l'heure) : relevé sans attendre.
	write(t, dir, "10.json", `{"pid":10,"status":"busy"}`)
	if !c.Refresh(t0) {
		t.Error("horloge reculée : pas de relevé")
	}
}

func TestOpenCodeSessionsGoToTheirModelProvider(t *testing.T) {
	oc := &fakeOpenCode{
		active: `{"data":{"ses_a":{"type":"running"},"ses_b":{"type":"running"},"ses_sub":{"type":"running"},"ses_ant":{"type":"running"},"ses_gone":{"type":"running"},"ses_c":{"type":"autre"}}}`,
		sessions: map[string]string{
			"ses_a":   session("github-copilot", ""),
			"ses_b":   session("github-copilot", ""),
			"ses_sub": session("github-copilot", "ses_a"), // sous-agent de ses_a
			"ses_ant": session("anthropic", ""),           // pas d'écran pour lui
			"ses_c":   session("github-copilot", ""),
			// ses_gone : supprimée entre les deux requêtes (404)
		},
	}
	server := oc.serve(t)
	c, dir := newCounter(t)
	write(t, dir, "10.json", `{"pid":10,"status":"busy"}`)
	c.OpenCode = &OpenCode{ServiceFile: serviceFile(t, server.URL, os.Getpid())}

	if !c.Refresh(t0) || c.Counts() != (Counts{Claude: 1, Copilot: 2}) || c.Busy(quota.Copilot) != 2 {
		t.Errorf("compte %v, attendu Claude 1 (Claude Code), Copilot 2", c.Counts())
	}
	oc.active = `{"data":{}}`
	if !c.Refresh(t0.Add(DefaultEvery)) || c.Counts().Copilot != 0 {
		t.Errorf("fin des sessions non vue : %v", c.Counts())
	}
}

func TestOpenCodeServiceAbsentIsNotAnError(t *testing.T) {
	// Fichier absent : service jamais lancé.
	o := &OpenCode{ServiceFile: filepath.Join(t.TempDir(), "service.json")}
	if n, err := active(o); len(n) != 0 || err != nil {
		t.Errorf("sans fichier : %v, %v", n, err)
	}
	// Processus du service disparu (arrêt brutal) : fichier ignoré.
	o.ServiceFile = serviceFile(t, "http://127.0.0.1:1", 999999)
	if n, err := active(o); len(n) != 0 || err != nil {
		t.Errorf("service mort : %v, %v", n, err)
	}
	// Service arrêté entre-temps : connexion refusée.
	server := httptest.NewServer(http.NotFoundHandler())
	url := server.URL
	server.Close()
	o.ServiceFile = serviceFile(t, url, os.Getpid())
	if n, err := active(o); len(n) != 0 || err != nil {
		t.Errorf("connexion refusée : %v, %v", n, err)
	}
}

func TestOpenCodeErrorsNeverLeakThePassword(t *testing.T) {
	server := (&fakeOpenCode{active: `{"data":{}}`}).serve(t)
	var logs bytes.Buffer
	c := &Counter{Log: log.New(&logs, "", 0)}

	// Refusé (mot de passe changé) : erreur journalisée une fois, sans secret.
	file := serviceFile(t, server.URL, os.Getpid())
	write(t, filepath.Dir(file), "service.json", fmt.Sprintf(`{"url":%q,"pid":%d,"password":"autre"}`, server.URL, os.Getpid()))
	c.OpenCode = &OpenCode{ServiceFile: file}
	c.Refresh(t0)
	c.Refresh(t0.Add(DefaultEvery))
	if strings.Count(logs.String(), "HTTP 401") != 1 || strings.Contains(logs.String(), "autre") {
		t.Errorf("logs :\n%s", logs.String())
	}

	// Adresse hors de la boucle locale : rien n'est envoyé.
	c.OpenCode.ServiceFile = serviceFile(t, "http://example.com:49374", os.Getpid())
	if n, err := active(c.OpenCode); len(n) != 0 || err == nil || strings.Contains(err.Error(), password) {
		t.Errorf("hors boucle locale : %v, %v", n, err)
	}

	// Rétabli : une ligne.
	c.OpenCode.ServiceFile = serviceFile(t, server.URL, os.Getpid())
	logs.Reset()
	c.Refresh(t0.Add(2 * DefaultEvery))
	if !strings.Contains(logs.String(), "relevé rétabli") {
		t.Errorf("rétablissement non journalisé :\n%s", logs.String())
	}
}

func TestOpenCodeBadResponses(t *testing.T) {
	oc := &fakeOpenCode{active: `pas du json`}
	o := &OpenCode{ServiceFile: serviceFile(t, oc.serve(t).URL, os.Getpid())}
	if n, err := active(o); len(n) != 0 || err == nil {
		t.Errorf("liste illisible : %v, %v", n, err)
	}
	// Session illisible : relevé en erreur, rien de compté plutôt qu'un
	// compte partiel.
	oc.active = `{"data":{"ses_a":{"type":"running"},"ses_b":{"type":"running"}}}`
	oc.sessions = map[string]string{"ses_a": session("github-copilot", ""), "ses_b": `pas du json`}
	if n, err := active(o); len(n) != 0 || err == nil {
		t.Errorf("session illisible : %v, %v", n, err)
	}
}

func TestProcessAlive(t *testing.T) {
	if !processAlive(os.Getpid()) {
		t.Error("le processus du test devrait être vivant")
	}
}

// active : le compte d'un relevé OpenCode.
func active(o *OpenCode) (map[string]int, error) {
	scan, err := o.scan(nil)
	return scan.counts, err
}

func TestOpenCodeRunningFromServiceFile(t *testing.T) {
	o := &OpenCode{ServiceFile: filepath.Join(t.TempDir(), "service.json")}
	if ok, err := o.Running(); ok || err != nil {
		t.Errorf("sans fichier : %v, %v", ok, err)
	}
	o.ServiceFile = serviceFile(t, "http://127.0.0.1:1", 999999)
	if ok, err := o.Running(); ok || err != nil {
		t.Errorf("processus disparu : %v, %v", ok, err)
	}
	o.ServiceFile = serviceFile(t, "http://127.0.0.1:1", os.Getpid())
	if ok, err := o.Running(); !ok || err != nil {
		t.Errorf("service en marche : %v, %v", ok, err)
	}
}
