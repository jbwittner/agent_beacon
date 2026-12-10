package web

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/config"
	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/logfile"
	"github.com/jbwittner/agent_beacon/server/internal/usb"
)

// --- S15 : journal, afficheurs branchés, états des sources -------------------

func TestJournalTab(t *testing.T) {
	s, _, _ := setup(t)
	s.Journal = logfile.NewRecent(10)
	s.Info.Log = "/tmp/agent-beacon.log"
	io.WriteString(s.Journal, "2026/12/09 09:12:09 source opencode : branchée\n2026/12/09 09:12:10 page de suivi : action /action/pause refusée, jeton absent\n")
	body := get(t, s, "GET", "127.0.0.1:7342", "/journal").Body.String()
	first := strings.Index(body, "action /action/pause refusée")
	second := strings.Index(body, "source opencode : branchée")
	if first < 0 || second < 0 || first > second {
		t.Fatalf("lignes absentes ou pas la plus récente d'abord :\n%s", body)
	}
	for _, want := range []string{`sse-swap="journal"`, "<time>09:12:10</time>", `class="alerte-ligne"`, "2 dernières lignes sur 2", "/tmp/agent-beacon.log", "Agent Beacon · Journal"} {
		if !strings.Contains(body, want) {
			t.Errorf("onglet Journal sans %q", want)
		}
	}
}

func TestJournalLinePushed(t *testing.T) {
	s, _, _ := setup(t)
	s.Journal = logfile.NewRecent(10)
	r, stop := openEvents(t, s)
	defer stop()
	readEvent(t, r, tabJournal) // premier envoi
	io.WriteString(s.Journal, "2026/12/09 09:12:09 nouvelle ligne\n")
	if got := readEvent(t, r, tabJournal); !strings.Contains(got, "nouvelle ligne") {
		t.Fatalf("journal poussé sans la ligne : %s", got)
	}
}

func TestPluggedDisplays(t *testing.T) {
	s, _, _ := setup(t)
	ports := []usb.Port{{Path: "/dev/cu.usbmodem101", VID: 0x303A, PID: 0x1001, Product: "USB JTAG/serial debug unit"}}
	s.USB = &usb.Watcher{List: func() ([]usb.Port, error) { return ports, nil }}
	s.USB.Refresh()
	body := get(t, s, "GET", "127.0.0.1:7342", "/afficheurs").Body.String()
	for _, want := range []string{"<code>/dev/cu.usbmodem101</code>", "écran rond ESP32-S3 ?", "303A:1001"} {
		if !strings.Contains(body, want) {
			t.Errorf("onglet Afficheurs sans %q", want)
		}
	}
	if strings.Contains(body, `class="branche"`) {
		t.Error("pastille « relié » sans écran relié")
	}
	s.Info.Started = t0
	if status := get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String(); !strings.Contains(status, "aucun relié : Afficheur probable : écran rond ESP32-S3 ? sur /dev/cu.usbmodem101.") {
		t.Error("onglet Statut sans l'afficheur probable")
	}
	ports = []usb.Port{{Path: "/dev/cu.autre", VID: 0x1234, PID: 0x5678}}
	s.USB.Refresh()
	s.Info.Started = t0
	status := get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String()
	for _, want := range []string{"Aucun afficheur branché : aucun port série USB", "modèle connu (303A:1001, 1A86:7522)", ">aucun<"} {
		if !strings.Contains(status, want) {
			t.Errorf("onglet Statut sans %q", want)
		}
	}
	s.USB = &usb.Watcher{List: func() ([]usb.Port, error) { return nil, errors.New("ioreg : introuvable") }}
	s.USB.Refresh()
	if body := get(t, s, "GET", "127.0.0.1:7342", "/afficheurs").Body.String(); !strings.Contains(body, "Ports USB illisibles : ioreg : introuvable") {
		t.Error("erreur des ports non montrée")
	}
}

