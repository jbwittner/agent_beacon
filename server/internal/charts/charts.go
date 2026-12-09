// Package charts : séries temporelles → `<svg>` complet, fonction pure sans
// dépendance (hors `internal/display` pour le format des pourcentages).
//
// Aucun attribut `style` (CSP) : tout est habillé par des classes CSS de la
// feuille de la page. Classes émises :
//
//   - graphe : l'élément <svg> ;
//   - titre-graphe : le titre en haut à gauche ;
//   - grille : lignes horizontales (tous les 20 %) ; graduation-x : traits
//     verticaux des graduations du temps ;
//   - etiquette-y, etiquette-x : textes des axes ;
//   - seuil-attention (80 %), seuil-critique (95 %) : lignes de seuil ;
//   - serie serie-<clé> : une courbe (un <path> par segment) ;
//     serie-point serie-<clé> : mesure isolée (cercle) ;
//   - legende-trait serie-<clé>, legende-texte : la légende ;
//   - aucune-mesure : le texte « aucune mesure sur cette période ».
//
// Graduations du temps, déduites de To - From et de `Loc` : un pas pris dans
// une liste fixe (10 min, 15 min, 30 min, 1 h, 3 h, 6 h, 12 h, 1 jour,
// 2 jours, 7 jours), le plus petit qui laisse au moins 66 px d'une graduation
// à l'autre (1 h : 10 min ; 3 h : 30 min ; 24 h : 3 h ; 48 h : 6 h ; 7 jours :
// 1 jour ; 35 jours : 7 jours), aligné sur l'horloge locale ; étiquettes
// « 14:00 » sous la journée (« mer. 03 » sur un minuit), « mer. 03 » par jour
// jusqu'à 7 jours, « 03/12 » au-delà.
package charts

import (
	"html"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/display"
)

const (
	// MaxGap : au-delà, deux mesures ne sont pas reliées (PC éteint, serveur arrêté).
	MaxGap = 45 * time.Minute
	// MaxPoints : points par courbe au plus ; de chaque intervalle, le plus haut est gardé.
	MaxPoints = 600
)

// Dessin : viewBox fixe 1200 × 340 (pleine largeur de la carte).
const (
	width, height = 1200, 340
	left, right   = 52.0, 1180.0
	top, bottom   = 36.0, 290.0
	minTickGap    = 112.0 // px entre deux graduations du temps : une étiquette (« mer. 03 », ~50 px) et un blanc
	noData        = "aucune mesure sur cette période"
)

// Point : une mesure, Value en % (62 = 62 %).
type Point struct {
	At    time.Time
	Value float64
}

// Series : une courbe. Key : five_hour, seven_day, month (classe « serie-<key> »).
type Series struct {
	Key     string
	Caption string
	Points  []Point
}

// Chart : un graphe.
type Chart struct {
	Title    string         // « 7 derniers jours »
	From, To time.Time      // To : maintenant arrondi à la minute (fait par l'appelant)
	Loc      *time.Location // horloge des graduations et des étiquettes ; nil : time.Local
	Series   []Series
}

var weekdays = [...]string{"dim.", "lun.", "mar.", "mer.", "jeu.", "ven.", "sam."}

type sample struct {
	at  time.Time
	v   float64
	gap bool // trop loin de la mesure précédente : nouveau segment
}

