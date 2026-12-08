package web

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/display"
	"github.com/jbwittner/agent_beacon/server/internal/ressources"
)

// État du cœur mis en forme pour la page : les textes, durées, priorités et
// compteurs viennent des règles d'affichage (paquet display), les mêmes que
// sur les écrans ; la page n'ajoute que les heures (15:04:05) et quelques
// valeurs brutes utiles au suivi (identifiants, états).

type view struct {
	Tab      string // onglet affiché (page complète) ; vide pour les morceaux
	Version  string
	Server   serverView
	Updated  string // heure du rendu
	Alert    bool   // quelque chose à regarder dans l'onglet Statut (source en erreur, outil requis absent)
	Paused   bool
	Sources  []sourceView
	Requests []requestView
	Sessions []sessionView
	// Notices : la file montrée aux afficheurs, la plus urgente d'abord ;
	// More : « +N » derrière la première ; Dismissed : les acquittées.
	Notices   []noticeView
	More      string
	Dismissed []noticeView
	Agents    []agentView // pastille d'agents par fournisseur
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
	v := view{Version: s.Version, Updated: clock(now), Paused: snap.Paused}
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
		v.Requests = append(v.Requests, requestView{RequestView: x, Created: clock(x.Request.Created)})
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
