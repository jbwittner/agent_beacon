package demo

import (
	"context"
	"sync"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// Détail scripté des sessions de la démonstration (S35) : pour voir le
// panneau de la page et le focus des écrans sans vrai outil.

// live : état des sessions publiées par le scénario.
type live struct {
	mu      sync.Mutex
	states  map[string]core.State
	changed map[string]time.Time // dernier changement d'état : base des heures du détail
	now     func() time.Time
}

// recorder : le Sink du cœur, qui note au passage l'état des sessions.
type recorder struct {
	core.Sink
	l *live
}

func (k recorder) Session(x core.Session) error {
	if err := k.Sink.Session(x); err != nil {
		return err
	}
	k.l.mu.Lock()
	if k.l.states == nil {
		k.l.states, k.l.changed = map[string]core.State{}, map[string]time.Time{}
	}
	if st, ok := k.l.states[x.ID]; !ok || st != x.State {
		k.l.changed[x.ID] = k.l.now()
	}
	k.l.states[x.ID] = x.State
	k.l.mu.Unlock()
	return nil
}

func (k recorder) SessionClosed(id string) {
	k.Sink.SessionClosed(id)
	k.l.mu.Lock()
	delete(k.l.states, id)
	delete(k.l.changed, id)
	k.l.mu.Unlock()
}

// Detail : le détail scripté de la session id ; sa dernière action est en
// cours tant que la session travaille. Inconnue : core.ErrUnknownSession.
func (s *Source) Detail(_ context.Context, id string) (core.SessionDetail, error) {
	s.live.mu.Lock()
	st, ok := s.live.states[id]
	s.live.mu.Unlock()
	if !ok {
		return core.SessionDetail{}, core.ErrUnknownSession
	}
	// Heures comptées depuis le dernier changement de la session (et non
	// depuis l'appel) : le détail ne change pas tant qu'elle ne change pas.
	s.live.mu.Lock()
	now := s.live.changed[id]
	s.live.mu.Unlock()
	at := func(sec int) time.Time { return now.Add(time.Duration(sec) * time.Second) }
	done := func(tool, arg string, start, ms int) core.Action {
		return core.Action{Tool: tool, Arg: arg, Status: core.ActionOK, Started: at(start), Ended: at(start).Add(time.Duration(ms) * time.Millisecond)}
	}
	last := func(tool, arg string, start, ms int) core.Action {
		if st == core.Running {
			return core.Action{Tool: tool, Arg: arg, Status: core.ActionRunning, Started: at(start)}
		}
		return done(tool, arg, start, ms)
	}
	task := func(text string, s core.TaskStatus) core.Task { return core.Task{Text: text, Status: s} }
	var d core.SessionDetail
	switch id {
	case "a":
		d = core.SessionDetail{
			Prompt: "refais le cœur avec une interface de source et une source factice pour les tests",
			Said:   "Le modèle commun est en place ; je lance les tests du cœur.", Mode: "auto",
			Actions: []core.Action{
				done("Read", "core.go", -95, 120), done("Edit", "core.go", -80, 210),
				done("Bash", "go test ./internal/core", -60, 4200), done("Agent", "Relire le cœur", -45, 1800),
				last("Bash", "go vet ./...", -12, 2600),
			},
			Tasks:      []core.Task{task("Lire le modèle actuel", core.TaskDone), task("Écrire l'interface de source", core.TaskDone), task("Tester le cycle des demandes", core.TaskActive), task("Documenter", core.TaskTodo)},
			Files:      []core.File{{Path: "server/internal/core/core.go", Added: 120, Removed: 34}, {Path: "server/internal/core/model.go", Added: 48, Removed: 0}, {Path: "docs/serveur.md", Added: 12, Removed: 2}},
			FilesCount: 3,
		}
		if st == core.Running || st == core.Waiting {
			d.Agents = []core.SubAgent{{Description: "Relire le cœur", Kind: "general-purpose", Started: at(-45)}}
		}
	case "b":
		d = core.SessionDetail{
			Prompt: "le menu burger ne s'ouvre plus sur mobile", Said: "Le test échoue sur Safari, je regarde le CSS.", Mode: "build",
			Actions: []core.Action{
				done("read", "menu.css", -70, 300), done("edit", "menu.css", -50, 150),
				{Tool: "shell", Arg: "npm test", Status: core.ActionError, Started: at(-40), Ended: at(-31)},
				last("shell", "npm run build", -8, 5100),
			},
			Tasks:      []core.Task{task("Reproduire", core.TaskDone), task("Corriger le CSS", core.TaskActive), task("Tester sur Safari", core.TaskTodo)},
			Files:      []core.File{{Path: "src/menu.css", Added: 12, Removed: 3}},
			FilesCount: 1,
		}
	default:
		d = core.SessionDetail{
			Prompt: "rédige le rapport hebdomadaire à partir du journal git", Said: "Rapport écrit dans rapport.md.",
			Actions:    []core.Action{done("Bash", "git log --since=1.week", -30, 400), last("Write", "rapport.md", -5, 200)},
			Files:      []core.File{{Path: "rapport.md", Added: 80, Removed: 0}},
			FilesCount: 1,
		}
	}
	d.Updated = now
	return d, nil
}
