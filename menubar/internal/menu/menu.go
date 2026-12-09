// Package menu calcule ce que montre l'icône à partir de l'état du serveur :
// compteur à côté de l'icône, lignes du menu, bulle d'aide, couleur de
// l'alerte de quota. Sans AppKit, pour être testé seul. Les seuils des
// quotas ne sont pas recalculés ici : le serveur donne l'alerte toute prête.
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
	// Displays : ligne des afficheurs reliés (« Afficheur : Rond relié ») ; vide :
	// serveur injoignable, ligne cachée.
	Displays string
	Paused   bool // ligne « En pause » visible
	// Quotas : une ligne par fenêtre de quota, telle que le serveur l'a
	// écrite (au plus MaxQuotaLines) ; vide : la section est cachée.
	Quotas []string
	// AlertLevel : « warning » ou « critical », la couleur de l'icône (vide :
	// gabarit).
	AlertLevel string
	// Pause : libellé de l'entrée Pause (« Mettre en pause » ou
	// « Reprendre ») ; vide : entrée inactive (serveur injoignable).
	Pause string
}

// MaxQuotaLines : nombre d'entrées de quota du menu, créées une fois au
// démarrage (systray n'en retire pas) ; les lignes en trop sont ignorées.
const MaxQuotaLines = 8

// Libellés de l'entrée Pause.
const (
	PauseOn  = "Mettre en pause (aucune décision acceptée)"
	PauseOff = "Reprendre (accepter de nouveau les décisions)"
)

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
		Displays: displays(s.Displays),
		Paused:   s.Paused,
		Pause:    PauseOn,
	}
	if s.Paused {
		l.Pause = PauseOff
	}
	if n > 0 {
		l.Title = fmt.Sprint(n)
	}
	l.Tooltip = "Agent Beacon : " + strings.ToLower(l.Requests[:1]) + l.Requests[1:]
	for _, q := range s.QuotaLines[:min(len(s.QuotaLines), MaxQuotaLines)] {
		l.Quotas = append(l.Quotas, q.Text)
	}
	if a := s.QuotaAlert; a != nil && (a.Level == "warning" || a.Level == "critical") {
		l.AlertLevel = a.Level
		l.Tooltip += " · quota " + a.Text
	}
	return l
}

// StateLinked : l'état d'un écran relié dans /api/etat.
const StateLinked = "relié"

// displays : la ligne des afficheurs reliés, par nom (l'identifiant à défaut).
func displays(list []feed.Display) string {
	var names []string
	for _, d := range list {
		if d.State != StateLinked {
			continue
		}
		if d.Name == "" {
			d.Name = d.ID
		}
		names = append(names, d.Name)
	}
	switch len(names) {
	case 0:
		return "Aucun afficheur relié"
	case 1:
		return "Afficheur : " + names[0] + " relié"
	}
	return fmt.Sprintf("Afficheurs : %d reliés (%s)", len(names), strings.Join(names, ", "))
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

// stateLabel : l'état d'une source en français (comme la page).
func stateLabel(st string) string {
	switch st {
	case "ok":
		return "branchée"
	case "error":
		return "en erreur"
	case "starting":
		return "démarrage"
	case "stopped":
		return "arrêtée"
	}
	return st
}

func sources(list []feed.Source) string {
	if len(list) == 0 {
		return "Aucune source"
	}
	parts := make([]string, len(list))
	for i, s := range list {
		parts[i] = s.Name + " " + stateLabel(s.Health.State)
	}
	return "Sources : " + strings.Join(parts, ", ")
}
