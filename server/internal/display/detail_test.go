package display

import (
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

func TestModeText(t *testing.T) {
	cases := []struct {
		in    string
		text  string
		alert bool
	}{
		{"", "", false},
		{"default", "", false},
		{"build", "", false},
		{"plan", "plan", false},
		{"acceptEdits", "éditions acceptées", false},
		{"auto", "auto", false},
		{"bypassPermissions", "sans permission", true},
		{"revue", "revue", false},
	}
	for _, c := range cases {
		if text, alert := ModeText(c.in); text != c.text || alert != c.alert {
			t.Errorf("ModeText(%q) = %q, %v ; attendu %q, %v", c.in, text, alert, c.text, c.alert)
		}
	}
}

func TestActionDuration(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{0, "0,0 s"},
		{200 * time.Millisecond, "0,2 s"},
		{2150 * time.Millisecond, "2,1 s"},
		{9990 * time.Millisecond, "9,9 s"},
		{12 * time.Second, "12 s"},
		{80 * time.Second, "1:20"},
		{3900 * time.Second, "1 h 05"},
		{-time.Second, "0,0 s"},
	}
	for _, c := range cases {
		if got := ActionDuration(c.d); got != c.want {
			t.Errorf("ActionDuration(%v) = %q, attendu %q", c.d, got, c.want)
		}
	}
}

func TestTaskProgress(t *testing.T) {
	tasks := []core.Task{{Status: core.TaskDone}, {Status: core.TaskDone}, {Status: core.TaskDone}, {Status: core.TaskActive}, {Status: core.TaskTodo}, {Status: core.TaskTodo}, {Status: core.TaskTodo}}
	if got := TaskProgress(tasks); got != "3/7" {
		t.Errorf("TaskProgress = %q", got)
	}
	if got := TaskProgress(nil); got != "" {
		t.Errorf("TaskProgress(nil) = %q", got)
	}
}

func TestCutText(t *testing.T) {
	if got := CutText("a\n\tb   c", 300); got != "a b c" {
		t.Errorf("une ligne : %q", got)
	}
	s := strings.Repeat("x", 301)
	got := CutText(s, 300)
	if utf8.RuneCountInString(got) != 300 || !strings.HasSuffix(got, "…") {
		t.Errorf("301 caractères : %d, %q…", utf8.RuneCountInString(got), got[len(got)-6:])
	}
	emoji := strings.Repeat("😀", 10)
	got = CutText(emoji, 5)
	if !utf8.ValidString(got) || got != "😀😀😀😀…" {
		t.Errorf("emoji : %q", got)
	}
	if got := CutText("court", 300); got != "court" {
		t.Errorf("court : %q", got)
	}
}

func TestCutPath(t *testing.T) {
	if got := CutPath("server/internal/core/model.go", 20); got != "…/core/model.go" {
		t.Errorf("CutPath = %q", got)
	}
	if got := CutPath("a/b.go", 20); got != "a/b.go" {
		t.Errorf("court : %q", got)
	}
	if got := CutPath(strings.Repeat("n", 30)+".go", 10); utf8.RuneCountInString(got) != 10 || !strings.HasPrefix(got, "…") {
		t.Errorf("nom seul trop long : %q", got)
	}
}

func TestDetail(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	var tasks []core.Task
	for range 12 {
		tasks = append(tasks, core.Task{Text: "t", Status: core.TaskTodo})
	}
	d := core.SessionDetail{
		Prompt: "corrige", Said: "fait", Mode: "plan",
		Actions: []core.Action{
			{Tool: "Bash", Arg: "go test", Status: core.ActionOK, Started: now.Add(-time.Minute), Ended: now.Add(-time.Minute + 2100*time.Millisecond)},
			{Tool: "Agent", Arg: "relire", Status: core.ActionRunning, Started: now.Add(-80 * time.Second)},
		},
		Tasks:      tasks,
		Agents:     []core.SubAgent{{Description: "relire", Kind: "Explore", Started: now.Add(-80 * time.Second)}},
		Files:      []core.File{{Path: "a.go", Added: 12, Removed: 3}, {Path: "b.go", Added: -1, Removed: -1}},
		FilesCount: 7,
	}
	v := Detail(d, now, true)
	if v.Mode != "plan" || v.ModeAlert || v.Prompt != "corrige" || v.Said != "fait" {
		t.Errorf("textes : %+v", v)
	}
	if v.Actions[0].Duration != "2,1 s" || v.Actions[0].Status != "ok" || v.Actions[1].Duration != "" || v.Actions[1].StartMS != now.Add(-80*time.Second).UnixMilli() || v.Actions[1].Status != "running" {
		t.Errorf("actions : %+v", v.Actions)
	}
	if len(v.Tasks) != 10 || v.TasksMore != 2 || v.Progress != "0/12" {
		t.Errorf("tâches : %d, +%d, %q", len(v.Tasks), v.TasksMore, v.Progress)
	}
	if v.Agents[0].StartMS != now.Add(-80*time.Second).UnixMilli() || v.Agents[0].Kind != "Explore" {
		t.Errorf("sous-agents : %+v", v.Agents)
	}
	if v.Files[0].Change != "+12 −3" || v.Files[1].Change != "" || v.FilesCount != 7 {
		t.Errorf("fichiers : %+v (%d)", v.Files, v.FilesCount)
	}
}

// Une durée qui court n'est pas dans le texte (décomptée par la page) : le
// rendu ne change pas d'une seconde à l'autre.
func TestDetailStable(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	d := core.SessionDetail{
		Actions: []core.Action{{Tool: "Bash", Arg: "sleep 9", Status: core.ActionRunning, Started: now.Add(-2 * time.Second)}},
		Agents:  []core.SubAgent{{Description: "d", Started: now.Add(-time.Minute)}},
	}
	a, b := Detail(d, now, true), Detail(d, now.Add(1700*time.Millisecond), true)
	if !reflect.DeepEqual(a, b) {
		t.Errorf("rendu changé avec le temps :\n %+v\n %+v", a, b)
	}
}

// Session au repos : un appel jamais terminé (Claude arrêté pendant
// l'appel) n'est plus « en cours », et aucun sous-agent n'est montré.
func TestDetailInactive(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	d := core.SessionDetail{
		Actions: []core.Action{{Tool: "Bash", Arg: "make", Status: core.ActionRunning, Started: now.Add(-time.Hour)}},
		Agents:  []core.SubAgent{{Description: "d", Started: now.Add(-time.Hour)}},
	}
	v := Detail(d, now, false)
	if a := v.Actions[0]; a.Status != "unknown" || a.Duration != "" || a.StartMS != 0 {
		t.Errorf("action d'une session au repos : %+v", a)
	}
	if len(v.Agents) != 0 {
		t.Errorf("sous-agents d'une session au repos : %+v", v.Agents)
	}
}

// Heures absentes (outil qui ne les donne pas) : ni durée ni début à
// décompter, jamais une durée depuis l'an 1.
func TestDetailNoTimes(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	d := core.SessionDetail{
		Actions: []core.Action{{Tool: "shell", Status: core.ActionRunning}, {Tool: "read", Status: core.ActionOK}},
		Agents:  []core.SubAgent{{Description: "d"}},
	}
	v := Detail(d, now, true)
	if a := v.Actions[0]; a.StartMS != 0 || a.Duration != "" {
		t.Errorf("action en cours sans début : %+v", a)
	}
	if a := v.Actions[1]; a.Duration != "" {
		t.Errorf("action finie sans heures : %+v", a)
	}
	if a := v.Agents[0]; a.StartMS != 0 {
		t.Errorf("sous-agent sans début : %+v", a)
	}
}
