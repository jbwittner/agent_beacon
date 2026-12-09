package web

import (
	"strings"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/quotas"
)

// Statut : le bilan de la reprise de beacon-host, lu au démarrage ; sans
// bilan, aucune ligne.
func TestStatusReprise(t *testing.T) {
	s, _, _ := quotaSetup(t)
	body := get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String()
	if strings.Contains(body, "Reprise de beacon-host") {
		t.Error("ligne de reprise sans témoin")
	}

	s.Reprise = &quotas.Reprise{At: t0.Add(-time.Hour),
		History: quotas.RepriseHistory{Read: 7000, Imported: 6011, Skipped: 18, Unreadable: 2},
		State:   map[string]string{"claude": quotas.StateTaken, "copilot": quotas.StateAbsent}}
	body = get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String()
	for _, want := range []string{"Reprise de beacon-host", ">09:00:00</time>", "6 011 mesures reprises", "Claude : repris", "Copilot : absent"} {
		if !strings.Contains(body, want) {
			t.Errorf("Statut sans %q", want)
		}
	}
}
