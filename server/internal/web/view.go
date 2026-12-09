package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/display"
	"github.com/jbwittner/agent_beacon/server/internal/protocol"
	"github.com/jbwittner/agent_beacon/server/internal/ressources"
)

// État du cœur mis en forme pour la page : les textes, durées, priorités et
// compteurs viennent des règles d'affichage (paquet display), les mêmes que
// sur les écrans ; la page n'ajoute que les heures (15:04:05) et quelques
// valeurs brutes utiles au suivi (identifiants, états).

type view struct {
	Tab string // onglet affiché (page complète) ; vide pour les morceaux
	// Token : jeton des actions, écrit dans la page complète seulement (vide
	// dans les morceaux poussés). Actions : boutons montrés ; HooksButton :
	// bouton des hooks de Claude Code montré.
	Token       string
	Actions     bool
	HooksButton bool
	Version     string
	Server      serverView
	Updated     string // heure du rendu
	Alert       bool   // quelque chose à regarder dans l'onglet Statut (source en erreur, outil requis absent)
	Paused      bool
	Sources     []sourceView
	Requests    []requestView
	Sessions    []sessionView
	// Notices : la file montrée aux afficheurs, la plus urgente d'abord ;
	// More : « +N » derrière la première ; Dismissed : les acquittées.
	Notices   []noticeView
	More      string
	Dismissed []noticeView
	Agents    []agentView // pastille d'agents par fournisseur
	// Displays : l'instantané que recevrait chaque écran connu (onglet
	// Afficheurs).
	Displays []displayView
}

type serverView struct {
	Info
	Started  string   // heure de démarrage
	Uptime   string   // durée de marche
	Usage    []string // consommation, une ligne par processus
	UsageErr string   // dernier relevé raté
	Hooks    *Check   // hooks de Claude Code dans settings.json ; nil : non montrés
}

type sourceView struct {
	core.SourceInfo
	Since string
}

type requestView struct {
	display.RequestView
	Created string
	MsgID   string // id du champ « message », stable d'un rendu à l'autre (hx-preserve)
	// DeadlineMS : délai du serveur en millisecondes Unix : la page décompte
	// seule les secondes restantes, sans renvoi du morceau.
	DeadlineMS int64
}

type sessionView struct {
	display.SessionView
	Started string
	Updated string
}

type noticeView struct {
	display.NoticeView
	Since string // heure d'apparition
}

// displayView : un écran connu et l'instantané du protocole qu'il recevrait.
type displayView struct {
	Model   string
	Name    string // « Écran rond »
	Caps    string // capacités, en clair
	Summary string // ce que porte l'instantané
	JSON    string // l'instantané, indenté
}

// agentView : agents actifs d'un fournisseur et le texte de sa pastille.
type agentView struct {
	Name  string
	Count int
	Badge string
}

func clock(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("15:04:05")
}

func (s *Server) view(snap core.Snapshot) view {
	now := s.now()
	v := view{Version: s.Version, Updated: clock(now), Paused: snap.Paused, Actions: s.PageToken != ""}
	v.HooksButton = v.Actions && s.HooksAction != nil
	v.Server = serverView{Info: s.Info, Started: clock(s.Info.Started)}
	for _, t := range s.Info.Tools {
		v.Alert = v.Alert || (!t.OK && !t.Optional)
	}
	if !s.Info.Started.IsZero() {
		v.Server.Uptime = display.FormatDuration(now.Sub(s.Info.Started))
	}
	if s.Hooks != nil {
		c := s.Hooks()
		v.Server.Hooks = &c
	}
	if s.Usage != nil {
		for _, st := range s.Usage.Stats() {
			v.Server.Usage = append(v.Server.Usage, usageLine(st))
		}
		if err := s.Usage.Err(); err != nil {
			v.Server.UsageErr = err.Error()
		}
	}
	for _, x := range snap.Sources {
		v.Sources = append(v.Sources, sourceView{SourceInfo: x, Since: clock(x.Health.Since)})
		v.Alert = v.Alert || x.Health.State == core.Error
	}

	a := display.Build(snap, now)
	for _, x := range a.Sessions {
		v.Sessions = append(v.Sessions, sessionView{SessionView: x, Started: clock(x.Session.Started), Updated: clock(x.Session.Updated)})
	}
	for _, x := range a.Requests {
		v.Requests = append(v.Requests, requestView{RequestView: x, Created: clock(x.Request.Created), MsgID: fieldID("message", x.ID), DeadlineMS: x.Request.Deadline.UnixMilli()})
	}
	for _, x := range a.Notices {
		v.Notices = append(v.Notices, noticeView{NoticeView: x, Since: clock(x.Notification.Since)})
	}
	for _, x := range a.Dismissed {
		v.Dismissed = append(v.Dismissed, noticeView{NoticeView: x, Since: clock(x.Notification.Since)})
	}
	v.More = a.More
	// Fournisseurs connus toujours montrés (pastille vide à zéro), puis les
	// autres qui ont des agents.
	providers := []string{"claude", "copilot"}
	for p := range a.Agents {
		if p != "claude" && p != "copilot" {
			providers = append(providers, p)
		}
	}
	slices.Sort(providers[2:])
	for _, p := range providers {
		v.Agents = append(v.Agents, agentView{Name: display.ProviderName(p), Count: a.Agents[p], Badge: display.Badge(a.Agents[p])})
	}
	v.Displays = s.displays(snap, now)
	return v
}

