package web

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/link"
	"github.com/jbwittner/agent_beacon/server/internal/ressources"
	"github.com/jbwittner/agent_beacon/server/internal/sources/claude"
	"github.com/jbwittner/agent_beacon/server/internal/sources/fake"
)

var t0 = time.Date(2026, 12, 8, 10, 0, 0, 0, time.Local)

// setup : un cœur lancé avec une source factice, et la page sur le port 7342
// (les requêtes passent par le Handler, aucun port n'est ouvert).
func setup(t *testing.T) (*Server, *fake.Source, *core.Core) {
	t.Helper()
	now := func() time.Time { return t0 }
	c := core.New(core.Options{Timeout: 5 * time.Minute, Now: now})
	src := fake.New("essai", core.Capabilities{ReplyPermission: true})
	c.Add(src)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	if !src.WaitStarted(2 * time.Second) {
		t.Fatal("source jamais lancée")
	}
	return &Server{Core: c, Version: "v-essai", Port: 7342, Now: now}, src, c
}

func get(t *testing.T, s *Server, method, host, path string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, nil)
	r.Host = host
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func TestHostChecked(t *testing.T) {
	s, _, _ := setup(t)
	for _, host := range []string{"127.0.0.1:7342", "localhost:7342", "LOCALHOST:7342"} {
		if w := get(t, s, "GET", host, "/"); w.Code != http.StatusOK {
			t.Errorf("%s : %d", host, w.Code)
		}
	}
	for _, host := range []string{"evil.example:7342", "127.0.0.1", "127.0.0.1:80", "localhost:7343", "", "127.0.0.1.evil.example:7342"} {
		for _, path := range []string{"/", "/statut", "/quotas", "/etat", "/events", "/static/page.js", "/api/etat", "/api/events"} {
			if w := get(t, s, "GET", host, path); w.Code != http.StatusMisdirectedRequest {
				t.Errorf("%q %s : %d", host, path, w.Code)
			}
		}
	}
}

func TestReadOnly(t *testing.T) {
	s, _, _ := setup(t)
	for _, m := range []string{"POST", "PUT", "DELETE", "PATCH"} {
		w := get(t, s, m, "127.0.0.1:7342", "/")
		if w.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s : %d", m, w.Code)
		}
	}
	if w := get(t, s, "HEAD", "127.0.0.1:7342", "/"); w.Code != http.StatusOK {
		t.Errorf("HEAD : %d", w.Code)
	}
	if w := get(t, s, "GET", "127.0.0.1:7342", "/inconnu"); w.Code != http.StatusNotFound {
		t.Errorf("route inconnue : %d", w.Code)
	}
}

func TestSecurityHeaders(t *testing.T) {
	s, _, _ := setup(t)
	w := get(t, s, "GET", "127.0.0.1:7342", "/")
	csp := w.Header().Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'self'", "frame-ancestors 'none'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP sans %q : %q", want, csp)
		}
	}
	if strings.Contains(csp, "unsafe-inline") {
		t.Errorf("CSP trop large : %q", csp)
	}
	if w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("nosniff absent")
	}
	if w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("CORS ouvert")
	}
}

func TestPageWithoutSources(t *testing.T) {
	c := core.New(core.Options{})
	s := &Server{Core: c, Version: "v-essai", Port: 7342}
	body := get(t, s, "GET", "127.0.0.1:7342", "/").Body.String()
	for _, want := range []string{"Agent Beacon", "v-essai", "Aucune demande en attente", "Aucune session suivie", "aucune source", `href="/statut"`, `src="/static/page.js"`} {
		if !strings.Contains(body, want) {
			t.Errorf("page sans %q", want)
		}
	}
	status := get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String()
	for _, want := range []string{"Aucune source", "Agent Beacon · Statut"} {
		if !strings.Contains(status, want) {
			t.Errorf("onglet Statut sans %q", want)
		}
	}
	if strings.Contains(body, "<script>") {
		t.Error("script en ligne : interdit par la CSP")
	}
}

func TestStateShowsCore(t *testing.T) {
	s, src, c := setup(t)
	s.ContextWindows = func() map[string]int { return map[string]int{"claude-": 200000} }
	sink := src.Sink()
	sink.Health(core.Health{State: core.Error, Reason: "outil absent"})
	sink.Session(core.Session{ID: "s1", Tool: "claude-code", Origin: "Desktop", Project: "beacon", Title: "Refonte",
		Model: "claude-opus-5-5", Branch: "main", State: core.Waiting, ContextTokens: 42000, Provider: "claude"})
	sink.Request(core.Request{ID: "r1", SessionID: "s1", Kind: core.Permission, Text: "rm -rf <build>", Description: "Nettoyer"})
	c.SetPaused(true)

	body := get(t, s, "GET", "127.0.0.1:7342", "/etat").Body.String()
	for _, want := range []string{
		"<code>essai</code>", "outil absent", // source
		"beacon · Refonte", "rm -rf &lt;build&gt;", "Nettoyer", "<code>allow_once</code> · <code>deny</code>", "300 s", // demande
		"Claude · Desktop", "claude-opus-5-5", "42 000 tokens · 21 %", `badge waiting">Attend une réponse`, // session
		`badge permission">Autorisation demandée`, "à l&#39;instant", "Sessions en cours", "Agents par abonnement", // file, pastilles avec les sessions
		"En pause", "10:00:00",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("état sans %q", want)
		}
	}
	if strings.Contains(body, "<build>") {
		t.Error("texte non échappé")
	}
	if strings.Contains(body, "<html") {
		t.Error("/etat rend la page entière")
	}
}

func TestRemainingNeverNegative(t *testing.T) {
	s, src, _ := setup(t)
	sink := src.Sink()
	sink.Session(core.Session{ID: "s", State: core.Waiting})
	sink.Request(core.Request{ID: "r", SessionID: "s", Kind: core.Question, Text: "Quel nom ?"})
	s.Now = func() time.Time { return t0.Add(time.Hour) }
	body := get(t, s, "GET", "127.0.0.1:7342", "/etat").Body.String()
	if !strings.Contains(body, ">0 s<") || !strings.Contains(body, "aucune (montrée seulement)") {
		t.Errorf("délai ou réponses : %s", body)
	}
}

