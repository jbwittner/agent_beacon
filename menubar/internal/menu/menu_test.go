package menu

import (
	"errors"
	"testing"

	"github.com/jbwittner/agent_beacon/menubar/internal/feed"
)

func source(name, state string) feed.Source {
	var s feed.Source
	s.Name, s.Health.State = name, state
	return s
}

func TestLabels(t *testing.T) {
	for _, c := range []struct {
		name string
		in   feed.Update
		want Labels
	}{
		{"injoignable", feed.Update{Err: errors.New("refusé")}, Labels{
			Tooltip: "Agent Beacon : serveur injoignable", Requests: "Serveur injoignable", Sessions: "Nouvel essai en cours…",
		}},
		{"vide", feed.Update{Connected: true}, Labels{
			Tooltip: "Agent Beacon : aucune demande en attente", Requests: "Aucune demande en attente",
			Sessions: "Aucune session suivie", Sources: "Aucune source", Pause: PauseOn,
		}},
		{"une", feed.Update{Connected: true, Snap: feed.Snapshot{
			Sources:  []feed.Source{source("demo", "ok")},
			Sessions: []feed.Session{{ID: "a"}},
			Requests: []feed.Request{{ID: "r"}},
		}}, Labels{
			Title: "1", Tooltip: "Agent Beacon : 1 demande en attente", Requests: "1 demande en attente",
			Sessions: "1 session suivie", Sources: "Sources : demo branchée", Pause: PauseOn,
		}},
		{"plusieurs, pause", feed.Update{Connected: true, Snap: feed.Snapshot{
			Paused:   true,
			Sources:  []feed.Source{source("claude-code", "error"), source("opencode", "stopped")},
			Sessions: []feed.Session{{ID: "a"}, {ID: "b"}, {ID: "c"}},
			Requests: []feed.Request{{ID: "r"}, {ID: "q"}},
		}}, Labels{
			Title: "2", Tooltip: "Agent Beacon : 2 demandes en attente", Requests: "2 demandes en attente",
			Sessions: "3 sessions suivies", Sources: "Sources : claude-code en erreur, opencode arrêtée", Paused: true, Pause: PauseOff,
		}},
		{"alerte de quota", feed.Update{Connected: true, Snap: feed.Snapshot{
			QuotaAlert: &feed.QuotaAlert{Level: "critical", Text: "Claude · 7 jours : 96 %", Test: true},
		}}, Labels{
			Tooltip: "Agent Beacon : aucune demande en attente · quota Claude · 7 jours : 96 %", Requests: "Aucune demande en attente",
			Sessions: "Aucune session suivie", Sources: "Aucune source", Pause: PauseOn,
			Alert: "Quota : Claude · 7 jours : 96 % (données de test)", AlertLevel: "critical",
		}},
		{"niveau inconnu ignoré", feed.Update{Connected: true, Snap: feed.Snapshot{
			QuotaAlert: &feed.QuotaAlert{Level: "stale", Text: "x"},
		}}, Labels{
			Tooltip: "Agent Beacon : aucune demande en attente", Requests: "Aucune demande en attente",
			Sessions: "Aucune session suivie", Sources: "Aucune source", Pause: PauseOn,
		}},
	} {
		if got := For(c.in); got != c.want {
			t.Errorf("%s :\n obtenu  %+v\n attendu %+v", c.name, got, c.want)
		}
	}
}
