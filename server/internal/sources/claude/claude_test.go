package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// clock : temps du cœur piloté par le test.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type rig struct {
	src   *Source
	core  *core.Core
	clock *clock
	srv   *httptest.Server
}

// setup : la source branchée sur un vrai cœur et servie en HTTP.
func setup(t *testing.T) *rig {
	t.Helper()
	ck := &clock{t: time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)}
	src := &Source{}
	c := core.New(core.Options{Timeout: time.Minute, Now: ck.now})
	if err := c.Add(src); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	srv := httptest.NewServer(src)
	t.Cleanup(func() {
		srv.Close()
		cancel()
		<-done
	})
	r := &rig{src: src, core: c, clock: ck, srv: srv}
	r.waitFor(t, "source ok", func(s core.Snapshot) bool { return len(s.Sources) == 1 && s.Sources[0].Health.State == core.OK })
	return r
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

// post envoie un événement ; renvoie le code et le corps.
func (r *rig) post(t *testing.T, ctx context.Context, ev map[string]any, entry string) (int, string) {
	t.Helper()
	data, _ := json.Marshal(ev)
	req, _ := http.NewRequestWithContext(ctx, "POST", r.srv.URL, bytes.NewReader(data))
	if entry != "" {
		req.Header.Set(EntrypointHeader, entry)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err.Error()
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

// async : post dans une goroutine ; le résultat arrive sur le canal.
func (r *rig) async(t *testing.T, ctx context.Context, ev map[string]any) chan string {
	out := make(chan string, 1)
	go func() {
		_, body := r.post(t, ctx, ev, "")
		out <- body
	}()
	return out
}

func wait(t *testing.T, ch chan string) string {
	t.Helper()
	select {
	case s := <-ch:
		return s
	case <-time.After(3 * time.Second):
		t.Fatal("le hook n'a pas eu de réponse")
		return ""
	}
}

func ev(name string, kv ...any) map[string]any {
	m := map[string]any{"hook_event_name": name, "session_id": "s1", "cwd": "/Users/x/projets/beacon", "transcript_path": "/tmp/t.jsonl"}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return m
}

func bash(cmd string) map[string]any {
	return ev("PermissionRequest", "tool_name", "Bash", "tool_input", map[string]any{"command": cmd, "description": "Liste"})
}

func hasRequest(s core.Snapshot) bool { return len(s.Requests) == 1 }
func noRequest(s core.Snapshot) bool  { return len(s.Requests) == 0 }

func sessionState(s core.Snapshot) core.State {
	if len(s.Sessions) != 1 {
		return ""
	}
	return s.Sessions[0].State
}

func TestSessionStart(t *testing.T) {
	r := setup(t)
	code, body := r.post(t, context.Background(), ev("SessionStart", "model", "claude-opus-5-5", "source", "startup"), "claude-desktop")
	if code != 200 || body != "" {
		t.Fatalf("%d %q", code, body)
	}
	s := r.waitFor(t, "session", func(s core.Snapshot) bool { return len(s.Sessions) == 1 })
	x := s.Sessions[0]
	if x.ID != "claude-code/s1" || x.Tool != "claude-code" || x.Origin != "Desktop" || x.Project != "beacon" ||
		x.Model != "claude-opus-5-5" || x.State != core.Done || x.Provider != "claude" {
		t.Errorf("session : %+v", x)
	}
}

func TestStates(t *testing.T) {
	r := setup(t)
	bg := context.Background()
	steps := []struct {
		ev   map[string]any
		want core.State
	}{
		{ev("UserPromptSubmit"), core.Running},
		{ev("Stop"), core.Done},
		{ev("PreToolUse", "tool_name", "Bash"), core.Running},
		{ev("StopFailure", "error", "rate_limit"), core.Failed},
		{ev("PostToolUse", "tool_name", "Bash"), core.Running},
		{ev("Notification", "notification_type", "idle_prompt"), core.Done},
		{ev("Notification", "notification_type", "permission_prompt"), core.Done},
		{ev("SubagentStop"), core.Done},
	}
	for _, st := range steps {
		r.post(t, bg, st.ev, "cli")
		if got := sessionState(r.core.Snapshot()); got != st.want {
			t.Errorf("après %s : %s, attendu %s", st.ev["hook_event_name"], got, st.want)
		}
	}
	if o := r.core.Snapshot().Sessions[0].Origin; o != "Terminal" {
		t.Errorf("origine : %q", o)
	}
	r.post(t, bg, ev("SessionEnd"), "")
	r.waitFor(t, "session fermée", func(s core.Snapshot) bool { return len(s.Sessions) == 0 })
}

func TestAllow(t *testing.T) {
	r := setup(t)
	out := r.async(t, context.Background(), bash("ls -la"))
	s := r.waitFor(t, "demande", hasRequest)
	q := s.Requests[0]
	if q.Kind != core.Permission || q.Text != "ls -la" || q.Description != "Bash · Liste" || !q.Decidable() || sessionState(s) != core.Waiting {
		t.Fatalf("demande : %+v, session %s", q, sessionState(s))
	}
	if err := r.core.Decide(context.Background(), core.Decision{RequestID: q.ID, Answer: core.AllowOnce, From: "test"}); err != nil {
		t.Fatal(err)
	}
	body := wait(t, out)
	if body != `{"hookSpecificOutput":{"decision":{"behavior":"allow"},"hookEventName":"PermissionRequest"}}` {
		t.Errorf("sortie : %s", body)
	}
	r.waitFor(t, "session reprise", func(s core.Snapshot) bool { return noRequest(s) && sessionState(s) == core.Running })
}

func TestDenyWithMessage(t *testing.T) {
	r := setup(t)
	for _, c := range []struct{ msg, want string }{{"pas ça", "pas ça"}, {"", defaultDenyMessage}} {
		out := r.async(t, context.Background(), bash("rm -rf build"))
		q := r.waitFor(t, "demande", hasRequest).Requests[0]
		if err := r.core.Decide(context.Background(), core.Decision{RequestID: q.ID, Answer: core.Deny, Message: c.msg, From: "test"}); err != nil {
			t.Fatal(err)
		}
		var got struct {
			Out struct {
				Decision struct{ Behavior, Message string }
			} `json:"hookSpecificOutput"`
		}
		json.Unmarshal([]byte(wait(t, out)), &got)
		if got.Out.Decision.Behavior != "deny" || got.Out.Decision.Message != c.want {
			t.Errorf("refus : %+v", got)
		}
		r.waitFor(t, "retirée", noRequest)
	}
}

func TestTimeoutReleasesWithoutDecision(t *testing.T) {
	r := setup(t)
	out := r.async(t, context.Background(), bash("make"))
	r.waitFor(t, "demande", hasRequest)
	r.clock.add(2 * time.Minute)
	r.core.ExpireDue()
	if body := wait(t, out); body != "" {
		t.Errorf("délai : sortie %q, attendu vide (aucune décision)", body)
	}
	r.waitFor(t, "session en attente du dialogue", func(s core.Snapshot) bool { return noRequest(s) && sessionState(s) == core.Waiting })
}

func TestHookKilledRemovesRequest(t *testing.T) {
	r := setup(t)
	ctx, cancel := context.WithCancel(context.Background())
	out := r.async(t, ctx, bash("git push"))
	q := r.waitFor(t, "demande", hasRequest).Requests[0]
	cancel() // Claude tue le hook : répondue dans le terminal
	wait(t, out)
	r.waitFor(t, "retirée", noRequest)
	if err := r.core.Decide(context.Background(), core.Decision{RequestID: q.ID, Answer: core.AllowOnce, From: "test"}); !errors.Is(err, core.ErrUnknownRequest) {
		t.Errorf("décision après coupure : %v", err)
	}
	if err := r.src.Decide(context.Background(), "r1", core.AllowOnce, ""); !errors.Is(err, ErrGone) {
		t.Errorf("Decide sans hook : %v", err)
	}
}

func TestQuestionNeverDecidedClosedOnActivity(t *testing.T) {
	r := setup(t)
	for _, next := range []string{"PostToolUse", "Stop", "UserPromptSubmit", "PreToolUse", "SessionEnd"} {
		out := r.async(t, context.Background(), ev("PermissionRequest", "tool_name", "AskUserQuestion", "tool_input",
			map[string]any{"questions": []any{map[string]any{"question": "Quel nom ?", "header": "Nom"}}}))
		q := r.waitFor(t, "question", hasRequest).Requests[0]
		if q.Kind != core.Question || q.Text != "Quel nom ?" || q.Decidable() {
			t.Fatalf("question : %+v", q)
		}
		if err := r.core.Decide(context.Background(), core.Decision{RequestID: q.ID, Answer: core.AllowOnce, From: "test"}); !errors.Is(err, core.ErrNotDecidable) {
			t.Errorf("question décidée : %v", err)
		}
		r.post(t, context.Background(), ev(next, "tool_name", "AskUserQuestion"), "")
		if body := wait(t, out); body != "" {
			t.Errorf("question après %s : sortie %q", next, body)
		}
		r.waitFor(t, "question retirée après "+next, noRequest)
	}
}

func TestDesktopInternalToolsIgnored(t *testing.T) {
	r := setup(t)
	code, body := r.post(t, context.Background(), ev("PermissionRequest", "tool_name", "mcp__ccd_session__mark_chapter"), "")
	if code != 200 || body != "" {
		t.Errorf("%d %q", code, body)
	}
	if s := r.core.Snapshot(); len(s.Requests) != 0 {
		t.Errorf("demande créée : %+v", s.Requests)
	}
}

func TestBadEvents(t *testing.T) {
	r := setup(t)
	for _, body := range []string{"pas du json", `{"hook_event_name":"Stop"}`, `{"hook_event_name":"Stop","session_id":"../x"}`, `{"session_id":"s1"}`} {
		resp, err := http.Post(r.srv.URL, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%q : %d", body, resp.StatusCode)
		}
	}
	resp, _ := http.Post(r.srv.URL, "application/json", strings.NewReader(strings.Repeat(" ", MaxEvent+1)))
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("trop gros : %d", resp.StatusCode)
	}
}

// Avant Run (ou entre deux lancements) : rien n'est décidable, le hook
// rend la main tout de suite ; les sessions vues sont publiées au lancement.
func TestBeforeRun(t *testing.T) {
	src := &Source{}
	srv := httptest.NewServer(src)
	defer srv.Close()
	data, _ := json.Marshal(bash("ls"))
	resp, err := http.Post(srv.URL, "application/json", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || len(body) != 0 {
		t.Fatalf("%d %q", resp.StatusCode, body)
	}
	c := core.New(core.Options{})
	c.Add(src)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.Run(ctx)
	r := &rig{core: c}
	r.waitFor(t, "session republiée", func(s core.Snapshot) bool { return len(s.Sessions) == 1 && len(s.Requests) == 0 })
}

func TestClosedListenerIsAnError(t *testing.T) {
	c := core.New(core.Options{})
	c.Add(&Source{Closed: "point d'écoute fermé (web.port = 0)"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.Run(ctx)
	r := &rig{core: c}
	r.waitFor(t, "erreur", func(s core.Snapshot) bool {
		return s.Sources[0].Health.State == core.Error && strings.Contains(s.Sources[0].Health.Reason, "web.port")
	})
}

func TestDescribe(t *testing.T) {
	long := strings.Repeat("é", MaxText+10)
	cases := []struct {
		tool, input string
		kind        core.Kind
		text, desc  string
	}{
		{"Bash", `{"command":"go test ./...","description":"Tests"}`, core.Permission, "go test ./...", "Bash · Tests"},
		{"Bash", `{"command":"ls"}`, core.Permission, "ls", "Bash"},
		{"Write", `{"file_path":"/a/b.go","content":"x"}`, core.Permission, "/a/b.go", "Write"},
		{"Edit", `{"file_path":"/a/c.go"}`, core.Permission, "/a/c.go", "Edit"},
		{"NotebookEdit", `{"notebook_path":"/n.ipynb"}`, core.Permission, "/n.ipynb", "NotebookEdit"},
		{"WebFetch", `{"url":"https://go.dev","prompt":"?"}`, core.Permission, "https://go.dev", "WebFetch"},
		{"WebSearch", `{"query":"htmx sse"}`, core.Permission, "htmx sse", "WebSearch"},
		{"mcp__github__create_issue", `{"title":"x"}`, core.Permission, `mcp__github__create_issue {"title":"x"}`, ""},
		{"mcp__x__ping", `{}`, core.Permission, "mcp__x__ping", ""},
		{"AskUserQuestion", `{"questions":[{"question":"A ?","header":"H"},{"question":"B ?"}]}`, core.Question, "A ?", "AskUserQuestion · H · 2 questions"},
		{"AskUserQuestion", `{}`, core.Question, "question", "AskUserQuestion"},
		{"ExitPlanMode", "{\"plan\":\"\\n## Refonte du cœur\\n- étape\"}", core.Question, "Refonte du cœur", "ExitPlanMode · plan à approuver"},
		{"Bash", `{"command":"` + long + `"}`, core.Permission, strings.Repeat("é", MaxText-1) + "…", "Bash"},
		{"", ``, core.Permission, "outil", ""},
	}
	for _, c := range cases {
		kind, text, desc := describe(c.tool, json.RawMessage(c.input))
		if kind != c.kind || text != c.text || desc != c.desc {
			t.Errorf("%s %s : %s %q %q", c.tool, c.input, kind, text, desc)
		}
	}
}

func TestModelForms(t *testing.T) {
	for raw, want := range map[string]string{`"claude-haiku-5-5"`: "claude-haiku-5-5", `{"id":"claude-opus-5-5","display_name":"Opus"}`: "claude-opus-5-5", `null`: "", ``: ""} {
		if got := model(json.RawMessage(raw)); got != want {
			t.Errorf("model(%s) = %q", raw, got)
		}
	}
	for entry, want := range map[string]string{"cli": "Terminal", "claude-desktop": "Desktop", "sdk-cli": "Autonome", "": "", "autre": "autre", "a b": ""} {
		if got := origin(entry); got != want {
			t.Errorf("origin(%q) = %q", entry, got)
		}
	}
}

func TestSettings(t *testing.T) {
	got := Settings("/Users/x/Library/Application Support/agent-beacon/beacon-hook", 5*time.Minute)
	hooks := got["hooks"].(map[string]any)
	if len(hooks) != len(Events) {
		t.Fatalf("%d événements", len(hooks))
	}
	hook := func(ev string) map[string]any {
		return hooks[ev].([]any)[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)
	}
	perm := hook("PermissionRequest")
	if perm["timeout"] != 360 || perm["async"] != nil || perm["command"] != "'/Users/x/Library/Application Support/agent-beacon/beacon-hook'" {
		t.Errorf("PermissionRequest : %v", perm)
	}
	if stop := hook("Stop"); stop["async"] != true || stop["timeout"] != 5 || stop["type"] != "command" {
		t.Errorf("Stop : %v", stop)
	}
	nine := Settings("/b", 9*time.Minute)["hooks"].(map[string]any)["PermissionRequest"].([]any)[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)
	if nine["timeout"] != 600 {
		t.Errorf("plafond : %v", nine["timeout"])
	}
	if q := shellQuote("/a/l'outil"); q != `'/a/l'\''outil'` {
		t.Errorf("shellQuote : %s", q)
	}
}
