package display

import (
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// Alert : le quota le plus proche de sa limite, pour l'icône de barre des
// menus (et tout client qui veut une seule alerte).
type Alert struct {
	Level    Level  `json:"level"`    // Warning ou Critical
	Provider string `json:"provider"` // « claude »
	Window   string `json:"window"`   // « seven_day »
	Percent  int    `json:"percent"`  // arrondi, comme à l'écran
	Text     string `json:"text"`     // « Claude · 7 jours : 96 % »
	Test     bool   `json:"test"`     // données de test
}

// QuotaAlert : la fenêtre la plus haute parmi celles au niveau Warning ou
// Critical (les mêmes niveaux qu'à l'écran : une mesure ancienne, absente ou
// dont la période est finie n'alerte pas) ; faux si aucune.
func QuotaAlert(quotas []core.Quota, now time.Time) (Alert, bool) {
	var best Alert
	found := false
	for _, q := range quotas {
		if q.Status != core.QuotaOK {
			continue
		}
		stale := IsStale(q, now)
		for _, w := range q.Windows {
			lv := WindowLevel(w, stale, now)
			if lv != Warning && lv != Critical {
				continue
			}
			p := Percent(w.Used)
			if found && p <= best.Percent {
				continue
			}
			found = true
			best = Alert{Level: lv, Provider: q.Provider, Window: w.Name, Percent: p, Test: q.Test,
				Text: ProviderName(q.Provider) + " · " + Caption(w.Name) + " : " + FormatPercent(w.Used)}
		}
	}
	return best, found
}