func TestStaticFiles(t *testing.T) {
	s, _, _ := setup(t)
	for path, ctype := range map[string]string{"/static/page.js": "javascript", "/static/page.css": "text/css"} {
		w := get(t, s, "GET", "127.0.0.1:7342", path)
		if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Type"), ctype) {
			t.Errorf("%s : %d %s", path, w.Code, w.Header().Get("Content-Type"))
		}
	}
}

func TestWriteEvent(t *testing.T) {
	var b strings.Builder
	writeEvent(&b, "etat", "<p>a</p>\r\n<p>b</p>")
	want := "event: etat\ndata: <p>a</p>\ndata: <p>b</p>\n\n"
	if b.String() != want {
		t.Errorf("%q", b.String())
	}
}

// readEvent lit le prochain événement `name` du flux (les autres sont
// sautés).
func readEvent(t *testing.T, r *bufio.Reader, name string) string {
	t.Helper()
	var data []string
	event := ""
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("flux coupé : %v", err)
		}
		line = strings.TrimSuffix(line, "\n")
		switch {
		case strings.HasPrefix(line, "event: "):
			event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = append(data, strings.TrimPrefix(line, "data: "))
		case line == "" && data != nil:
			if event == name {
				return strings.Join(data, "\n")
			}
			event, data = "", nil
		}
	}
}

// Le flux SSE envoie l'état à la connexion, puis à chaque changement.
func TestEventsFollowCore(t *testing.T) {
	s, src, _ := setup(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	s.Port, _ = strconv.Atoi(port) // Host attendu : celui du serveur de test
	srv := httptest.NewUnstartedServer(s.Handler())
	srv.Listener.Close()
	srv.Listener = ln
	srv.Start()
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("réponse : %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	r := bufio.NewReader(resp.Body)
	if first := readEvent(t, r, "encours"); !strings.Contains(first, "Aucune session ne travaille") {
		t.Errorf("premier état : %s", first)
	}
	src.Sink().Session(core.Session{ID: "s1", Project: "beacon", State: core.Running})
	if next := readEvent(t, r, "encours"); !strings.Contains(next, "beacon") {
		t.Errorf("état après changement : %s", next)
	}
}

// Run sert la page sur 127.0.0.1 et s'arrête avec le contexte, même avec un
// flux SSE ouvert.
func TestRunStopsWithOpenStream(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	s := &Server{Core: core.New(core.Options{}), Version: "v", Port: port}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()

	var resp *http.Response
	deadline := time.Now().Add(2 * time.Second)
	for {
		resp, err = http.Get(s.URL() + "events")
		if err == nil || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	readEvent(t, bufio.NewReader(resp.Body), "onglets")
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("arrêt : %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run ne s'arrête pas avec un flux ouvert")
	}
	io.Copy(io.Discard, resp.Body)
}

func TestRunPortTaken(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	s := &Server{Core: core.New(core.Options{}), Port: ln.Addr().(*net.TCPAddr).Port}
	if err := s.Run(context.Background()); err == nil {
		t.Error("port pris accepté")
	}
}

func TestAPIState(t *testing.T) {
	s, src, _ := setup(t)
	sink := src.Sink()
	sink.Session(core.Session{ID: "s1", State: core.Waiting})
	sink.Request(core.Request{ID: "r1", SessionID: "s1", Kind: core.Permission, Text: "ls"})
	w := get(t, s, "GET", "127.0.0.1:7342", "/api/etat")
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("%d %s", w.Code, w.Header().Get("Content-Type"))
	}
	var snap core.Snapshot
	if err := json.Unmarshal(w.Body.Bytes(), &snap); err != nil {
		t.Fatal(err)
	}
	if len(snap.Requests) != 1 || snap.Requests[0].ID != "essai/r1" || snap.Sources[0].Name != "essai" {
		t.Errorf("état : %+v", snap)
	}
}

// Le flux JSON envoie l'état complet sur une ligne, puis à chaque changement.
func TestAPIEvents(t *testing.T) {
	s, src, _ := setup(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.Port = ln.Addr().(*net.TCPAddr).Port
	srv := httptest.NewUnstartedServer(s.Handler())
	srv.Listener.Close()
	srv.Listener = ln
	srv.Start()
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	r := bufio.NewReader(resp.Body)
	var snap core.Snapshot
	if err := json.Unmarshal([]byte(readEvent(t, r, "etat")), &snap); err != nil || len(snap.Sources) != 1 {
		t.Fatalf("premier état : %+v %v", snap, err)
	}
	src.Sink().Session(core.Session{ID: "s1", State: core.Running})
	snap = core.Snapshot{}
	if err := json.Unmarshal([]byte(readEvent(t, r, "etat")), &snap); err != nil || len(snap.Sessions) != 1 {
		t.Errorf("après changement : %+v %v", snap, err)
	}
}

func TestServerBlock(t *testing.T) {
	s, _, _ := setup(t)
	// Sans Info : pas de bloc.
	if body := get(t, s, "GET", "127.0.0.1:7342", "/etat").Body.String(); strings.Contains(body, "<h2>Serveur</h2>") {
		t.Error("bloc Serveur sans information")
	}
	s.Info = Info{
		Started:  t0.Add(-(3*time.Hour + 5*time.Minute)),
		PID:      4242,
		Config:   "/chemin/config.json absent, valeurs par défaut",
		Settings: [][2]string{{"requests.timeout_s", "300"}, {"web.port", "7342"}},
		Log:      "/chemin/agent-beacon.log",
		Tools:    []Check{{OK: true, Text: "Claude Code : installé (/x)"}, {Text: "opencode : introuvable"}, {Optional: true, Text: "opencode Desktop : absent, facultatif"}},
		Icon:     "lancée par le serveur",
	}
	body := get(t, s, "GET", "127.0.0.1:7342", "/etat").Body.String()
	for _, want := range []string{
		"<h2>Serveur</h2>", "depuis 3 h 05", "pid 4242", "valeurs par défaut",
		"requests.timeout_s = 300", "web.port = 7342", "agent-beacon.log",
		`badge ok">trouvé</span> Claude Code : installé`, `badge error">absent</span> opencode : introuvable`, `badge stopped">absent</span> opencode Desktop`,
		"lancée par le serveur", "<th>Pause</th><td>non</td>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("bloc Serveur sans %q", want)
		}
	}
}

// La page charge htmx et son extension SSE embarqués, branchés sur /events,
// avec une configuration qui n'exige ni eval ni style en ligne.
func TestPageUsesEmbeddedHtmx(t *testing.T) {
	s, _, _ := setup(t)
	body := get(t, s, "GET", "127.0.0.1:7342", "/").Body.String()
	for _, want := range []string{
		`src="/static/vendor/htmx-2.0.11.min.js"`, `src="/static/vendor/htmx-ext-sse-2.2.4.js"`,
		`hx-ext="sse"`, `sse-connect="/events"`, `sse-swap="encours"`, `sse-swap="onglets"`,
		`"allowEval":false`, `"includeIndicatorStyles":false`, `"selfRequestsOnly":true`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page sans %q", want)
		}
	}
	if strings.Contains(body, "https://") {
		t.Error("ressource externe dans la page")
	}
	csp := get(t, s, "GET", "127.0.0.1:7342", "/").Header().Get("Content-Security-Policy")
	if strings.Contains(csp, "unsafe-eval") || strings.Contains(csp, "unsafe-inline") {
		t.Errorf("CSP assouplie : %q", csp)
	}
}

