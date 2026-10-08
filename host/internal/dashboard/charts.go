package dashboard

import (
	"fmt"
	"math"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/feed"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/history"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

// Courbes du tableau de bord (GET /v1/history), tirées de l'historique des
// mesures. Comme pour le reste de la page, tout est calculé ici, textes
// compris ; la page trace.
const (
	// ClaudeRange, CopilotRange : période montrée, une fenêtre de 7 jours et
	// un mois de crédits.
	ClaudeRange  = 7 * 24 * time.Hour
	CopilotRange = 30 * 24 * time.Hour
	// MaxGap : au-delà, deux mesures ne sont pas reliées (PC éteint,
	// beacon-host arrêté) ; les mesures arrivent toutes les 10 min au plus,
	// 30 min après des refus (429).
	MaxGap = 45 * time.Minute
	// MaxPoints : points par courbe au plus ; au-delà, la plus haute valeur
	// de chaque intervalle est gardée (un pic ne disparaît jamais).
	MaxPoints = 600
)

// ChartsView : la section « Historique ».
type ChartsView struct {
	Note   string      `json:"note"` // « historique indisponible » ; vide : courbes
	Charts []ChartView `json:"charts"`
}

// ChartView : les courbes d'un fournisseur.
type ChartView struct {
	Provider string       `json:"provider"`
	Name     string       `json:"name"`  // « Claude »
	Range    string       `json:"range"` // « 7 derniers jours »
	From     int64        `json:"from"`  // ms Unix, bord gauche
	To       int64        `json:"to"`    // ms Unix, bord droit (maintenant)
	Max      float64      `json:"max"`   // haut de l'axe, en %, 100 au moins
	Ticks    []TickView   `json:"ticks"` // graduations du temps
	Series   []SeriesView `json:"series"`
	Note     string       `json:"note"` // « aucune mesure sur cette période » ; vide : des points
}

// TickView : une graduation du temps (minuit).
type TickView struct {
	At    int64  `json:"at"`
	Label string `json:"label"` // « mer. 08 », « 08/10 »
}

// SeriesView : une fenêtre de quota au fil du temps.
type SeriesView struct {
	Key      string        `json:"key"`     // five_hour, seven_day, month : couleur propre
	Caption  string        `json:"caption"` // « 5 h », « 7 jours », « crédits du mois »
	Segments [][]PointView `json:"segments"`
	Last     string        `json:"last"` // dernière valeur, « 62 % » ; vide : aucune
}

// PointView : une mesure d'une courbe.
type PointView struct {
	At    int64   `json:"t"`    // ms Unix
	Value float64 `json:"v"`    // part utilisée, en %
	Time  string  `json:"time"` // « mer. 08/10 14:32 »
	Text  string  `json:"text"` // « 62 % »
}

// HistorySource : les mesures gardées (history.History).
type HistorySource interface {
	Since(provider string, from time.Time) []history.Point
}

// BuildCharts : une carte de courbes par fournisseur actif, dans l'ordre
// des rapports. `h` nil : historique indisponible.
func BuildCharts(h HistorySource, reports []feed.Report, now time.Time) ChartsView {
	view := ChartsView{Charts: []ChartView{}}
	if h == nil {
		view.Note = "historique indisponible (voir le journal)"
		return view
	}
	for _, r := range reports {
		if r.Status == quota.Disabled {
			continue
		}
		view.Charts = append(view.Charts, buildChart(h, r.Provider, now))
	}
	return view
}

func buildChart(h HistorySource, provider string, now time.Time) ChartView {
	span, step, label := ClaudeRange, 1, "Mon 02"
	series := []struct{ key, caption string }{{history.FiveHour, "5 h"}, {history.SevenDay, "7 jours"}}
	if provider == quota.Copilot {
		span, step, label = CopilotRange, 5, "02/01"
		series = []struct{ key, caption string }{{history.Month, "crédits du mois"}}
	}
	from := now.Add(-span)
	chart := ChartView{
		Provider: provider, Name: providerName(provider),
		Range: fmt.Sprintf("%d derniers jours", int(span/(24*time.Hour))),
		From:  from.UnixMilli(), To: now.UnixMilli(), Max: 100,
		Ticks: ticks(from, now, step, label), Series: []SeriesView{},
	}
	points := h.Since(provider, from)
	if len(points) == 0 {
		chart.Note = "aucune mesure sur cette période"
	}
	for _, s := range series {
		view := SeriesView{Key: s.key, Caption: s.caption, Segments: [][]PointView{}}
		var segment []PointView
		for _, p := range downsample(points, s.key, from, now) {
			if len(segment) > 0 && p.gap {
				view.Segments = append(view.Segments, segment)
				segment = nil
			}
			percent := math.Round(p.used*1000) / 10
			text := fmt.Sprintf("%d %%", int(math.Round(p.used*100)))
			segment = append(segment, PointView{At: p.at.UnixMilli(), Value: percent,
				Time: frenchDate(p.at.In(now.Location()), "Mon 02/01 15:04"), Text: text})
			chart.Max = max(chart.Max, math.Ceil(percent/10)*10)
			view.Last = text
		}
		if len(segment) > 0 {
			view.Segments = append(view.Segments, segment)
		}
		chart.Series = append(chart.Series, view)
	}
	return chart
}

type sample struct {
	at   time.Time
	used float64
	gap  bool // trop loin de la mesure précédente : nouveau segment
}

// downsample : les valeurs de la fenêtre `key`, MaxPoints au plus ; de
// chaque intervalle, la plus haute. Les trous (plus de MaxGap entre deux
// mesures) sont repérés avant : les points gardés, plus espacés, restent
// reliés.
func downsample(points []history.Point, key string, from, to time.Time) []sample {
	var all []sample
	for _, p := range points {
		if v, ok := p.Windows[key]; ok {
			far := len(all) > 0 && p.At.Sub(all[len(all)-1].at) > MaxGap
			all = append(all, sample{p.At, v.Used, far})
		}
	}
	if len(all) <= MaxPoints {
		return all
	}
	width := to.Sub(from) / MaxPoints
	var out []sample
	bucket := -1
	for _, s := range all {
		b := int(s.at.Sub(from) / width)
		switch {
		case b != bucket || s.gap:
			out, bucket = append(out, s), b
		case s.used > out[len(out)-1].used:
			s.gap = out[len(out)-1].gap
			out[len(out)-1] = s
		}
	}
	return out
}

// ticks : minuits entre `from` et `to`, un tous les `step` jours en
// remontant depuis le dernier.
func ticks(from, to time.Time, step int, layout string) []TickView {
	y, m, d := to.Date()
	day := time.Date(y, m, d, 0, 0, 0, 0, to.Location())
	var out []TickView
	for ; !day.Before(from); day = day.AddDate(0, 0, -step) {
		out = append([]TickView{{At: day.UnixMilli(), Label: frenchDate(day, layout)}}, out...)
	}
	return out
}

var weekdays = [...]string{"dim.", "lun.", "mar.", "mer.", "jeu.", "ven.", "sam."}

// frenchDate : comme time.Format, « Mon » écrit en français (« mer. »).
func frenchDate(t time.Time, layout string) string {
	const mon = "Mon"
	for i := 0; i+len(mon) <= len(layout); i++ {
		if layout[i:i+len(mon)] == mon {
			return t.Format(layout[:i]) + weekdays[t.Weekday()] + frenchDate(t, layout[i+len(mon):])
		}
	}
	return t.Format(layout)
}
