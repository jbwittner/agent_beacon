package web

import (
	"bufio"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/sources/fake"
)

// detailSetup : la page avec une source factice qui donne (ou non) le
// détail, et sa session s1.
func detailSetup(t *testing.T, caps core.Capabilities) (*Server, *fake.Source, *core.Core) {
	t.Helper()
	now := func() time.Time { return t0 }
	c := core.New(core.Options{Timeout: 5 * time.Minute, Now: now})
	src := fake.New("essai", caps)
	c.Add(src)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	if !src.WaitStarted(2 * time.Second) {
		t.Fatal("source jamais lancée")
	}
	if err := src.Sink().Session(core.Session{ID: "s1", Tool: "claude-code", Title: "Ma session", Project: "projet", State: core.Running}); err != nil {
		t.Fatal(err)
	}
	var tasks []core.Task
	for i := range 7 {
		st := core.TaskTodo
		if i < 3 {
			st = core.TaskDone
		}
		tasks = append(tasks, core.Task{Text: "tâche", Status: st})
	}
	src.SetDetail("s1", core.SessionDetail{
		Prompt:  "corrige le cache",
		Actions: []core.Action{{Tool: "Bash", Arg: "go test ./...", Status: core.ActionOK, Started: t0.Add(-3 * time.Second), Ended: t0.Add(-time.Second)}},
		Tasks:   tasks,
	})
	return &Server{Core: c, Version: "v-essai", Port: 7342, Now: now}, src, c
}

func TestDetailPanel(t *testing.T) {
	s, src, _ := detailSetup(t, core.Capabilities{Detail: true})
	body := get(t, s, "GET", "127.0.0.1:7342", "/").Body.String()
	if strings.Contains(body, `class="detail"`) || src.DetailCalls() != 0 {
		t.Errorf("panneau ouvert ou détail demandé sans ?session= (%d appels)", src.DetailCalls())
	}
	if !strings.Contains(body, `href="/?session=essai%2fs1#detail"`) {
		t.Errorf("ligne de session sans lien vers son détail")
	}
	body = get(t, s, "GET", "127.0.0.1:7342", "/?session=essai/s1").Body.String()
	for _, want := range []string{`class="detail"`, "corrige le cache", "go test ./...", "Tâches · 3/7", `aria-current="true"`, `href="/"`, `sse-connect="/events?session=essai%2Fs1"`} {
		if !strings.Contains(body, want) {
			t.Errorf("panneau sans %q", want)
		}
	}
}

func TestDetailClosed(t *testing.T) {
	s, src, _ := detailSetup(t, core.Capabilities{Detail: true})
	src.Sink().SessionClosed("s1")
	body := get(t, s, "GET", "127.0.0.1:7342", "/?session=essai/s1").Body.String()
	if !strings.Contains(body, "Session fermée.") || !strings.Contains(body, `class="fermer" href="/"`) {
		t.Errorf("session fermée : panneau %q", panelOf(body))
	}
}

func TestDetailNoSource(t *testing.T) {
	s, src, _ := detailSetup(t, core.Capabilities{})
	body := get(t, s, "GET", "127.0.0.1:7342", "/?session=essai/s1").Body.String()
	if !strings.Contains(body, "Pas de détail pour cette source.") || src.DetailCalls() != 0 {
		t.Errorf("source sans détail : panneau %q (%d appels)", panelOf(body), src.DetailCalls())
	}
}

func TestDetailEscape(t *testing.T) {
	s, _, _ := detailSetup(t, core.Capabilities{Detail: true})
	body := get(t, s, "GET", "127.0.0.1:7342", "/?session=%3Cscript%3Ealert(1)%3C/script%3E").Body.String()
	if strings.Contains(body, "<script>alert") || !strings.Contains(body, "Session fermée.") {
		t.Errorf("identifiant interprété : %q", panelOf(body))
	}
}

func TestDetailStream(t *testing.T) {
	s, src, _ := detailSetup(t, core.Capabilities{Detail: true})
	r, stop := openEventsAt(t, s, "/events?session=essai/s1")
	defer stop()
	if first := readEvent(t, r, "detail"); !strings.Contains(first, "corrige le cache") {
		t.Fatalf("premier détail : %q", first)
	}
	// Détail changé sans changement du cœur : renvoyé par la cadence de 2 s.
	src.SetDetail("s1", core.SessionDetail{Prompt: "nouveau prompt"})
	start := time.Now()
	if next := readEvent(t, r, "detail"); !strings.Contains(next, "nouveau prompt") {
		t.Errorf("détail suivant : %q", next)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("détail renvoyé après %v", d)
	}
	// Détail inchangé : rien de plus pendant 2,5 s.
	if names := eventsFor(r, 2500*time.Millisecond); contains(names, "detail") {
		t.Errorf("détail inchangé renvoyé : %v", names)
	}
}

func TestDetailStreamWithout(t *testing.T) {
	s, src, _ := detailSetup(t, core.Capabilities{Detail: true})
	r, stop := openEventsAt(t, s, "/events")
	defer stop()
	readEvent(t, r, "encours")
	eventsFor(r, 2500*time.Millisecond)
	if n := src.DetailCalls(); n != 0 {
		t.Errorf("%d appels à Detail sans ?session=", n)
	}
}

