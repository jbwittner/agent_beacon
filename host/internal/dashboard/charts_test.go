package dashboard

import (
	"encoding/json"
	"testing"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/feed"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/history"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

// fakeHistory : mesures en mémoire, filtrées comme history.History.
type fakeHistory []history.Point

func (f fakeHistory) Since(provider string, from time.Time) []history.Point {
	var out []history.Point
	for _, p := range f {
		if p.Provider == provider && !p.At.Before(from) {
			out = append(out, p)
		}
	}
	return out
}

func claudePoint(at time.Time, fiveHour, sevenDay float64) history.Point {
	return history.Point{At: at, Provider: quota.Claude, Windows: map[string]history.Value{
		history.FiveHour: {Used: fiveHour}, history.SevenDay: {Used: sevenDay}}}
}

func TestCharts(t *testing.T) {
	h := fakeHistory{
		claudePoint(t0.Add(-8*24*time.Hour), 0.9, 0.9), // hors période
		claudePoint(t0.Add(-3*time.Hour), 0.10, 0.40),
		claudePoint(t0.Add(-170*time.Minute), 0.20, 0.41),
		claudePoint(t0.Add(-time.Hour), 1.084, 0.45), // après un trou : nouveau segment
	}
	reports := []feed.Report{{Provider: quota.Claude}, {Provider: quota.Copilot}, {Provider: "autre", Status: quota.Disabled}}
	view := BuildCharts(h, reports, t0)
	if view.Note != "" || len(view.Charts) != 2 {
		t.Fatalf("vue : %+v", view)
	}
	claude := view.Charts[0]
	if claude.Name != "Claude" || claude.Range != "7 derniers jours" || claude.To != t0.UnixMilli() || claude.Max != 110 {
		t.Errorf("Claude : %+v", claude)
	}
	if len(claude.Ticks) != 7 || claude.Ticks[6].Label != "jeu. 08" || claude.Ticks[0].Label != "ven. 02" {
		t.Errorf("graduations : %+v", claude.Ticks)
	}
	five := claude.Series[0]
	if five.Key != history.FiveHour || len(five.Segments) != 2 || len(five.Segments[0]) != 2 || five.Last != "108 %" {
		t.Fatalf("5 h : %+v", five)
	}
	if p := five.Segments[1][0]; p.Value != 108.4 || p.Time != "jeu. 08/10 13:00" || p.Text != "108 %" {
		t.Errorf("point : %+v", p)
	}
	copilot := view.Charts[1]
	if copilot.Range != "30 derniers jours" || copilot.Note == "" || len(copilot.Series) != 1 || copilot.Series[0].Caption != "crédits du mois" {
		t.Errorf("Copilot : %+v", copilot)
	}
	if len(copilot.Ticks) != 6 || copilot.Ticks[5].Label != "08/10" || copilot.Ticks[4].Label != "03/10" {
		t.Errorf("graduations Copilot : %+v", copilot.Ticks)
	}

	if view := BuildCharts(nil, reports, t0); view.Note == "" || view.Charts == nil {
		t.Errorf("sans historique : %+v", view)
	}
}

func TestChartsKeepPeaksWhenDownsampling(t *testing.T) {
	var h fakeHistory
	for i := range 3 * MaxPoints {
		used := 0.1
		if i == 1001 {
			used = 0.97 // un pic isolé
		}
		h = append(h, claudePoint(t0.Add(-ClaudeRange+time.Duration(i)*ClaudeRange/(3*MaxPoints)), used, 0.5))
	}
	chart := BuildCharts(h, []feed.Report{{Provider: quota.Claude}}, t0).Charts[0]
	n, peak := 0, 0.0
	for _, seg := range chart.Series[0].Segments {
		n += len(seg)
		for _, p := range seg {
			peak = max(peak, p.Value)
		}
	}
	if n > MaxPoints || peak != 97 {
		t.Errorf("%d points, pic %g", n, peak)
	}
}

func TestHistoryEndpoint(t *testing.T) {
	s := newServer()
	s.History = fakeHistory{claudePoint(t0.Add(-time.Hour), 0.5, 0.5)}
	rec := get(s, "http://127.0.0.1:7342/v1/history")
	var view ChartsView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%v : %s", err, rec.Body.String())
	}
	// Avant le premier relevé, aucun fournisseur connu : aucune courbe.
	if view.Charts == nil || len(view.Charts) != 0 {
		t.Errorf("vue : %+v", view)
	}
}

// Mesures toutes les 30 min sur 30 jours : réduites à MaxPoints, plus
// espacées que MaxGap, elles restent une seule courbe.
func TestDownsampledPointsStayConnected(t *testing.T) {
	var h fakeHistory
	for at := t0.Add(-CopilotRange); at.Before(t0); at = at.Add(30 * time.Minute) {
		h = append(h, history.Point{At: at, Provider: quota.Copilot, Windows: map[string]history.Value{history.Month: {Used: 0.4}}})
	}
	chart := BuildCharts(h, []feed.Report{{Provider: quota.Copilot}}, t0).Charts[0]
	if n := len(chart.Series[0].Segments); n != 1 {
		t.Errorf("%d segments", n)
	}
}
