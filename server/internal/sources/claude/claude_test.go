package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	return setupWith(t, &Source{})
}

// setupWith : comme setup, avec une source déjà réglée.
func setupWith(t *testing.T, src *Source) *rig {
	t.Helper()
	ck := &clock{t: time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)}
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

func TestCanonical(t *testing.T) {
	if canonical(json.RawMessage(`{"b":1, "a":[2]}`)) != canonical(json.RawMessage(`{"a":[2],"b":1}`)) {
		t.Error("ordre des clés")
	}
	if canonical(json.RawMessage(`pas du json`)) != "pas du json" {
		t.Error("illisible")
	}
}

// pending : nombre de demandes ouvertes dans le cœur.
func (r *rig) pending() int { return len(r.core.Snapshot().Requests) }

// stillWaiting : le hook n'a pas encore de réponse.
func stillWaiting(t *testing.T, out chan string, what string) {
	t.Helper()
	select {
	case body := <-out:
		t.Fatalf("%s : le hook a déjà sa réponse (%q)", what, body)
	case <-time.After(50 * time.Millisecond):
	}
}

// Autorisée dans le dialogue de Claude, dans l'ordre réel des hooks :
// PreToolUse (rtk réécrit la commande), PermissionRequest (commande
// réécrite), PostToolUse (même appel). Claude 2.1.323 en terminal ne tue pas
// le hook qui attend : c'est PostToolUse qui retire la demande.
func TestAllowedInClaudeRealOrder(t *testing.T) {
	r := setup(t)
	bg := context.Background()
	r.post(t, bg, ev("PreToolUse", "tool_name", "Bash", "tool_input", map[string]any{"command": "git status", "description": "État"}), "cli")
	rewritten := map[string]any{"command": "rtk git status", "description": "État"}
	out := r.async(t, bg, ev("PermissionRequest", "tool_name", "Bash", "tool_input", rewritten))
	r.waitFor(t, "demande", hasRequest)

	// Rien de tout ceci n'est l'exécution de cet appel.
	for _, other := range []map[string]any{
		ev("PreToolUse", "tool_name", "Bash", "tool_input", rewritten), // asynchrone, arrivé en retard
		ev("PostToolUse", "tool_name", "Bash", "tool_input", map[string]any{"command": "ls", "description": "État"}),
		ev("PostToolUse", "tool_name", "Read", "tool_input", map[string]any{"file_path": "/a"}),
		ev("PostToolUseFailure", "tool_name", "Bash", "tool_input", map[string]any{"command": "git status"}),
		ev("Notification", "notification_type", "permission_prompt"),
		ev("Notification", "notification_type", "idle_prompt"),
		ev("SubagentStop"),
	} {
		r.post(t, bg, other, "")
		if r.pending() != 1 {
			t.Fatalf("%s %v a retiré la demande", other["hook_event_name"], other["tool_input"])
		}
	}
	stillWaiting(t, out, "avant l'exécution")
	if st := sessionState(r.core.Snapshot()); st != core.Waiting {
		t.Errorf("session : %s, attendu waiting", st)
	}

	// L'exécution, clés dans un autre ordre.
	r.post(t, bg, ev("PostToolUse", "tool_name", "Bash", "tool_input", map[string]any{"description": "État", "command": "rtk git status"}), "")
	if s := r.core.Snapshot(); len(s.Requests) != 0 || sessionState(s) != core.Running {
		t.Fatalf("après PostToolUse : %d demandes, %s", len(s.Requests), sessionState(s))
	}
	if body := wait(t, out); body != "" {
		t.Errorf("hook : %q, attendu vide (Claude a déjà appliqué la réponse)", body)
	}
	r.post(t, bg, ev("Stop"), "")
	if st := sessionState(r.core.Snapshot()); st != core.Done {
		t.Errorf("après Stop : %s", st)
	}
}

// Échec de l'outil autorisé : PostToolUseFailure du même appel retire aussi.
func TestAllowedInClaudeToolFailed(t *testing.T) {
	r := setup(t)
	in := map[string]any{"command": "make"}
	out := r.async(t, context.Background(), ev("PermissionRequest", "tool_name", "Bash", "tool_input", in))
	r.waitFor(t, "demande", hasRequest)
	r.post(t, context.Background(), ev("PostToolUseFailure", "tool_name", "Bash", "tool_input", in, "error", "Exit code 2"), "")
	if r.pending() != 0 {
		t.Error("PostToolUseFailure du même appel n'a pas retiré la demande")
	}
	wait(t, out)
}

