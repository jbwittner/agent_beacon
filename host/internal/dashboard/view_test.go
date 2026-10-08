package dashboard

import (
	"testing"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/feed"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/link"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/protocol"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

var t0 = time.Date(2026, 10, 8, 14, 0, 0, 0, time.UTC)

func intp(n int) *int { return &n }

func claudeReport(snap *quota.Snapshot) feed.Report {
	return feed.Report{Provider: quota.Claude, State: protocol.Fresh, Snapshot: snap, NextAt: t0.Add(7 * time.Minute), Agents: intp(0)}
}

func TestClaudeWindows(t *testing.T) {
	snap := &quota.Snapshot{
		Provider:   quota.Claude,
		AcquiredAt: t0.Add(-3 * time.Minute),
		FiveHour:   &quota.Window{Used: 0.795, ResetsAt: t0.Add(2*time.Hour + 5*time.Minute)},
		SevenDay:   &quota.Window{Used: 0.35, ResetsAt: t0.Add(3*24*time.Hour + 4*time.Hour)},
	}
	p := buildProvider(claudeReport(snap), t0)
	if p.Name != "Claude" || p.Status != nil || p.Agents != "" || p.Test {
		t.Fatalf("carte : %+v", p)
	}
	want := []WindowView{
		{Key: "five_hour", Caption: "5 h · utilisé", Value: "80 %", Arc: 80, Tone: ToneWarning, Reset: "reset dans 2 h 05 · à 16:05"},
		{Key: "seven_day", Caption: "7 jours · utilisé", Value: "35 %", Arc: 35, Tone: ToneNormal, Reset: "reset dans 3 j 4 h · le 11/10 à 18:00"},
	}
	if len(p.Windows) != 2 || p.Windows[0] != want[0] || p.Windows[1] != want[1] {
		t.Errorf("fenêtres %+v\nattendu %+v", p.Windows, want)
	}
	if p.Footer != "Maj : 7 min" || p.Measured != "mesuré à 13:57" {
		t.Errorf("bas : %q, %q", p.Footer, p.Measured)
	}
}

func TestCopilotMonthWithCount(t *testing.T) {
	snap := &quota.Snapshot{
		Provider:   quota.Copilot,
		Test:       true,
		AcquiredAt: t0,
		Month:      &quota.Window{Used: 0.954, ResetsAt: t0.Add(23 * 24 * time.Hour), Count: &quota.Count{Used: 5724, Limit: 6000}},
	}
	p := buildProvider(feed.Report{Provider: quota.Copilot, State: protocol.Fresh, Snapshot: snap, Agents: intp(120)}, t0)
	w := p.Windows[0]
	if p.Name != "Copilot" || !p.Test || p.Agents != "99+" || len(p.Windows) != 1 {
		t.Fatalf("carte : %+v", p)
	}
	if w.Key != "month" || w.Value != "95 %" || w.Tone != ToneCritical || w.Count != "5 724 / 6 000" || w.Reset != "reset dans 23 j · le 31/10 à 14:00" {
		t.Errorf("mois : %+v", w)
	}
	if p.Footer != "" {
		t.Errorf("sans échéance (API de test), pas de bas : %q", p.Footer)
	}
}

func TestOldMeasureKeepsValuesGreyed(t *testing.T) {
	snap := &quota.Snapshot{
		Provider:   quota.Claude,
		AcquiredAt: t0.Add(-25 * time.Minute),
		FiveHour:   &quota.Window{Used: 0.97},
		SevenDay:   nil,
	}
	p := buildProvider(claudeReport(snap), t0)
	if w := p.Windows[0]; w.Value != "97 %" || w.Tone != ToneStale || w.Reset != "reset inconnu" {
		t.Errorf("5 h : %+v", w)
	}
	if w := p.Windows[1]; w.Value != "--" || w.Tone != ToneAbsent || w.Reset != "donnée absente" || w.Arc != 0 {
		t.Errorf("7 jours : %+v", w)
	}
	if p.Footer != "il y a 25 min · Maj : 7 min" {
		t.Errorf("bas : %q", p.Footer)
	}
}

func TestExpiredMeasureHasNoValues(t *testing.T) {
	snap := &quota.Snapshot{Provider: quota.Claude, AcquiredAt: t0.Add(-25 * time.Hour), FiveHour: &quota.Window{Used: 0.5}}
	r := claudeReport(snap)
	r.State, r.NextAt = protocol.Stale, time.Time{}
	p := buildProvider(r, t0)
	if w := p.Windows[0]; w.Value != "--" || w.Tone != ToneAbsent {
		t.Errorf("5 h : %+v", w)
	}
	if p.Footer != "mesuré il y a 1 j 1 h" || p.Measured != "mesuré le 07/10 à 13:00" {
		t.Errorf("bas : %q, %q", p.Footer, p.Measured)
	}
}

func TestPastResetHidesValue(t *testing.T) {
	snap := &quota.Snapshot{Provider: quota.Claude, AcquiredAt: t0, FiveHour: &quota.Window{Used: 0.9, ResetsAt: t0.Add(-time.Second)}}
	if w := buildProvider(claudeReport(snap), t0).Windows[0]; w.Value != "--" || w.Tone != ToneAbsent || w.Reset != "reset atteint" {
		t.Errorf("5 h : %+v", w)
	}
}

func TestStatusReplacesQuotas(t *testing.T) {
	tests := []struct {
		provider string
		status   quota.Status
		title    string
		detail   string
	}{
		{quota.Claude, quota.TokenExpired, "En veille", "Ouvre Claude Code"},
		{quota.Claude, quota.AuthRefused, "Accès Claude refusé", "Reconnecte Claude Code"},
		{quota.Claude, quota.NoCredentials, "Claude Code introuvable", "Connecte-toi à Claude Code"},
		{quota.Copilot, quota.AuthRefused, "Accès Copilot refusé", "Reconnecte OpenCode"},
		{quota.Copilot, quota.NoCredentials, "Copilot introuvable", "Connecte-toi dans OpenCode"},
		{quota.Copilot, quota.TokenExpired, "Quotas indisponibles", "Voir les logs de beacon-host"},
	}
	snap := &quota.Snapshot{Provider: quota.Claude, AcquiredAt: t0, FiveHour: &quota.Window{Used: 0.5}}
	for _, tt := range tests {
		r := feed.Report{Provider: tt.provider, State: protocol.Unavailable, Status: tt.status, Snapshot: snap, Error: "jeton expiré", Agents: intp(1)}
		p := buildProvider(r, t0)
		if p.Status == nil || p.Status.Title != tt.title || p.Status.Detail != tt.detail || len(p.Windows) != 0 || p.Error != "jeton expiré" || p.Agents != "1" {
			t.Errorf("%s %s : %+v %+v", tt.provider, tt.status, p, p.Status)
		}
	}
}

func TestWaitingForFirstMeasure(t *testing.T) {
	tests := []struct {
		next   time.Time
		detail string
	}{
		{time.Time{}, "Aucune mesure prévue"},
		{t0, "Mesure en cours"},
		{t0.Add(90 * time.Second), "Mesure dans 1 min"},
	}
	for _, tt := range tests {
		p := buildProvider(feed.Report{Provider: quota.Copilot, NextAt: tt.next, Error: "réseau coupé"}, t0)
		if p.Status == nil || p.Status.Title != "En attente de données" || p.Status.Detail != tt.detail || p.Error != "réseau coupé" {
			t.Errorf("échéance %s : %+v", tt.next, p.Status)
		}
	}
}

func TestLink(t *testing.T) {
	if l := buildLink(link.Status{}); l.Connected || l.Title != "Beacon non branché" {
		t.Errorf("débranché : %+v", l)
	}
	l := buildLink(link.Status{Connected: true, Port: "/dev/cu.usbmodem1101", Board: "# pret (protocole 5, firmware 1a2b3c4d)"})
	if !l.Connected || l.Title != "Beacon connecté" || l.Detail != "/dev/cu.usbmodem1101 · pret (protocole 5, firmware 1a2b3c4d)" {
		t.Errorf("branché : %+v", l)
	}
}

func TestDuration(t *testing.T) {
	tests := map[time.Duration]string{
		-time.Minute:                    "< 1 min",
		59 * time.Second:                "< 1 min",
		12*time.Minute + 59*time.Second: "12 min",
		2*time.Hour + 5*time.Minute:     "2 h 05",
		48 * time.Hour:                  "2 j",
		49 * time.Hour:                  "2 j 1 h",
	}
	for d, want := range tests {
		if got := Duration(d); got != want {
			t.Errorf("Duration(%s) = %q, attendu %q", d, got, want)
		}
	}
}

func TestThousands(t *testing.T) {
	for n, want := range map[int64]string{0: "0", 999: "999", 6000: "6 000", 12345678: "12 345 678", -1500: "-1 500"} {
		if got := thousands(n); got != want {
			t.Errorf("thousands(%d) = %q, attendu %q", n, got, want)
		}
	}
}
