package dashboard

import (
	"fmt"
	"strings"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/config"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/feed"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/link"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/protocol"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

// HostInfo : ce que beacon-host sait de lui-même, fixé au démarrage.
type HostInfo struct {
	Version        string    // git describe ; vide : inconnue
	Firmware       string    // empreinte du firmware compilé avec ce programme ; vide : inconnue
	Started        time.Time // lancement
	Source         string    // « quotas réels », « API de test http://… »
	ClaudeSessions string    // dossier des sessions Claude Code suivi ; vide : non suivi
	OpenCode       string    // fichier du service OpenCode ; vide : non suivi
	Home           string    // dossier personnel, écrit « ~ » dans les chemins ; vide : chemins entiers
	Config         config.Config
}

// Tons d'une ligne de santé.
const (
	HealthOK      = "ok"
	HealthWarning = "warning"
	HealthOff     = "off"
)

// HealthRow : une ligne de la section « Santé ».
type HealthRow struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Tone  string `json:"tone"` // HealthOK, HealthWarning, HealthOff ; vide : neutre
}

// ConfigView : la configuration effective.
type ConfigView struct {
	File     string           `json:"file"`
	Note     string           `json:"note"` // « fichier absent : valeurs par défaut »…
	Settings []config.Setting `json:"settings"`
}

// buildHealth : état de beacon-host, de la liaison, des mesures et des
// relevés d'agents, une ligne chacun.
func buildHealth(info HostInfo, reports []feed.Report, status link.Status, agentsErr string, now time.Time) []HealthRow {
	host := "démarré " + clock(info.Started, now) + " (il y a " + Duration(now.Sub(info.Started)) + ")"
	if info.Version != "" {
		host = info.Version + " · " + host
	}
	rows := []HealthRow{
		{Label: "beacon-host", Value: host, Tone: HealthOK},
		{Label: "Source", Value: info.Source},
		buildBoardHealth(status, info.Firmware, now),
	}
	for _, r := range reports {
		rows = append(rows, buildMeasureHealth(r, now))
	}
	claude := HealthRow{Label: "Agents Claude Code", Value: "non suivis (config.json)", Tone: HealthOff}
	if info.ClaudeSessions != "" {
		claude = HealthRow{Label: "Agents Claude Code", Value: "suivis · " + info.short(info.ClaudeSessions), Tone: HealthOK}
	}
	openCode := HealthRow{Label: "Agents OpenCode", Value: "non suivis (config.json)", Tone: HealthOff}
	switch {
	case info.OpenCode == "":
	case agentsErr != "":
		openCode = HealthRow{Label: "Agents OpenCode", Value: agentsErr + " (comptés 0)", Tone: HealthWarning}
	default:
		openCode = HealthRow{Label: "Agents OpenCode", Value: "suivis · " + info.short(info.OpenCode), Tone: HealthOK}
	}
	rows = append(rows, claude, openCode, notificationsHealth(info.Config.Notifications))
	return rows
}

// buildBoardHealth : port, version annoncée par la carte (comparée à celle
// compilée avec beacon-host, `firmware`), dernière émission.
func buildBoardHealth(status link.Status, firmware string, now time.Time) HealthRow {
	row := HealthRow{Label: "Beacon", Value: "non branché", Tone: HealthWarning}
	if !status.Connected {
		return row
	}
	row.Tone = HealthOK
	parts := []string{status.Port}
	if ready, ok := link.ParseReady(status.Board); ok {
		version, upToDate := boardVersion(ready, firmware)
		parts = append(parts, version)
		if !upToDate {
			row.Tone = HealthWarning
		}
	}
	if !status.LastSentAt.IsZero() {
		parts = append(parts, "dernière ligne il y a "+shortDuration(now.Sub(status.LastSentAt)))
	}
	parts = append(parts, plural(status.Acks, "accusé", "accusés")+" « # ok »")
	row.Value = strings.Join(parts, " · ")
	return row
}

