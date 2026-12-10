package display

import (
	"reflect"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

func TestQuotaLines(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	reset := now.Add(time.Hour)
	fresh := now.Add(-time.Minute)
	win := func(name string, used float64) core.QuotaWindow {
		return core.QuotaWindow{Name: name, Known: true, Used: used, ResetAt: reset}
	}
	claude := core.Quota{Provider: "claude", Status: core.QuotaOK, MeasuredAt: fresh,
		Windows: []core.QuotaWindow{win(core.WindowFiveHour, 0.31), win(core.WindowSevenDay, 0.70)}}
	copilotWin := win(core.WindowMonth, 0.83)
	copilotWin.Count, copilotWin.Limit = 4980, 6000
	copilot := core.Quota{Provider: "copilot", Status: core.QuotaOK, MeasuredAt: fresh, Windows: []core.QuotaWindow{copilotWin}}

	cases := []struct {
		name   string
		quotas []core.Quota
		want   []QuotaLine
	}{
		{"rien", nil, []QuotaLine{}},
		{"trois fenêtres dans l'ordre", []core.Quota{copilot, claude}, []QuotaLine{
			{"claude", "Claude · Session 5 h : 31 %", Normal},
			{"claude", "Claude · 7 jours : 70 %", Normal},
			{"copilot", "⚠ Copilot · Crédits du mois : 83 % (4 980 / 6 000)", Warning},
		}},
		{"critique", []core.Quota{{Provider: "claude", Status: core.QuotaOK, MeasuredAt: fresh,
			Windows: []core.QuotaWindow{win(core.WindowSevenDay, 0.96)}}}, []QuotaLine{
			{"claude", "⚠ Claude · 7 jours : 96 %", Critical},
		}},
		{"périmé", []core.Quota{{Provider: "claude", Status: core.QuotaOK, MeasuredAt: now.Add(-time.Hour),
			Windows: []core.QuotaWindow{win(core.WindowSevenDay, 0.99)}}}, []QuotaLine{
			{"claude", "Claude · 7 jours : 99 % (périmé)", Stale},
		}},
		{"fenêtre absente", []core.Quota{{Provider: "claude", Status: core.QuotaOK, MeasuredAt: fresh,
			Windows: []core.QuotaWindow{{Name: core.WindowFiveHour}, win(core.WindowSevenDay, 0.1)}}}, []QuotaLine{
			{"claude", "Claude · Session 5 h : —", Absent},
			{"claude", "Claude · 7 jours : 10 %", Normal},
		}},
		{"période finie", []core.Quota{{Provider: "claude", Status: core.QuotaOK, MeasuredAt: fresh,
			Windows: []core.QuotaWindow{{Name: core.WindowFiveHour, Known: true, Used: 0.99, ResetAt: now.Add(-time.Minute)}}}}, []QuotaLine{
			{"claude", "Claude · Session 5 h : reset atteint", Expired},
		}},
		{"jeton expiré, mesure gardée", []core.Quota{{Provider: "claude", Status: core.QuotaTokenExpired, MeasuredAt: fresh, Windows: []core.QuotaWindow{win(core.WindowFiveHour, 0.31)}}}, []QuotaLine{
			{"claude", "Claude · Session 5 h : 31 %", Normal},
			{"claude", "Claude : jeton expiré, lance claude dans un terminal", Absent},
		}},
		{"jeton expiré sans mesure", []core.Quota{{Provider: "claude", Status: core.QuotaTokenExpired}}, []QuotaLine{
			{"claude", "Claude : jeton expiré, lance claude dans un terminal", Absent},
		}},
		{"accès refusé", []core.Quota{{Provider: "copilot", Status: core.QuotaAuthRefused}}, []QuotaLine{
			{"copilot", "Copilot : accès refusé, reconnecte opencode", Absent},
		}},
		{"accès Claude refusé", []core.Quota{{Provider: "claude", Status: core.QuotaAuthRefused}}, []QuotaLine{
			{"claude", "Claude : accès refusé, reconnecte Claude Code", Absent},
		}},
		{"identifiants introuvables", []core.Quota{{Provider: "claude", Status: core.QuotaNoCredentials}, {Provider: "copilot", Status: core.QuotaNoCredentials}}, []QuotaLine{
			{"claude", "Claude : identifiants introuvables, connecte-toi à Claude Code", Absent},
			{"copilot", "Copilot : identifiants introuvables, connecte-toi dans opencode", Absent},
		}},
		{"trousseau refusé", []core.Quota{{Provider: "claude", Status: core.QuotaKeychainDenied}}, []QuotaLine{
			{"claude", "Claude : accès au trousseau refusé, autorise agent-beacon sur le Mac", Absent},
		}},
		{"statut sans objet pour le fournisseur", []core.Quota{{Provider: "copilot", Status: core.QuotaTokenExpired}}, []QuotaLine{
			{"copilot", "Copilot : quotas indisponibles", Absent},
		}},
		{"indisponible", []core.Quota{{Provider: "claude", Status: core.QuotaUnavailable}}, []QuotaLine{
			{"claude", "Claude : quotas indisponibles", Absent},
		}},
		{"désactivé", []core.Quota{{Provider: "copilot", Status: core.QuotaDisabled}}, []QuotaLine{
			{"copilot", "Copilot : désactivé", Absent},
		}},
		{"test", []core.Quota{{Provider: "claude", Status: core.QuotaOK, Test: true, MeasuredAt: fresh,
			Windows: []core.QuotaWindow{win(core.WindowSevenDay, 0.5)}}}, []QuotaLine{
			{"claude", "Claude · 7 jours : 50 % (test)", Normal},
		}},
		{"autre fournisseur après Claude et Copilot", []core.Quota{
			{Provider: "openai", Status: core.QuotaOK, MeasuredAt: fresh, Windows: []core.QuotaWindow{win(core.WindowMonth, 0.2)}},
			copilot, {Provider: "claude", Status: core.QuotaDisabled}}, []QuotaLine{
			{"claude", "Claude : désactivé", Absent},
			{"copilot", "⚠ Copilot · Crédits du mois : 83 % (4 980 / 6 000)", Warning},
			{"openai", "OpenAI · Crédits du mois : 20 %", Normal},
		}},
	}
	for _, c := range cases {
		if got := QuotaLines(c.quotas, now); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s :\n obtenu  %+v\n attendu %+v", c.name, got, c.want)
		}
	}
}
