package claude

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// feed applique une ligne de transcript à a, comme le lecteur du
// transcript le fait.
func feed(t *testing.T, a *activity, line string) {
	t.Helper()
	var rec record
	if err := json.Unmarshal([]byte(line), &rec); err != nil {
		t.Fatalf("ligne invalide : %v\n%s", err, line)
	}
	ts, _ := time.Parse(time.RFC3339Nano, rec.Timestamp)
	a.apply(&rec, ts)
}

func feedFile(t *testing.T, a *activity, path string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		feed(t, a, sc.Text())
	}
}

func at(s string) time.Time {
	ts, err := time.Parse(time.RFC3339Nano, "2026-12-10T"+s+"Z")
	if err != nil {
		panic(err)
	}
	return ts
}

func TestActivityDesktop(t *testing.T) {
	var a activity
	feedFile(t, &a, "testdata/activite-desktop.jsonl")
	if !a.changed() {
		t.Error("changed faux après des lignes")
	}
	want := core.SessionDetail{
		Prompt: "ajoute la page des réglages",
		Said:   "La page est en place.",
		Mode:   "auto",
		Actions: []core.Action{
			{Tool: "Bash", Arg: "go test ./...", Status: core.ActionOK, Started: at("10:00:02.000"), Ended: at("10:00:04.150")},
			{Tool: "Edit", Arg: "page.go", Status: core.ActionOK, Started: at("10:00:05.000"), Ended: at("10:00:05.100")},
			{Tool: "Agent", Arg: "Relire la page", Status: core.ActionOK, Started: at("10:00:07.000"), Ended: at("10:00:07.200")},
			{Tool: "Read", Arg: "README.md", Status: core.ActionOK, Started: at("10:00:09.000"), Ended: at("10:00:09.040")},
			{Tool: "Bash", Arg: "./dev.sh test", Status: core.ActionRunning, Started: at("10:00:12.000")},
		},
		Tasks: []core.Task{
			{Text: "Lire le code", Status: core.TaskDone},
			{Text: "Écrire la page", Status: core.TaskActive},
			{Text: "Tester", Status: core.TaskTodo},
		},
		Agents:     []core.SubAgent{{Description: "Relire la page", Kind: "general-purpose", Started: at("10:00:07.000")}},
		Files:      []core.File{{Path: "internal/web/page.go", Added: 2, Removed: 1}},
		FilesCount: 1,
		Updated:    at("10:00:12.000"),
	}
	got := a.detail()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("détail :\n reçu   %+v\n attendu %+v", got, want)
	}
	if a.changed() {
		t.Error("changed vrai juste après detail()")
	}

	// La notification de fin du sous-agent en fond le retire.
	feed(t, &a, `{"type":"user","isSidechain":false,"timestamp":"2026-12-10T10:01:00.000Z","message":{"role":"user","content":"<task-notification>\n<task-id>a1</task-id>\n<tool-use-id>tu5</tool-use-id>\n<status>completed</status>\n</task-notification>"}}`)
	got = a.detail()
	if len(got.Agents) != 0 {
		t.Errorf("sous-agent encore actif après sa notification : %+v", got.Agents)
	}
	if got.Prompt != "ajoute la page des réglages" {
		t.Errorf("la notification a remplacé le prompt : %q", got.Prompt)
	}
}

func TestActivityCLI(t *testing.T) {
	var a activity
	feedFile(t, &a, "testdata/activite-cli.jsonl")
	want := core.SessionDetail{
		Prompt: "corrige le bug du cache",
		Said:   "Je cherche les appels.",
		Mode:   "default",
		Actions: []core.Action{
			{Tool: "Bash", Arg: "go test ./cache # encore", Status: core.ActionError, Started: at("11:00:04.000"), Ended: at("11:00:12.400")},
			{Tool: "Write", Arg: "x.go", Status: core.ActionOK, Started: at("11:00:14.000"), Ended: at("11:00:14.200")},
			{Tool: "Agent", Arg: "Chercher les appels", Status: core.ActionRunning, Started: at("11:00:15.000")},
		},
		Tasks: []core.Task{
			{Text: "Reproduire", Status: core.TaskDone},
			{Text: "Corriger", Status: core.TaskActive},
		},
		Agents:     []core.SubAgent{{Description: "Chercher les appels", Kind: "Explore", Started: at("11:00:15.000")}},
		Files:      []core.File{{Path: "/srv/autre/x.go", Added: 1, Removed: 0}},
		FilesCount: 1,
		Updated:    at("11:00:15.000"),
	}
	if got := a.detail(); !reflect.DeepEqual(got, want) {
		t.Errorf("détail :\n reçu   %+v\n attendu %+v", got, want)
	}
}

