package charts

import (
	"flag"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// update : go test ./internal/charts -update réécrit les fichiers de référence
var update = flag.Bool("update", false, "réécrire les fichiers de référence des graphes")

var (
	cet = time.FixedZone("CET", 3600)
	now = time.Date(2026, 12, 9, 14, 32, 0, 0, cet)
)

// série régulière : un point par `step` entre from et to, valeur donnée par f(i).
func regular(from, to time.Time, step time.Duration, f func(i int) float64) []Point {
	var out []Point
	for i, t := 0, from; !t.After(to); i, t = i+1, t.Add(step) {
		out = append(out, Point{At: t, Value: f(i)})
	}
	return out
}

func claude7j() Chart {
	from := now.Add(-7 * 24 * time.Hour)
	return Chart{
		Title: "7 derniers jours", From: from, To: now, Loc: cet,
		Series: []Series{
			{Key: "five_hour", Caption: "5 h", Points: regular(from, now, 10*time.Minute, func(i int) float64 {
				return math.Round(50 + 45*math.Sin(float64(i)/40))
			})},
			{Key: "seven_day", Caption: "7 jours", Points: regular(from, now, 10*time.Minute, func(i int) float64 {
				return math.Min(62, float64(i)/16)
			})},
		},
	}
}

func cases() map[string]Chart {
	from := now.Add(-7 * 24 * time.Hour)
	trou := Chart{Title: "7 derniers jours", From: from, To: now, Loc: cet,
		Series: []Series{{Key: "five_hour", Caption: "5 h", Points: append(
			regular(now.Add(-6*time.Hour), now.Add(-4*time.Hour), 10*time.Minute, func(i int) float64 { return float64(20 + i) }),
			regular(now.Add(-2*time.Hour), now, 10*time.Minute, func(i int) float64 { return float64(40 + i) })...)}}}

	picPoints := regular(from, now, 5*time.Minute+3*time.Second, func(i int) float64 { return float64(i % 40) })
	picPoints[1234].Value = 97
	pic := Chart{Title: "7 derniers jours", From: from, To: now, Loc: cet,
		Series: []Series{{Key: "five_hour", Caption: "5 h", Points: picPoints}}}

	one := func(v float64) Chart {
		return Chart{Title: "7 derniers jours", From: from, To: now, Loc: cet,
			Series: []Series{{Key: "five_hour", Caption: "5 h", Points: []Point{{At: now.Add(-3 * time.Hour), Value: v}}}}}
	}
	from35 := now.Add(-35 * 24 * time.Hour)
	claudeOver := func(title string, span time.Duration) Chart {
		c := claude7j()
		c.Title, c.From = title, now.Add(-span)
		return c
	}
	return map[string]Chart{
		"claude-7j":  claude7j(),
		"claude-24h": claudeOver("24 dernières heures", 24*time.Hour),
		"claude-1h":  claudeOver("Dernière heure", time.Hour),
		"trou":       trou,
		"pic":        pic,
		"vide": {Title: "7 derniers jours", From: from, To: now, Loc: cet,
			Series: []Series{{Key: "five_hour", Caption: "5 h"}, {Key: "seven_day", Caption: "7 jours"}}},
		"un-point": one(35),
		"zero":     one(0),
		"depassement": {Title: "7 derniers jours", From: from, To: now, Loc: cet,
			Series: []Series{{Key: "seven_day", Caption: "7 jours", Points: regular(from, now, 10*time.Minute, func(i int) float64 {
				return math.Min(112, float64(i)*0.12)
			})}}},
		"copilot-35j": {Title: "35 derniers jours", From: from35, To: now, Loc: cet,
			Series: []Series{{Key: "month", Caption: "crédits du mois", Points: regular(from35, now, 15*time.Minute, func(i int) float64 {
				return math.Mod(float64(i)/20, 100) // remise à zéro en cours de période
			})}}},
	}
}

func TestSVGGolden(t *testing.T) {
	for name, c := range cases() {
		t.Run(name, func(t *testing.T) {
			got := SVG(c)
			path := filepath.Join("testdata", name+".svg")
			if *update {
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Errorf("%s : diffère (go test ./internal/charts -update pour le réécrire)", path)
			}
		})
	}
}

func TestSVGStructure(t *testing.T) {
	cs := cases()
	if n := strings.Count(SVG(cs["trou"]), "<path"); n != 2 {
		t.Errorf("trou : %d <path>, attendu 2", n)
	}
	if !strings.Contains(SVG(cs["vide"]), "aucune mesure sur cette période") {
		t.Error("vide : texte d'absence de mesure manquant")
	}
	if !strings.Contains(SVG(cs["depassement"]), ">120<") {
		t.Error("depassement : axe à 120 attendu")
	}
	if !strings.Contains(SVG(cs["claude-7j"]), "mer. 09") {
		t.Error("claude-7j : graduation « mer. 09 » attendue")
	}
	if !strings.Contains(SVG(cs["copilot-35j"]), ">09/12<") {
		t.Error("copilot-35j : graduation « 09/12 » attendue")
	}
	if !strings.Contains(SVG(cs["un-point"]), "5 h · 35 %") {
		t.Error("un-point : légende « 5 h · 35 % » attendue")
	}
}

// Pas des graduations selon la durée, étiquettes, alignement sur l'horloge
// locale, et jamais deux étiquettes à moins de 112 px (minTickGap).
func TestTickSteps(t *testing.T) {
	for _, tc := range []struct {
		span     time.Duration
		step     time.Duration
		want     []string // étiquettes attendues
		unwanted []string
	}{
		{time.Hour, 10 * time.Minute, []string{"13:40", "14:10", "14:30"}, []string{"14:15"}},
		{3 * time.Hour, 30 * time.Minute, []string{"12:00", "13:30", "14:30"}, []string{"13:45", "12:15"}},
		{24 * time.Hour, 3 * time.Hour, []string{"15:00", "18:00", "mer. 09", "12:00"}, []string{"00:00", "16:00"}},
		{48 * time.Hour, 6 * time.Hour, []string{"18:00", "mar. 08", "06:00", "mer. 09", "12:00"}, []string{"15:00", "00:00"}},
		{7 * 24 * time.Hour, 24 * time.Hour, []string{"jeu. 03", "dim. 06", "mer. 09"}, []string{"12:00", "09/12"}},
		{35 * 24 * time.Hour, 7 * 24 * time.Hour, []string{"09/12", "02/12", "25/11", "18/11", "11/11"}, []string{"mer. 09", "04/11", "05/12"}},
	} {
		t.Run(tc.span.String(), func(t *testing.T) {
			if got := tickStep(tc.span); got != tc.step {
				t.Errorf("pas %v, attendu %v", got, tc.step)
			}
			c := Chart{Title: "t", From: now.Add(-tc.span), To: now, Loc: cet}
			for _, tk := range ticks(c, cet) {
				if tk.Before(c.From) || tk.After(c.To) {
					t.Errorf("graduation %v hors de la période", tk)
				}
				if tc.step < 24*time.Hour {
					if l := tk.In(cet); (time.Duration(l.Hour())*time.Hour+time.Duration(l.Minute())*time.Minute)%tc.step != 0 || l.Second() != 0 {
						t.Errorf("graduation %v non alignée sur %v", tk, tc.step)
					}
				}
			}
			s := SVG(c)
			labels, xs := xLabels(s)
			for _, w := range tc.want {
				if !slices.Contains(labels, w) {
					t.Errorf("étiquette %q absente : %v", w, labels)
				}
			}
			for _, u := range tc.unwanted {
				if slices.Contains(labels, u) {
					t.Errorf("étiquette %q inattendue : %v", u, labels)
				}
			}
			for i := 1; i < len(xs); i++ {
				if xs[i]-xs[i-1] < 112 {
					t.Errorf("étiquettes %q et %q à %.1f px", labels[i-1], labels[i], xs[i]-xs[i-1])
				}
			}
		})
	}
}

// Un minuit dans une vue de 24 h porte le jour, pas « 00:00 ».
func TestMidnightLabelInHours(t *testing.T) {
	s := SVG(cases()["claude-24h"])
	if !strings.Contains(s, ">mer. 09<") || strings.Contains(s, ">00:00<") {
		t.Error("claude-24h : minuit attendu « mer. 09 »")
	}
}

// xLabels : textes et abscisses des étiquettes du temps, dans l'ordre.
func xLabels(svg string) ([]string, []float64) {
	var labels []string
	var xs []float64
	for rest := svg; ; {
		i := strings.Index(rest, `<text class="etiquette-x" x="`)
		if i < 0 {
			return labels, xs
		}
		rest = rest[i+len(`<text class="etiquette-x" x="`):]
		x, _ := strconv.ParseFloat(rest[:strings.Index(rest, `"`)], 64)
		rest = rest[strings.Index(rest, ">")+1:]
		labels = append(labels, rest[:strings.Index(rest, "<")])
		xs = append(xs, x)
	}
}

// Le pic de 97 % survit au sous-échantillonnage, et la courbe garde au plus MaxPoints points.
func TestSVGPeakKept(t *testing.T) {
	c := cases()["pic"]
	s := SVG(c)
	// 97 % sur l'axe 0-100 (hauteur de tracé 254 px) : y = 36 + 254*(1-0,97) = 43,6
	if !strings.Contains(s, " 43.6") {
		t.Error("le pic à 97 % a disparu")
	}
	if n := countPoints(s); n > MaxPoints {
		t.Errorf("%d points, plus de %d", n, MaxPoints)
	}
	if n := countPoints(s); n < 100 {
		t.Errorf("%d points : sous-échantillonnage trop agressif", n)
	}
}

func countPoints(svg string) int {
	i := strings.Index(svg, `<path class="serie`)
	if i < 0 {
		return 0
	}
	j := strings.Index(svg[i:], `d="`)
	k := strings.Index(svg[i+j+3:], `"`)
	d := svg[i+j+3 : i+j+3+k]
	return strings.Count(d, "M") + strings.Count(d, "L")
}

func TestSVGEscapes(t *testing.T) {
	c := cases()["un-point"]
	c.Title = "<script>alert(1)</script>"
	c.Series[0].Caption = "<script>"
	s := SVG(c)
	if strings.Contains(s, "<script") {
		t.Error("<script non échappé")
	}
	if !strings.Contains(s, "&lt;script&gt;") {
		t.Error("&lt;script&gt; attendu")
	}
}

func TestSVGNoStyle(t *testing.T) {
	for name, c := range cases() {
		s := SVG(c)
		if strings.Contains(s, "style=") || strings.Contains(s, "<script") {
			t.Errorf("%s : style= ou <script dans la sortie", name)
		}
		if !strings.HasPrefix(s, "<svg ") || !strings.HasSuffix(s, "</svg>\n") {
			t.Errorf("%s : <svg> incomplet", name)
		}
	}
}

func TestSVGZeroLocUsesLocal(t *testing.T) {
	c := cases()["un-point"]
	c.Loc = nil
	if SVG(c) == "" {
		t.Fatal("sortie vide")
	}
}

// Chaque courbe a au plus MaxPoints points, même avec une mesure exactement sur To.
func TestSVGMaxPointsAtTo(t *testing.T) {
	for name, c := range cases() {
		for _, d := range pathData(SVG(c)) {
			if n := strings.Count(d, "M") + strings.Count(d, "L"); n > MaxPoints {
				t.Errorf("%s : %d points, plus de %d", name, n, MaxPoints)
			}
		}
	}
}

func pathData(svg string) []string {
	var out []string
	for rest := svg; ; {
		i := strings.Index(rest, `<path class="serie`)
		if i < 0 {
			return out
		}
		rest = rest[i:]
		j := strings.Index(rest, ` d="`)
		k := strings.Index(rest[j+4:], `"`)
		out = append(out, rest[j+4:j+4+k])
		rest = rest[j+4+k:]
	}
}

// Le dernier intervalle contient une valeur haute puis une basse : légende et courbe finissent sur la basse.
func TestSVGLastValueIsLatest(t *testing.T) {
	from := now.Add(-30 * 24 * time.Hour)
	pts := regular(from, now.Add(-time.Minute), time.Minute*10, func(i int) float64 { return 50 })
	pts = append(pts, Point{At: now.Add(-2 * time.Minute), Value: 98}, Point{At: now, Value: 0})
	s := SVG(Chart{Title: "t", From: from, To: now, Loc: cet, Series: []Series{{Key: "month", Caption: "m", Points: pts}}})
	if !strings.Contains(s, "m · 0 %") {
		t.Error("légende : 0 % attendu")
	}
	d := pathData(s)
	if len(d) != 1 || !strings.HasSuffix(d[0], " 290") {
		t.Errorf("la courbe doit finir à y=290 (0 pour cent) : %v", d)
	}
}

// To avant From : pas de boucle infinie.
func TestSVGInvertedRange(t *testing.T) {
	done := make(chan struct{})
	go func() {
		SVG(Chart{Title: "t", From: now, To: now.Add(-time.Hour), Loc: cet})
		SVG(Chart{Title: "t", From: now, To: now, Loc: cet})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("SVG ne rend pas la main")
	}
}
