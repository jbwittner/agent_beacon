package opencode

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

var t0 = time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

func ms(t time.Time) float64 { return float64(t.UnixMilli()) }

// fake : un faux service opencode, assez fidèle à 2.4 pour la source.
type fake struct {
	t        *testing.T
	password string
	srv      *httptest.Server

	mu         sync.Mutex
	sessions   map[string]map[string]any // GET /api/session/{id}
	recent     []string                  // GET /api/session (racines, plus récentes d'abord)
	active     []string
	perms      map[string][]map[string]any
	forms      map[string][]map[string]any
	tokens     map[string]map[string]any  // dernier message assistant
	messages   map[string]json.RawMessage // GET …/message sans type=assistant (réponse entière)
	diffs      map[string]json.RawMessage // GET …/diff (réponse entière)
	failMsgs   bool                       // GET …/message (détail) en erreur 500
	failDiff   bool                       // GET …/diff en erreur 500
	models     []map[string]any           // GET /api/model ; nil : 404
	branch     string
	replies    []reply
	replyCode  int
	refuseType bool // 400 si le flux est demandé avec un filtre
	streams    int  // connexions au flux
	queries    []string
	events     chan string
	drop       chan struct{}
	stopOnce   sync.Once
}

type reply struct {
	path, location string
	body           map[string]any
}

func newFake(t *testing.T) *fake {
	f := &fake{
		t: t, password: "secret-du-service", sessions: map[string]map[string]any{},
		perms: map[string][]map[string]any{}, forms: map[string][]map[string]any{}, tokens: map[string]map[string]any{}, messages: map[string]json.RawMessage{}, diffs: map[string]json.RawMessage{},
		branch: "main", replyCode: http.StatusNoContent, events: make(chan string, 64), drop: make(chan struct{}),
	}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(func() { f.stop(); f.srv.Close() })
	return f
}

func (f *fake) session(id, parent, title, dir string, updated time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	x := map[string]any{
		"id": id, "title": title, "location": map[string]any{"directory": dir},
		"model": map[string]any{"id": "claude-haiku-5.5", "providerID": "github-copilot"},
		"time":  map[string]any{"created": ms(updated.Add(-time.Hour)), "updated": ms(updated)},
	}
	if parent != "" {
		x["parentID"] = parent
	} else {
		f.recent = append(f.recent, id)
	}
	f.sessions[id] = x
}

func (f *fake) write(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func (f *fake) serve(w http.ResponseWriter, r *http.Request) {
	if user, pass, ok := r.BasicAuth(); !ok || user != "opencode" || pass != f.password {
		http.Error(w, "non", http.StatusUnauthorized)
		return
	}
	f.mu.Lock()
	f.queries = append(f.queries, r.URL.Path+"?"+r.URL.RawQuery)
	f.mu.Unlock()
	p := r.URL.Path
	switch {
	case p == "/api/event":
		f.stream(w, r)
	case p == "/api/session":
		f.mu.Lock()
		var out []any
		for _, id := range f.recent {
			if x, ok := f.sessions[id]; ok {
				out = append(out, x)
			}
		}
		f.mu.Unlock()
		f.write(w, map[string]any{"data": out})
	case p == "/api/session/active":
		f.mu.Lock()
		out := map[string]any{}
		for _, id := range f.active {
			out[id] = map[string]string{"type": "running"}
		}
		f.mu.Unlock()
		f.write(w, map[string]any{"data": out})
	case p == "/api/model":
		f.mu.Lock()
		m := f.models
		f.mu.Unlock()
		if m == nil {
			http.NotFound(w, r)
			return
		}
		f.write(w, map[string]any{"location": map[string]string{"directory": r.URL.Query().Get("location[directory]")}, "data": m})
	case p == "/api/vcs":
		f.mu.Lock()
		b := f.branch
		f.mu.Unlock()
		f.write(w, map[string]any{"location": map[string]string{"directory": r.URL.Query().Get("location[directory]")}, "data": map[string]any{"provider": "git", "branch": map[string]string{"current": b}}})
	case strings.HasPrefix(p, "/api/session/"):
		parts := strings.Split(strings.TrimPrefix(p, "/api/session/"), "/")
		id := parts[0]
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case len(parts) == 1:
			x, ok := f.sessions[id]
			if !ok {
				http.NotFound(w, r)
				return
			}
			f.write(w, map[string]any{"data": x})
		case len(parts) == 2 && parts[1] == "permission":
			f.write(w, map[string]any{"data": orEmpty(f.perms[id])})
		case len(parts) == 2 && parts[1] == "form":
			f.write(w, map[string]any{"data": orEmpty(f.forms[id])})
		case len(parts) == 2 && parts[1] == "message" && r.URL.Query().Get("type") != "assistant":
			if f.failMsgs {
				http.Error(w, "panne", http.StatusInternalServerError)
				return
			}
			if m, ok := f.messages[id]; ok {
				w.Header().Set("Content-Type", "application/json")
				w.Write(m)
				return
			}
			f.write(w, map[string]any{"data": []any{}})
		case len(parts) == 2 && parts[1] == "diff":
			if f.failDiff {
				http.Error(w, "panne", http.StatusInternalServerError)
				return
			}
			if m, ok := f.diffs[id]; ok {
				w.Header().Set("Content-Type", "application/json")
				w.Write(m)
				return
			}
			f.write(w, map[string]any{"data": []any{}})
		case len(parts) == 2 && parts[1] == "message":
			var out []any
			if tk, ok := f.tokens[id]; ok {
				out = append(out, map[string]any{"type": "assistant", "tokens": tk})
			}
			f.write(w, map[string]any{"data": out})
		case len(parts) == 4 && parts[1] == "permission" && parts[3] == "reply" && r.Method == http.MethodPost:
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			f.replies = append(f.replies, reply{path: p, location: r.URL.Query().Get("location[directory]"), body: body})
			w.WriteHeader(f.replyCode)
		default:
			http.NotFound(w, r)
		}
	default:
		http.NotFound(w, r)
	}
}