// Lignes construites pour les cas de règle.

const cwdTest = "/home/dev/projet"

func call(id, name, input string, sec int) string {
	return fmt.Sprintf(`{"type":"assistant","isSidechain":false,"cwd":%q,"timestamp":"2026-12-10T12:00:%02d.000Z","message":{"model":"claude-opus-5-5","content":[{"type":"tool_use","id":%q,"name":%q,"input":%s}]}}`, cwdTest, sec, id, name, input)
}

func result(id string, isError bool, tur string, sec int) string {
	if tur == "" {
		tur = `{}`
	}
	return fmt.Sprintf(`{"type":"user","isSidechain":false,"cwd":%q,"timestamp":"2026-12-10T12:00:%02d.500Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":%q,"content":"x","is_error":%t}]},"toolUseResult":%s}`, cwdTest, sec, id, isError, tur)
}

func userText(content string) string {
	b, _ := json.Marshal(content)
	return fmt.Sprintf(`{"type":"user","isSidechain":false,"cwd":%q,"timestamp":"2026-12-10T12:00:30.000Z","message":{"role":"user","content":%s}}`, cwdTest, b)
}

func assistantText(text string) string {
	b, _ := json.Marshal(text)
	return fmt.Sprintf(`{"type":"assistant","isSidechain":false,"timestamp":"2026-12-10T12:00:31.000Z","message":{"model":"claude-opus-5-5","content":[{"type":"text","text":%s}]}}`, b)
}

