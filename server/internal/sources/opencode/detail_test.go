package opencode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// clockAt : une heure que le test fait avancer.
type clockAt struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clockAt) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clockAt) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// detailRig : le faux service avec la racine ses_1 (dossier /home/dev/site)
// et son sous-agent ses_sub en cours, les fixtures en réponse.
func detailRig(t *testing.T) (*rig, *clockAt) {
	t.Helper()
	f := newFake(t)
	f.session("ses_1", "", "Menu", "/home/dev/site", t0)
	f.session("ses_sub", "ses_1", "Vérifier Safari", "/home/dev/site", t0)
	f.session("ses_fini", "ses_1", "Sous-agent fini", "/home/dev/site", t0) // pas actif
	f.active = []string{"ses_sub"}
	for name, m := range map[string]map[string]json.RawMessage{"testdata/messages.json": f.messages, "testdata/diff.json": f.diffs} {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		m["ses_1"] = data
	}
	clk := &clockAt{t: t0}
	logs := &lockedWriter{}
	src := &Source{ServiceFile: f.serviceFile(t), Now: clk.now, Backoff: 20 * time.Millisecond, Log: log.New(logs, "", 0)}
	c := core.New(core.Options{Timeout: time.Minute, Now: clk.now})
	if err := c.Add(src); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	r := &rig{src: src, core: c, f: f, logs: logs}
	r.waitFor(t, "racine", func(s core.Snapshot) bool { return healthy(s) && len(s.Sessions) == 1 })
	return r, clk
}

func ms0(n int64) time.Time { return time.UnixMilli(n) }

// detailQueries : requêtes du détail reçues par le faux service.
func (f *fake) detailQueries() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, q := range f.queries {
		if strings.HasSuffix(strings.SplitN(q, "?", 2)[0], "/diff") || (strings.Contains(q, "/message?") && !strings.Contains(q, "type=assistant")) {
			n++
		}
	}
	return n
}

func TestDetailMapping(t *testing.T) {
	if !(&Source{}).Capabilities().Detail {
		t.Fatal("capacité Detail absente")
	}
	r, _ := detailRig(t)
	d, err := r.src.Detail(context.Background(), "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	want := core.SessionDetail{
		Prompt: "répare le menu burger", Said: "Il reste à tester sur Safari.", Mode: "build",
		Actions: []core.Action{
			{Tool: "read", Arg: "menu.css", Status: core.ActionOK, Started: ms0(1796900021500), Ended: ms0(1796900021700)},
			{Tool: "edit", Arg: "menu.css", Status: core.ActionOK, Started: ms0(1796900023000), Ended: ms0(1796900023100)},
			{Tool: "grep", Arg: "burger", Status: core.ActionError, Started: ms0(1796900024200), Ended: ms0(1796900025000)},
			{Tool: "subagent", Arg: "Vérifier Safari", Status: core.ActionOK, Started: ms0(1796900026500), Ended: ms0(1796900026800)},
			{Tool: "shell", Arg: "npm run build", Status: core.ActionRunning, Started: ms0(1796900051000)},
		},
		Tasks: []core.Task{
			{Text: "Lire le menu", Status: core.TaskDone},
			{Text: "Corriger le CSS", Status: core.TaskActive},
			{Text: "Tester", Status: core.TaskTodo},
		},
		Agents:     []core.SubAgent{{Description: "Vérifier Safari", Started: t0.Add(-time.Hour).Local()}},
		Files:      []core.File{{Path: "src/menu.css", Added: 12, Removed: 3}, {Path: "src/menu.js", Added: 40, Removed: 0}},
		FilesCount: 2,
		Updated:    ms0(1796900060000),
	}
	// Les heures comparées à la milliseconde (le service les donne ainsi).
	if !reflect.DeepEqual(d, want) {
		t.Errorf("détail :\n reçu   %+v\n attendu %+v", d, want)
	}
}

// Rien n'est demandé au service tant que Detail n'est pas appelé.
func TestDetailNoRequestWithoutCall(t *testing.T) {
	r, _ := detailRig(t)
	time.Sleep(100 * time.Millisecond)
	if n := r.f.detailQueries(); n != 0 {
		t.Errorf("%d requêtes de détail sans appel", n)
	}
}

func TestDetailCache(t *testing.T) {
	r, clk := detailRig(t)
	ctx := context.Background()
	r.src.Detail(ctx, "ses_1")
	first := r.f.detailQueries()
	if first == 0 {
		t.Fatal("aucune requête au premier appel")
	}
	clk.add(time.Second)
	r.src.Detail(ctx, "ses_1")
	if n := r.f.detailQueries(); n != first {
		t.Errorf("nouvelle rafale dans les 2 s : %d puis %d", first, n)
	}
	clk.add(1500 * time.Millisecond)
	r.src.Detail(ctx, "ses_1")
	if n := r.f.detailQueries(); n != 2*first {
		t.Errorf("pas de nouvelle rafale après 2 s : %d puis %d", first, n)
	}
}