// Les fichiers embarqués sont ceux vérifiés au téléchargement (voir
// static/vendor/README.md) : une modification doit être volontaire.
func TestVendorFilesPinned(t *testing.T) {
	s, _, _ := setup(t)
	for path, want := range map[string]string{
		"/static/vendor/htmx-2.0.11.min.js":    "d6fdc75f204e6bdefa99b69bf1e6d4ac69b8a364f77929f45c13476b4000f717",
		"/static/vendor/htmx-ext-sse-2.2.4.js": "3b5992a541619babefc4c169505af474df5c3039da51e59b96ccf9241ecd61d2",
	} {
		w := get(t, s, "GET", "127.0.0.1:7342", path)
		if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Type"), "javascript") {
			t.Errorf("%s : %d %s", path, w.Code, w.Header().Get("Content-Type"))
			continue
		}
		if got := fmt.Sprintf("%x", sha256.Sum256(w.Body.Bytes())); got != want {
			t.Errorf("%s : sha256 %s, attendu %s", path, got, want)
		}
	}
}

// Chaque onglet ne montre que sa partie ; la barre marque l'onglet actif et
// annonce ce qui attend dans l'autre.
func TestTabs(t *testing.T) {
	s, src, _ := setup(t)
	s.Info = Info{Started: t0, Tools: []Check{{OK: true, Text: "Claude Code : installé"}}}
	sink := src.Sink()
	sink.Session(core.Session{ID: "s1", Project: "beacon", State: core.Waiting})

	home := get(t, s, "GET", "127.0.0.1:7342", "/").Body.String()
	status := get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String()
	if !strings.Contains(home, `data-page="encours"`) || !strings.Contains(status, `data-page="statut"`) {
		t.Error("onglet actif non marqué")
	}
	if !strings.Contains(home, "beacon") || strings.Contains(home, "<h2>Serveur</h2>") || strings.Contains(home, "<h2>Sources") {
		t.Error("onglet En cours : contenu")
	}
	if strings.Contains(status, "<h2>Sessions") || !strings.Contains(status, "<h2>Serveur</h2>") || !strings.Contains(status, "<h2>Sources") {
		t.Error("onglet Statut : contenu")
	}
	// Compteur de sessions actives, puis de demandes (prioritaire), dans la barre.
	if !strings.Contains(home, `En cours <span class="nb actif">1</span>`) {
		t.Errorf("compteur de sessions absent")
	}
	sink.Request(core.Request{ID: "r1", SessionID: "s1", Kind: core.Permission, Text: "ls"})
	if body := get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String(); !strings.Contains(body, `En cours <span class="nb attente">1</span>`) {
		t.Error("compteur de demandes absent de la barre")
	}
	// Alerte sur l'onglet Statut : source en erreur.
	if strings.Contains(status, `class="alerte"`) {
		t.Error("alerte sans raison")
	}
	sink.Health(core.Health{State: core.Error, Reason: "outil absent"})
	if body := get(t, s, "GET", "127.0.0.1:7342", "/").Body.String(); !strings.Contains(body, `class="alerte"`) {
		t.Error("alerte absente avec une source en erreur")
	}
}

func TestStatusAlertOnMissingRequiredTool(t *testing.T) {
	c := core.New(core.Options{})
	s := &Server{Core: c, Port: 7342, Info: Info{Started: t0, Tools: []Check{{Optional: true, Text: "app facultative"}}}}
	if strings.Contains(get(t, s, "GET", "127.0.0.1:7342", "/").Body.String(), `class="alerte"`) {
		t.Error("alerte pour un outil facultatif")
	}
	s.Info.Tools = append(s.Info.Tools, Check{Text: "outil requis absent"})
	if !strings.Contains(get(t, s, "GET", "127.0.0.1:7342", "/").Body.String(), `class="alerte"`) {
		t.Error("pas d'alerte pour un outil requis absent")
	}
}

// usageMonitor : deux relevés à 5 min d'écart, serveur et icône arrêtée.
func usageMonitor(t *testing.T) *ressources.Monitor {
	t.Helper()
	now := t0.Add(-5 * time.Minute)
	cpu := time.Duration(0)
	m := &ressources.Monitor{
		Now: func() time.Time { return now },
		Read: func(_ context.Context, pids []int) (map[int]ressources.Usage, error) {
			return map[int]ressources.Usage{4242: {CPU: cpu, RSS: 14 << 20}}, nil
		},
	}
	m.Add("serveur", func() int { return 4242 })
	m.Add("icône", func() int { return 0 })
	m.Sample(context.Background())
	now, cpu = t0, 3*time.Second // 3 s sur 300 s : 1 %
	m.Sample(context.Background())
	return m
}

