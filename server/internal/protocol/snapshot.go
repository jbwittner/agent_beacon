package protocol

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/display"
)

// Snapshot : tout ce qu'un afficheur doit montrer, conclusions comprises
// (niveaux, textes en français, durées), coupé à ses capacités. Envoyé à
// chaque changement et toutes les Heartbeat secondes. L'afficheur ne garde
// rien d'un instantané à l'autre : un message perdu est réparé par le
// suivant.
type Snapshot struct {
	Type   string `json:"type"`
	Seq    uint64 `json:"seq"`    // numéro de l'instantané sur la liaison, de 1 en 1
	Server string `json:"server"` // version du serveur
	Paused bool   `json:"paused"` // en pause : aucune décision acceptée
	// Message : texte plein écran du serveur (firmware à mettre à jour…) ;
	// vide : aucun.
	Message string `json:"message"`
	// Sound : sorte de la notification la plus urgente apparue depuis
	// l'instantané précédent, à faire sonner une fois ; vide : rien. Toujours
	// vide si l'afficheur n'a pas annoncé de sons, et au premier instantané
	// d'une liaison (rien ne sonne à la connexion).
	Sound string `json:"sound"`

	Quotas []Quota `json:"quotas"` // Claude, Copilot, puis les autres
	Agents []Agent `json:"agents"` // même ordre

	Sessions     []Session `json:"sessions"`
	SessionsMore int       `json:"sessions_more"` // sessions non envoyées (capacité, taille)
	Requests     []Request `json:"requests"`
	RequestsMore int       `json:"requests_more"`
	// Notifications : la file, acquittées exclues, la plus urgente d'abord ;
	// More : « +N », les notifications derrière la première sur toute la
	// file (envoyées ou non) ; vide s'il n'y en a pas.
	Notifications     []Notice `json:"notifications"`
	NotificationsMore int      `json:"notifications_more"`
	More              string   `json:"more"`
}

// Quota : quotas d'un fournisseur prêts à afficher (voir display.QuotaView).
type Quota struct {
	Provider string   `json:"provider"`
	Name     string   `json:"name"`   // « Claude »
	Title    string   `json:"title"`  // remplace les valeurs illisibles (« En veille ») ; vide sinon
	Detail   string   `json:"detail"` // « Ouvre Claude Code »
	Windows  []Window `json:"windows"`
	Refresh  string   `json:"refresh"`   // « Maj : 7 min » ; vide : rien à dire
	AgeS     int      `json:"age_s"`     // âge de la mesure ; -1 : inconnu
	NextInS  int      `json:"next_in_s"` // avant la prochaine mesure ; -1 : inconnu
	Stale    bool     `json:"stale"`
	Test     bool     `json:"test"` // données de test
}

// Window : une fenêtre de quota (voir display.WindowView).
type Window struct {
	Name     string        `json:"name"`
	Caption  string        `json:"caption"` // « Session 5 h »
	Level    display.Level `json:"level"`   // normal, warning, critical, stale, absent, expired
	Percent  int           `json:"percent"`
	Arc      int           `json:"arc"`        // longueur d'anneau, 0 à 100
	Value    string        `json:"value"`      // « 62 % », « -- »
	Reset    string        `json:"reset"`      // « reset dans 1 h 30 »
	ResetInS int           `json:"reset_in_s"` // -1 : inconnu
	Count    string        `json:"count"`      // « 2 371 / 6 000 » ; vide : pas de compteur
}

// Agent : agents actifs d'un fournisseur (pastille du rond).
type Agent struct {
	Provider string `json:"provider"`
	Name     string `json:"name"`  // « Claude »
	Count    int    `json:"count"` // sessions qui travaillent ou attendent
	Badge    string `json:"badge"` // « 3 », « 99+ », vide à zéro
}

// Session : une carte de session.
type Session struct {
	ID         string     `json:"id"`
	Tool       string     `json:"tool"`     // « claude-code », « opencode » : le logo
	Label      string     `json:"label"`    // « Claude · Desktop »
	Provider   string     `json:"provider"` // fournisseur du modèle ; vide : aucun
	Project    string     `json:"project"`
	Title      string     `json:"title"`
	Name       string     `json:"name"` // « projet · titre »
	Model      string     `json:"model"`
	Branch     string     `json:"branch"`
	State      core.State `json:"state"`       // running, waiting, done, failed
	StateLabel string     `json:"state_label"` // « Travaille »
	Autonomous bool       `json:"autonomous"`
	Context    string     `json:"context"`    // « 84 846 tokens » ; vide : inconnu
	Duration   string     `json:"duration"`   // « 1 h 05 »
	DurationS  int        `json:"duration_s"` // -1 : inconnue
}