func TestDetailUnknown(t *testing.T) {
	r, _ := detailRig(t)
	for _, id := range []string{"inconnue", "ses_sub"} {
		if _, err := r.src.Detail(context.Background(), id); !errors.Is(err, core.ErrUnknownSession) {
			t.Errorf("%s : erreur %v", id, err)
		}
	}
}

func TestDetailServiceDown(t *testing.T) {
	r, _ := detailRig(t)
	r.f.stop() // flux fermé d'abord : Close attend les connexions ouvertes
	r.f.srv.Close()
	if _, err := r.src.Detail(context.Background(), "ses_1"); err == nil {
		t.Error("service coupé : pas d'erreur")
	}
}

// Réponse incomplète : détail partiel, sans panique.
func TestDetailPartial(t *testing.T) {
	r, _ := detailRig(t)
	r.f.mu.Lock()
	r.f.messages["ses_1"] = json.RawMessage(`{"data":[
		{"type":"assistant","content":[{"type":"tool","name":"shell"},{"type":"tool","name":"read","state":{"status":"completed"}},{"type":"text"}]},
		{"type":"user","text":"bonjour"}
	]}`)
	r.f.mu.Unlock()
	d, err := r.src.Detail(context.Background(), "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if d.Prompt != "bonjour" || len(d.Actions) != 2 || d.Actions[0].Status != core.ActionRunning || d.Actions[1].Status != core.ActionOK {
		t.Errorf("détail partiel : %+v", d)
	}
}

// Bornes pour les pages du CrowPanel : 8 actions, 10 fichiers (nombre total gardé).
func TestDetailBounds(t *testing.T) {
	r, _ := detailRig(t)
	var parts []string
	for i := range 12 {
		parts = append(parts, fmt.Sprintf(`{"type":"tool","name":"read","state":{"status":"completed","input":{"path":"/p/f%d"}},"time":{"ran":%d,"completed":%d}}`, i, 1796900000000+i*1000, 1796900000500+i*1000))
	}
	var files []string
	for i := range 15 {
		files = append(files, fmt.Sprintf(`{"file":"f%d.go","additions":1,"deletions":0}`, i))
	}
	r.f.mu.Lock()
	r.f.messages["ses_1"] = json.RawMessage(`{"data":[{"type":"assistant","content":[` + strings.Join(parts, ",") + `]},{"type":"user","text":"x"}]}`)
	r.f.diffs["ses_1"] = json.RawMessage(`{"data":[` + strings.Join(files, ",") + `]}`)
	r.f.mu.Unlock()
	d, err := r.src.Detail(context.Background(), "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Actions) != 8 || d.Actions[7].Arg != "f11" || len(d.Files) != 10 || d.FilesCount != 15 {
		t.Errorf("%d actions (dernière %q), %d fichiers sur %d", len(d.Actions), d.Actions[len(d.Actions)-1].Arg, len(d.Files), d.FilesCount)
	}
}

// Seuls les sous-agents en cours sont listés.
func TestDetailSubagents(t *testing.T) {
	r, _ := detailRig(t)
	d, err := r.src.Detail(context.Background(), "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Agents) != 1 || d.Agents[0].Description != "Vérifier Safari" {
		t.Errorf("sous-agents : %+v", d.Agents)
	}
}

// Erreur passagère du service : le dernier bon détail est rendu, et un /diff
// en échec garde les fichiers précédents (jamais « 0 fichier » par erreur).
func TestDetailKeepsLastGood(t *testing.T) {
	r, clk := detailRig(t)
	ctx := context.Background()
	good, err := r.src.Detail(ctx, "ses_1")
	if err != nil || good.Prompt == "" || good.FilesCount != 2 {
		t.Fatalf("premier détail : %+v, %v", good, err)
	}
	clk.add(3 * time.Second)
	r.f.mu.Lock()
	r.f.failDiff = true
	r.f.mu.Unlock()
	d, err := r.src.Detail(ctx, "ses_1")
	if err != nil || d.FilesCount != 2 || len(d.Files) != 2 {
		t.Errorf("diff en panne : %d fichiers sur %d, %v", len(d.Files), d.FilesCount, err)
	}
	clk.add(3 * time.Second)
	r.f.mu.Lock()
	r.f.failMsgs = true
	r.f.mu.Unlock()
	d, err = r.src.Detail(ctx, "ses_1")
	if err != nil || d.Prompt != good.Prompt {
		t.Errorf("messages en panne : %+v, %v", d, err)
	}
}
