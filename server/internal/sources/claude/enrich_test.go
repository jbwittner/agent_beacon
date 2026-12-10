package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// procs : processus vivants simulés.
type procs struct {
	mu    sync.Mutex
	alive map[int]bool
}

func (p *procs) set(pid int, v bool) {
	p.mu.Lock()
	p.alive[pid] = v
	p.mu.Unlock()
}

func (p *procs) is(pid int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.alive[pid]
}

// claudeDir : un faux dossier de Claude Code.
type claudeDir struct {
	t   *testing.T
	dir string
}

func newClaudeDir(t *testing.T) *claudeDir {
	d := &claudeDir{t: t, dir: t.TempDir()}
	os.MkdirAll(filepath.Join(d.dir, "sessions"), 0o700)
	return d
}

func (d *claudeDir) pidFile(pid int, fields map[string]any) {
	d.t.Helper()
	f := map[string]any{"pid": pid, "kind": "interactive", "status": "idle"}
	for k, v := range fields {
		f[k] = v
	}
	data, _ := json.Marshal(f)
	if err := os.WriteFile(filepath.Join(d.dir, "sessions", fmt.Sprintf("%d.json", pid)), data, 0o600); err != nil {
		d.t.Fatal(err)
	}
}

// transcript écrit le transcript de la session id lancée dans cwd, à
// l'endroit où Claude le range ; renvoie son chemin.
func (d *claudeDir) transcript(cwd, id string, lines ...string) string {
	d.t.Helper()
	dir := filepath.Join(d.dir, "projects", projectDir(cwd))
	os.MkdirAll(dir, 0o700)
	path := filepath.Join(dir, id+".jsonl")
	var data []byte
	for _, l := range lines {
		data = append(data, l+"\n"...)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		d.t.Fatal(err)
	}
	return path
}

func setupDir(t *testing.T, d *claudeDir, p *procs) *rig {
	t.Helper()
	return setupWith(t, &Source{ClaudeDir: d.dir, Alive: p.is, Every: 10 * time.Millisecond})
}

func sessionOf(s core.Snapshot, id string) (core.Session, bool) {
	for _, x := range s.Sessions {
		if x.ID == Name+"/"+id {
			return x, true
		}
	}
	return core.Session{}, false
}

func TestProjectDir(t *testing.T) {
	for in, want := range map[string]string{
		"/Users/jbwittner/workspace/agent_beacon":              "-Users-jbwittner-workspace-agent-beacon",
		"/Users/jbwittner/workspace/agent_beacon/.build/e2e/p": "-Users-jbwittner-workspace-agent-beacon--build-e2e-p",
		"/tmp/é t": "-tmp----t",
	} {
		if got := projectDir(in); got != want {
			t.Errorf("projectDir(%q) = %q, attendu %q", in, got, want)
		}
	}
}

// Session ouverte avant le serveur : amorcée depuis sessions/<pid>.json,
// enrichie par son transcript.
func TestBootstrap(t *testing.T) {
	d := newClaudeDir(t)
	p := &procs{alive: map[int]bool{100: true, 200: true}}
	cwd := "/Users/x/agent_beacon"
	d.transcript(cwd, "s1", lineUser, lineAssistant, lineTitle)
	d.pidFile(100, map[string]any{"sessionId": "s1", "cwd": cwd, "entrypoint": "claude-desktop", "name": "Nom Desktop",
		"status": "busy", "startedAt": time.Date(2026, 12, 8, 21, 0, 0, 0, time.UTC).UnixMilli()})
	d.pidFile(200, map[string]any{"sessionId": "s2", "cwd": "/tmp/auto", "kind": "print", "entrypoint": "sdk-cli"})
	d.pidFile(300, map[string]any{"sessionId": "s3", "cwd": "/tmp/mort"}) // processus mort
	os.WriteFile(filepath.Join(d.dir, "sessions", "400.json"), []byte("{pas fini"), 0o600)

	r := setupDir(t, d, p)
	s := r.waitFor(t, "s1 enrichie", func(s core.Snapshot) bool {
		x, ok := sessionOf(s, "s1")
		return ok && x.Model != ""
	})
	x, _ := sessionOf(s, "s1")
	want := core.Session{
		Tool: Tool, Origin: "Desktop", Provider: "claude", Project: "agent_beacon",
		Title: "Lance S9", Model: "claude-opus-5-5", Branch: "main", State: core.Running,
		ContextTokens: 2 + 949 + 118277,
	}
	got := x
	got.ID, got.Source, got.Started, got.Updated, got.Activity = "", "", time.Time{}, time.Time{}, time.Time{}
	// Sans hook, l'activité est le dernier horodatage du transcript.
	if x.Activity.IsZero() || x.Activity.Before(x.Started) {
		t.Errorf("activité %v (début %v)", x.Activity, x.Started)
	}
	if got != want {
		t.Errorf("s1 : %+v\nattendu %+v", got, want)
	}
	// Début : le premier message (21 h 20) est après le lancement du processus (21 h).
	if !x.Started.Equal(time.Date(2026, 12, 8, 21, 20, 0, 0, time.UTC)) {
		t.Errorf("début %v", x.Started)
	}
	if y, ok := sessionOf(s, "s2"); !ok || !y.Autonomous || y.Origin != "Autonome" || y.State != core.Done {
		t.Errorf("s2 : %+v (présente %v)", y, ok)
	}
	if _, ok := sessionOf(s, "s3"); ok {
		t.Error("session d'un processus mort amorcée")
	}
	if len(s.Sessions) != 2 {
		t.Errorf("%d sessions", len(s.Sessions))
	}
}