// Request : une demande en attente.
type Request struct {
	ID          string    `json:"id"`
	SessionID   string    `json:"session_id"`
	Kind        core.Kind `json:"kind"`    // permission, question
	Title       string    `json:"title"`   // « Autorisation demandée »
	Session     string    `json:"session"` // nom de la session
	Label       string    `json:"label"`   // « Claude · Terminal »
	Text        string    `json:"text"`    // commande exacte ou question
	Description string    `json:"description"`
	// Answers : réponses que cet afficheur peut envoyer ; vide : montrée
	// seulement (question, source qui ne sait pas répondre, afficheur sans
	// boutons).
	Answers    []core.Answer `json:"answers"`
	SinceText  string        `json:"since_text"` // « depuis 3 min »
	SinceS     int           `json:"since_s"`
	RemainingS int           `json:"remaining_s"` // avant que le serveur rende la main
}

// Notice : une notification de la file.
type Notice struct {
	ID        string          `json:"id"` // à renvoyer dans Dismiss
	Seq       uint64          `json:"seq"`
	Kind      core.NoticeKind `json:"kind"`  // permission, question, failed, done
	Title     string          `json:"title"` // « Autorisation demandée »
	Session   string          `json:"session"`
	Project   string          `json:"project"`
	Label     string          `json:"label"`
	Tool      string          `json:"tool"`
	Provider  string          `json:"provider"`
	RequestID string          `json:"request_id"` // vide pour une fin
	SinceText string          `json:"since_text"` // « depuis 3 min », « il y a 5 min »
	SinceS    int             `json:"since_s"`
	New       bool            `json:"new"` // apparue depuis l'instantané précédent
}

// Input : ce que le serveur sait au moment d'un instantané.
type Input struct {
	Core    core.Snapshot
	Quotas  []core.Quota // mesures ; un fournisseur connu sans mesure est montré « en attente »
	Server  string       // version du serveur
	Message string       // message plein écran ; vide : aucun
	Now     time.Time
}

// Stream : la suite des instantanés d'une liaison, qui en tient le numéro
// et les notifications déjà vues (pour New et Sound). Une liaison neuve
// (nouveau Hello) prend un Stream neuf.
type Stream struct {
	Caps    Capabilities
	seq     uint64
	seen    uint64 // plus grand numéro de notification déjà envoyé
	started bool
}

// NewStream : une liaison avec ces capacités (ramenées aux limites hautes).
func NewStream(caps Capabilities) *Stream { return &Stream{Caps: caps.clamp()} }

// Next : l'instantané suivant de la liaison, qui tient dans MaxLine.
func (st *Stream) Next(in Input) Snapshot {
	st.seq++
	snap := build(in, st.Caps, st.seen, st.started)
	snap.Seq = st.seq
	for _, n := range in.Core.Notifications {
		st.seen = max(st.seen, n.Seq)
	}
	st.started = true
	return snap
}

// Preview : l'instantané qu'un afficheur de ces capacités recevrait en se
// connectant maintenant (page de suivi, exemples).
func Preview(in Input, caps Capabilities) Snapshot { return NewStream(caps).Next(in) }

// Providers : fournisseurs connus, toujours montrés, dans cet ordre.
var Providers = []string{"claude", "copilot"}

