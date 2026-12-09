package menu

import (
	"errors"
	"fmt"
	"reflect"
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
			Sessions: "Aucune session suivie", Sources: "Aucune source", Displays: "Aucun afficheur relié", Pause: PauseOn,
		}},
		{"une", feed.Update{Connected: true, Snap: feed.Snapshot{
			Sources:  []feed.Source{source("demo", "ok")},
			Sessions: []feed.Session{{ID: "a"}},
			Requests: []feed.Request{{ID: "r"}},
		}}, Labels{
			Title: "1", Tooltip: "Agent Beacon : 1 demande en attente", Requests: "1 demande en attente",
			Sessions: "1 session suivie", Sources: "Sources : demo branchée", Displays: "Aucun afficheur relié", Pause: PauseOn,
		}},
		{"plusieurs, pause", feed.Update{Connected: true, Snap: feed.Snapshot{
			Paused:   true,
			Sources:  []feed.Source{source("claude-code", "error"), source("opencode", "stopped")},
			Sessions: []feed.Session{{ID: "a"}, {ID: "b"}, {ID: "c"}},
			Requests: []feed.Request{{ID: "r"}, {ID: "q"}},
		}}, Labels{
			Title: "2", Tooltip: "Agent Beacon : 2 demandes en attente", Requests: "2 demandes en attente",
			Sessions: "3 sessions suivies", Sources: "Sources : claude-code en erreur, opencode arrêtée", Displays: "Aucun afficheur relié", Paused: true, Pause: PauseOff,
		}},
		{"alerte de quota", feed.Update{Connected: true, Snap: feed.Snapshot{
			QuotaAlert: &feed.QuotaAlert{Level: "critical", Text: "Claude · 7 jours : 96 %", Test: true},
		}}, Labels{
			Tooltip: "Agent Beacon : aucune demande en attente · quota Claude · 7 jours : 96 %", Requests: "Aucune demande en attente",
			Sessions: "Aucune session suivie", Sources: "Aucune source", Displays: "Aucun afficheur relié", Pause: PauseOn,
			AlertLevel: "critical",
		}},
		{"niveau inconnu ignoré", feed.Update{Connected: true, Snap: feed.Snapshot{
			QuotaAlert: &feed.QuotaAlert{Level: "stale", Text: "x"},
		}}, Labels{
			Tooltip: "Agent Beacon : aucune demande en attente", Requests: "Aucune demande en attente",
			Sessions: "Aucune session suivie", Sources: "Aucune source", Displays: "Aucun afficheur relié", Pause: PauseOn,
		}},
	} {
		if got := For(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s :\n obtenu  %+v\n attendu %+v", c.name, got, c.want)
		}
	}
}

func TestQuotaMenu(t *testing.T) {
	lines := []feed.QuotaLine{
		{Provider: "claude", Text: "Claude · Session 5 h : 31 %", Level: "normal"},
		{Provider: "claude", Text: "Claude · 7 jours : 70 %", Level: "normal"},
		{Provider: "copilot", Text: "⚠ Copilot · Crédits du mois : 83 % (4 980 / 6 000)", Level: "warning"},
	}
	l := For(feed.Update{Connected: true, Snap: feed.Snapshot{
		QuotaLines: lines,
		QuotaAlert: &feed.QuotaAlert{Level: "warning", Text: "Copilot · Crédits du mois : 83 %"},
	}})
	want := []string{lines[0].Text, lines[1].Text, lines[2].Text}
	if !reflect.DeepEqual(l.Quotas, want) {
		t.Errorf("lignes : %q, attendu %q", l.Quotas, want)
	}
	if l.AlertLevel != "warning" {
		t.Errorf("couleur : %q", l.AlertLevel)
	}
	if l.Tooltip != "Agent Beacon : aucune demande en attente · quota Copilot · Crédits du mois : 83 %" {
		t.Errorf("bulle d'aide : %q", l.Tooltip)
	}

	var many []feed.QuotaLine
	for i := range 12 {
		many = append(many, feed.QuotaLine{Text: fmt.Sprint("ligne ", i)})
	}
	l = For(feed.Update{Connected: true, Snap: feed.Snapshot{QuotaLines: many}})
	if len(l.Quotas) != MaxQuotaLines || l.Quotas[MaxQuotaLines-1] != "ligne 7" {
		t.Errorf("plus de %d lignes : %q", MaxQuotaLines, l.Quotas)
	}

	if l := For(feed.Update{Err: errors.New("refusé")}); len(l.Quotas) != 0 {
		t.Errorf("serveur injoignable : %q", l.Quotas)
	}
	if l := For(feed.Update{Connected: true}); len(l.Quotas) != 0 {
		t.Errorf("sans quota : %q", l.Quotas)
	}
}

func TestDisplaysLine(t *testing.T) {
	d := func(name, state string) feed.Display { return feed.Display{ID: "id-" + name, Name: name, State: state} }
	for _, c := range []struct {
		name string
		list []feed.Display
		want string
	}{
		{"aucun", nil, "Aucun afficheur relié"},
		{"un", []feed.Display{d("Rond du bureau", "relié")}, "Afficheur : Rond du bureau relié"},
		{"deux", []feed.Display{d("A", "relié"), d("B", "relié")}, "Afficheurs : 2 reliés (A, B)"},
		{"libéré ou figé pas compté", []feed.Display{d("A", "libéré"), d("B", "relié"), d("C", "figé, nouvel essai à 10:00:00")}, "Afficheur : B relié"},
		{"seulement libérés", []feed.Display{d("A", "libéré")}, "Aucun afficheur relié"},
		{"sans nom : l'identifiant", []feed.Display{{ID: "rond-1", State: "relié"}}, "Afficheur : rond-1 relié"},
	} {
		got := For(feed.Update{Connected: true, Snap: feed.Snapshot{Displays: c.list}}).Displays
		if got != c.want {
			t.Errorf("%s : %q, attendu %q", c.name, got, c.want)
		}
	}
	// Serveur injoignable : la ligne est cachée (vide).
	if got := For(feed.Update{Err: errors.New("refusé")}).Displays; got != "" {
		t.Errorf("injoignable : %q", got)
	}
}
