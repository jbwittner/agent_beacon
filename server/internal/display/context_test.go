package display

import (
	"slices"
	"testing"
	"time"
)

func TestContextPercent(t *testing.T) {
	windows := map[string]int{"claude-": 200000, "claude-opus-5-5": 1000000}
	for _, c := range []struct {
		name          string
		tokens, limit int
		model         string
		windows       map[string]int
		want          int
	}{
		{"préfixe", 84846, 0, "claude-sonnet-5-5", windows, 42},
		{"plus long préfixe", 84846, 0, "claude-opus-5-5", windows, 8},
		{"taille de l'outil d'abord", 84846, 400000, "claude-sonnet-5-5", windows, 21},
		{"arrondi moitié vers le haut", 1000, 0, "x", map[string]int{"x": 8000}, 13},
		{"au-delà de 100 %", 250000, 0, "claude-haiku", windows, -1},
		{"100 % pile", 200000, 0, "claude-haiku", windows, 100},
		{"aucun token", 0, 0, "claude-haiku", windows, -1},
		{"modèle inconnu", 5000, 0, "gpt-6", windows, -1},
		{"modèle vide", 5000, 0, "", windows, -1},
		{"sans table", 5000, 0, "claude-haiku", nil, -1},
	} {
		if got := ContextPercent(c.tokens, c.limit, c.model, c.windows); got != c.want {
			t.Errorf("%s : %d, attendu %d", c.name, got, c.want)
		}
	}
	if got := ContextText(84846, 42); got != "84 846 tokens · 42 %" {
		t.Errorf("ContextText = %q", got)
	}
	if got := ContextText(84846, -1); got != "84 846 tokens" {
		t.Errorf("ContextText sans pourcentage = %q", got)
	}
	if got := ContextText(0, 42); got != "" {
		t.Errorf("ContextText sans tokens = %q", got)
	}
}

func TestHistory(t *testing.T) {
	now := time.Date(2026, 12, 10, 22, 0, 0, 0, time.UTC)
	step := func(i int) time.Time { return now.Add(-time.Duration(HistoryPoints-i) * HistoryStep) } // début de la case i
	samples := []Sample{
		{At: now.Add(-25 * time.Hour), Used: map[string]float64{"five_hour": 0.99}}, // trop vieux
		{At: step(0).Add(time.Minute), Used: map[string]float64{"five_hour": 0.10}},
		{At: step(0).Add(10 * time.Minute), Used: map[string]float64{"five_hour": 0.125}}, // la dernière de la case
		{At: step(5), Used: map[string]float64{"seven_day": 0.5}},                         // autre fenêtre
		{At: step(19).Add(time.Minute), Used: map[string]float64{"five_hour": 1.2}},
		{At: now, Used: map[string]float64{"five_hour": 0.3}}, // fin incluse, dernière case
	}
	got := History(samples, "five_hour", now)
	if len(got) != HistoryPoints {
		t.Fatalf("%d points", len(got))
	}
	want := slices.Repeat([]int{-1}, HistoryPoints)
	want[0], want[19] = 13, 30
	if !slices.Equal(got, want) {
		t.Errorf("History =\n%v\nattendu\n%v", got, want)
	}
	if got := History(nil, "five_hour", now); !slices.Equal(got, slices.Repeat([]int{-1}, HistoryPoints)) {
		t.Errorf("sans mesure : %v", got)
	}
	if HistoryPoints*HistoryStep != 24*time.Hour {
		t.Error("la courbe ne couvre pas 24 h")
	}
}

func TestClockSeconds(t *testing.T) {
	paris := time.FixedZone("Paris", 3600)
	if got := ClockSeconds(time.Date(2026, 12, 10, 21, 41, 7, 0, time.UTC).In(paris)); got != 81667 {
		t.Errorf("ClockSeconds = %d", got)
	}
}