// boardVersion : « protocole 5, firmware 1a2b3c4d (à jour) » ; faux quand
// la carte ne parle pas le protocole de beacon-host ou ne tourne pas le
// firmware compilé avec lui.
func boardVersion(ready link.Ready, firmware string) (string, bool) {
	if ready.Protocol != protocol.Version {
		return fmt.Sprintf("protocole %d, attendu %d : ./dev.sh upload", ready.Protocol, protocol.Version), false
	}
	text := fmt.Sprintf("protocole %d", ready.Protocol)
	switch {
	case ready.Firmware == "":
		return text, true
	case firmware == "":
		return text + ", firmware " + ready.Firmware, true
	case ready.Firmware != firmware:
		return text + ", firmware " + ready.Firmware + ", attendu " + firmware + " : ./dev.sh upload", false
	}
	return text + ", firmware " + ready.Firmware + " (à jour)", true
}

// buildMeasureHealth : dernière mesure réussie, prochaine, dernière erreur.
func buildMeasureHealth(r feed.Report, now time.Time) HealthRow {
	row := HealthRow{Label: "Mesures " + providerName(r.Provider)}
	if r.Status == quota.Disabled {
		row.Value, row.Tone = "désactivées (config.json)", HealthOff
		return row
	}
	var parts []string
	if r.Snapshot != nil {
		parts = append(parts, "dernière réussie "+clock(r.Snapshot.AcquiredAt, now))
	} else {
		parts = append(parts, "aucune réussie")
	}
	switch {
	case r.NextAt.IsZero():
	case !now.Before(r.NextAt):
		parts = append(parts, "prochaine : en cours")
	default:
		parts = append(parts, "prochaine dans "+Duration(r.NextAt.Sub(now))+" ("+r.NextAt.In(now.Location()).Format("15:04")+")")
	}
	row.Tone = HealthOK
	if r.Error != "" {
		parts = append(parts, r.Error)
		row.Tone = HealthWarning
	}
	row.Value = strings.Join(parts, " · ")
	return row
}

// notificationsHealth : sortes de notifications transmises au Beacon.
func notificationsHealth(n config.Notifications) HealthRow {
	var on, off []string
	for _, k := range []struct {
		name    string
		enabled bool
	}{{"autorisation", n.Permission}, {"question", n.Question}, {"échec", n.Failed}, {"terminé", n.Done}} {
		if k.enabled {
			on = append(on, k.name)
		} else {
			off = append(off, k.name)
		}
	}
	row := HealthRow{Label: "Notifications", Tone: HealthOK}
	switch {
	case len(off) == 0:
		row.Value = "toutes transmises"
	case len(on) == 0:
		row.Value, row.Tone = "aucune transmise (config.json)", HealthOff
	default:
		row.Value = "transmises : " + strings.Join(on, ", ") + " · coupées : " + strings.Join(off, ", ")
	}
	return row
}

// short : « ~/.claude/sessions » plutôt que le chemin entier.
func (info HostInfo) short(path string) string {
	if info.Home != "" && strings.HasPrefix(path, info.Home+"/") {
		return "~" + path[len(info.Home):]
	}
	return path
}

func buildConfig(info HostInfo) ConfigView {
	c := info.Config
	view := ConfigView{File: info.short(c.Path), Settings: c.Settings()}
	switch {
	case c.Path == "":
	case c.Found:
		view.Note = "lu au démarrage ; une modification demande de relancer beacon-host (./dev.sh restart)"
	default:
		view.Note = "fichier absent : valeurs par défaut et options"
	}
	return view
}

// shortDuration : à la seconde sous la minute (« 3 s »), sinon comme Duration.
func shortDuration(d time.Duration) string {
	if d >= 0 && d < time.Minute {
		return fmt.Sprintf("%d s", int(d/time.Second))
	}
	return Duration(d)
}

func plural(n int, one, many string) string {
	if n <= 1 {
		return fmt.Sprint(n) + " " + one
	}
	return thousands(int64(n)) + " " + many
}