func build(in Input, caps Capabilities, seen uint64, started bool) Snapshot {
	cs := caps.Charset
	now := in.Now
	a := display.Build(in.Core, now)
	snap := Snapshot{
		Type: TypeSnapshot, Server: Fit(in.Server, MaxShort, cs), Paused: in.Core.Paused, Message: Fit(in.Message, MaxMessage, cs),
		Quotas: []Quota{}, Agents: []Agent{}, Sessions: []Session{}, Requests: []Request{}, Notifications: []Notice{},
	}

	// Quotas et agents : fournisseurs connus, puis les autres, par nom.
	quotas := map[string]*core.Quota{}
	for i := range in.Quotas {
		quotas[in.Quotas[i].Provider] = &in.Quotas[i]
	}
	providers := slices.Clone(Providers)
	var others []string
	for p := range quotas {
		if !slices.Contains(providers, p) {
			others = append(others, p)
		}
	}
	for p := range a.Agents {
		if !slices.Contains(providers, p) && !slices.Contains(others, p) {
			others = append(others, p)
		}
	}
	slices.Sort(others)
	for _, p := range providers {
		snap.Quotas = append(snap.Quotas, quota(display.Quota(p, quotas[p], now), cs))
	}
	for _, p := range others {
		if q := quotas[p]; q != nil {
			snap.Quotas = append(snap.Quotas, quota(display.Quota(p, q, now), cs))
		}
	}
	for _, p := range append(providers, others...) {
		n := a.Agents[p]
		snap.Agents = append(snap.Agents, Agent{Provider: p, Name: Fit(display.ProviderName(p), MaxShort, cs), Count: n, Badge: display.Badge(n)})
	}

	// Sessions : qui attend, puis qui travaille, puis les fins ; à rang
	// égal, la plus ancienne d'abord (les cartes ne sautent pas d'une place
	// à l'autre à chaque mise à jour).
	sessions := slices.Clone(a.Sessions)
	slices.SortStableFunc(sessions, func(x, y display.SessionView) int {
		return cmp.Or(cmp.Compare(stateRank(x.State), stateRank(y.State)), x.Session.Started.Compare(y.Session.Started))
	})
	for i, s := range sessions {
		if i >= caps.MaxSessions {
			snap.SessionsMore = len(sessions) - i
			break
		}
		snap.Sessions = append(snap.Sessions, Session{
			ID: s.ID, Tool: s.Tool, Label: Fit(s.Label, MaxShort, cs), Provider: s.Provider,
			Project: Fit(s.Project, MaxShort, cs), Title: Fit(s.Title, MaxName, cs), Name: Fit(s.Name, MaxName, cs),
			Model: Fit(s.Model, MaxShort, cs), Branch: Fit(s.Branch, MaxBranch, cs),
			State: s.State, StateLabel: s.StateLabel, Autonomous: s.Autonomous,
			Context: s.Context, Duration: s.Duration, DurationS: s.DurationS,
		})
	}

	for i, r := range a.Requests {
		if i >= caps.MaxRequests {
			snap.RequestsMore = len(a.Requests) - i
			break
		}
		answers := []core.Answer{}
		if caps.CanReply && r.Kind == core.Permission {
			answers = append(answers, r.Answers...)
		}
		snap.Requests = append(snap.Requests, Request{
			ID: r.ID, SessionID: r.SessionID, Kind: r.Kind, Title: r.Title,
			Session: Fit(r.Session, MaxName, cs), Label: Fit(r.Label, MaxShort, cs),
			Text: Fit(r.Text, MaxText, cs), Description: Fit(r.Description, MaxDescription, cs),
			Answers: answers, SinceText: r.SinceText, SinceS: r.SinceS, RemainingS: r.RemainingS,
		})
	}

	projects := map[string]string{}
	tools := map[string]string{}
	for _, s := range in.Core.Sessions {
		projects[s.ID], tools[s.ID] = s.Project, s.Tool
	}
	var sound core.NoticeKind
	for i, n := range a.Notices {
		fresh := started && n.Seq > seen
		if fresh && caps.Sounds && (sound == "" || n.Kind.Rank() < sound.Rank()) {
			sound = n.Kind
		}
		if i >= caps.MaxNotifications {
			snap.NotificationsMore++
			continue
		}
		snap.Notifications = append(snap.Notifications, Notice{
			ID: n.ID, Seq: n.Seq, Kind: n.Kind, Title: n.Title,
			Session: Fit(n.Session, MaxName, cs), Project: Fit(projects[n.SessionID], MaxShort, cs),
			Label: Fit(n.Label, MaxShort, cs), Tool: tools[n.SessionID], Provider: n.Provider,
			RequestID: n.RequestID, SinceText: n.SinceText, SinceS: n.SinceS, New: fresh,
		})
	}
	snap.Sound = string(sound)
	snap.More = a.More
	shrink(&snap)
	return snap
}

// stateRank : ordre des cartes de session.
func stateRank(s core.State) int {
	switch s {
	case core.Waiting:
		return 0
	case core.Running:
		return 1
	case core.Failed:
		return 2
	}
	return 3
}

func quota(v display.QuotaView, cs string) Quota {
	q := Quota{
		Provider: v.Provider, Name: Fit(v.Name, MaxShort, cs), Title: Fit(v.Title, MaxShort, cs), Detail: Fit(v.Detail, MaxShort, cs),
		Windows: []Window{}, Refresh: Fit(v.Refresh, MaxShort, cs), AgeS: v.AgeS, NextInS: v.NextInS, Stale: v.Stale, Test: v.Test,
	}
	for _, w := range v.Windows {
		q.Windows = append(q.Windows, Window{
			Name: w.Name, Caption: Fit(w.Caption, MaxShort, cs), Level: w.Level, Percent: w.Percent, Arc: w.Arc,
			Value: w.Value, Reset: Fit(w.Reset, MaxShort, cs), ResetInS: w.ResetInS, Count: w.Count,
		})
	}
	return q
}

// shrink : tant que l'instantané dépasse MaxLine, retire la dernière
// session, puis la dernière demande, puis la dernière notification, en les
// comptant dans les champs …_more. Les quotas et les agents restent.
func shrink(snap *Snapshot) {
	for {
		data, err := Encode(snap)
		if err == nil && len(data) <= MaxLine {
			return
		}
		switch {
		case len(snap.Sessions) > 0:
			snap.Sessions = snap.Sessions[:len(snap.Sessions)-1]
			snap.SessionsMore++
		case len(snap.Requests) > 0:
			snap.Requests = snap.Requests[:len(snap.Requests)-1]
			snap.RequestsMore++
		case len(snap.Notifications) > 0:
			snap.Notifications = snap.Notifications[:len(snap.Notifications)-1]
			snap.NotificationsMore++
		default:
			r := []rune(snap.Message)
			snap.Message = strings.TrimSpace(string(r[:len(r)/2]))
			if snap.Message == "" {
				return
			}
		}
	}
}