// SVG dessine le graphe.
func SVG(c Chart) string {
	loc := c.Loc
	if loc == nil {
		loc = time.Local
	}
	span := c.To.Sub(c.From)
	if span <= 0 {
		span = time.Second
	}

	// Points de chaque courbe, dans la période, trous repérés puis sous-échantillonnage.
	curves := make([][]sample, len(c.Series))
	peak := 100.0
	hasData := false
	for i, s := range c.Series {
		curves[i] = downsample(s.Points, c.From, c.To, span)
		for _, p := range curves[i] {
			peak = math.Max(peak, p.v)
			hasData = true
		}
	}
	axisMax := math.Ceil(peak/10) * 10

	x := func(t time.Time) float64 { return left + (right-left)*float64(t.Sub(c.From))/float64(span) }
	y := func(v float64) float64 { return bottom - (bottom-top)*v/axisMax }

	var b strings.Builder
	w := func(parts ...string) {
		for _, p := range parts {
			b.WriteString(p)
		}
	}
	esc := html.EscapeString

	w(`<svg class="graphe" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 `, itoa(width), " ", itoa(height),
		`" role="img" aria-label="`, esc(c.Title), `">`, "\n")
	w(`<text class="titre-graphe" x="`, num(left), `" y="20">`, esc(c.Title), "</text>\n")

	// Grille horizontale et étiquettes de l'axe vertical.
	step := 20.0
	if axisMax > 120 {
		step = 50
	}
	for v := 0.0; v <= axisMax; v += step {
		w(`<line class="grille" x1="`, num(left), `" y1="`, num(y(v)), `" x2="`, num(right), `" y2="`, num(y(v)), `"/>`, "\n")
		w(`<text class="etiquette-y" x="`, num(left-8), `" y="`, num(y(v)+4), `" text-anchor="end">`, itoa(int(v)), "</text>\n")
	}
	if axisMax != math.Floor(axisMax/step)*step {
		w(`<text class="etiquette-y" x="`, num(left-8), `" y="`, num(y(axisMax)+4), `" text-anchor="end">`, itoa(int(axisMax)), "</text>\n")
	}

	// Graduations du temps (minuits).
	for _, t := range ticks(c, loc) {
		px := x(t)
		w(`<line class="graduation-x" x1="`, num(px), `" y1="`, num(top), `" x2="`, num(px), `" y2="`, num(bottom), `"/>`, "\n")
		w(`<text class="etiquette-x" x="`, num(px), `" y="`, num(bottom+22), `" text-anchor="middle">`, esc(tickLabel(t, span, loc)), "</text>\n")
	}

	// Seuils.
	for _, th := range []struct {
		class string
		v     float64
	}{{"seuil-attention", 80}, {"seuil-critique", 95}} {
		w(`<line class="`, th.class, `" x1="`, num(left), `" y1="`, num(y(th.v)), `" x2="`, num(right), `" y2="`, num(y(th.v)), `"/>`, "\n")
	}

	if !hasData {
		w(`<text class="aucune-mesure" x="`, num((left+right)/2), `" y="`, num((top+bottom)/2), `" text-anchor="middle">`, noData, "</text>\n")
	}

	// Courbes : un <path> par segment, un cercle pour une mesure isolée.
	for i, s := range c.Series {
		class := "serie-" + esc(s.Key)
		title := "<title>" + esc(s.Caption) + "</title>"
		for _, seg := range segments(curves[i]) {
			if len(seg) == 1 {
				p := seg[0]
				w(`<circle class="serie-point `, class, `" cx="`, num(x(p.at)), `" cy="`, num(y(p.v)), `" r="2.5">`, title, "</circle>\n")
				continue
			}
			w(`<path class="serie `, class, `" fill="none" d="`)
			for j, p := range seg {
				if j == 0 {
					w("M")
				} else {
					w(" L")
				}
				w(num(x(p.at)), " ", num(y(p.v)))
			}
			w(`">`, title, "</path>\n")
		}
	}

	// Légende : trait + « légende · dernière valeur ».
	lx := left
	for i, s := range c.Series {
		text := s.Caption + " · "
		if n := len(curves[i]); n > 0 {
			text += display.FormatPercent(curves[i][n-1].v / 100)
		} else {
			text += "aucune mesure"
		}
		class := "serie-" + esc(s.Key)
		w(`<g class="legende"><title>`, esc(text), "</title>")
		w(`<line class="legende-trait `, class, `" x1="`, num(lx), `" y1="324" x2="`, num(lx+22), `" y2="324"/>`)
		w(`<text class="legende-texte" x="`, num(lx+28), `" y="329">`, esc(text), "</text></g>\n")
		lx += 28 + 7.8*float64(len([]rune(text))) + 20
	}
	w("</svg>\n")
	return b.String()
}

