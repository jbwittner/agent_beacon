package display

import (
	"strconv"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// Textes des notifications, des sessions et des demandes.
const (
	textJustNow = "à l'instant"
	textSince   = "depuis "
)

// NoticeTitle : titre d'une notification.
func NoticeTitle(k core.NoticeKind) string {
	switch k {
	case core.NoticePermission:
		return "Autorisation demandée"
	case core.NoticeQuestion:
		return "Question posée"
	case core.NoticeFailed:
		return "Échec"
	case core.NoticeDone:
		return "Terminé"
	}
	return string(k)
}

// waiting : la sorte attend l'utilisateur (le temps court « depuis »), par
// opposition à une fin (« il y a »).
func waiting(k core.NoticeKind) bool { return k == core.NoticePermission || k == core.NoticeQuestion }

// SinceText : « à l'instant » sous une minute, puis « depuis 3 min » pour
// ce qui attend, « il y a 5 min » pour une fin.
func SinceText(waitingKind bool, d time.Duration) string {
	switch {
	case d < time.Minute:
		return textJustNow
	case waitingKind:
		return textSince + FormatDuration(d)
	}
	return textAgo + FormatDuration(d)
}

// ToolName : nom de l'outil d'agent, pour les libellés.
func ToolName(tool string) string {
	switch tool {
	case "claude-code":
		return "Claude"
	case "opencode":
		return "opencode"
	}
	return tool
}

// OriginLabel : « Claude · Desktop », « Claude · Terminal », « opencode ».
func OriginLabel(s core.Session) string {
	name := ToolName(s.Tool)
	switch {
	case name == "":
		return s.Origin
	case s.Origin == "":
		return name
	}
	return name + " · " + s.Origin
}

// StateLabel : état d'une session.
func StateLabel(s core.State) string {
	switch s {
	case core.Running:
		return "Travaille"
	case core.Waiting:
		return "Attend une réponse"
	case core.Done:
		return "Au repos"
	case core.Failed:
		return "En échec"
	}
	return string(s)
}

// SessionName : « projet · titre », l'un ou l'autre s'il manque ; vide si
// les deux manquent.
func SessionName(s core.Session) string {
	switch {
	case s.Project == "":
		return s.Title
	case s.Title == "":
		return s.Project
	}
	return s.Project + " · " + s.Title
}

// SessionView : une session prête à afficher.
type SessionView struct {
	core.Session
	Name       string `json:"name"`        // « projet · titre »
	Label      string `json:"label"`       // « Claude · Desktop »
	StateLabel string `json:"state_label"` // « Travaille »…
	Context    string `json:"context"`     // « 84 846 tokens · 42 % »
	// ContextPercent : part du contexte utilisée ; -1 : inconnue.
	ContextPercent int    `json:"context_percent"`
	Duration       string `json:"duration"` // depuis le début : « 1 h 05 »
	DurationS      int    `json:"duration_s"`
}

// Session : la vue d'une session ; windows : tailles de contexte par
// préfixe de modèle (config context.windows), pour le pourcentage.
func Session(s core.Session, now time.Time, windows map[string]int) SessionView {
	pct := ContextPercent(s.ContextTokens, s.ContextLimit, s.Model, windows)
	v := SessionView{Session: s, Name: SessionName(s), Label: OriginLabel(s), StateLabel: StateLabel(s.State),
		Context: ContextText(s.ContextTokens, pct), ContextPercent: pct, DurationS: -1}
	if !s.Started.IsZero() {
		v.DurationS = seconds(now.Sub(s.Started))
		v.Duration = FormatDuration(now.Sub(s.Started))
	}
	return v
}

// RequestView : une demande prête à afficher.
type RequestView struct {
	core.Request
	Title      string `json:"title"`   // « Autorisation demandée », « Question posée »
	Session    string `json:"session"` // nom de la session, sinon son identifiant
	Label      string `json:"label"`   // outil et origine de la session
	SinceText  string `json:"since_text"`
	SinceS     int    `json:"since_s"`
	RemainingS int    `json:"remaining_s"` // avant le délai du serveur, jamais négatif
}

// NoticeView : une notification prête à afficher.
type NoticeView struct {
	core.Notification
	Title     string `json:"title"`    // « Autorisation demandée »…
	Session   string `json:"session"`  // nom de la session
	Label     string `json:"label"`    // « Claude · Desktop »
	Provider  string `json:"provider"` // fournisseur de la session (logo, page du rond)
	SinceText string `json:"since_text"`
	SinceS    int    `json:"since_s"`
}

// Activity : sessions, demandes et notifications prêtes à afficher, avec le
// compteur d'agents.
type Activity struct {
	Sessions []SessionView `json:"sessions"`
	Requests []RequestView `json:"requests"`
	// Notices : les notifications montrées aux afficheurs (acquittées
	// exclues), la plus urgente d'abord ; Dismissed : les acquittées, que la
	// page montre à part.
	Notices   []NoticeView `json:"notices"`
	Dismissed []NoticeView `json:"dismissed"`
	// More : « +2 », les notifications derrière la première ; vide s'il n'y
	// en a pas.
	More string `json:"more"`
	// Agents : agents actifs par fournisseur (voir Agents).
	Agents map[string]int `json:"agents"`
}

// Build : l'activité d'un instantané du cœur ; windows : voir Session.
func Build(snap core.Snapshot, now time.Time, windows map[string]int) Activity {
	a := Activity{Sessions: []SessionView{}, Requests: []RequestView{}, Notices: []NoticeView{}, Dismissed: []NoticeView{}, Agents: Agents(snap.Sessions)}
	sessions := map[string]core.Session{}
	for _, s := range snap.Sessions {
		sessions[s.ID] = s
		a.Sessions = append(a.Sessions, Session(s, now, windows))
	}
	name := func(id string) string {
		if n := SessionName(sessions[id]); n != "" {
			return n
		}
		return id
	}
	for _, r := range snap.Requests {
		kind := core.NoticePermission
		if r.Kind == core.Question {
			kind = core.NoticeQuestion
		}
		a.Requests = append(a.Requests, RequestView{
			Request: r, Title: NoticeTitle(kind), Session: name(r.SessionID), Label: OriginLabel(sessions[r.SessionID]),
			SinceText: SinceText(true, now.Sub(r.Created)), SinceS: seconds(now.Sub(r.Created)),
			RemainingS: seconds(r.Deadline.Sub(now) + time.Second - 1), // arrondi au-dessus
		})
	}
	for _, n := range snap.Notifications {
		s := sessions[n.SessionID]
		v := NoticeView{
			Notification: n, Title: NoticeTitle(n.Kind), Session: name(n.SessionID), Label: OriginLabel(s), Provider: s.Provider,
			SinceText: SinceText(waiting(n.Kind), now.Sub(n.Since)), SinceS: seconds(now.Sub(n.Since)),
		}
		if n.Dismissed {
			a.Dismissed = append(a.Dismissed, v)
		} else {
			a.Notices = append(a.Notices, v)
		}
	}
	a.More = More(len(a.Notices))
	return a
}

// More : « +N » pour les notifications derrière la première ; vide s'il n'y
// en a qu'une ou aucune.
func More(shown int) string {
	if shown < 2 {
		return ""
	}
	return "+" + strconv.Itoa(shown-1)
}

// Agents : agents actifs par fournisseur, pour la pastille de chaque page du
// rond : les sessions qui travaillent ou attendent une réponse (running,
// waiting). Les sessions au repos ne comptent pas : Claude Desktop garde un
// processus par session ouverte dans sa barre latérale, même inactive depuis
// des heures. Une session sans fournisseur ne compte pour aucun.
func Agents(sessions []core.Session) map[string]int {
	out := map[string]int{}
	for _, s := range sessions {
		if s.Provider != "" && (s.State == core.Running || s.State == core.Waiting) {
			out[s.Provider]++
		}
	}
	return out
}

// Badge : texte de la pastille d'agents ; vide à zéro (l'écran au repos
// reste sobre), « 99+ » au-delà de 99.
func Badge(n int) string {
	switch {
	case n <= 0:
		return ""
	case n > 99:
		return "99+"
	}
	return strconv.Itoa(n)
}

// RecentRest : une session au repos reste « récente » ce temps après la fin
// de son dernier tour. Le CrowPanel la liste alors en gris : une session
// autonome, un tour interrompu ou une sorte de notification coupée n'ont pas
// de notification de fin, et disparaîtraient sinon sans trace.
const RecentRest = 10 * time.Minute

// Recent : la session est au repos (done, failed) depuis moins de RecentRest ;
// la fin du tour est sa dernière activité (Activity, sinon Updated).
func Recent(s core.Session, now time.Time) bool {
	if s.State != core.Done && s.State != core.Failed {
		return false
	}
	at := s.Activity
	if at.IsZero() {
		at = s.Updated
	}
	return now.Sub(at) < RecentRest
}
