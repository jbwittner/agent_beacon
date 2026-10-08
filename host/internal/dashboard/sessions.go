package dashboard

import (
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/agents"
)

// SessionsView : la section « Sessions », sessions d'agents vues au dernier
// relevé, la plus urgente d'abord.
type SessionsView struct {
	Note string        `json:"note"` // « non suivies (config.json) », « aucune session » ; vide : liste
	List []SessionView `json:"list"`
}

// SessionView : une ligne de la section « Sessions ».
type SessionView struct {
	Tool     string `json:"tool"`     // « Claude Code », « OpenCode »
	Provider string `json:"provider"` // écran du Beacon : « Claude », « Copilot »
	Project  string `json:"project"`  // vide : inconnu
	Name     string `json:"name"`     // « sans nom » si la session n'en a pas
	State    string `json:"state"`    // agents.SessionPermission… : couleur de la pastille
	Label    string `json:"label"`    // « autorisation demandée »
	Since    string `json:"since"`    // « depuis 12 min », « il y a 3 min »
}

// sessionLabels : mêmes mots que les notifications du Beacon pour les
// quatre sortes qu'il affiche.
var sessionLabels = map[string]string{
	agents.SessionPermission: "autorisation demandée",
	agents.SessionQuestion:   "question posée",
	agents.SessionFailed:     "échec",
	agents.SessionDone:       "terminé",
	agents.SessionBusy:       "travaille",
	agents.SessionIdle:       "au repos",
}

// buildSessions : `tracked` faux quand aucun outil n'est suivi.
func buildSessions(sessions []agents.Session, tracked bool, now time.Time) SessionsView {
	view := SessionsView{List: []SessionView{}}
	switch {
	case !tracked:
		view.Note = "non suivies (config.json)"
		return view
	case len(sessions) == 0:
		view.Note = "aucune session ouverte"
		return view
	}
	for _, s := range sessions {
		row := SessionView{
			Tool: s.Tool, Provider: providerName(s.Provider), Project: s.Project, Name: s.Name,
			State: s.State, Label: sessionLabels[s.State],
		}
		if row.Name == "" {
			row.Name = "sans nom"
		}
		// Une fin se date ; un état en cours dure.
		if s.State == agents.SessionDone || s.State == agents.SessionFailed {
			row.Since = "il y a " + Duration(now.Sub(s.Since))
		} else {
			row.Since = "depuis " + Duration(now.Sub(s.Since))
		}
		view.List = append(view.List, row)
	}
	return view
}