func orEmpty(v []map[string]any) []map[string]any {
	if v == nil {
		return []map[string]any{}
	}
	return v
}

func (f *fake) stream(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	refuse := f.refuseType && len(r.URL.Query()["types"]) > 0
	f.streams++
	drop := f.drop
	f.mu.Unlock()
	if refuse {
		http.Error(w, `{"_tag":"InvalidRequestError"}`, http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	fl := w.(http.Flusher)
	io.WriteString(w, `data: {"id":"evt_0","type":"server.connected","data":{"stream":"x"}}`+"\n\n: heartbeat\n\n")
	fl.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-drop:
			return
		case ev := <-f.events:
			io.WriteString(w, "data: "+ev+"\n\n")
			fl.Flush()
		}
	}
}

// send : un événement du flux.
func (f *fake) send(typ string, at time.Time, data map[string]any, dir string) {
	ev := map[string]any{"id": "evt_x", "created": at.UnixMilli(), "type": typ, "data": data}
	if dir != "" {
		ev["location"] = map[string]string{"directory": dir}
	}
	b, _ := json.Marshal(ev)
	f.events <- string(b)
}

// serviceFile : service.json qui pointe sur le faux service.
func (f *fake) serviceFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "service.json")
	writeService(t, path, f.srv.URL, f.password)
	return path
}

