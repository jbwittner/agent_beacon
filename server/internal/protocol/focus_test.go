package protocol

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// focusDetail : un détail plein pour opencode/ses_2 de fixture().
func focusDetail() core.SessionDetail {
	var tasks []core.Task
	for i := range 7 {
		st := core.TaskTodo
		if i < 3 {
			st = core.TaskDone
		} else if i == 3 {
			st = core.TaskActive
		}
		tasks = append(tasks, core.Task{Text: fmt.Sprintf("Tâche %d", i+1), Status: st})
	}
	return core.SessionDetail{
		Prompt: "répare le menu burger sur mobile", Said: "Le menu s'ouvre de nouveau.", Mode: "build",
		Actions: []core.Action{
			{Tool: "shell", Arg: "npm test", Status: core.ActionOK, Started: now.Add(-3 * time.Minute), Ended: now.Add(-3*time.Minute + 2100*time.Millisecond)},
			{Tool: "edit", Arg: "menu.css", Status: core.ActionOK, Started: now.Add(-2 * time.Minute), Ended: now.Add(-2*time.Minute + 100*time.Millisecond)},
			{Tool: "shell", Arg: "npm run build", Status: core.ActionRunning, Started: now.Add(-80 * time.Second)},
		},
		Tasks:      tasks,
		Agents:     []core.SubAgent{{Description: "Vérifier Safari", Kind: "general", Started: now.Add(-40 * time.Second)}},
		Files:      []core.File{{Path: "src/menu.css", Added: 12, Removed: 3}, {Path: "src/menu.js", Added: -1, Removed: -1}},
		FilesCount: 2,
	}
}

func focusSettings() Settings {
	s := AllSettings()
	s.Sections[SectionSessionFocus] = true
	return s
}

func TestFocusDecode(t *testing.T) {
	for name, want := range map[string]string{"focus.json": "opencode/ses_2", "focus-close.json": ""} {
		m, err := Decode(compact(t, readExample(t, name)))
		if err != nil {
			t.Fatalf("%s : %v", name, err)
		}
		f, ok := m.(FocusRequest)
		if !ok || f.SessionID != want {
			t.Errorf("%s : %+v", name, m)
		}
		strict(t, name, readExample(t, name), &FocusRequest{})
	}
	for _, id := range []string{strings.Repeat("a", 300), "a\nb"} {
		line, _ := json.Marshal(FocusRequest{Type: TypeFocus, SessionID: id})
		if _, err := Decode(line); !errors.Is(err, ErrInvalid) {
			t.Errorf("session_id %q accepté : %v", id[:min(len(id), 10)], err)
		}
	}
}

func TestFocusSnapshot(t *testing.T) {
	in := fixture()
	in.Focus = &FocusInput{SessionID: "opencode/ses_2", Detail: focusDetail()}
	f := Preview(in, focusSettings()).Focus
	if f == nil {
		t.Fatal("pas de focus")
	}
	if !f.Available || f.SessionID != "opencode/ses_2" || f.Prompt != "répare le menu burger sur mobile" || f.Mode != "" {
		t.Errorf("focus : %+v", f)
	}
	if a := f.Actions[2]; a.Status != "running" || a.SinceS != 80 || a.Duration != "" {
		t.Errorf("action en cours : %+v", a)
	}
	if a := f.Actions[0]; a.Duration != "2,1 s" || a.SinceS != -1 {
		t.Errorf("action finie : %+v", a)
	}
	if !f.Tasks.Listed || f.Tasks.Progress != "3/7" || len(f.Tasks.Items) != 7 {
		t.Errorf("tâches : %+v", f.Tasks)
	}
	if f.Agents[0].SinceS != 40 || f.Files.Count != 2 || f.Files.Items[0].Change != "+12 −3" || f.Files.Items[1].Change != "" {
		t.Errorf("sous-agents %+v, fichiers %+v", f.Agents, f.Files)
	}
}