// usageLine : la consommation d'un processus sur la fenêtre, par exemple
// « serveur (pid 123) : 0,1 % CPU · 14,2 Mo en moyenne sur 5 min (pic 16,0 Mo,
// actuel 14,1 Mo) ».
func usageLine(st ressources.Stat) string {
	switch {
	case st.PID == 0:
		return st.Name + " : ne tourne pas"
	case !st.Running || st.Samples == 0:
		return fmt.Sprintf("%s (pid %d) : pas encore mesuré", st.Name, st.PID)
	case !st.HasCPU:
		return fmt.Sprintf("%s (pid %d) : %s, premier relevé (processeur au suivant)", st.Name, st.PID, megabytes(st.RSS))
	}
	return fmt.Sprintf("%s (pid %d) : %s CPU · %s en moyenne sur %s (pic %s, actuel %s)",
		st.Name, st.PID, percent(st.CPU), megabytes(st.RSSAvg), span(st.Span), megabytes(st.RSSPeak), megabytes(st.RSS))
}

// decimal : un chiffre après la virgule, à la française.
func decimal(f float64) string {
	return strings.Replace(fmt.Sprintf("%.1f", f), ".", ",", 1)
}

func percent(p float64) string {
	if p > 0 && p < 0.05 {
		return "moins de 0,1 %"
	}
	return decimal(p) + " %"
}

// megabytes : en Mo (2^20 octets).
func megabytes(b int64) string { return decimal(float64(b)/(1<<20)) + " Mo" }

// span : durée couverte par les relevés, à la minute (à la seconde en
// dessous d'une minute).
func span(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d s", int(d.Round(time.Second)/time.Second))
	}
	return fmt.Sprintf("%d min", int(d.Round(time.Minute)/time.Minute))
}

// displayModels : écrans connus, dans l'ordre de l'onglet Afficheurs.
var displayModels = []struct{ model, name string }{
	{protocol.ModelRound, "Écran rond"},
	{protocol.ModelCrowPanel, "CrowPanel 10.1\""},
}

// protocolInput : ce que le serveur sait, pour un instantané du protocole.
// Pas encore de quotas mesurés (étape 7) : ils sont montrés « en attente ».
func (s *Server) protocolInput(snap core.Snapshot, now time.Time) protocol.Input {
	return protocol.Input{Core: snap, Server: s.Version, Now: now}
}

func (s *Server) displays(snap core.Snapshot, now time.Time) []displayView {
	in := s.protocolInput(snap, now)
	var out []displayView
	for _, d := range displayModels {
		caps := protocol.Profiles[d.model]
		p := protocol.Preview(in, caps)
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false) // comme sur la liaison ; html/template échappe à l'affichage
		enc.SetIndent("", "  ")
		if err := enc.Encode(p); err != nil {
			continue
		}
		raw, _ := protocol.Encode(p)
		out = append(out, displayView{
			Model: d.model, Name: d.name, Caps: capsText(caps), JSON: buf.String(),
			Summary: fmt.Sprintf("Instantané : %d sessions (+%d), %d demandes (+%d), %d notifications (+%d), %s octets sur %s au plus.",
				len(p.Sessions), p.SessionsMore, len(p.Requests), p.RequestsMore, len(p.Notifications), p.NotificationsMore,
				display.Thousands(len(raw)), display.Thousands(protocol.MaxLine)),
		})
	}
	return out
}

// capsText : « répond aux permissions · 8 sessions · 4 demandes · 4
// notifications · sons · utf-8 ».
func capsText(c protocol.Capabilities) string {
	reply := "ne répond pas aux permissions"
	if c.CanReply {
		reply = "répond aux permissions"
	}
	parts := []string{reply, fmt.Sprintf("%d sessions", c.MaxSessions), fmt.Sprintf("%d demandes", c.MaxRequests), fmt.Sprintf("%d notifications", c.MaxNotifications)}
	if c.Sounds {
		parts = append(parts, "sons")
	}
	return strings.Join(append(parts, c.Charset), " · ")
}

// fieldID : un id HTML sûr et stable pour le champ prefix de l'objet id
// (« message-claude-code-toolu_01… »).
func fieldID(prefix, id string) string {
	var b strings.Builder
	b.WriteString(prefix)
	b.WriteByte('-')
	for _, r := range id {
		if r < 128 && (r == '_' || r == '-' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')) {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return b.String()
}