// eventsFor : les noms des événements reçus pendant d (la lecture
// continue en tâche de fond jusqu'à la fermeture du flux).
func eventsFor(r *bufio.Reader, d time.Duration) []string {
	ch := make(chan string, 64)
	go func() {
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				close(ch)
				return
			}
			if name, ok := strings.CutPrefix(strings.TrimSuffix(line, "\n"), "event: "); ok {
				ch <- name
			}
		}
	}()
	var names []string
	deadline := time.After(d)
	for {
		select {
		case n, ok := <-ch:
			if !ok {
				return names
			}
			names = append(names, n)
		case <-deadline:
			return names
		}
	}
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// panelOf : le panneau de détail d'une page, pour les messages d'erreur.
func panelOf(body string) string {
	i := strings.Index(body, `id="detail"`)
	if i < 0 {
		return "(pas de panneau)"
	}
	return body[i:min(len(body), i+600)]
}

// Une action en cours : le panneau ne change pas avec le temps (la page
// décompte data-debut), il n'est donc pas remplacé sous le pointeur.
func TestDetailPanelStable(t *testing.T) {
	s, src, _ := detailSetup(t, core.Capabilities{Detail: true})
	src.SetDetail("s1", core.SessionDetail{Actions: []core.Action{{Tool: "Bash", Arg: "sleep 9", Status: core.ActionRunning, Started: t0.Add(-2 * time.Second)}}})
	at := t0
	s.Now = func() time.Time { return at }
	first := panelOf(get(t, s, "GET", "127.0.0.1:7342", "/?session=essai/s1").Body.String())
	at = t0.Add(1700 * time.Millisecond)
	second := panelOf(get(t, s, "GET", "127.0.0.1:7342", "/?session=essai/s1").Body.String())
	if first != second {
		t.Errorf("panneau changé avec le temps :\n%s\n---\n%s", first, second)
	}
	if !strings.Contains(first, `data-debut="`) {
		t.Errorf("durée en cours sans data-debut : %s", first)
	}
}

// Session au repos : un appel jamais terminé n'est plus « en cours ».
func TestDetailInactiveSession(t *testing.T) {
	s, src, _ := detailSetup(t, core.Capabilities{Detail: true})
	src.Sink().Session(core.Session{ID: "s1", Tool: "claude-code", Title: "Ma session", Project: "projet", State: core.Done})
	src.SetDetail("s1", core.SessionDetail{Actions: []core.Action{{Tool: "Bash", Arg: "make", Status: core.ActionRunning, Started: t0.Add(-time.Hour)}}})
	panel := panelOf(get(t, s, "GET", "127.0.0.1:7342", "/?session=essai/s1").Body.String())
	if !strings.Contains(panel, "action-unknown") || strings.Contains(panel, "data-debut") {
		t.Errorf("action d'une session au repos : %s", panel)
	}
}

// Heures absentes : pas de data-debut (la page compterait depuis 1970).
func TestDetailPanelNoTimes(t *testing.T) {
	s, src, _ := detailSetup(t, core.Capabilities{Detail: true})
	src.SetDetail("s1", core.SessionDetail{Actions: []core.Action{{Tool: "shell", Status: core.ActionRunning}}, Agents: []core.SubAgent{{Description: "d"}}})
	panel := panelOf(get(t, s, "GET", "127.0.0.1:7342", "/?session=essai/s1").Body.String())
	if strings.Contains(panel, `data-debut="0"`) {
		t.Errorf("data-debut à 0 : %s", panel)
	}
}

// Le panneau se voit sans faire défiler : avant les quotas et les tableaux
// de sessions, et le lien y mène (#detail).
func TestDetailPanelVisible(t *testing.T) {
	s, _, _ := detailSetup(t, core.Capabilities{Detail: true})
	body := get(t, s, "GET", "127.0.0.1:7342", "/?session=essai/s1").Body.String()
	panel, quotas, sessions := strings.Index(body, `id="detail"`), strings.Index(body, `id="quotas"`), strings.Index(body, `id="sessions"`)
	if panel < 0 || panel > quotas || panel > sessions {
		t.Errorf("panneau à %d, quotas à %d, sessions à %d", panel, quotas, sessions)
	}
	if !strings.Contains(body, `href="/?session=essai%2fs1#detail"`) {
		t.Error("lien sans #detail")
	}
}

// Session fermée panneau ouvert : le titre reste son nom, pas son identifiant.
func TestDetailClosedKeepsTitle(t *testing.T) {
	s, src, _ := detailSetup(t, core.Capabilities{Detail: true})
	r, stop := openEventsAt(t, s, "/events?session=essai/s1")
	defer stop()
	if first := readEvent(t, r, "detail"); !strings.Contains(first, "Ma session") {
		t.Fatalf("premier détail : %q", first)
	}
	src.Sink().SessionClosed("s1")
	for {
		ev := readEvent(t, r, "detail")
		if !strings.Contains(ev, "Session fermée.") {
			continue
		}
		if !strings.Contains(ev, "Ma session") || strings.Contains(ev, "Détail · essai/s1") {
			t.Errorf("titre après fermeture : %q", ev)
		}
		return
	}
}