func TestFocusAbsent(t *testing.T) {
	in := fixture()
	in.Focus = &FocusInput{SessionID: "opencode/ses_2", Detail: focusDetail()}
	for name, c := range map[string]struct {
		in Input
		s  Settings
	}{"sans rubrique": {in, withoutFocus()}, "sans focus": {fixture(), focusSettings()}} {
		snap := Preview(c.in, c.s)
		data, _ := json.Marshal(snap)
		if snap.Focus != nil || strings.Contains(string(data), `"focus"`) {
			t.Errorf("%s : focus envoyé", name)
		}
	}
}

func TestFocusReasons(t *testing.T) {
	cases := []struct {
		in   FocusInput
		want string
	}{
		{FocusInput{Loading: true}, "chargement…"},
		{FocusInput{Err: fmt.Errorf("%w : x", core.ErrUnknownSession)}, "session fermée"},
		{FocusInput{Err: core.ErrNoDetail}, "pas de détail pour cette source"},
		{FocusInput{Err: errors.New("service opencode : pas de réponse")}, "détail indisponible"},
	}
	for _, c := range cases {
		in := fixture()
		c.in.SessionID = "opencode/ses_2"
		in.Focus = &c.in
		f := Preview(in, focusSettings()).Focus
		if f == nil || f.Available || f.Reason != c.want || f.Actions == nil || f.Tasks.Items == nil || f.Agents == nil || f.Files.Items == nil {
			t.Errorf("%+v : focus %+v", c.in, f)
		}
	}
}

// Instantané minuscule : la demande et la session ouverte restent, le
// détail est réduit, rien ne dépasse.
func TestFocusSqueeze(t *testing.T) {
	in := fixture()
	for i := range 40 {
		in.Core.Sessions = append(in.Core.Sessions, core.Session{ID: fmt.Sprintf("claude-code/x%d", i), Tool: "claude-code", Provider: "claude", Project: "projet", Title: strings.Repeat("titre ", 10), State: core.Done, Started: now.Add(-time.Duration(i+10) * time.Hour)})
	}
	d := focusDetail()
	d.Prompt = strings.Repeat("p", 300)
	d.Files = nil
	for i := range 5 {
		d.Files = append(d.Files, core.File{Path: fmt.Sprintf("src/dossier/fichier-%d.go", i), Added: 1, Removed: 1})
	}
	d.FilesCount = 5
	for i := range 3 {
		d.Tasks = append(d.Tasks, core.Task{Text: fmt.Sprintf("Encore %d", i), Status: core.TaskTodo})
	}
	in.Focus = &FocusInput{SessionID: "claude-code/sess-3", Detail: d}
	s := focusSettings()
	s.MaxBytes = MinMaxBytes
	snap := Preview(in, s)
	data, err := Encode(snap)
	if err != nil || len(data) > MinMaxBytes {
		t.Fatalf("encodé : %d octets, %v", len(data), err)
	}
	if len(snap.Requests) == 0 {
		t.Error("demande retirée pour le détail")
	}
	pinned := false
	for _, x := range snap.Sessions {
		pinned = pinned || x.ID == "claude-code/sess-3"
	}
	if !pinned {
		t.Error("session ouverte retirée")
	}
	if snap.Focus == nil || len(snap.Focus.Files.Items) != 0 || snap.Focus.Files.Count != 5 {
		t.Errorf("focus réduit : %+v", snap.Focus)
	}
}

func withoutFocus() Settings {
	s := AllSettings()
	delete(s.Sections, SectionSessionFocus)
	return s
}

// focusFixture : l'état des exemples, avec le détail d'opencode/ses_2
// ouvert par l'écran (exemple snapshot-focus.json).
func focusFixture() Input {
	in := fixture()
	in.Focus = &FocusInput{SessionID: "opencode/ses_2", Detail: focusDetail()}
	return in
}

// focusPanel : la fiche du CrowPanel avec la rubrique session_focus cochée.
func focusPanel(s Settings) Settings {
	s.Sections = maps.Clone(s.Sections)
	s.Sections[SectionSessionFocus] = true
	return s
}