// Refusée dans le dialogue : aucun hook ne suit ; la demande part au message
// suivant ou à la fin du tour, et une décision tardive est refusée.
func TestDeniedInClaude(t *testing.T) {
	for _, next := range []string{"UserPromptSubmit", "Stop", "StopFailure"} {
		t.Run(next, func(t *testing.T) {
			r := setup(t)
			out := r.async(t, context.Background(), bash("rm -rf build"))
			q := r.waitFor(t, "demande", hasRequest).Requests[0]
			r.post(t, context.Background(), ev(next), "")
			if r.pending() != 0 {
				t.Fatalf("%s n'a pas retiré la demande", next)
			}
			if body := wait(t, out); body != "" {
				t.Errorf("hook : %q", body)
			}
			if err := r.core.Decide(context.Background(), core.Decision{RequestID: q.ID, Answer: core.AllowOnce, From: "test"}); !errors.Is(err, core.ErrUnknownRequest) {
				t.Errorf("décision tardive : %v", err)
			}
		})
	}
}

// Questions et plans : jamais décidés ; retirés par l'exécution du même appel
// (PostToolUse de AskUserQuestion avec ses réponses), la fin du tour, un
// nouveau message ou la fin de la session — pas par l'activité d'un autre
// outil, ni par leur propre PreToolUse arrivé en retard.
func TestQuestionLifecycle(t *testing.T) {
	question := map[string]any{"questions": []any{map[string]any{"question": "Quel nom ?", "header": "Nom"}}}
	plan := map[string]any{"plan": "# Refonte\n- étape"}
	for _, c := range []struct {
		tool  string
		input map[string]any
		close map[string]any
	}{
		{"AskUserQuestion", question, ev("PostToolUse", "tool_name", "AskUserQuestion", "tool_input", map[string]any{"questions": question["questions"], "answers": map[string]any{"Quel nom ?": "Beacon"}})}, // réponses ajoutées aux arguments (constaté par ./dev.sh e2e)
		{"AskUserQuestion", question, ev("UserPromptSubmit")},
		{"AskUserQuestion", question, ev("SessionEnd")},
		{"ExitPlanMode", plan, ev("Stop")}, // plan refusé avec un commentaire : seulement Stop
		{"ExitPlanMode", plan, ev("PostToolUse", "tool_name", "ExitPlanMode", "tool_input", plan)},
	} {
		t.Run(c.tool+"/"+c.close["hook_event_name"].(string), func(t *testing.T) {
			r := setup(t)
			bg := context.Background()
			out := r.async(t, bg, ev("PermissionRequest", "tool_name", c.tool, "tool_input", c.input))
			q := r.waitFor(t, "question", hasRequest).Requests[0]
			if q.Kind != core.Question || q.Decidable() {
				t.Fatalf("question : %+v", q)
			}
			if err := r.core.Decide(bg, core.Decision{RequestID: q.ID, Answer: core.AllowOnce, From: "test"}); !errors.Is(err, core.ErrNotDecidable) {
				t.Errorf("question décidée : %v", err)
			}
			for _, other := range []map[string]any{
				ev("PreToolUse", "tool_name", c.tool, "tool_input", c.input),
				ev("PreToolUse", "tool_name", "Bash", "tool_input", map[string]any{"command": "ls"}),
				ev("PostToolUse", "tool_name", "Bash", "tool_input", map[string]any{"command": "ls"}),
				ev("Notification", "notification_type", "idle_prompt"),
			} {
				r.post(t, bg, other, "")
				if r.pending() != 1 {
					t.Fatalf("%s %s a retiré la question", other["hook_event_name"], other["tool_name"])
				}
			}
			r.post(t, bg, c.close, "")
			if r.pending() != 0 {
				t.Fatalf("%s n'a pas retiré la question", c.close["hook_event_name"])
			}
			if body := wait(t, out); body != "" {
				t.Errorf("hook : %q, attendu vide (jamais de décision sur une question)", body)
			}
		})
	}
}