// downsample : mesures de la période, trous repérés avant (plus de MaxGap),
// puis au plus MaxPoints points en gardant le plus haut de chaque intervalle.
func downsample(points []Point, from, to time.Time, span time.Duration) []sample {
	var all []sample
	for _, p := range points {
		if p.At.Before(from) || p.At.After(to) {
			continue
		}
		far := len(all) > 0 && p.At.Sub(all[len(all)-1].at) > MaxGap
		all = append(all, sample{p.At, p.Value, far})
	}
	if len(all) <= MaxPoints {
		return all
	}
	// MaxPoints-1 intervalles + la dernière mesure réelle gardée à part : jamais plus de MaxPoints.
	bw := span / (MaxPoints - 1)
	if bw <= 0 {
		bw = 1
	}
	var out []sample
	bucket := -1
	for _, s := range all {
		bk := min(int(s.at.Sub(from)/bw), MaxPoints-2)
		switch {
		case bk != bucket || s.gap:
			out, bucket = append(out, s), bk
		case s.v > out[len(out)-1].v:
			s.gap = out[len(out)-1].gap
			out[len(out)-1] = s
		}
	}
	// La courbe finit sur la dernière mesure réelle (pas sur le maximum de son intervalle).
	if last := all[len(all)-1]; !out[len(out)-1].at.Equal(last.at) {
		out = append(out, last)
	}
	return out
}

func segments(all []sample) [][]sample {
	var out [][]sample
	for i, s := range all {
		if i == 0 || s.gap {
			out = append(out, nil)
		}
		out[len(out)-1] = append(out[len(out)-1], s)
	}
	return out
}

// tickSteps : pas possibles des graduations du temps, du plus fin au plus large.
var tickSteps = []time.Duration{
	10 * time.Minute, 15 * time.Minute, 30 * time.Minute,
	time.Hour, 3 * time.Hour, 6 * time.Hour, 12 * time.Hour,
	day, 2 * day, 7 * day,
}

const day = 24 * time.Hour

// tickStep : le plus petit pas qui laisse au moins minTickGap entre deux
// graduations sur une période de cette durée (le plus large au-delà).
func tickStep(span time.Duration) time.Duration {
	for _, s := range tickSteps {
		if (right-left)*float64(s)/float64(span) >= minTickGap {
			return s
		}
	}
	return tickSteps[len(tickSteps)-1]
}

// ticks : graduations dans [From, To], alignées sur l'horloge de loc. Pas
// d'un jour ou plus : un minuit sur N en remontant depuis le dernier ; sous
// le jour : les heures « rondes » du pas (14:00, 14:30…) depuis minuit,
// construites en heure locale (un changement d'heure ne les décale pas).
func ticks(c Chart, loc *time.Location) []time.Time {
	if !c.To.After(c.From) {
		return nil
	}
	step := tickStep(c.To.Sub(c.From))
	var out []time.Time
	if step >= day {
		y, m, d := c.To.In(loc).Date()
		for t := time.Date(y, m, d, 0, 0, 0, 0, loc); !t.Before(c.From); t = t.AddDate(0, 0, -int(step/day)) {
			out = append([]time.Time{t}, out...)
		}
		return out
	}
	y, m, d := c.From.In(loc).Date()
	for midnight := time.Date(y, m, d, 0, 0, 0, 0, loc); !midnight.After(c.To); midnight = midnight.AddDate(0, 0, 1) {
		dy, dm, dd := midnight.Date()
		for off := time.Duration(0); off < day; off += step {
			t := time.Date(dy, dm, dd, int(off/time.Hour), int(off%time.Hour/time.Minute), 0, 0, loc)
			if t.Before(c.From) || t.After(c.To) {
				continue
			}
			if n := len(out); n > 0 && !t.After(out[n-1]) {
				continue // heure répétée au passage à l'heure d'hiver
			}
			out = append(out, t)
		}
	}
	return out
}

// tickLabel : « 14:00 » sous la journée (le jour sur un minuit), « mer. 03 »
// par jour jusqu'à 7 jours, « 03/12 » au-delà.
func tickLabel(t time.Time, span time.Duration, loc *time.Location) string {
	t = t.In(loc)
	switch {
	case t.Hour() != 0 || t.Minute() != 0:
		return t.Format("15:04")
	case span > 7*day:
		return t.Format("02/01")
	}
	return weekdays[t.Weekday()] + t.Format(" 02")
}

func itoa(n int) string { return strconv.Itoa(n) }

// num : au plus une décimale.
func num(f float64) string {
	return strconv.FormatFloat(math.Round(f*10)/10, 'f', -1, 64)
}