func TestServerUsage(t *testing.T) {
	s, _, _ := setup(t)
	s.Info = Info{Started: t0.Add(-time.Hour), PID: 4242}
	if body := get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String(); strings.Contains(body, "<th>Ressources</th>") {
		t.Error("ligne Ressources sans mesure")
	}
	s.Usage = usageMonitor(t)
	body := get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String()
	for _, want := range []string{
		"<th>Ressources</th>",
		"serveur (pid 4242) : 1,0 % CPU · 14,0 Mo en moyenne sur 5 min (pic 14,0 Mo, actuel 14,0 Mo)",
		"icône : ne tourne pas",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("onglet Statut sans %q", want)
		}
	}

	var st struct {
		Sessions  []core.Session    `json:"sessions"`
		Resources []ressources.Stat `json:"resources"`
	}
	if err := json.Unmarshal(get(t, s, "GET", "127.0.0.1:7342", "/api/etat").Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if len(st.Resources) != 2 || st.Resources[0].PID != 4242 || st.Resources[0].CPU < 0.99 || st.Resources[1].Running {
		t.Errorf("/api/etat : %+v", st.Resources)
	}
}

func TestUsageLine(t *testing.T) {
	for want, st := range map[string]ressources.Stat{
		"icône : ne tourne pas":                                          {Name: "icône"},
		"icône (pid 7) : pas encore mesuré":                              {Name: "icône", PID: 7},
		"icône (pid 7) : 2,5 Mo, premier relevé (processeur au suivant)": {Name: "icône", PID: 7, Running: true, Samples: 1, RSS: 5 << 19},
		"serveur (pid 1) : moins de 0,1 % CPU · 1,0 Mo en moyenne sur 40 s (pic 1,0 Mo, actuel 1,0 Mo)": {
			Name: "serveur", PID: 1, Running: true, Samples: 5, HasCPU: true, CPU: 0.01, Span: 40 * time.Second, RSS: 1 << 20, RSSAvg: 1 << 20, RSSPeak: 1 << 20,
		},
	} {
		if got := usageLine(st); got != want {
			t.Errorf("%q, attendu %q", got, want)
		}
	}
}

func TestUsageReadError(t *testing.T) {
	s, _, _ := setup(t)
	s.Info = Info{Started: t0}
	s.Usage = &ressources.Monitor{Read: func(context.Context, []int) (map[int]ressources.Usage, error) {
		return nil, errors.New("ps : introuvable")
	}}
	s.Usage.Add("serveur", func() int { return 1 })
	s.Usage.Sample(context.Background())
	body := get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String()
	if !strings.Contains(body, "relevé impossible</span> ps : introuvable") {
		t.Error("erreur de relevé non montrée")
	}
}

const testToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// post : requête POST avec corps JSON, jeton et en-têtes donnés.
func post(t *testing.T, s *Server, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Host = "127.0.0.1:7342"
	r.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		if v == "" {
			r.Header.Del(k)
		} else {
			r.Header.Set(k, v)
		}
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

var bearer = map[string]string{"Authorization": "Bearer " + testToken}

func with(h map[string]string, k, v string) map[string]string {
	out := map[string]string{k: v}
	for a, b := range h {
		if a != k {
			out[a] = b
		}
	}
	return out
}

func TestActionsNeedToken(t *testing.T) {
	s, _, _ := setup(t)
	hits := 0
	s.Claude = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++ })
	s.Token = testToken
	for _, path := range []string{"/hook/claude", "/api/decision", "/api/dismiss", "/api/afficheur"} {
		cases := []struct {
			headers map[string]string
			code    int
		}{
			{nil, http.StatusUnauthorized},
			{map[string]string{"Authorization": "Bearer " + strings.Repeat("0", 64)}, http.StatusUnauthorized},
			{map[string]string{"Authorization": testToken}, http.StatusUnauthorized},
			{with(bearer, "Origin", "http://127.0.0.1:7342"), http.StatusForbidden},
			{with(bearer, "Origin", "https://evil.example"), http.StatusForbidden},
			{with(bearer, "Content-Type", "text/plain"), http.StatusUnsupportedMediaType},
			{with(bearer, "Content-Type", ""), http.StatusUnsupportedMediaType},
		}
		for _, c := range cases {
			if w := post(t, s, path, "{}", c.headers); w.Code != c.code {
				t.Errorf("%s %v : %d, attendu %d", path, c.headers, w.Code, c.code)
			}
		}
	}
	if hits != 0 {
		t.Fatalf("hook appelé sans jeton valide (%d)", hits)
	}
	if w := post(t, s, "/hook/claude", "{}", bearer); w.Code != http.StatusOK || hits != 1 {
		t.Errorf("hook avec jeton : %d, %d appels", w.Code, hits)
	}
	// Jeton vide côté serveur : routes fermées, même avec un en-tête vide.
	s.Token = ""
	if w := post(t, s, "/api/decision", "{}", map[string]string{"Authorization": "Bearer "}); w.Code != http.StatusUnauthorized {
		t.Errorf("jeton vide accepté : %d", w.Code)
	}
	// Les autres routes restent en lecture seule.
	if w := post(t, s, "/", "{}", bearer); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST / : %d", w.Code)
	}
	if w := post(t, s, "/api/etat", "{}", bearer); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /api/etat : %d", w.Code)
	}
	// Host étranger : refusé avant le jeton.
	r := httptest.NewRequest("POST", "/hook/claude", strings.NewReader("{}"))
	r.Host = "evil.example:7342"
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != http.StatusMisdirectedRequest {
		t.Errorf("Host étranger : %d", w.Code)
	}
}

func TestHookRouteAbsentWithoutSource(t *testing.T) {
	s, _, _ := setup(t)
	s.Token = testToken
	if w := post(t, s, "/hook/claude", "{}", bearer); w.Code != http.StatusNotFound {
		t.Errorf("sans source Claude : %d", w.Code)
	}
}

