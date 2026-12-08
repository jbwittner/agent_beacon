package web

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/ressources"
)

// État brut du cœur mis en forme pour la page. Les textes calculés (libellés
// d'état, durées relatives, priorités) viendront des règles d'affichage
// (S10), communes à la page et aux écrans ; d'ici là, la page montre les
// valeurs telles quelles, avec des heures et des secondes.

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
	core.Request
	Session    string // projet et titre de la session, sinon son identifiant
	Created    string
	RemainingS int // secondes avant le délai, jamais négatif
}

type sessionView struct {
	core.Session
	Started  string
	Duration string // depuis le début de la session
	Updated  string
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
		v.Server.Uptime = uptime(now.Sub(s.Info.Started))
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
	names := map[string]string{}
	for _, x := range snap.Sessions {
		sv := sessionView{Session: x, Started: clock(x.Started), Updated: clock(x.Updated)}
		if !x.Started.IsZero() {
			sv.Duration = uptime(now.Sub(x.Started))
		}
		v.Sessions = append(v.Sessions, sv)
		name := x.Project
		if x.Title != "" {
			if name != "" {
				name += " · "
			}
			name += x.Title
		}
		if name == "" {
			name = x.ID
		}
		names[x.ID] = name
	}
	for _, x := range snap.Sources {
		v.Sources = append(v.Sources, sourceView{SourceInfo: x, Since: clock(x.Health.Since)})
		v.Alert = v.Alert || x.Health.State == core.Error
	}
	for _, x := range snap.Requests {
		left := int(math.Ceil(x.Deadline.Sub(now).Seconds()))
		v.Requests = append(v.Requests, requestView{
			Request:    x,
			Session:    names[x.SessionID],
			Created:    clock(x.Created),
			RemainingS: max(left, 0),
		})
	}
	return v
}

// uptime : durée de marche à la minute (« moins d'une minute », « 12 min »,
// « 3 h 05 min », « 2 j 4 h »). Mise en forme provisoire, avant les règles
// d'affichage communes (S10).
func uptime(d time.Duration) string {
	m := int(d / time.Minute)
	switch {
	case m < 1:
		return "moins d'une minute"
	case m < 60:
		return fmt.Sprintf("%d min", m)
	case m < 24*60:
		return fmt.Sprintf("%d h %02d min", m/60, m%60)
	}
	return fmt.Sprintf("%d j %d h", m/(24*60), m%(24*60)/60)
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