// Deux sessions : l'activité de l'une ne touche pas les demandes de l'autre.
func TestTwoSessionsIndependent(t *testing.T) {
	r := setup(t)
	bg := context.Background()
	in := map[string]any{"command": "git push"}
	out := r.async(t, bg, ev("PermissionRequest", "tool_name", "Bash", "tool_input", in))
	r.waitFor(t, "demande", hasRequest)
	other := func(name string, kv ...any) map[string]any {
		m := ev(name, kv...)
		m["session_id"] = "s2"
		return m
	}
	for _, e := range []map[string]any{
		other("SessionStart"), other("UserPromptSubmit"),
		other("PostToolUse", "tool_name", "Bash", "tool_input", in), // même appel, autre session
		other("Stop"), other("SessionEnd"),
	} {
		r.post(t, bg, e, "")
		if r.pending() != 1 {
			t.Fatalf("%s de s2 a retiré la demande de s1", e["hook_event_name"])
		}
	}
	stillWaiting(t, out, "après l'activité de s2")
	r.post(t, bg, ev("Stop"), "")
	wait(t, out)
}

// Deux permissions ouvertes dans une session (appels parallèles) : chacune son
// identifiant ; l'exécution de l'une ne retire qu'elle.
func TestParallelPermissions(t *testing.T) {
	r := setup(t)
	bg := context.Background()
	a := map[string]any{"command": "make a"}
	b := map[string]any{"command": "make b"}
	outA := r.async(t, bg, ev("PermissionRequest", "tool_name", "Bash", "tool_input", a))
	r.waitFor(t, "a", hasRequest)
	outB := r.async(t, bg, ev("PermissionRequest", "tool_name", "Bash", "tool_input", b))
	s := r.waitFor(t, "a et b", func(s core.Snapshot) bool { return len(s.Requests) == 2 })
	if s.Requests[0].ID == s.Requests[1].ID {
		t.Fatalf("identifiants identiques : %s", s.Requests[0].ID)
	}
	r.post(t, bg, ev("PostToolUse", "tool_name", "Bash", "tool_input", b), "")
	s = r.core.Snapshot()
	if len(s.Requests) != 1 || s.Requests[0].Text != "make a" || sessionState(s) != core.Waiting {
		t.Fatalf("après b : %+v, %s", s.Requests, sessionState(s))
	}
	wait(t, outB)
	stillWaiting(t, outA, "a après b")
	if err := r.core.Decide(bg, core.Decision{RequestID: s.Requests[0].ID, Answer: core.AllowOnce, From: "test"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(wait(t, outA), `"allow"`) {
		t.Error("a non autorisée")
	}
}

// Après le délai du serveur, la session reste en attente (le dialogue de
// Claude attend), puis repart quand l'outil tourne.
func TestReleaseThenToolRuns(t *testing.T) {
	r := setup(t)
	in := map[string]any{"command": "make"}
	out := r.async(t, context.Background(), ev("PermissionRequest", "tool_name", "Bash", "tool_input", in))
	r.waitFor(t, "demande", hasRequest)
	r.clock.add(2 * time.Minute)
	r.core.ExpireDue()
	wait(t, out)
	r.waitFor(t, "waiting", func(s core.Snapshot) bool { return noRequest(s) && sessionState(s) == core.Waiting })
	r.post(t, context.Background(), ev("PostToolUse", "tool_name", "Bash", "tool_input", in), "")
	if st := sessionState(r.core.Snapshot()); st != core.Running {
		t.Errorf("après PostToolUse : %s", st)
	}
}

// Une décision abandonnée (client parti, contexte annulé) ne doit jamais être
// « en échec » pour le cœur et appliquée par Claude : soit le hook n'a rien
// reçu et la demande reste décidable, soit il a reçu la décision et Decide
// réussit.
func TestAbandonedDecisionIsConsistent(t *testing.T) {
	r := setup(t)
	for i := 0; i < 30; i++ {
		out := r.async(t, context.Background(), bash(fmt.Sprintf("make %d", i)))
		q := r.waitFor(t, "demande", hasRequest).Requests[0]
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := r.core.Decide(ctx, core.Decision{RequestID: q.ID, Answer: core.AllowOnce, From: "test"})
		if err == nil {
			if !strings.Contains(wait(t, out), `"allow"`) {
				t.Fatalf("%d : Decide a réussi mais le hook n'a pas la décision", i)
			}
			r.waitFor(t, "retirée", noRequest)
			continue
		}
		stillWaiting(t, out, fmt.Sprintf("%d : Decide en échec (%v)", i, err))
		s := r.core.Snapshot()
		if len(s.Requests) != 1 || s.Requests[0].Deciding {
			t.Fatalf("%d : après l'échec, demande %+v", i, s.Requests)
		}
		if err := r.core.Decide(context.Background(), core.Decision{RequestID: q.ID, Answer: core.Deny, From: "test"}); err != nil {
			t.Fatalf("%d : seconde décision : %v", i, err)
		}
		if !strings.Contains(wait(t, out), `"deny"`) {
			t.Fatalf("%d : refus non transmis", i)
		}
		r.waitFor(t, "retirée", noRequest)
	}
}

// Décision et coupure du hook en même temps : à la fin, plus aucune demande
// dans le cœur, et une décision réussie a bien été écrite.
func TestDecisionRacingHookKilled(t *testing.T) {
	r := setup(t)
	for i := 0; i < 30; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		out := r.async(t, ctx, bash(fmt.Sprintf("make %d", i)))
		q := r.waitFor(t, "demande", hasRequest).Requests[0]
		errc := make(chan error, 1)
		go func() {
			errc <- r.core.Decide(context.Background(), core.Decision{RequestID: q.ID, Answer: core.AllowOnce, From: "test"})
		}()
		cancel()
		err := <-errc
		<-out
		r.waitFor(t, fmt.Sprintf("%d : plus de demande (Decide : %v)", i, err), noRequest)
	}
}

// Relance de la source pendant qu'un hook attend : le hook continue
// d'attendre, la demande est republiée au lancement suivant (nouveau délai) et
// reste décidable ; si le cœur la refuse, le hook est rendu sans décision.
func TestRunRestartWhileHookWaits(t *testing.T) {
	src := &Source{}
	srv := httptest.NewServer(src)
	defer srv.Close()
	r := &rig{src: src, srv: srv}

	first := &recSink{}
	ctx1, cancel1 := context.WithCancel(context.Background())
	run1 := make(chan struct{})
	go func() { src.Run(ctx1, first); close(run1) }()
	waitRec(t, "lancement", func() bool { return first.healthOK() })
	out := r.async(t, context.Background(), bash("make"))
	waitRec(t, "demande", func() bool { return len(first.requests()) == 1 })
	cancel1()
	<-run1
	stillWaiting(t, out, "après l'arrêt de la source")

	second := &recSink{}
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	run2 := make(chan struct{})
	go func() { src.Run(ctx2, second); close(run2) }()
	waitRec(t, "republiée", func() bool { return len(second.requests()) == 1 && len(second.sessions()) == 1 })
	if got := second.requests()[0]; got.ID != first.requests()[0].ID || got.Text != "make" {
		t.Errorf("republiée : %+v", got)
	}
	if err := src.Decide(context.Background(), second.requests()[0].ID, core.AllowOnce, ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(wait(t, out), `"allow"`) {
		t.Error("décision après relance non transmise")
	}

	// Republication refusée par le cœur : le hook rend la main.
	cancel2()
	<-run2
	third := &recSink{}
	ctx3, cancel3 := context.WithCancel(context.Background())
	defer cancel3()
	run3 := make(chan struct{})
	go func() { src.Run(ctx3, third); close(run3) }()
	waitRec(t, "lancement 3", func() bool { return third.healthOK() })
	out = r.async(t, context.Background(), bash("make 2"))
	waitRec(t, "demande 2", func() bool { return len(third.requests()) == 1 })
	cancel3()
	<-run3
	refusing := &recSink{refuse: true}
	ctx4, cancel4 := context.WithCancel(context.Background())
	defer cancel4()
	go src.Run(ctx4, refusing)
	if body := wait(t, out); body != "" {
		t.Errorf("republication refusée : hook %q, attendu vide", body)
	}
}

// recSink : un Sink qui note ce qu'il reçoit (refuse : refuse les demandes).
type recSink struct {
	mu     sync.Mutex
	refuse bool
	ok     bool
	reqs   []core.Request
	sess   map[string]core.Session
}

func (s *recSink) Session(x core.Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sess == nil {
		s.sess = map[string]core.Session{}
	}
	s.sess[x.ID] = x
	return nil
}
func (s *recSink) SessionClosed(string) {}
func (s *recSink) Request(r core.Request) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refuse {
		return core.ErrInvalid
	}
	s.reqs = append(s.reqs, r)
	return nil
}
func (s *recSink) RequestClosed(string) {}
func (s *recSink) Health(h core.Health) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ok = h.State == core.OK
}
func (s *recSink) healthOK() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ok
}
func (s *recSink) requests() []core.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]core.Request(nil), s.reqs...)
}
func (s *recSink) sessions() map[string]core.Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sess
}

func waitRec(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("jamais vu : %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}