// Sans titre dans le transcript, le nom de sessions/<pid>.json.
func TestBootstrapTitleFromPidFile(t *testing.T) {
	d := newClaudeDir(t)
	p := &procs{alive: map[int]bool{100: true}}
	d.transcript("/tmp/p", "s1", lineUser, lineAgentName)
	d.pidFile(100, map[string]any{"sessionId": "s1", "cwd": "/tmp/p", "name": "Nom Desktop"})
	r := setupDir(t, d, p)
	r.waitFor(t, "titre", func(s core.Snapshot) bool {
		x, ok := sessionOf(s, "s1")
		return ok && x.Title == "Nom Desktop" && x.Branch == "main"
	})
}

func TestProcessDied(t *testing.T) {
	d := newClaudeDir(t)
	p := &procs{alive: map[int]bool{100: true}}
	d.pidFile(100, map[string]any{"sessionId": "s1", "cwd": "/tmp/p"})
	r := setupDir(t, d, p)
	r.waitFor(t, "amorcée", func(s core.Snapshot) bool { _, ok := sessionOf(s, "s1"); return ok })
	// Fichier retiré, processus encore là : gardée.
	os.Remove(filepath.Join(d.dir, "sessions", "100.json"))
	time.Sleep(50 * time.Millisecond)
	if _, ok := sessionOf(r.core.Snapshot(), "s1"); !ok {
		t.Fatal("fermée alors que le processus vit")
	}
	p.set(100, false)
	r.waitFor(t, "fermée", func(s core.Snapshot) bool { _, ok := sessionOf(s, "s1"); return !ok })
}

// Processus mort avec une permission en attente : la demande part avec lui.
func TestProcessDiedWithRequest(t *testing.T) {
	d := newClaudeDir(t)
	p := &procs{alive: map[int]bool{100: true}}
	d.pidFile(100, map[string]any{"sessionId": "s1", "cwd": "/tmp/p"})
	r := setupDir(t, d, p)
	r.waitFor(t, "amorcée", func(s core.Snapshot) bool { _, ok := sessionOf(s, "s1"); return ok })
	ctx := context.Background()
	hook := r.async(t, ctx, map[string]any{"hook_event_name": "PermissionRequest", "session_id": "s1", "tool_name": "Bash", "tool_input": map[string]any{"command": "ls"}})
	r.waitFor(t, "demande", func(s core.Snapshot) bool { return len(s.Requests) == 1 })
	p.set(100, false)
	if body := wait(t, hook); body != "" {
		t.Errorf("hook : %q, attendu vide (sans décision)", body)
	}
	r.waitFor(t, "tout retiré", func(s core.Snapshot) bool { return len(s.Requests) == 0 && len(s.Sessions) == 0 })
}

// /clear : le même processus passe à une nouvelle session.
func TestClear(t *testing.T) {
	d := newClaudeDir(t)
	p := &procs{alive: map[int]bool{100: true}}
	d.pidFile(100, map[string]any{"sessionId": "s1", "cwd": "/tmp/p"})
	r := setupDir(t, d, p)
	r.waitFor(t, "s1", func(s core.Snapshot) bool { _, ok := sessionOf(s, "s1"); return ok })
	d.pidFile(100, map[string]any{"sessionId": "s2", "cwd": "/tmp/p"})
	r.waitFor(t, "s2 seule", func(s core.Snapshot) bool {
		_, ok1 := sessionOf(s, "s1")
		_, ok2 := sessionOf(s, "s2")
		return !ok1 && ok2
	})
}