func TestDecisionAPI(t *testing.T) {
	s, src, c := setup(t)
	s.Token = testToken
	sink := src.Sink()
	sink.Session(core.Session{ID: "s1", State: core.Waiting})
	sink.Request(core.Request{ID: "r1", SessionID: "s1", Kind: core.Permission, Text: "ls"})
	sink.Request(core.Request{ID: "q1", SessionID: "s1", Kind: core.Question, Text: "nom ?"})

	cases := []struct {
		body string
		code int
	}{
		{`pas du json`, http.StatusBadRequest},
		{`{"request_id":"essai/inconnue","answer":"allow_once"}`, http.StatusNotFound},
		{`{"request_id":"essai/q1","answer":"allow_once"}`, http.StatusConflict},
		{`{"request_id":"essai/r1","answer":"allow_always"}`, http.StatusBadRequest},
		{`{"request_id":"essai/r1","answer":"allow_once","message":"non"}`, http.StatusBadRequest},
	}
	for _, x := range cases {
		if w := post(t, s, "/api/decision", x.body, bearer); w.Code != x.code {
			t.Errorf("%s : %d %s", x.body, w.Code, w.Body)
		}
	}
	c.SetPaused(true)
	if w := post(t, s, "/api/decision", `{"request_id":"essai/r1","answer":"deny"}`, bearer); w.Code != http.StatusConflict {
		t.Errorf("en pause : %d", w.Code)
	}
	c.SetPaused(false)
	w := post(t, s, "/api/decision", `{"request_id":"essai/r1","answer":"deny","message":"pas maintenant"}`, bearer)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ok":true`) {
		t.Fatalf("décision : %d %s", w.Code, w.Body)
	}
	if d := src.Decided(); len(d) != 1 || d[0].Answer != core.Deny || d[0].Message != "pas maintenant" {
		t.Errorf("source : %+v", d)
	}
	src.FailDecide(errors.New("outil injoignable"))
	sink.Request(core.Request{ID: "r2", SessionID: "s1", Kind: core.Permission, Text: "ls"})
	if w := post(t, s, "/api/decision", `{"request_id":"essai/r2","answer":"allow_once"}`, bearer); w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "injoignable") {
		t.Errorf("échec de la source : %d %s", w.Code, w.Body)
	}
}

func TestPageShowsRequestID(t *testing.T) {
	s, src, _ := setup(t)
	sink := src.Sink()
	sink.Session(core.Session{ID: "s1", State: core.Waiting})
	sink.Request(core.Request{ID: "r7", SessionID: "s1", Kind: core.Permission, Text: "ls"})
	if body := get(t, s, "GET", "127.0.0.1:7342", "/").Body.String(); !strings.Contains(body, "<code>essai/r7</code>") {
		t.Error("identifiant de la demande absent de la page")
	}
}

// Avec la vraie source Claude derrière le jeton, sur un vrai port : une
// permission attend en long, une décision par /api/decision lui parvient, et
// l'arrêt du serveur rend la main au hook en attente sans décision, vite.
func TestClaudeHookThroughServer(t *testing.T) {
	src := &claude.Source{}
	c := core.New(core.Options{Timeout: time.Minute})
	c.Add(src)
	ctx, cancel := context.WithCancel(context.Background())
	coreDone := make(chan struct{})
	go func() { c.Run(ctx); close(coreDone) }()
	defer func() { cancel(); <-coreDone }()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Core: c, Port: ln.Addr().(*net.TCPAddr).Port, Token: testToken, Claude: src}
	srvCtx, stop := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- s.Serve(srvCtx, ln) }()

	hook := func(event string) chan string {
		out := make(chan string, 1)
		go func() {
			req, _ := http.NewRequest("POST", s.URL()+"hook/claude", strings.NewReader(event))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+testToken)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				out <- "erreur : " + err.Error()
				return
			}
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			out <- string(body)
		}()
		return out
	}
	waitReq := func() core.Request {
		deadline := time.Now().Add(3 * time.Second)
		for {
			if s := c.Snapshot(); len(s.Requests) == 1 {
				return s.Requests[0]
			}
			if time.Now().After(deadline) {
				t.Fatal("demande jamais vue")
			}
			time.Sleep(2 * time.Millisecond)
		}
	}
	const perm = `{"hook_event_name":"PermissionRequest","session_id":"s1","cwd":"/p","tool_name":"Bash","tool_input":{"command":"ls"}}`

	out := hook(perm)
	q := waitReq()
	body, _ := json.Marshal(map[string]string{"request_id": q.ID, "answer": "allow_once"})
	req, _ := http.NewRequest("POST", s.URL()+"api/decision", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+testToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("décision : %v %v", resp, err)
	}
	resp.Body.Close()
	if got := <-out; !strings.Contains(got, `"behavior":"allow"`) {
		t.Fatalf("hook : %q", got)
	}

	out = hook(perm)
	waitReq()
	start := time.Now()
	stop()
	select {
	case err := <-served:
		if err != nil {
			t.Errorf("Serve : %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve ne s'arrête pas avec un hook en attente")
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("arrêt en %v", d)
	}
	if got := <-out; strings.Contains(got, "behavior") {
		t.Errorf("hook à l'arrêt : %q, attendu sans décision", got)
	}
}

// Durée de la session, marque « autonome », état des hooks dans Statut.
func TestSessionDurationAndHooks(t *testing.T) {
	s, src, _ := setup(t)
	s.Info = Info{Started: t0}
	src.Sink().Session(core.Session{ID: "s1", Tool: "claude-code", Origin: "Autonome", Autonomous: true, State: core.Running, Started: t0.Add(-75 * time.Minute)})
	body := get(t, s, "GET", "127.0.0.1:7342", "/etat").Body.String()
	for _, want := range []string{"1 h 15", ">autonome<"} {
		if !strings.Contains(body, want) {
			t.Errorf("état sans %q", want)
		}
	}
	if strings.Contains(get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String(), "Hooks Claude Code") {
		t.Error("hooks montrés sans Hooks")
	}
	for _, c := range []struct {
		check Check
		want  string
	}{
		{Check{OK: true, Text: "dans x"}, `badge ok">installés</span> dans x`},
		{Check{Optional: true, Text: "dans y"}, `badge stopped">absents</span> dans y`},
		{Check{Text: "autre chemin"}, `badge error">à revoir</span> autre chemin`},
	} {
		s.Hooks = func() Check { return c.check }
		if body := get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String(); !strings.Contains(body, c.want) {
			t.Errorf("statut sans %q", c.want)
		}
	}
}