func TestActivityRules(t *testing.T) {
	long := strings.Repeat("é", 499) + "😀😀"
	cases := []struct {
		name  string
		lines []string
		check func(d core.SessionDetail) string
	}{
		{"outil masqué", []string{call("1", "mcp__ccd_session__start_session", `{}`, 1), result("1", false, "", 1), call("2", "ToolSearch", `{}`, 2), call("3", "TodoWrite", `{"todos":[]}`, 3), call("4", "TaskList", `{}`, 4)},
			func(d core.SessionDetail) string { return expectLen(len(d.Actions), 0) }},
		{"appel sans résultat en cours", []string{call("1", "Bash", `{"command":"sleep 9"}`, 1)},
			func(d core.SessionDetail) string { return expect(d.Actions[0].Status, core.ActionRunning) }},
		{"résultat sans appel ignoré", []string{result("x", false, "", 1)},
			func(d core.SessionDetail) string { return expectLen(len(d.Actions), 0) }},
		{"interrompu = erreur", []string{call("1", "Bash", `{"command":"make"}`, 1), result("1", false, `{"interrupted":true}`, 2)},
			func(d core.SessionDetail) string { return expect(d.Actions[0].Status, core.ActionError) }},
		{"Grep", []string{call("1", "Grep", `{"pattern":"func main","path":"."}`, 1)}, argIs("func main")},
		{"Glob", []string{call("1", "Glob", `{"pattern":"**/*.go"}`, 1)}, argIs("**/*.go")},
		{"NotebookEdit", []string{call("1", "NotebookEdit", `{"notebook_path":"/home/dev/projet/n.ipynb"}`, 1)}, argIs("n.ipynb")},
		{"WebFetch", []string{call("1", "WebFetch", `{"url":"https://exemple.org/page?q=1","prompt":"lis"}`, 1)}, argIs("exemple.org")},
		{"WebSearch", []string{call("1", "WebSearch", `{"query":"lvgl 9.5"}`, 1)}, argIs("lvgl 9.5")},
		{"Skill", []string{call("1", "Skill", `{"skill":"superpowers:brainstorming","args":"x"}`, 1)}, argIs("superpowers:brainstorming")},
		{"MCP", []string{call("1", "mcp__freecad__get_view", `{"view":"iso"}`, 1)},
			func(d core.SessionDetail) string {
				return expect(d.Actions[0].Tool, "get_view") + expect(d.Actions[0].Arg, "")
			}},
		{"autre outil : premier texte", []string{call("1", "Monitor", `{"timeout":5,"until":"prêt","label":"z"}`, 1)}, argIs("prêt")},
		{"argument sur une ligne", []string{call("1", "Bash", `{"command":"a\n\tb"}`, 1)}, argIs("a  b")},
		{"prompt fait d'un rappel ignoré", []string{userText("<system-reminder>x</system-reminder>")},
			func(d core.SessionDetail) string { return expect(d.Prompt, "") }},
		{"notification jamais prise pour prompt", []string{userText("vrai prompt"), userText("<task-notification><tool-use-id>z</tool-use-id></task-notification>")},
			func(d core.SessionDetail) string { return expect(d.Prompt, "vrai prompt") }},
		{"coupe UTF-8 à la lecture", []string{userText(long)},
			func(d core.SessionDetail) string {
				if !utf8.ValidString(d.Prompt) || len(d.Prompt) > maxText {
					return fmt.Sprintf("prompt de %d octets, valide %t", len(d.Prompt), utf8.ValidString(d.Prompt))
				}
				return ""
			}},
		{"dernier paragraphe", []string{assistantText("Premier.\n\n\nSecond paragraphe.\n\n  ")},
			func(d core.SessionDetail) string { return expect(d.Said, "Second paragraphe.") }},
		{"chemin hors du dossier gardé absolu", []string{call("1", "Edit", `{"file_path":"/etc/hosts"}`, 1), result("1", false, `{"filePath":"/etc/hosts","structuredPatch":[]}`, 1)},
			func(d core.SessionDetail) string {
				return expect(d.Files[0].Path, "/etc/hosts") + expectLen(d.Files[0].Added, 0)
			}},
		{"fichier en échec non compté", []string{call("1", "Edit", `{"file_path":"/home/dev/projet/a.go"}`, 1), result("1", true, `"Error"`, 1)},
			func(d core.SessionDetail) string { return expectLen(d.FilesCount, 0) }},
		{"fichier deux fois, compté une fois, +/- cumulés", []string{
			call("1", "Edit", `{"file_path":"/home/dev/projet/a.go"}`, 1), result("1", false, `{"structuredPatch":[{"lines":["+x"]}]}`, 1),
			call("2", "Edit", `{"file_path":"/home/dev/projet/a.go"}`, 2), result("2", false, `{"structuredPatch":[{"lines":["-y","+z"]}]}`, 2)},
			func(d core.SessionDetail) string {
				return expectLen(d.FilesCount, 1) + expectLen(d.Files[0].Added, 2) + expectLen(d.Files[0].Removed, 1)
			}},
		{"fin de sous-agent par queue-operation", []string{
			call("1", "Agent", `{"description":"d","subagent_type":"x","run_in_background":true}`, 1), result("1", false, `{"isAsync":true,"status":"async_launched"}`, 1),
			`{"type":"queue-operation","operation":"enqueue","timestamp":"2026-12-10T12:00:09.000Z","content":"<task-notification>\n<task-id>a</task-id>\n<tool-use-id>1</tool-use-id>\n<status>completed</status>"}`},
			func(d core.SessionDetail) string { return expectLen(len(d.Agents), 0) }},
		{"fin de sous-agent par attachment", []string{
			call("1", "Agent", `{"description":"d","subagent_type":"x","run_in_background":true}`, 1), result("1", false, `{"isAsync":true,"status":"async_launched"}`, 1),
			`{"type":"attachment","isSidechain":false,"timestamp":"2026-12-10T12:00:09.000Z","attachment":{"type":"queued_command","prompt":"<task-notification>\n<task-id>a</task-id>\n<tool-use-id>1</tool-use-id>\n</task-notification>"}}`},
			func(d core.SessionDetail) string { return expectLen(len(d.Agents), 0) }},
		{"Write de création : lignes du contenu", []string{call("1", "Write", `{"file_path":"/home/dev/projet/n.go","content":"a\nb\nc\n"}`, 1), result("1", false, `{"type":"create","filePath":"/home/dev/projet/n.go","content":"a\nb\nc\n","structuredPatch":[]}`, 1)},
			func(d core.SessionDetail) string {
				return expectLen(d.Files[0].Added, 3) + expectLen(d.Files[0].Removed, 0)
			}},
		{"sous-agent synchrone fini", []string{call("1", "Agent", `{"description":"d","subagent_type":"Explore"}`, 1), result("1", false, `{"status":"completed"}`, 2)},
			func(d core.SessionDetail) string { return expectLen(len(d.Agents), 0) }},
		{"chaîne latérale ignorée", []string{strings.Replace(call("1", "Bash", `{"command":"x"}`, 1), `"isSidechain":false`, `"isSidechain":true`, 1)},
			func(d core.SessionDetail) string { return expectLen(len(d.Actions), 0) }},
		{"TodoWrite remplace la liste", withResults([]string{call("1", "TodoWrite", `{"todos":[{"content":"a","status":"completed"},{"content":"b","status":"in_progress"}]}`, 1)}),
			func(d core.SessionDetail) string {
				return expectLen(len(d.Tasks), 2) + expect(d.Tasks[1].Status, core.TaskActive)
			}},
		{"sans liste : nil", []string{call("1", "Bash", `{"command":"x"}`, 1)},
			func(d core.SessionDetail) string {
				if d.Tasks != nil {
					return "Tasks non nil"
				}
				return ""
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var a activity
			for _, l := range tc.lines {
				feed(t, &a, l)
			}
			if msg := tc.check(a.detail()); msg != "" {
				t.Error(msg)
			}
		})
	}
}

