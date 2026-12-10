package display

import (
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

func TestQuotaAlert(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	reset := now.Add(time.Hour)
	win := func(name string, used float64) core.QuotaWindow {
		return core.QuotaWindow{Name: name, Known: true, Used: used, ResetAt: reset}
	}
	fresh := now.Add(-time.Minute)
	cases := []struct {
		name   string
		quotas []core.Quota
		want   string // texte ; vide : pas d'alerte
		level  Level
	}{
		{"rien", nil, "", ""},
		{"sous le seuil", []core.Quota{{Provider: "claude", Status: core.QuotaOK, MeasuredAt: fresh, Windows: []core.QuotaWindow{win(core.WindowFiveHour, 0.794)}}}, "", ""},
		{"arrondi à 80 %", []core.Quota{{Provider: "claude", Status: core.QuotaOK, MeasuredAt: fresh, Windows: []core.QuotaWindow{win(core.WindowFiveHour, 0.795)}}}, "Claude · Session 5 h : 80 %", Warning},
		{"la plus haute gagne", []core.Quota{
			{Provider: "claude", Status: core.QuotaOK, MeasuredAt: fresh, Windows: []core.QuotaWindow{win(core.WindowFiveHour, 0.85), win(core.WindowSevenDay, 0.6)}},
			{Provider: "copilot", Status: core.QuotaOK, MeasuredAt: fresh, Windows: []core.QuotaWindow{win(core.WindowMonth, 0.96)}},
		}, "Copilot · Crédits du mois : 96 %", Critical},
		{"mesure ancienne", []core.Quota{{Provider: "claude", Status: core.QuotaOK, MeasuredAt: now.Add(-time.Hour), Windows: []core.QuotaWindow{win(core.WindowFiveHour, 0.99)}}}, "", ""},
		{"période finie", []core.Quota{{Provider: "claude", Status: core.QuotaOK, MeasuredAt: fresh, Windows: []core.QuotaWindow{{Name: core.WindowFiveHour, Known: true, Used: 0.99, ResetAt: now.Add(-time.Minute)}}}}, "", ""},
		// Jeton de Claude expiré : la dernière mesure reste à l'écran, l'alerte la suit.
		{"jeton expiré, mesure gardée", []core.Quota{{Provider: "claude", Status: core.QuotaTokenExpired, MeasuredAt: fresh, Windows: []core.QuotaWindow{win(core.WindowFiveHour, 0.99)}}}, "Claude · Session 5 h : 99 %", Critical},
		{"statut illisible", []core.Quota{{Provider: "claude", Status: core.QuotaAuthRefused, MeasuredAt: fresh, Windows: []core.QuotaWindow{win(core.WindowFiveHour, 0.99)}}}, "", ""},
	}
	for _, c := range cases {
		a, ok := QuotaAlert(c.quotas, now)
		if ok != (c.want != "") || a.Text != c.want || a.Level != c.level {
			t.Errorf("%s : %+v %v, attendu %q %q", c.name, a, ok, c.want, c.level)
		}
	}
}