func TestDismissAPI(t *testing.T) {
	s, src, c := setup(t)
	s.Token = testToken
	sink := src.Sink()
	sink.Session(core.Session{ID: "s1", State: core.Waiting})
	sink.Request(core.Request{ID: "r1", SessionID: "s1", Kind: core.Permission, Text: "ls"})
	if w := post(t, s, "/api/dismiss", `pas du json`, bearer); w.Code != http.StatusBadRequest {
		t.Errorf("illisible : %d", w.Code)
	}
	if w := post(t, s, "/api/dismiss", `{"id":"essai/inconnue"}`, bearer); w.Code != http.StatusNotFound {
		t.Errorf("inconnue : %d", w.Code)
	}
	if w := post(t, s, "/api/dismiss", `{"id":"essai/r1"}`, bearer); w.Code != http.StatusOK {
		t.Fatalf("acquittement : %d %s", w.Code, w.Body)
	}
	snap := c.Snapshot()
	if len(snap.Requests) != 1 || len(snap.Notifications) != 1 || !snap.Notifications[0].Dismissed {
		t.Errorf("après acquittement : %+v", snap)
	}
}

// L'onglet Afficheurs et /api/instantane montrent l'instantané du protocole
// qu'un écran recevrait avec une fiche fictive « tout coché, 16 Kio ».
func TestDisplaysTab(t *testing.T) {
	s, src, _ := setup(t)
	sink := src.Sink()
	sink.Session(core.Session{ID: "s1", Tool: "claude-code", Origin: "Terminal", Project: "beacon", Title: "Menu 🍔", State: core.Waiting})
	sink.Request(core.Request{ID: "r1", SessionID: "s1", Kind: core.Permission, Text: "ls <x>"})

	body := get(t, s, "GET", "127.0.0.1:7342", "/afficheurs").Body.String()
	for _, want := range []string{`data-page="afficheurs"`, "Fiche fictive", "session_details", "répond aux permissions", "16 384 octets", `&#34;type&#34;: &#34;snapshot&#34;`, "ls &lt;x&gt;"} {
		if !strings.Contains(body, want) {
			t.Errorf("onglet Afficheurs sans %q", want)
		}
	}
	if body := get(t, s, "GET", "127.0.0.1:7342", "/etat").Body.String(); !strings.Contains(body, "Fiche fictive") {
		t.Error("/etat sans l'onglet Afficheurs")
	}

	w := get(t, s, "GET", "127.0.0.1:7342", "/api/instantane")
	var snap struct {
		Type          string `json:"type"`
		Sessions      []any  `json:"sessions"`
		Notifications []struct {
			Session string `json:"session"`
		} `json:"notifications"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &snap); err != nil || w.Code != http.StatusOK {
		t.Fatalf("instantané : %d %v %s", w.Code, err, w.Body)
	}
	if snap.Type != "snapshot" || len(snap.Sessions) != 1 || len(snap.Notifications) != 1 || snap.Notifications[0].Session != "beacon · Menu 🍔" {
		t.Errorf("instantané : %+v", snap)
	}
	if !strings.Contains(w.Body.String(), `"answers":["allow_once","deny"]`) || !strings.Contains(w.Body.String(), "ls <x>") {
		t.Errorf("instantané sans réponses ni commande : %s", w.Body)
	}
}

// --- actions de la page (S14) ------------------------------------------------

const pageToken = "jeton-de-la-page"

// action : POST d'un bouton de la page, tel que l'envoie htmx depuis la page.
func action(t *testing.T, s *Server, path string, form url.Values, mod func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", path, strings.NewReader(form.Encode()))
	r.Host = "127.0.0.1:7342"
	r.Header.Set("Origin", "http://127.0.0.1:7342")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set(PageTokenHeader, pageToken)
	r.Header.Set("HX-Request", "true")
	if mod != nil {
		mod(r)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func withActions(t *testing.T) (*Server, *fake.Source, *core.Core) {
	s, src, c := setup(t)
	s.PageToken = pageToken
	return s, src, c
}

// La page complète porte le jeton (hx-headers) et les boutons ; les
// morceaux poussés, l'état JSON et les autres routes, jamais.
func TestPageTokenOnlyInPage(t *testing.T) {
	s, src, _ := withActions(t)
	s.Token = "jeton-des-hooks"
	sink := src.Sink()
	sink.Session(core.Session{ID: "s1", Project: "beacon", State: core.Waiting})
	sink.Request(core.Request{ID: "r1", SessionID: "s1", Kind: core.Permission, Text: "ls"})
	page := get(t, s, "GET", "127.0.0.1:7342", "/").Body.String()
	for _, want := range []string{`hx-headers='{"X-Beacon-Token":"jeton-de-la-page"}'`, `hx-post="/action/decision"`, `value="allow_once"`, `value="deny"`, `hx-post="/action/dismiss"`, `hx-post="/action/pause"`, `hx-preserve="true"`, `id="message-essai-r1"`} {
		if !strings.Contains(page, want) {
			t.Errorf("page sans %q", want)
		}
	}
	if strings.Contains(page, "jeton-des-hooks") {
		t.Error("jeton d'acces.json dans la page")
	}
	for _, path := range []string{"/etat", "/api/etat", "/api/instantane", "/static/page.js"} {
		if body := get(t, s, "GET", "127.0.0.1:7342", path).Body.String(); strings.Contains(body, pageToken) {
			t.Errorf("%s porte le jeton de la page", path)
		}
	}
	// Sans jeton de page : aucun bouton.
	s.PageToken = ""
	if page := get(t, s, "GET", "127.0.0.1:7342", "/").Body.String(); strings.Contains(page, "/action/") || strings.Contains(page, "hx-headers") {
		t.Error("boutons sans jeton de page")
	}
}

// Un site tiers ne peut rien déclencher : chaque protection, seule, suffit
// à refuser l'action, et rien n'est décidé.
func TestActionsRefusedFromElsewhere(t *testing.T) {
	s, src, c := withActions(t)
	sink := src.Sink()
	sink.Session(core.Session{ID: "s1", State: core.Waiting})
	sink.Request(core.Request{ID: "r1", SessionID: "s1", Kind: core.Permission, Text: "rm -rf /"})
	allow := url.Values{"request_id": {"essai/r1"}, "answer": {"allow_once"}}
	cases := []struct {
		name string
		mod  func(*http.Request)
		code int
	}{
		{"autre origine", func(r *http.Request) { r.Header.Set("Origin", "https://site-tiers.example") }, http.StatusForbidden},
		{"origine nulle", func(r *http.Request) { r.Header.Set("Origin", "null") }, http.StatusForbidden},
		{"sans origine", func(r *http.Request) { r.Header.Del("Origin") }, http.StatusForbidden},
		{"autre port local", func(r *http.Request) { r.Header.Set("Origin", "http://127.0.0.1:8080") }, http.StatusForbidden},
		{"requête inter-sites", func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }, http.StatusForbidden},
		{"même site, autre origine", func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-site") }, http.StatusForbidden},
		{"sans jeton", func(r *http.Request) { r.Header.Del(PageTokenHeader) }, http.StatusForbidden},
		{"faux jeton", func(r *http.Request) { r.Header.Set(PageTokenHeader, "devine") }, http.StatusForbidden},
		{"jeton d'acces.json", func(r *http.Request) {
			r.Header.Del(PageTokenHeader)
			r.Header.Set("Authorization", "Bearer "+pageToken)
		}, http.StatusForbidden},
		{"JSON au lieu d'un formulaire", func(r *http.Request) { r.Header.Set("Content-Type", "application/json") }, http.StatusUnsupportedMediaType},
		{"texte brut (formulaire tiers)", func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, http.StatusUnsupportedMediaType},
		{"Host d'un autre nom (rebinding DNS)", func(r *http.Request) { r.Host = "attaquant.example:7342" }, http.StatusMisdirectedRequest},
	}
	for _, x := range cases {
		w := action(t, s, ActionDecision, allow, x.mod)
		if w.Code != x.code {
			t.Errorf("%s : %d, attendu %d", x.name, w.Code, x.code)
		}
		if w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("%s : en-tête CORS", x.name)
		}
	}
	// Préflight CORS et GET : refusés, sans en-tête CORS.
	for _, m := range []string{"OPTIONS", "GET", "PUT"} {
		w := get(t, s, m, "127.0.0.1:7342", ActionDecision)
		if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("%s : %d", m, w.Code)
		}
	}
	// Actions fermées sans jeton de page, même avec tout le reste.
	s.PageToken = ""
	if w := action(t, s, ActionDecision, allow, func(r *http.Request) { r.Header.Set(PageTokenHeader, "") }); w.Code != http.StatusForbidden {
		t.Errorf("sans jeton de page : %d", w.Code)
	}
	if got := src.Decided(); len(got) != 0 {
		t.Fatalf("décisions exécutées : %+v", got)
	}
	if snap := c.Snapshot(); len(snap.Requests) != 1 || snap.Paused {
		t.Fatalf("état touché : %+v", snap)
	}
}

// Depuis la page : autoriser, refuser avec message, acquitter, pause.
func TestActionsFromPage(t *testing.T) {
	s, src, c := withActions(t)
	sink := src.Sink()
	sink.Session(core.Session{ID: "s1", State: core.Waiting})
	sink.Request(core.Request{ID: "r1", SessionID: "s1", Kind: core.Permission, Text: "ls"})
	sink.Request(core.Request{ID: "r2", SessionID: "s1", Kind: core.Permission, Text: "rm"})
	sink.Request(core.Request{ID: "r3", SessionID: "s1", Kind: core.Question, Text: "Quel nom ?"})

	// Autoriser : le message éventuel n'est pas transmis.
	w := action(t, s, ActionDecision, url.Values{"request_id": {"essai/r1"}, "answer": {"allow_once"}, "message": {"ignoré"}}, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "autorisée une fois") || !strings.Contains(w.Body.String(), `class="retour ok"`) {
		t.Errorf("autoriser : %d %s", w.Code, w.Body)
	}
	w = action(t, s, ActionDecision, url.Values{"request_id": {"essai/r2"}, "answer": {"deny"}, "message": {"  pas <ça>  "}}, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "refusée, avec le message") {
		t.Errorf("refuser : %d %s", w.Code, w.Body)
	}
	got := src.Decided()
	if len(got) != 2 || got[0].Answer != core.AllowOnce || got[0].Message != "" || got[1].Answer != core.Deny || got[1].Message != "pas <ça>" {
		t.Errorf("décisions : %+v", got)
	}
	// Une question ne se décide pas ; une demande inconnue non plus.
	if w := action(t, s, ActionDecision, url.Values{"request_id": {"essai/r3"}, "answer": {"deny"}}, nil); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "erreur") {
		t.Errorf("question : %d %s", w.Code, w.Body)
	}
	if w := action(t, s, ActionDecision, url.Values{"request_id": {"essai/r1"}, "answer": {"deny"}}, nil); w.Code != http.StatusNotFound {
		t.Errorf("déjà décidée : %d", w.Code)
	}
	if w := action(t, s, ActionDecision, url.Values{"request_id": {"essai/r3"}, "answer": {"allow_always"}}, nil); w.Code == http.StatusOK {
		t.Error("allow_always accepté")
	}

	// Acquitter la question : elle reste ouverte.
	w = action(t, s, ActionDismiss, url.Values{"id": {"essai/r3"}}, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "reste en attente") {
		t.Errorf("acquitter : %d %s", w.Code, w.Body)
	}
	if snap := c.Snapshot(); len(snap.Requests) != 1 || !snap.Notifications[0].Dismissed {
		t.Errorf("après acquittement : %+v", snap)
	}
	if w := action(t, s, ActionDismiss, url.Values{"id": {"essai/inconnue"}}, nil); w.Code != http.StatusNotFound {
		t.Errorf("acquitter inconnue : %d", w.Code)
	}

	// Pause : plus aucune décision, puis reprise.
	sink.Request(core.Request{ID: "r4", SessionID: "s1", Kind: core.Permission, Text: "make"})
	if w := action(t, s, ActionPause, url.Values{"paused": {"true"}}, nil); w.Code != http.StatusOK || !c.Paused() {
		t.Fatalf("pause : %d", w.Code)
	}
	if page := get(t, s, "GET", "127.0.0.1:7342", "/").Body.String(); !strings.Contains(page, ">Reprendre</button>") {
		t.Error("bouton Reprendre absent en pause")
	}
	if w := action(t, s, ActionDecision, url.Values{"request_id": {"essai/r4"}, "answer": {"allow_once"}}, nil); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "En pause") {
		t.Errorf("décision en pause : %d %s", w.Code, w.Body)
	}
	if w := action(t, s, ActionPause, url.Values{"paused": {"false"}}, nil); w.Code != http.StatusOK || c.Paused() {
		t.Fatalf("reprise : %d", w.Code)
	}
	if w := action(t, s, ActionPause, url.Values{"paused": {"peut-être"}}, nil); w.Code != http.StatusBadRequest {
		t.Errorf("pause invalide : %d", w.Code)
	}
	// Corps trop gros : refusé.
	if w := action(t, s, ActionDecision, url.Values{"message": {strings.Repeat("x", maxForm)}}, nil); w.Code != http.StatusBadRequest {
		t.Errorf("corps trop gros : %d", w.Code)
	}
}

// Bouton des hooks : installe ou retire selon l'état, et la page se met à
// jour.
func TestHooksButton(t *testing.T) {
	s, _, _ := withActions(t)
	s.Info.Started = t0 // le bloc Serveur, où vit la ligne des hooks
	installed := false
	s.Hooks = func() Check {
		if installed {
			return Check{OK: true, Text: "dans settings.json"}
		}
		return Check{Optional: true, Text: "dans settings.json"}
	}
	if body := get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String(); strings.Contains(body, "/action/hooks") {
		t.Error("bouton des hooks sans HooksAction")
	}
	var calls []bool
	s.HooksAction = func(install bool) (string, error) {
		calls = append(calls, install)
		installed = install
		return "fait", nil
	}
	body := get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String()
	if !strings.Contains(html.UnescapeString(body), `hx-vals="{"install":"true"}"`) || !strings.Contains(body, ">Installer</button>") {
		t.Errorf("bouton Installer absent")
	}
	if w := action(t, s, ActionHooks, url.Values{"install": {"true"}}, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "fait") {
		t.Errorf("installer : %d %s", w.Code, w.Body)
	}
	body = get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String()
	if !strings.Contains(body, ">Retirer</button>") || !strings.Contains(body, "hx-confirm") {
		t.Error("bouton Retirer absent après installation")
	}
	s.HooksAction = func(bool) (string, error) { return "", errors.New("settings.json illisible") }
	if w := action(t, s, ActionHooks, url.Values{"install": {"false"}}, nil); w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "illisible") {
		t.Errorf("erreur : %d %s", w.Code, w.Body)
	}
	if fmt.Sprint(calls) != "[true]" {
		t.Errorf("appels : %v", calls)
	}
}

// Un morceau inchangé n'est pas renvoyé : les boutons d'une demande ne sont
// pas remplacés quand seule une session bouge.
func TestEventsOnlyWhenChanged(t *testing.T) {
	s, src, _ := withActions(t)
	src.Sink().Session(core.Session{ID: "s1", Project: "beacon", State: core.Waiting})
	src.Sink().Request(core.Request{ID: "r1", SessionID: "s1", Kind: core.Permission, Text: "ls"})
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
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	r := bufio.NewReader(resp.Body)
	if first := readEvent(t, r, "demandes"); !strings.Contains(first, `data-fin="`) {
		t.Errorf("demandes : %s", first)
	}
	readEvent(t, r, tabDisplays) // fin du premier envoi
	src.Sink().Session(core.Session{ID: "s2", Project: "autre", State: core.Running})
	var names []string
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if name, ok := strings.CutPrefix(strings.TrimSpace(line), "event: "); ok {
			names = append(names, name)
			if name == tabActivity {
				break
			}
		}
	}
	if slices.Contains(names, "demandes") {
		t.Errorf("demandes renvoyées sans changement : %v", names)
	}
}