func TestStoppedSourceShowsReason(t *testing.T) {
	s, _, c := setup(t)
	if err := c.SetEnabled("essai", false, "désactivée (essai.enabled = false)"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for c.Snapshot().Sources[0].Health.State != core.Stopped && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	body := get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String()
	for _, want := range []string{`<span class="badge stopped">arrêtée</span>`, "désactivée (essai.enabled = false)"} {
		if !strings.Contains(body, want) {
			t.Errorf("onglet Statut sans %q", want)
		}
	}
}

// --- S16 : réglages ----------------------------------------------------------

// editor : un ConfigEditor de test.
type editor struct {
	form    ConfigForm
	got     url.Values
	res     SaveResult
	err     error
	version string
}

func (e *editor) Form() ConfigForm { return e.form }
func (e *editor) Save(v url.Values, version string) (SaveResult, error) {
	e.got, e.version = v, version
	return e.res, e.err
}

func TestConfigTab(t *testing.T) {
	s, _, _ := withActions(t)
	e := &editor{form: ConfigForm{Path: "/tmp/config.json", Version: "abc123", Fields: config.Default().Fields()}}
	s.Config = e
	body := get(t, s, "GET", "127.0.0.1:7342", "/reglages").Body.String()
	for _, want := range []string{`hx-post="/action/config"`, `name="version" id="config-version" value="abc123"`, `name="logs.max_size_mb" value="5" min="1" max="100"`,
		`type="checkbox" name="opencode.enabled" checked`, "au redémarrage", "à chaud", "Page de suivi", "/tmp/config.json", "absent : valeurs par défaut", `<textarea id="context.windows" name="context.windows" rows="4" spellcheck="false">claude- = 200000
</textarea>`, "Contexte des modèles"} {
		if !strings.Contains(body, want) {
			t.Errorf("onglet Réglages sans %q", want)
		}
	}
	if strings.Contains(body, `sse-swap="reglages"`) {
		t.Error("formulaire dans le flux : il bougerait pendant la saisie")
	}
	// Sans éditeur : lecture seule.
	s.Config = nil
	if body := get(t, s, "GET", "127.0.0.1:7342", "/reglages").Body.String(); strings.Contains(body, "/action/config") || !strings.Contains(body, "Modification indisponible") {
		t.Error("formulaire sans éditeur")
	}
}

func TestConfigAction(t *testing.T) {
	s, _, _ := withActions(t)
	e := &editor{res: SaveResult{Changed: []string{"logs.keep", "web.port"}, Restart: []string{"web.port"}, Notes: []string{"à faire"}, Version: "neuve"}}
	s.Config = e
	w := action(t, s, ActionConfig, url.Values{"version": {"abc"}, "logs.keep": {"7"}}, nil)
	body := w.Body.String()
	if w.Code != http.StatusOK || e.version != "abc" || e.got.Get("logs.keep") != "7" {
		t.Fatalf("%d, reçu %v %q", w.Code, e.got, e.version)
	}
	for _, want := range []string{"Enregistré : logs.keep, web.port.", "au prochain démarrage seulement (./dev.sh restart) : web.port", "à faire", `id="config-version" value="neuve" hx-swap-oob="true"`} {
		if !strings.Contains(body, want) {
			t.Errorf("retour sans %q : %s", want, body)
		}
	}
	e.err = ErrConfigChanged
	if w := action(t, s, ActionConfig, url.Values{"version": {"vieille"}}, nil); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "recharger la page") || strings.Contains(w.Body.String(), "hx-swap-oob") {
		t.Errorf("fichier changé : %d %s", w.Code, w.Body)
	}
	e.err = errors.New("logs.keep : 99 hors de 1 à 20")
	if w := action(t, s, ActionConfig, url.Values{"version": {"abc"}}, nil); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "Rien enregistré : logs.keep : 99 hors de 1 à 20") {
		t.Errorf("valeur refusée : %d %s", w.Code, w.Body)
	}
	// Mêmes protections que les autres actions.
	e.got = nil
	for name, mod := range map[string]func(*http.Request){
		"autre origine": func(r *http.Request) { r.Header.Set("Origin", "https://site-tiers.example") },
		"sans jeton":    func(r *http.Request) { r.Header.Del(PageTokenHeader) },
		"inter-sites":   func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
	} {
		if w := action(t, s, ActionConfig, url.Values{"version": {"abc"}, "web.port": {"0"}}, mod); w.Code != http.StatusForbidden {
			t.Errorf("%s : %d", name, w.Code)
		}
	}
	if e.got != nil {
		t.Fatal("réglages enregistrés depuis un autre site")
	}
}

// --- S17 : pause à jeton, alerte de quota -------------------------------------