func argIs(want string) func(core.SessionDetail) string {
	return func(d core.SessionDetail) string {
		if len(d.Actions) != 1 {
			return fmt.Sprintf("%d actions", len(d.Actions))
		}
		return expect(d.Actions[0].Arg, want)
	}
}

func expect[T comparable](got, want T) string {
	if got != want {
		return fmt.Sprintf("reçu %v, attendu %v ; ", got, want)
	}
	return ""
}

func expectLen(got, want int) string { return expect(got, want) }

func TestActivityTasksOddities(t *testing.T) {
	plan := call("1", "mcp__ccd_turn__update_plan", `{"items":[{"content":"a","status":"completed"},{"content":"b","status":"in_progress"}]}`, 1)
	cases := []struct {
		name  string
		lines []string
		want  []core.TaskStatus
	}{
		{"done 0", []string{plan, call("2", "mcp__ccd_turn__update_plan", `{"done":[0]}`, 2)}, []core.TaskStatus{core.TaskDone, core.TaskActive}},
		{"done 99", []string{plan, call("2", "mcp__ccd_turn__update_plan", `{"done":[99]}`, 2)}, []core.TaskStatus{core.TaskDone, core.TaskActive}},
		{"start 99", []string{plan, call("2", "mcp__ccd_turn__update_plan", `{"start":99}`, 2)}, []core.TaskStatus{core.TaskDone, core.TaskActive}},
		{"advance après la dernière", []string{plan, call("2", "mcp__ccd_turn__update_plan", `{"advance":true}`, 2), call("3", "mcp__ccd_turn__update_plan", `{"advance":true}`, 3)}, []core.TaskStatus{core.TaskDone, core.TaskDone}},
		{"done et start", []string{call("1", "mcp__ccd_turn__update_plan", `{"items":[{"content":"a","status":"pending"},{"content":"b","status":"pending"},{"content":"c","status":"pending"}]}`, 1), call("2", "mcp__ccd_turn__update_plan", `{"done":[1,2],"start":3}`, 2)}, []core.TaskStatus{core.TaskDone, core.TaskDone, core.TaskActive}},
		{"TaskUpdate inconnu", []string{call("1", "TaskCreate", `{"subject":"a"}`, 1), result("1", false, `{"task":{"id":"1","subject":"a"}}`, 1), call("2", "TaskUpdate", `{"taskId":"9","status":"completed"}`, 2)}, []core.TaskStatus{core.TaskTodo}},
		{"TaskUpdate deleted", []string{call("1", "TaskCreate", `{"subject":"a"}`, 1), result("1", false, `{"task":{"id":"1","subject":"a"}}`, 1), call("2", "TaskUpdate", `{"taskId":"1","status":"deleted"}`, 2)}, []core.TaskStatus{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var a activity
			for _, l := range withResults(tc.lines) {
				feed(t, &a, l)
			}
			var got []core.TaskStatus
			for _, x := range a.detail().Tasks {
				got = append(got, x.Status)
			}
			if len(got) != len(tc.want) || (len(got) > 0 && !reflect.DeepEqual(got, tc.want)) {
				t.Errorf("statuts %v, attendu %v", got, tc.want)
			}
		})
	}
}

