package dashboard

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/config"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/feed"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/link"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/logtail"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/protocol"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

func rowsByLabel(rows []HealthRow) map[string]HealthRow {
	byLabel := map[string]HealthRow{}
	for _, r := range rows {
		byLabel[r.Label] = r
	}
	return byLabel
}

func TestHealth(t *testing.T) {
	cfg := config.Default()
	cfg.Notifications.Done = false
	info := HostInfo{
		Version: "v1.2.0-3-gabc1234", Started: t0.Add(-2*time.Hour - 5*time.Minute), Source: "quotas réels (Anthropic, GitHub)",
		Home: "/Users/moi", ClaudeSessions: "/Users/moi/.claude/sessions", OpenCode: "/Users/moi/.local/state/opencode/service.json", Config: cfg,
	}
	snap := &quota.Snapshot{Provider: quota.Claude, AcquiredAt: t0.Add(-3 * time.Minute)}
	reports := []feed.Report{
		{Provider: quota.Claude, Snapshot: snap, NextAt: t0.Add(7 * time.Minute), Error: "trop de requêtes (429)"},
		{Provider: quota.Copilot, Status: quota.Disabled, Error: "désactivé dans la configuration, aucune mesure"},
	}
	status := link.Status{Connected: true, Port: "/dev/cu.usbmodem1101", Board: "# pret (protocole 5, firmware 1a2b3c4d)", LastSentAt: t0.Add(-3 * time.Second), Acks: 1520}
	rows := rowsByLabel(buildHealth(info, reports, status, "service injoignable", t0))

	for label, want := range map[string]HealthRow{
		"beacon-host":        {"beacon-host", "v1.2.0-3-gabc1234 · démarré à 11:55 (il y a 2 h 05)", HealthOK},
		"Beacon":             {"Beacon", "/dev/cu.usbmodem1101 · protocole 5, firmware 1a2b3c4d · dernière ligne il y a 3 s · 1 520 accusés « # ok »", HealthOK},
		"Mesures Claude":     {"Mesures Claude", "dernière réussie à 13:57 · prochaine dans 7 min (14:07) · trop de requêtes (429)", HealthWarning},
		"Mesures Copilot":    {"Mesures Copilot", "désactivées (config.json)", HealthOff},
		"Agents Claude Code": {"Agents Claude Code", "suivis · ~/.claude/sessions", HealthOK},
		"Agents OpenCode":    {"Agents OpenCode", "service injoignable (comptés 0)", HealthWarning},
		"Notifications":      {"Notifications", "transmises : autorisation, question, échec · coupées : terminé", HealthOK},
	} {
		if rows[label] != want {
			t.Errorf("%s :\n %+v\nattendu\n %+v", label, rows[label], want)
		}
	}

	info.OpenCode, info.Version = "", ""
	rows = rowsByLabel(buildHealth(info, nil, link.Status{}, "", t0))
	if rows["Agents OpenCode"].Tone != HealthOff || rows["Beacon"].Value != "non branché" || strings.HasPrefix(rows["beacon-host"].Value, " ·") {
		t.Errorf("sans OpenCode ni carte : %+v", rows)
	}
}

func TestBoardVersion(t *testing.T) {
	for _, c := range []struct {
		board, firmware, want string
		tone                  string
	}{
		{"# pret (protocole 5, firmware 1a2b3c4d)", "1a2b3c4d", "pipe · protocole 5, firmware 1a2b3c4d (à jour) · 0 accusé « # ok »", HealthOK},
		{"# pret (protocole 5, firmware 1a2b3c4d)", "99999999", "pipe · protocole 5, firmware 1a2b3c4d, attendu 99999999 : ./dev.sh upload · 0 accusé « # ok »", HealthWarning},
		{"# pret (protocole 4, firmware 1a2b3c4d)", "1a2b3c4d", "pipe · protocole 4, attendu 5 : ./dev.sh upload · 0 accusé « # ok »", HealthWarning},
		{"# pret (protocole 5)", "1a2b3c4d", "pipe · protocole 5 · 0 accusé « # ok »", HealthOK}, // simulateur
		{"", "1a2b3c4d", "pipe · 0 accusé « # ok »", HealthOK},                                   // pas encore annoncé
	} {
		row := buildBoardHealth(link.Status{Connected: true, Port: "pipe", Board: c.board}, c.firmware, t0)
		if row.Value != c.want || row.Tone != c.tone {
			t.Errorf("%q, attendu %s :\n %q (%s)\nattendu\n %q (%s)", c.board, c.firmware, row.Value, row.Tone, c.want, c.tone)
		}
	}
}

func TestDisabledProviderCard(t *testing.T) {
	p := buildProvider(feed.Report{Provider: quota.Copilot, State: protocol.Unavailable, Status: quota.Disabled, Error: "désactivé"}, t0)
	if p.Status == nil || p.Status.Title != "Désactivé" || p.Error != "" {
		t.Errorf("carte : %+v", p)
	}
}

func TestConfigView(t *testing.T) {
	cfg := config.Default()
	cfg.Path = "/Users/moi/Library/Application Support/agent-beacon/config.json"
	view := buildConfig(HostInfo{Config: cfg, Home: "/Users/moi"})
	if view.File != "~/Library/Application Support/agent-beacon/config.json" || !strings.Contains(view.Note, "absent") || len(view.Settings) != len(cfg.Settings()) {
		t.Errorf("sans fichier : %+v", view)
	}
	cfg.Found = true
	if view := buildConfig(HostInfo{Config: cfg}); !strings.Contains(view.Note, "./dev.sh restart") {
		t.Errorf("avec fichier : %q", view.Note)
	}
}

func TestStateWithHostInfoAndLogs(t *testing.T) {
	s := newServer()
	s.Info = &HostInfo{Started: t0, Config: config.Default()}
	s.Logs = &logtail.Tail{}
	fmt.Fprintln(s.Logs, "beacon-host 2026/10/08 14:00:00 démarrage")
	var page Page
	if err := json.Unmarshal(get(s, "http://127.0.0.1:7342/v1/state").Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Health) == 0 || len(page.Config.Settings) == 0 || len(page.Logs) != 1 {
		t.Errorf("page : %+v", page)
	}
}
