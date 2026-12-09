package quotas

import (
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// DemoOrigin : origine montrée pour les données de test (-demo).
const DemoOrigin = "données de test"

// demoStep : un point de test toutes les 10 min.
const demoStep = 10 * time.Minute

// Demo : l'historique de test de `-demo`, en mémoire seulement (jamais
// écrit, aucun identifiant lu, aucune requête). Ses fenêtres suivent les
// quotas de test de la source de démonstration : réinitialisation de la
// fenêtre 7 jours de Claude dans 3 j 4 h, de la session 5 h dans 2 h 15,
// des crédits Copilot (6 000) dans 12 jours.
type Demo struct {
	points map[string][]Point // par fournisseur, dans l'ordre des dates
}

// NewDemo : 7 jours de Claude (five_hour, seven_day) et 30 jours de Copilot
// (month), un point toutes les 10 min jusqu'à now. La consommation monte de
// 9 h à 19 h (heure locale) et retombe à chaque réinitialisation.
func NewDemo(now time.Time) *Demo {
	now = now.Round(0)
	d := &Demo{points: map[string][]Point{}}
	d.points[Claude] = demoClaude(now)
	d.points[Copilot] = demoCopilot(now)
	return d
}

// demoActive : heures « de travail » où la consommation monte.
func demoActive(t time.Time) bool {
	h := t.Local().Hour()
	return h >= 9 && h < 19
}

// demoWindow : la fenêtre de longueur `length` qui contient t, les fenêtres
// finissant à `end` - n × length. Rend sa fin et son rang (croissant).
func demoWindow(t, end time.Time, length time.Duration) (time.Time, int) {
	// Plus petit n tel que end + n × length > t.
	d := t.Sub(end)
	q := int(d / length) // tronqué vers zéro : ramené à la partie entière inférieure
	if d%length != 0 && d < 0 {
		q--
	}
	return end.Add(time.Duration(q+1) * length), q + 1
}

func demoClaude(now time.Time) []Point {
	weekEnd := now.Add(3*24*time.Hour + 4*time.Hour)
	fiveEnd := now.Add(2*time.Hour + 15*time.Minute)
	var out []Point
	var week, five float64 // heures actives depuis le début de chaque fenêtre
	var lastWeek, lastFive time.Time
	for t := now.Add(-7 * 24 * time.Hour).Truncate(demoStep); !t.After(now); t = t.Add(demoStep) {
		wEnd, _ := demoWindow(t, weekEnd, 7*24*time.Hour)
		fEnd, fIdx := demoWindow(t, fiveEnd, 5*time.Hour)
		if !wEnd.Equal(lastWeek) {
			week, lastWeek = 0, wEnd
		}
		if !fEnd.Equal(lastFive) {
			five, lastFive = 0, fEnd
		}
		if demoActive(t) {
			week += demoStep.Hours()
			five += demoStep.Hours()
		}
		// Rythme propre à chaque session de 5 h : certaines passent 80 %.
		k := ((fIdx % 5) + 5) % 5
		rate := 0.1 + 0.1*float64(k*3%5)/4
		out = append(out, Point{At: t.UTC(), Provider: Claude, Windows: map[string]Value{
			core.WindowFiveHour: {Used: min(five*rate, 1), ResetAt: fEnd.UTC()},
			core.WindowSevenDay: {Used: min(week*0.012, 1), ResetAt: wEnd.UTC()},
		}})
	}
	return out
}

func demoCopilot(now time.Time) []Point {
	const limit = 6000
	monthEnd := now.Add(12 * 24 * time.Hour)
	var out []Point
	var hours float64
	var last time.Time
	for t := now.Add(-30 * 24 * time.Hour).Truncate(demoStep); !t.After(now); t = t.Add(demoStep) {
		end, _ := demoWindow(t, monthEnd, 30*24*time.Hour)
		if !end.Equal(last) {
			hours, last = 0, end
		}
		if demoActive(t) {
			hours += demoStep.Hours()
		}
		count := int(hours * 13)
		out = append(out, Point{At: t.UTC(), Provider: Copilot, Windows: map[string]Value{
			core.WindowMonth: {Used: float64(count) / limit, ResetAt: end.UTC(), Count: count, Limit: limit},
		}})
	}
	return out
}

// demoIntervals : les intervalles par défaut de la configuration
// (quotas.<fournisseur>.interval_min), montrés pour les données de test.
var demoIntervals = map[string]time.Duration{Claude: defaultInterval, Copilot: 2 * time.Minute}

// Details : Claude puis Copilot, origine « données de test ».
func (d *Demo) Details() []Details {
	var out []Details
	for _, p := range providers {
		out = append(out, Details{Provider: p, Origin: DemoOrigin, Interval: demoIntervals[p], Enabled: true})
	}
	return out
}

// Since : les points de test de provider depuis from.
func (d *Demo) Since(provider string, from time.Time) []Point {
	var out []Point
	for _, p := range d.points[provider] {
		if !p.At.Before(from) {
			out = append(out, p)
		}
	}
	return out
}
