// Package demo est une source de démonstration : elle joue en boucle un
// scénario de sessions et de demandes inventées (Claude Code et opencode,
// permission, question, échec), pour voir la page de suivi vivre avant que
// les vraies sources existent ; avec Quotas, des quotas de test qui passent
// par tous les niveaux (l'alerte de l'icône). Lancée seulement par `agent-beacon -demo`
// (`./dev.sh run -demo`), jamais par le service. Elle ne touche à aucun
// outil : une décision qu'on lui confie est seulement journalisée.
package demo

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// Name : nom de la source.
const Name = "demo"

// DefaultStep : temps entre deux pas du scénario.
const DefaultStep = 3 * time.Second

// Source : la source de démonstration.
type Source struct {
	Step time.Duration // zéro : DefaultStep
	Log  *log.Logger   // décisions reçues ; nil : rien
	// Quotas : reçoit des quotas de test (Test vrai) qui passent par tous
	// les niveaux au fil du scénario ; nil : pas de quotas.
	Quotas func(core.Quota)
	Now    func() time.Time // nil : time.Now

	live live // sessions publiées, pour Detail
}

// Name : « demo ».
func (s *Source) Name() string { return Name }

// Capabilities : elle accepte les décisions, pour qu'elles soient visibles.
func (s *Source) Capabilities() core.Capabilities {
	return core.Capabilities{ReplyPermission: true, Detail: true}
}

// Decide journalise la décision ; rien n'est exécuté.
func (s *Source) Decide(_ context.Context, id string, a core.Answer, msg string) error {
	if s.Log != nil {
		s.Log.Printf("demo : décision %s sur %s (rien n'est exécuté)", a, id)
	}
	return nil
}

// Release : rien à rendre.
func (s *Source) Release(string) {}

// Run joue le scénario en boucle jusqu'à l'annulation de ctx. Une
// publication refusée par le cœur arrête la source avec l'erreur (le
// scénario est faux).
func (s *Source) Run(ctx context.Context, sink core.Sink) error {
	step := s.Step
	if step <= 0 {
		step = DefaultStep
	}
	sink.Health(core.Health{State: core.OK})
	s.live.now = s.clock
	k := recorder{Sink: sink, l: &s.live} // note l'état des sessions pour Detail
	for round := 1; ; round++ {
		for i, act := range scenario(round) {
			s.quotas(i)
			if err := act(k); err != nil {
				return fmt.Errorf("scénario : %w", err)
			}
			select {
			case <-time.After(step):
			case <-ctx.Done():
				return nil
			}
		}
	}
}

type act func(core.Sink) error

// scenario : un tour d'environ une minute au pas par défaut ; les
// identifiants des demandes changent à chaque tour.
func scenario(round int) []act {
	a := core.Session{
		ID: "a", Tool: "claude-code", Origin: "Terminal", Provider: "claude",
		Project: "agent_beacon", Title: "Refonte du cœur", Model: "claude-opus-5-5",
		Branch: "main", State: core.Running, ContextTokens: 42180,
	}
	b := core.Session{
		ID: "b", Tool: "opencode", Origin: "Desktop", Provider: "copilot",
		Project: "site-perso", Title: "Corriger le menu", Model: "gpt-5",
		Branch: "fix/menu", State: core.Running, ContextTokens: 18400,
	}
	c := core.Session{
		ID: "c", Tool: "claude-code", Origin: "Autonome", Provider: "claude",
		Project: "rapports", Title: "Rapport hebdomadaire", Model: "claude-haiku-5-5",
		State: core.Running,
	}
	perm := fmt.Sprintf("p%d", round)
	quest := fmt.Sprintf("q%d", round)
	set := func(x *core.Session, st core.State) act {
		return func(k core.Sink) error { x.State = st; return k.Session(*x) }
	}
	return []act{
		set(&a, core.Running),
		set(&b, core.Running),
		set(&a, core.Waiting),
		func(k core.Sink) error {
			return k.Request(core.Request{ID: perm, SessionID: "a", Kind: core.Permission,
				Text: "go test ./...", Description: "Lancer les tests du serveur"})
		},
		set(&b, core.Done),
		set(&c, core.Running),
		func(k core.Sink) error { k.RequestClosed(perm); return nil }, // répondue dans le terminal
		func(k core.Sink) error { a.State, a.ContextTokens = core.Running, 61250; return k.Session(a) },
		set(&b, core.Waiting),
		func(k core.Sink) error {
			return k.Request(core.Request{ID: quest, SessionID: "b", Kind: core.Question,
				Text: "Quel nom pour la nouvelle page ?", Description: "Question de l'agent"})
		},
		set(&c, core.Failed),
		func(k core.Sink) error { k.RequestClosed(quest); return nil },
		set(&b, core.Running),
		set(&a, core.Done),
		func(k core.Sink) error { k.SessionClosed("c"); return nil },
		set(&b, core.Done),
		func(k core.Sink) error { k.SessionClosed("a"); return nil },
		func(k core.Sink) error { k.SessionClosed("b"); return nil },
	}
}

// quotaSteps : consommation de test de la fenêtre 7 jours de Claude à
// chaque pas du scénario : normale, alerte (80 %), critique (95 %), puis
// retour (le tour suivant recommence).
var quotaSteps = []float64{0.42, 0.42, 0.62, 0.62, 0.83, 0.83, 0.83, 0.96, 0.96, 0.96, 0.7, 0.7, 0.5, 0.5, 0.42, 0.42, 0.42, 0.42}

// quotas publie les quotas de test du pas i.
func (s *Source) quotas(i int) {
	if s.Quotas == nil {
		return
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	t := now()
	used := quotaSteps[i%len(quotaSteps)]
	s.Quotas(core.Quota{Provider: "claude", Status: core.QuotaOK, Test: true, MeasuredAt: t, NextAt: t.Add(10 * time.Minute),
		Windows: []core.QuotaWindow{
			{Name: core.WindowFiveHour, Known: true, Used: 0.31, ResetAt: t.Add(2*time.Hour + 15*time.Minute)},
			{Name: core.WindowSevenDay, Known: true, Used: used, ResetAt: t.Add(3*24*time.Hour + 4*time.Hour)},
		}})
	s.Quotas(core.Quota{Provider: "copilot", Status: core.QuotaOK, Test: true, MeasuredAt: t, NextAt: t.Add(2 * time.Minute),
		Windows: []core.QuotaWindow{
			{Name: core.WindowMonth, Known: true, Used: 0.395, Count: 2371, Limit: 6000, ResetAt: t.Add(12 * 24 * time.Hour)},
		}})
}

// clock : l'heure de Now, sinon time.Now.
func (s *Source) clock() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}
