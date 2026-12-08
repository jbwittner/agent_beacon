// Package menu calcule ce que montre l'icône à partir de l'état du serveur :
// compteur à côté de l'icône, lignes du menu, bulle d'aide. Sans AppKit,
// pour être testé seul.
package menu

import (
	"fmt"
	"strings"

	"github.com/jbwittner/agent_beacon/menubar/internal/feed"
)

// Labels : le contenu de l'icône et de son menu.
type Labels struct {
	Title    string // à droite de l'icône : nombre de demandes en attente, vide sans demande
	Tooltip  string
	Requests string // ligne d'état des demandes
	Sessions string
	Sources  string
	Paused   bool // ligne « En pause » visible
}

// For : le contenu pour une mise à jour du flux.
func For(u feed.Update) Labels {
	if !u.Connected {
		return Labels{
			Tooltip:  "Agent Beacon : serveur injoignable",
			Requests: "Serveur injoignable",
			Sessions: "Nouvel essai en cours…",
		}
	}
	s := u.Snap
	n := len(s.Requests)
	l := Labels{
		Requests: count(n, "Aucune demande en attente", "demande en attente", "demandes en attente"),
		Sessions: count(len(s.Sessions), "Aucune session suivie", "session suivie", "sessions suivies"),
		Sources:  sources(s.Sources),
		Paused:   s.Paused,
	}
	if n > 0 {
		l.Title = fmt.Sprint(n)
	}
	l.Tooltip = "Agent Beacon : " + strings.ToLower(l.Requests[:1]) + l.Requests[1:]
	return l
}

func count(n int, none, one, many string) string {
	switch n {
	case 0:
		return none
	case 1:
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func sources(list []feed.Source) string {
	if len(list) == 0 {
		return "Aucune source"
	}
	parts := make([]string, len(list))
	for i, s := range list {
		parts[i] = s.Name + " " + s.Health.State
	}
	return "Sources : " + strings.Join(parts, ", ")
}