// SessionEnd : pas réamorcée par un sessions/<pid>.json pas encore retiré,
// ni recréée par un événement asynchrone arrivé en retard ; une reprise
// (SessionStart) la fait revenir.
func TestSessionEndNotRevived(t *testing.T) {
	d := newClaudeDir(t)
	p := &procs{alive: map[int]bool{100: true}}
	d.pidFile(100, map[string]any{"sessionId": "s1", "cwd": "/tmp/p"})
	r := setupDir(t, d, p)
	r.waitFor(t, "s1", func(s core.Snapshot) bool { _, ok := sessionOf(s, "s1"); return ok })
	ctx := context.Background()
	r.post(t, ctx, map[string]any{"hook_event_name": "SessionEnd", "session_id": "s1"}, "")
	r.post(t, ctx, map[string]any{"hook_event_name": "Stop", "session_id": "s1"}, "")
	time.Sleep(50 * time.Millisecond)
	if _, ok := sessionOf(r.core.Snapshot(), "s1"); ok {
		t.Fatal("session revenue après SessionEnd")
	}
	r.post(t, ctx, map[string]any{"hook_event_name": "SessionStart", "session_id": "s1", "source": "resume"}, "")
	r.waitFor(t, "reprise", func(s core.Snapshot) bool { _, ok := sessionOf(s, "s1"); return ok })
}

// Sous-agent lancé en tâche de fond : Stop arrive alors que Claude se dit
// encore « busy » dans sessions/<pid>.json. La session reste en cours, sans
// notification, jusqu'à ce que Claude repasse « idle ».
func TestStopWhileBusy(t *testing.T) {
	d := newClaudeDir(t)
	p := &procs{alive: map[int]bool{100: true}}
	d.pidFile(100, map[string]any{"sessionId": "s1", "cwd": "/tmp/p", "status": "busy"})
	r := setupDir(t, d, p)
	r.waitFor(t, "s1", func(s core.Snapshot) bool { _, ok := sessionOf(s, "s1"); return ok })
	ctx := context.Background()
	r.post(t, ctx, map[string]any{"hook_event_name": "UserPromptSubmit", "session_id": "s1"}, "")
	r.post(t, ctx, map[string]any{"hook_event_name": "Stop", "session_id": "s1"}, "")
	time.Sleep(50 * time.Millisecond) // plusieurs relevés de sessions/
	s := r.core.Snapshot()
	if x, _ := sessionOf(s, "s1"); x.State != core.Running || len(s.Notifications) != 0 {
		t.Fatalf("pendant le sous-agent : %s, notifications %+v", x.State, s.Notifications)
	}
	d.pidFile(100, map[string]any{"sessionId": "s1", "cwd": "/tmp/p", "status": "idle"})
	r.waitFor(t, "fin du sous-agent", func(s core.Snapshot) bool {
		x, _ := sessionOf(s, "s1")
		return x.State == core.Done && len(s.Notifications) == 1 && s.Notifications[0].Kind == core.NoticeDone
	})
}

// Le transcript donné par les hooks est relu à chaque événement, et
// l'origine qu'il donne passe avant celle de l'environnement du hook.
func TestTranscriptFromHook(t *testing.T) {
	r := setup(t)
	path := writeTranscript(t, `{"type":"user","entrypoint":"cli","gitBranch":"s9","timestamp":"2026-12-08T09:00:00Z"}`)
	ctx := context.Background()
	r.post(t, ctx, map[string]any{"hook_event_name": "SessionStart", "session_id": "s1", "cwd": "/tmp/p", "transcript_path": path, "model": "claude-haiku-5-5"}, "claude-desktop")
	r.waitFor(t, "transcript lu", func(s core.Snapshot) bool {
		x, ok := sessionOf(s, "s1")
		return ok && x.Origin == "Terminal" && x.Branch == "s9" && x.Model == "claude-haiku-5-5"
	})
	appendTo(t, path, lineAssistant+"\n")
	r.post(t, ctx, map[string]any{"hook_event_name": "Stop", "session_id": "s1"}, "claude-desktop")
	r.waitFor(t, "réponse lue", func(s core.Snapshot) bool {
		x, _ := sessionOf(s, "s1")
		return x.Model == "claude-opus-5-5" && x.ContextTokens == 2+949+118277 && x.State == core.Done
	})
}

// Chemin de transcript douteux : ignoré.
func TestTranscriptPathRefused(t *testing.T) {
	for _, p := range []string{"relatif.jsonl", "/etc/passwd", "/tmp/../etc/x.jsonl", ""} {
		if validTranscript(p) {
			t.Errorf("%q accepté", p)
		}
	}
	if !validTranscript("/Users/x/.claude/projects/-p/s1.jsonl") {
		t.Error("vrai chemin refusé")
	}
}

func TestAutonomousFromHook(t *testing.T) {
	r := setup(t)
	r.post(t, context.Background(), map[string]any{"hook_event_name": "SessionStart", "session_id": "s1"}, "sdk-cli")
	r.waitFor(t, "autonome", func(s core.Snapshot) bool {
		x, ok := sessionOf(s, "s1")
		return ok && x.Autonomous && x.Origin == "Autonome"
	})
}