func TestActivityBounds(t *testing.T) {
	var a activity
	for i := range 100_000 {
		id := fmt.Sprint("b", i)
		feed(t, &a, call(id, "Bash", `{"command":"x"}`, 1))
		feed(t, &a, result(id, false, "", 1))
	}
	for i := range 5000 {
		id := fmt.Sprint("f", i)
		feed(t, &a, call(id, "Edit", fmt.Sprintf(`{"file_path":"/home/dev/projet/f%d.go"}`, i), 2))
		feed(t, &a, result(id, false, `{"structuredPatch":[]}`, 2))
	}
	for i := range 200 {
		feed(t, &a, call(fmt.Sprint("p", i), "Read", fmt.Sprintf(`{"file_path":"/p%d"}`, i), 3))
	}
	// Résultat tardif d'un appel oublié (le premier des 200) : ignoré.
	feed(t, &a, result("p0", false, "", 4))
	d := a.detail()
	if len(d.Actions) != 8 || d.FilesCount != 5000 || len(d.Files) != 10 {
		t.Errorf("actions %d, fichiers %d (%d montrés)", len(d.Actions), d.FilesCount, len(d.Files))
	}
	if n := len(a.files); n > maxFiles {
		t.Errorf("%d chemins retenus, plafond %d", n, maxFiles)
	}
	if n := len(a.pending); n != maxPending {
		t.Errorf("%d appels sans résultat gardés, attendu %d", n, maxPending)
	}
	for _, x := range d.Actions {
		if x.Status != core.ActionRunning {
			t.Errorf("action %+v : le résultat tardif d'un appel oublié a été pris", x)
		}
	}
}

// withResults : chaque appel suivi de son résultat réussi (sauf s'il en a
// déjà un juste après) : les listes de tâches changent au résultat.
func withResults(lines []string) []string {
	re := regexp.MustCompile(`"type":"tool_use","id":"([^"]+)"`)
	var out []string
	for i, l := range lines {
		out = append(out, l)
		m := re.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		if i+1 < len(lines) && strings.Contains(lines[i+1], `"tool_use_id":"`+m[1]+`"`) {
			continue
		}
		out = append(out, result(m[1], false, "", 1))
	}
	return out
}

// Un appel de liste de tâches en échec ne change pas la liste.
func TestActivityTasksFailedCall(t *testing.T) {
	plan := call("1", "mcp__ccd_turn__update_plan", `{"items":[{"content":"a","status":"in_progress"}]}`, 1)
	cases := map[string][]string{
		"update_plan en échec": {plan, result("1", false, "", 1), call("2", "mcp__ccd_turn__update_plan", `{"advance":true}`, 2), result("2", true, `"Error"`, 2)},
		"TodoWrite en échec":   {plan, result("1", false, "", 1), call("2", "TodoWrite", `{"todos":[]}`, 2), result("2", true, `"Error"`, 2)},
		"sans résultat":        {plan, result("1", false, "", 1), call("2", "mcp__ccd_turn__update_plan", `{"advance":true}`, 2)},
	}
	for name, lines := range cases {
		var a activity
		for _, l := range lines {
			feed(t, &a, l)
		}
		if ts := a.detail().Tasks; len(ts) != 1 || ts[0].Status != core.TaskActive {
			t.Errorf("%s : tâches %+v", name, ts)
		}
	}
}