func TestAPIPause(t *testing.T) {
	s, _, c := setup(t)
	s.Token = testToken
	if w := post(t, s, PausePath, `{"paused":true,"from":"icône"}`, bearer); w.Code != http.StatusOK || !c.Paused() {
		t.Fatalf("pause : %d %s", w.Code, w.Body)
	}
	if w := post(t, s, PausePath, `{"paused":false}`, bearer); w.Code != http.StatusOK || c.Paused() {
		t.Fatalf("reprise : %d %s", w.Code, w.Body)
	}
	for name, h := range map[string]map[string]string{
		"sans jeton":     {"Authorization": ""},
		"faux jeton":     {"Authorization": "Bearer devine"},
		"depuis un site": with(bearer, "Origin", "https://site-tiers.example"),
	} {
		if w := post(t, s, PausePath, `{"paused":true}`, h); w.Code == http.StatusOK || c.Paused() {
			t.Errorf("%s : %d, pause %v", name, w.Code, c.Paused())
		}
	}
	if w := post(t, s, PausePath, `{}`, bearer); w.Code != http.StatusBadRequest {
		t.Errorf("sans valeur : %d", w.Code)
	}
}

func TestQuotaAlert(t *testing.T) {
	s, src, c := setup(t)
	if body := get(t, s, "GET", "127.0.0.1:7342", "/api/etat").Body.String(); strings.Contains(body, "quota_alert") {
		t.Fatal("alerte sans quota")
	}
	c.SetQuota(core.Quota{Provider: "claude", Status: core.QuotaOK, Test: true, MeasuredAt: t0,
		Windows: []core.QuotaWindow{{Name: core.WindowSevenDay, Known: true, Used: 0.96, ResetAt: t0.Add(time.Hour)}}})
	var st struct {
		QuotaAlert struct {
			Level, Text string
			Test        bool
		} `json:"quota_alert"`
		QuotaLines []struct{ Provider, Text, Level string } `json:"quota_lines"`
	}
	json.Unmarshal(get(t, s, "GET", "127.0.0.1:7342", "/api/etat").Body.Bytes(), &st)
	if len(st.QuotaLines) != 1 || st.QuotaLines[0].Text != "⚠ Claude · 7 jours : 96 % (test)" || st.QuotaLines[0].Level != "critical" {
		t.Fatalf("lignes : %+v", st.QuotaLines)
	}
	if st.QuotaAlert.Level != "critical" || st.QuotaAlert.Text != "Claude · 7 jours : 96 %" || !st.QuotaAlert.Test {
		t.Fatalf("alerte : %+v", st.QuotaAlert)
	}
	if page := get(t, s, "GET", "127.0.0.1:7342", "/").Body.String(); strings.Contains(page, "<h3>Copilot") {
		t.Error("Copilot montré sans session ni mesure")
	}
	// Une session Copilot : sa carte apparaît, en attente de mesure.
	src.Sink().Session(core.Session{ID: "o1", Tool: "opencode", Provider: "copilot", State: core.Done})
	page := get(t, s, "GET", "127.0.0.1:7342", "/").Body.String()
	for _, want := range []string{`class="quota-alerte critical"`, `<progress class="jauge" max="100" value="96"`, "données de test", "Copilot", "En attente de données"} {
		if !strings.Contains(page, want) {
			t.Errorf("page sans %q", want)
		}
	}
	// L'instantané des afficheurs porte les mêmes quotas.
	if body := get(t, s, "GET", "127.0.0.1:7342", "/api/instantane").Body.String(); !strings.Contains(body, `"percent":96`) {
		t.Errorf("instantané sans le quota : %s", body)
	}
}

// openEvents : le flux /events d'un serveur de test sur un port libre.
func openEvents(t *testing.T, s *Server) (*bufio.Reader, func()) {
	t.Helper()
	return openEventsAt(t, s, "/events")
}

// openEventsAt : comme openEvents, sur une autre adresse du flux (/events?periode=1h).
func openEventsAt(t *testing.T, s *Server, path string) (*bufio.Reader, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	s.Port, _ = strconv.Atoi(port)
	srv := httptest.NewUnstartedServer(s.Handler())
	srv.Listener.Close()
	srv.Listener = ln
	srv.Start()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+path, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		srv.Close()
		t.Fatal(err)
	}
	return bufio.NewReader(resp.Body), func() { cancel(); resp.Body.Close(); srv.Close() }
}