func writeService(t *testing.T, path, url, password string) {
	t.Helper()
	data, _ := json.Marshal(map[string]any{"id": "x", "version": "2.4.6", "url": url, "pid": 1, "password": password})
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

type rig struct {
	src  *Source
	core *core.Core
	f    *fake
	logs *lockedWriter
}

func start(t *testing.T, f *fake, path string) *rig {
	t.Helper()
	logs := &lockedWriter{}
	src := &Source{ServiceFile: path, Now: func() time.Time { return t0 }, Backoff: 20 * time.Millisecond, Log: log.New(logs, "", 0)}
	c := core.New(core.Options{Timeout: time.Minute, Now: func() time.Time { return t0 }})
	if err := c.Add(src); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return &rig{src: src, core: c, f: f, logs: logs}
}

type lockedWriter struct {
	mu sync.Mutex
	b  strings.Builder
}

func (w *lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func (w *lockedWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.String()
}

func (r *rig) waitFor(t *testing.T, what string, ok func(core.Snapshot) bool) core.Snapshot {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		s := r.core.Snapshot()
		if ok(s) {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("jamais vu : %s\n%+v", what, s)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func healthy(s core.Snapshot) bool {
	return len(s.Sources) == 1 && s.Sources[0].Health.State == core.OK
}

func sessionOf(s core.Snapshot, id string) (core.Session, bool) {
	for _, x := range s.Sessions {
		if x.ID == "opencode/"+id {
			return x, true
		}
	}
	return core.Session{}, false
}

// État initial : sessions récentes et en cours, sous-agent rattaché à sa
// racine, demande en attente, contexte et branche relus ; une session sans
// activité depuis plus de Keep n'est pas suivie.
func TestInitialState(t *testing.T) {
	f := newFake(t)
	f.session("ses_root", "", "Refonte du menu", "/projets/site-web", t0.Add(-time.Minute))
	f.session("ses_child", "ses_root", "Sous-agent", "/projets/site-web", t0)
	f.session("ses_idle", "", "Hier", "/projets/notes", t0.Add(-2*time.Hour))
	f.session("ses_old", "", "Il y a longtemps", "/projets/vieux", t0.Add(-13*time.Hour))
	f.active = []string{"ses_root", "ses_child"}
	f.perms["ses_child"] = []map[string]any{{"id": "per_1", "sessionID": "ses_child", "action": "shell", "resources": []string{"npm test"}, "save": []string{"npm *"}}}
	f.tokens["ses_root"] = map[string]any{"input": 4, "output": 9, "reasoning": 0, "cache": map[string]any{"read": 5477, "write": 6173}}
	f.models = []map[string]any{
		{"id": "claude-haiku-5.5", "modelID": "claude-haiku-5.5", "providerID": "anthropic", "limit": map[string]any{"context": 999}},
		{"id": "claude-haiku-5.5", "modelID": "claude-haiku-5.5", "providerID": "github-copilot", "limit": map[string]any{"context": 200000, "output": 64000}},
	}
	f.branch = "fix/menu"
	r := start(t, f, f.serviceFile(t))

	s := r.waitFor(t, "état initial", func(s core.Snapshot) bool { return healthy(s) && len(s.Sessions) == 2 && len(s.Requests) == 1 })
	root, _ := sessionOf(s, "ses_root")
	want := core.Session{ID: "opencode/ses_root", Source: Name, Tool: Name, Provider: "copilot", Project: "site-web", Title: "Refonte du menu",
		Model: "claude-haiku-5.5", Branch: "fix/menu", State: core.Waiting, ContextTokens: 11654, ContextLimit: 200000, Started: t0.Add(-61 * time.Minute), Activity: t0} // activité : celle du sous-agent
	root.Updated = time.Time{}
	root.Started, root.Activity = root.Started.UTC(), root.Activity.UTC()
	if root != want {
		t.Errorf("racine :\n%+v\nattendu\n%+v", root, want)
	}
	if idle, ok := sessionOf(s, "ses_idle"); !ok || idle.State != core.Done {
		t.Errorf("session au repos : %+v", idle)
	}
	if _, ok := sessionOf(s, "ses_old"); ok {
		t.Error("session sans activité depuis 13 h suivie")
	}
	if _, ok := sessionOf(s, "ses_child"); ok {
		t.Error("sous-agent publié comme session")
	}
	req := s.Requests[0]
	if req.ID != "opencode/per_1" || req.SessionID != "opencode/ses_root" || req.Kind != core.Permission || req.Text != "npm test" || req.Description != "Commande shell" || !req.Decidable() {
		t.Errorf("demande : %+v", req)
	}
	if !strings.Contains(s.Sources[0].Health.Reason, "2.4.6") {
		t.Errorf("santé : %q", s.Sources[0].Health.Reason)
	}
	if strings.Contains(r.logs.String(), f.password) {
		t.Error("mot de passe dans le journal")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var listed string
	for _, q := range f.queries {
		if strings.HasPrefix(q, "/api/session?") {
			listed = q
		}
		if strings.HasPrefix(q, "/api/event?") && !strings.Contains(q, "types=permission.asked") {
			t.Errorf("flux sans filtre : %s", q)
		}
	}
	if !strings.Contains(listed, "parentID=null") || !strings.Contains(listed, "archived=false") {
		t.Errorf("liste des sessions : %s", listed)
	}
}

// Événements : création, travail, contexte, permission, fin, question,
// interruption, échec, renommage, branche, archivage.
func TestEvents(t *testing.T) {
	f := newFake(t)
	f.models = []map[string]any{{"id": "gpt-6", "providerID": "openai", "limit": map[string]any{"context": 400000}}}
	r := start(t, f, f.serviceFile(t))
	r.waitFor(t, "branchée", healthy)
	dir := "/projets/api"
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }

	f.send("session.created", at(1), map[string]any{"sessionID": "ses_a", "slug": "x", "version": "2.4.6", "projectID": "p", "location": map[string]any{"directory": dir}, "title": "Corriger l'API", "model": map[string]any{"id": "gpt-6", "providerID": "openai"}}, dir)
	f.send("session.execution.started", at(2), map[string]any{"sessionID": "ses_a"}, "")
	s := r.waitFor(t, "travaille", func(s core.Snapshot) bool { x, ok := sessionOf(s, "ses_a"); return ok && x.State == core.Running })
	if x, _ := sessionOf(s, "ses_a"); x.Provider != "openai" || x.Project != "api" || x.Model != "gpt-6" || x.ContextLimit != 400000 {
		t.Errorf("session : %+v", x)
	}

	f.send("session.step.ended", at(3), map[string]any{"sessionID": "ses_a", "tokens": map[string]any{"input": 10, "output": 5, "reasoning": 0, "cache": map[string]any{"read": 1000, "write": 90}}}, dir)
	f.send("vcs.branch.updated", at(3), map[string]any{"branch": "feat/x"}, dir)
	f.send("session.renamed", at(3), map[string]any{"sessionID": "ses_a", "title": "API corrigée"}, "")
	r.waitFor(t, "contexte, branche, titre", func(s core.Snapshot) bool {
		x, _ := sessionOf(s, "ses_a")
		return x.ContextTokens == 1100 && x.Branch == "feat/x" && x.Title == "API corrigée"
	})

	f.send("permission.asked", at(4), map[string]any{"id": "per_9", "sessionID": "ses_a", "action": "edit", "resources": []string{"src/a.go", "src/b.go"}, "message": "deux fichiers"}, dir)
	s = r.waitFor(t, "permission", func(s core.Snapshot) bool { return len(s.Requests) == 1 })
	if q := s.Requests[0]; q.Text != "src/a.go\nsrc/b.go" || q.Description != "Modification de fichier · deux fichiers" {
		t.Errorf("permission : %+v", q)
	}
	if x, _ := sessionOf(s, "ses_a"); x.State != core.Waiting {
		t.Errorf("état pendant la permission : %s", x.State)
	}
	f.send("permission.replied", at(5), map[string]any{"sessionID": "ses_a", "requestID": "per_9", "reply": "once"}, dir)
	r.waitFor(t, "permission répondue dans opencode", func(s core.Snapshot) bool {
		x, _ := sessionOf(s, "ses_a")
		return len(s.Requests) == 0 && x.State == core.Running
	})

	f.send("session.execution.succeeded", at(6), map[string]any{"sessionID": "ses_a"}, "")
	s = r.waitFor(t, "terminé", func(s core.Snapshot) bool { return len(s.Notifications) == 1 })
	if s.Notifications[0].Kind != core.NoticeDone {
		t.Errorf("fin : %+v", s.Notifications[0])
	}

	f.send("session.execution.started", at(7), map[string]any{"sessionID": "ses_a"}, "")
	f.send("form.created", at(8), map[string]any{"form": map[string]any{"id": "frm_1", "sessionID": "ses_a", "title": "Quelle base ?", "fields": []any{map[string]any{"type": "string", "label": "Nom"}}}}, dir)
	s = r.waitFor(t, "question", func(s core.Snapshot) bool { return len(s.Requests) == 1 })
	if q := s.Requests[0]; q.Kind != core.Question || q.Text != "Quelle base ?" || q.Description != "Nom" || q.Decidable() {
		t.Errorf("question : %+v", q)
	}
	f.send("form.cancelled", at(9), map[string]any{"id": "frm_1", "sessionID": "ses_a"}, dir)
	f.send("session.execution.interrupted", at(10), map[string]any{"sessionID": "ses_a", "reason": "user"}, "")
	s = r.waitFor(t, "interrompu", func(s core.Snapshot) bool {
		x, _ := sessionOf(s, "ses_a")
		return len(s.Requests) == 0 && x.State == core.Done && x.Interrupted
	})
	if len(s.Notifications) != 0 {
		t.Errorf("notification après une interruption : %+v", s.Notifications)
	}

	f.send("session.execution.started", at(11), map[string]any{"sessionID": "ses_a"}, "")
	f.send("session.execution.failed", at(12), map[string]any{"sessionID": "ses_a", "error": map[string]any{"type": "x"}}, "")
	r.waitFor(t, "échec", func(s core.Snapshot) bool {
		x, _ := sessionOf(s, "ses_a")
		return x.State == core.Failed && len(s.Notifications) == 1 && s.Notifications[0].Kind == core.NoticeFailed
	})

	f.send("session.archived", at(13), map[string]any{"sessionID": "ses_a"}, "")
	r.waitFor(t, "archivée", func(s core.Snapshot) bool { return len(s.Sessions) == 0 && len(s.Notifications) == 0 })
}

// Un sous-agent créé en cours de route : sa permission va à la racine.
func TestSubagentEvents(t *testing.T) {
	f := newFake(t)
	f.session("ses_root", "", "Racine", "/p/x", t0)
	r := start(t, f, f.serviceFile(t))
	r.waitFor(t, "racine", func(s core.Snapshot) bool { return healthy(s) && len(s.Sessions) == 1 })
	f.send("session.created", t0, map[string]any{"sessionID": "ses_sub", "parentID": "ses_root", "location": map[string]any{"directory": "/p/x"}, "title": "explore"}, "/p/x")
	f.send("session.execution.started", t0, map[string]any{"sessionID": "ses_sub"}, "")
	f.send("permission.asked", t0, map[string]any{"id": "per_s", "sessionID": "ses_sub", "action": "webfetch", "resources": []string{"https://exemple.fr"}}, "/p/x")
	s := r.waitFor(t, "permission du sous-agent", func(s core.Snapshot) bool { return len(s.Requests) == 1 })
	if s.Requests[0].SessionID != "opencode/ses_root" || len(s.Sessions) != 1 {
		t.Errorf("rattachement : %+v / %d sessions", s.Requests[0], len(s.Sessions))
	}
	// Une session inconnue (créée avant la connexion, hors des récentes) est
	// relue à son premier événement.
	f.session("ses_late", "", "Ancienne", "/p/y", t0.Add(-20*time.Hour))
	f.send("session.execution.started", t0, map[string]any{"sessionID": "ses_late"}, "")
	r.waitFor(t, "session relue", func(s core.Snapshot) bool { x, ok := sessionOf(s, "ses_late"); return ok && x.State == core.Running })
}

// Un sous-agent lancé en tâche de fond : la racine finit son tour pendant
// qu'il travaille (opencode 2.4). Elle reste « en cours » jusqu'à la fin du
// sous-agent, sans notification de fin entre-temps.
func TestSubagentBackground(t *testing.T) {
	f := newFake(t)
	f.session("ses_root", "", "Racine", "/p/x", t0)
	r := start(t, f, f.serviceFile(t))
	r.waitFor(t, "racine", func(s core.Snapshot) bool { return healthy(s) && len(s.Sessions) == 1 })
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	f.send("session.execution.started", at(1), map[string]any{"sessionID": "ses_root"}, "")
	f.send("session.created", at(2), map[string]any{"sessionID": "ses_sub", "parentID": "ses_root", "location": map[string]any{"directory": "/p/x"}, "title": "rebase"}, "/p/x")
	f.send("session.execution.started", at(2), map[string]any{"sessionID": "ses_sub"}, "")
	f.send("session.execution.succeeded", at(3), map[string]any{"sessionID": "ses_root"}, "")
	f.send("session.renamed", at(4), map[string]any{"sessionID": "ses_root", "title": "Racine en attente"}, "")
	s := r.waitFor(t, "racine relue", func(s core.Snapshot) bool { x, _ := sessionOf(s, "ses_root"); return x.Title == "Racine en attente" })
	if x, _ := sessionOf(s, "ses_root"); x.State != core.Running || len(s.Notifications) != 0 {
		t.Errorf("racine pendant le sous-agent : %s, notifications %+v", x.State, s.Notifications)
	}
	f.send("session.execution.succeeded", at(5), map[string]any{"sessionID": "ses_sub"}, "")
	r.waitFor(t, "fin du sous-agent", func(s core.Snapshot) bool {
		x, _ := sessionOf(s, "ses_root")
		return x.State == core.Done && len(s.Notifications) == 1 && s.Notifications[0].Kind == core.NoticeDone
	})
}

// À la connexion : racine au repos, sous-agent actif → racine en cours.
func TestSubagentBackgroundInitial(t *testing.T) {
	f := newFake(t)
	f.session("ses_root", "", "Racine", "/p/x", t0)
	f.session("ses_sub", "ses_root", "rebase", "/p/x", t0)
	f.active = []string{"ses_sub"}
	r := start(t, f, f.serviceFile(t))
	s := r.waitFor(t, "racine", func(s core.Snapshot) bool { return healthy(s) && len(s.Sessions) == 1 })
	if x, _ := sessionOf(s, "ses_root"); x.State != core.Running {
		t.Errorf("racine : %s", x.State)
	}
}

// Décisions : once ou reject (+ message) vers la bonne route, avec le
// dossier ; jamais always.
func TestDecide(t *testing.T) {
	f := newFake(t)
	f.session("ses_d", "", "Décider", "/p/d", t0)
	f.active = []string{"ses_d"}
	f.perms["ses_d"] = []map[string]any{
		{"id": "per_a", "sessionID": "ses_d", "action": "shell", "resources": []string{"ls"}},
		{"id": "per_b", "sessionID": "ses_d", "action": "shell", "resources": []string{"rm -rf build"}},
		{"id": "per_c", "sessionID": "ses_d", "action": "shell", "resources": []string{"make"}},
	}
	r := start(t, f, f.serviceFile(t))
	r.waitFor(t, "demandes", func(s core.Snapshot) bool { return healthy(s) && len(s.Requests) == 3 })
	ctx := context.Background()
	if err := r.core.Decide(ctx, core.Decision{RequestID: "opencode/per_a", Answer: core.AllowOnce, From: "essai"}); err != nil {
		t.Fatal(err)
	}
	if err := r.core.Decide(ctx, core.Decision{RequestID: "opencode/per_b", Answer: core.Deny, Message: "pas ça", From: "essai"}); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.replyCode = http.StatusNotFound
	f.mu.Unlock()
	if err := r.core.Decide(ctx, core.Decision{RequestID: "opencode/per_c", Answer: core.AllowOnce, From: "essai"}); err == nil || !strings.Contains(err.Error(), "déjà répondue") {
		t.Errorf("demande disparue : %v", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.replies) != 3 {
		t.Fatalf("%d réponses", len(f.replies))
	}
	a, b := f.replies[0], f.replies[1]
	if a.path != "/api/session/ses_d/permission/per_a/reply" || a.location != "/p/d" || fmt.Sprint(a.body) != "map[decision:once]" {
		t.Errorf("autoriser : %+v", a)
	}
	if b.path != "/api/session/ses_d/permission/per_b/reply" || fmt.Sprint(b.body) != "map[decision:reject message:pas ça]" {
		t.Errorf("refuser : %+v", b)
	}
	for _, x := range f.replies {
		if x.body["decision"] == "always" {
			t.Error("always envoyé")
		}
	}
	if err := r.src.Decide(ctx, "per_c", core.Answer("allow_always"), ""); err == nil {
		t.Error("réponse inconnue acceptée")
	}
}

// Reconnexion : les demandes partent dès la perte du flux, les sessions
// restent ; au retour (nouveau mot de passe, nouveau port), l'état est relu
// et ce qui a disparu est fermé.
func TestReconnect(t *testing.T) {
	f := newFake(t)
	f.session("ses_1", "", "Reste", "/p/1", t0)
	f.session("ses_2", "", "Partira", "/p/2", t0)
	f.active = []string{"ses_1"}
	f.perms["ses_1"] = []map[string]any{{"id": "per_1", "sessionID": "ses_1", "action": "shell", "resources": []string{"ls"}}}
	path := f.serviceFile(t)
	r := start(t, f, path)
	r.waitFor(t, "état", func(s core.Snapshot) bool { return healthy(s) && len(s.Sessions) == 2 && len(s.Requests) == 1 })

	// Le service redémarre : nouveau port, nouveau mot de passe.
	g := newFake(t)
	g.password = "autre-secret"
	g.session("ses_1", "", "Reste", "/p/1", t0)
	writeService(t, path, g.srv.URL, g.password)
	f.stop()
	f.srv.Close()

	r.waitFor(t, "relu", func(s core.Snapshot) bool {
		_, gone := sessionOf(s, "ses_2")
		return healthy(s) && len(s.Sessions) == 1 && !gone && len(s.Requests) == 0
	})
}

// Liaison perdue : demandes retirées tout de suite, sessions au-delà de
// Grace.
func TestLostGrace(t *testing.T) {
	f := newFake(t)
	f.session("ses_1", "", "Une", "/p/1", t0)
	f.active = []string{"ses_1"}
	f.perms["ses_1"] = []map[string]any{{"id": "per_1", "sessionID": "ses_1", "action": "shell", "resources": []string{"ls"}}}
	r := start(t, f, f.serviceFile(t))
	r.waitFor(t, "état", func(s core.Snapshot) bool { return healthy(s) && len(s.Requests) == 1 })
	now := time.Now()
	r.src.mu.Lock()
	r.src.lost(now)
	r.src.mu.Unlock()
	s := r.core.Snapshot()
	if len(s.Requests) != 0 || len(s.Sessions) != 1 {
		t.Fatalf("perte : %d demandes, %d sessions", len(s.Requests), len(s.Sessions))
	}
	r.src.mu.Lock()
	r.src.lost(now.Add(Grace))
	r.src.mu.Unlock()
	if s := r.core.Snapshot(); len(s.Sessions) != 0 {
		t.Fatalf("après %s : %d sessions", Grace, len(s.Sessions))
	}
}

// Filtre refusé (version d'opencode qui ne connaît pas un type) : flux
// complet.
func TestFilterRefused(t *testing.T) {
	f := newFake(t)
	f.refuseType = true
	r := start(t, f, f.serviceFile(t))
	r.waitFor(t, "branchée sans filtre", healthy)
	if !strings.Contains(r.logs.String(), "flux complet") {
		t.Errorf("journal : %s", r.logs.String())
	}
}

// service.json absent, adresse hors boucle locale, mot de passe refusé :
// erreur de santé lisible, sans secret.
func TestServiceErrors(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name, content, want string
	}{
		{"absent", "", "service.json absent"},
		{"illisible", "{", "JSON invalide"},
		{"distant", `{"url":"http://10.0.0.2:4096","password":"x"}`, "hors de la boucle locale"},
		{"sans mot de passe", `{"url":"http://127.0.0.1:4096"}`, "mot de passe absent"},
		{"identifiants dans l'adresse", `{"url":"http://a:b@127.0.0.1:4096","password":"x"}`, "adresse du service invalide"},
	}
	for _, c := range cases {
		path := filepath.Join(dir, c.name+".json")
		if c.content != "" {
			os.WriteFile(path, []byte(c.content), 0o600)
		}
		_, _, err := readService(path)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s : %v", c.name, err)
		}
	}
	f := newFake(t)
	path := filepath.Join(dir, "faux.json")
	writeService(t, path, f.srv.URL, "mauvais-mot-de-passe")
	r := start(t, f, path)
	s := r.waitFor(t, "erreur", func(s core.Snapshot) bool { return len(s.Sources) == 1 && s.Sources[0].Health.State == core.Error })
	if reason := s.Sources[0].Health.Reason; !strings.Contains(reason, "mot de passe refusé") || strings.Contains(reason, "mauvais") {
		t.Errorf("raison : %q", reason)
	}
}

// stop coupe les flux ouverts (le service s'arrête) ; sans quoi Close
// attendrait la fin de leurs requêtes.
func (f *fake) stop() { f.stopOnce.Do(func() { close(f.drop) }) }