type fakeLinks []link.Status

func (f fakeLinks) Status() []link.Status    { return f }
func (f fakeLinks) Release(string) error     { return nil }
func (f fakeLinks) Resume(string) error      { return nil }
func (f fakeLinks) Retry(string) error       { return nil }
func (f fakeLinks) Settings(string)          {}
func (f fakeLinks) ReleasePort(string) error { return nil }
func (f fakeLinks) ResumePort(string) error  { return nil }

func TestAPIStateDisplays(t *testing.T) {
	s, _, _ := setup(t)
	var st struct {
		Displays []DisplayState `json:"displays"`
	}
	body := func() string {
		w := get(t, s, "GET", "127.0.0.1:7342", "/api/etat")
		if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
		return w.Body.String()
	}
	if b := body(); !strings.Contains(b, `"displays":[]`) {
		t.Errorf("sans liaison, displays doit être [] : %s", b)
	}
	s.Links = fakeLinks{
		{Port: "/dev/cu.usbmodem1", ID: "rond-1", Name: "Rond du bureau", Model: "round-s3", State: link.StateLinked},
		{Port: "/dev/cu.usbserial2", State: link.StateUnknown}, // jamais annoncé : pas un écran
	}
	body()
	want := []DisplayState{{ID: "rond-1", Name: "Rond du bureau", Model: "round-s3", State: "relié", Port: "/dev/cu.usbmodem1"}}
	if !slices.Equal(st.Displays, want) {
		t.Errorf("displays = %+v", st.Displays)
	}
}
