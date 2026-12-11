package claude

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

const (
	detailPrompt = `{"type":"last-prompt","lastPrompt":"corrige le cache","sessionId":"s1"}`
	detailCall   = `{"type":"assistant","isSidechain":false,"cwd":"/tmp/p","timestamp":"2026-12-08T21:20:01.000Z","message":{"model":"claude-opus-5-5","content":[{"type":"tool_use","id":"b1","name":"Bash","input":{"command":"go test ./..."}}]}}`
	detailRes    = `{"type":"user","isSidechain":false,"cwd":"/tmp/p","timestamp":"2026-12-08T21:20:03.000Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"b1","content":"ok"}]},"toolUseResult":{"stdout":"ok"}}`
)

func appendLine(t *testing.T, path, line string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(line + "\n"); err != nil {
		t.Fatal(err)
	}
}

// detailOf attend que le détail de s1 vérifie ok.
func detailOf(t *testing.T, r *rig, what string, ok func(core.SessionDetail) bool) core.SessionDetail {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		d, err := r.core.Detail(context.Background(), Name+"/s1")
		if err == nil && ok(d) {
			return d
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s : dernier détail %+v (erreur %v)", what, d, err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func startS1(t *testing.T, every time.Duration, lines ...string) (*rig, string) {
	t.Helper()
	d := newClaudeDir(t)
	p := &procs{alive: map[int]bool{100: true}}
	path := d.transcript("/tmp/p", "s1", lines...)
	d.pidFile(100, map[string]any{"sessionId": "s1", "cwd": "/tmp/p", "status": "busy"})
	r := setupWith(t, &Source{ClaudeDir: d.dir, Alive: p.is, Every: every})
	r.waitFor(t, "s1", func(s core.Snapshot) bool { _, ok := sessionOf(s, "s1"); return ok })
	return r, path
}

func TestDetailFromTranscript(t *testing.T) {
	if !(&Source{}).Capabilities().Detail {
		t.Fatal("capacité Detail absente")
	}
	r, path := startS1(t, 10*time.Millisecond, lineUser, detailPrompt, detailCall, detailRes)
	d := detailOf(t, r, "prompt et action", func(d core.SessionDetail) bool { return d.Prompt != "" && len(d.Actions) == 1 })
	if d.Prompt != "corrige le cache" || d.Actions[0].Tool != "Bash" || d.Actions[0].Status != core.ActionOK {
		t.Errorf("détail %+v", d)
	}
	// maxActions appels de plus : le dernier est en cours, le premier (Bash) sort.
	var last string
	for i := 1; i <= maxActions; i++ {
		id := fmt.Sprint("c", i)
		last = id
		appendLine(t, path, `{"type":"assistant","isSidechain":false,"timestamp":"2026-12-08T21:21:00.000Z","message":{"model":"claude-opus-5-5","content":[{"type":"tool_use","id":"`+id+`","name":"Read","input":{"file_path":"/tmp/p/`+id+`"}}]}}`)
	}
	d = detailOf(t, r, "nouvelles actions", func(d core.SessionDetail) bool { return len(d.Actions) == maxActions && d.Actions[0].Tool == "Read" })
	if d.Actions[maxActions-1].Status != core.ActionRunning || d.Actions[maxActions-1].Arg != last {
		t.Errorf("dernière action %+v", d.Actions[maxActions-1])
	}
}

// Transcript réécrit plus court : le détail repart de son nouveau contenu,
// rien n'est compté deux fois.
func TestDetailShrunk(t *testing.T) {
	r, path := startS1(t, 10*time.Millisecond, lineUser, detailPrompt, detailCall, detailRes, lineAssistant)
	detailOf(t, r, "action", func(d core.SessionDetail) bool { return len(d.Actions) == 1 })
	if err := os.WriteFile(path, []byte(`{"type":"last-prompt","lastPrompt":"autre","sessionId":"s1"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d := detailOf(t, r, "réécrit", func(d core.SessionDetail) bool { return d.Prompt == "autre" })
	if len(d.Actions) != 0 {
		t.Errorf("actions de l'ancien contenu gardées : %+v", d.Actions)
	}
}

// Detail n'ouvre aucun fichier : il lit la copie publiée par la boucle.
func TestDetailNoExtraOpen(t *testing.T) {
	var opens atomic.Int64
	old := openFile
	openFile = func(name string) (*os.File, error) {
		opens.Add(1)
		return old(name)
	}
	t.Cleanup(func() { openFile = old })
	r, _ := startS1(t, time.Hour, lineUser, detailPrompt, detailCall, detailRes)
	detailOf(t, r, "prompt", func(d core.SessionDetail) bool { return d.Prompt != "" })
	before := opens.Load()
	for range 100 {
		if _, err := r.core.Detail(context.Background(), Name+"/s1"); err != nil {
			t.Fatal(err)
		}
	}
	if n := opens.Load() - before; n != 0 {
		t.Errorf("%d ouvertures de fichier pendant 100 appels à Detail", n)
	}
}

func TestDetailClosed(t *testing.T) {
	r, _ := startS1(t, 10*time.Millisecond, lineUser, detailPrompt)
	detailOf(t, r, "prompt", func(d core.SessionDetail) bool { return d.Prompt != "" })
	r.post(t, context.Background(), map[string]any{"hook_event_name": "SessionEnd", "session_id": "s1"}, "")
	r.waitFor(t, "s1 fermée", func(s core.Snapshot) bool { _, ok := sessionOf(s, "s1"); return !ok })
	if _, err := r.core.Detail(context.Background(), Name+"/s1"); !errors.Is(err, core.ErrUnknownSession) {
		t.Errorf("erreur %v", err)
	}
	if _, err := r.src.Detail(context.Background(), "s1"); !errors.Is(err, core.ErrUnknownSession) {
		t.Errorf("source : erreur %v", err)
	}
}

// Session terminée puis relancée (SessionEnd puis SessionStart) : son détail
// revient sans attendre une nouvelle ligne du transcript.
func TestDetailRevived(t *testing.T) {
	r, path := startS1(t, 10*time.Millisecond, lineUser, detailPrompt, detailCall, detailRes)
	detailOf(t, r, "prompt", func(d core.SessionDetail) bool { return d.Prompt != "" })
	ctx := context.Background()
	r.post(t, ctx, map[string]any{"hook_event_name": "SessionEnd", "session_id": "s1"}, "")
	r.waitFor(t, "s1 fermée", func(s core.Snapshot) bool { _, ok := sessionOf(s, "s1"); return !ok })
	r.post(t, ctx, map[string]any{"hook_event_name": "SessionStart", "session_id": "s1", "transcript_path": path, "cwd": "/tmp/p"}, "")
	d := detailOf(t, r, "détail revenu", func(d core.SessionDetail) bool { return d.Prompt != "" })
	if d.Prompt != "corrige le cache" || len(d.Actions) != 1 {
		t.Errorf("détail après relance : %+v", d)
	}
}
