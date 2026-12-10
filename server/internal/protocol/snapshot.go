package protocol

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/display"
)

// Snapshot : tout ce qu'un afficheur doit montrer, conclusions comprises
// (niveaux, textes en français, durées), limité aux rubriques de sa fiche et
// à la taille qu'il accepte. Envoyé à chaque changement et toutes les
// Heartbeat secondes. L'afficheur ne garde rien d'un instantané à l'autre :
// un message perdu est réparé par le suivant. Une rubrique non envoyée garde
// ses listes vides et ses compteurs à 0.
type Snapshot struct {
	Type   string `json:"type"`
	Seq    uint64 `json:"seq"`    // numéro de l'instantané sur la liaison, de 1 en 1
	Server string `json:"server"` // version du serveur
	Paused bool   `json:"paused"` // en pause : aucune décision acceptée
	// Message : texte plein écran du serveur (firmware à mettre à jour…) ;
	// vide : aucun.
	Message string `json:"message"`
	// ClockS : heure locale du serveur, en secondes depuis minuit, au moment
	// de l'instantané (l'afficheur la fait avancer entre deux) ; -1 : inconnue.
	ClockS int `json:"clock_s"`
	// Sound : sorte de la notification la plus urgente apparue depuis
	// l'instantané précédent, à faire sonner une fois ; vide : rien. Toujours
	// vide si l'afficheur n'a pas annoncé de sons ou ne reçoit pas les
	// notifications, et au premier instantané d'une liaison (rien ne sonne à
	// la connexion).
	Sound string `json:"sound"`

	Quotas []Quota `json:"quotas"` // rubrique quotas : Claude, Copilot, puis les autres
	Agents []Agent `json:"agents"` // rubrique agents : même ordre
	// Tools : rubrique tools, les outils suivis (onglets du CrowPanel) :
	// Claude Code, opencode, puis les autres par nom.
	Tools []Tool `json:"tools"`

	Sessions     []Session `json:"sessions"`
	SessionsMore int       `json:"sessions_more"` // sessions retirées pour tenir dans la taille maximale
	Requests     []Request `json:"requests"`
	RequestsMore int       `json:"requests_more"`
	// Notifications : la file, acquittées exclues, la plus urgente d'abord ;
	// More : « +N », les notifications derrière la première sur toute la
	// file (envoyées ou non) ; vide s'il n'y en a pas.
	Notifications     []Notice `json:"notifications"`
	NotificationsMore int      `json:"notifications_more"`
	More              string   `json:"more"`
	// Focus : rubrique session_focus, le détail de la session que l'écran a
	// ouverte (message focus) ; absent sans focus.
	Focus *Focus `json:"focus,omitempty"`
}

// Quota : quotas d'un fournisseur prêts à afficher (voir display.QuotaView).
type Quota struct {
	Provider string   `json:"provider"`
	Name     string   `json:"name"`   // « Claude »
	Title    string   `json:"title"`  // remplace les valeurs illisibles (« Jeton expiré ») ; vide sinon
	Detail   string   `json:"detail"` // conseil (« Lance claude dans un terminal ») ; sans Title : avertissement à côté des valeurs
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
	// History : rubrique quota_history, courbe des 24 h (display.History) :
	// 20 pourcentages, le plus ancien d'abord, -1 sans mesure ; vide sans la
	// rubrique.
	History []int `json:"history"`
}

// Agent : agents actifs d'un fournisseur (pastille du rond, mascotte).
type Agent struct {
	Provider string `json:"provider"`
	Name     string `json:"name"`    // « Claude »
	Count    int    `json:"count"`   // sessions qui travaillent ou attendent (Running + Waiting)
	Badge    string `json:"badge"`   // « 3 », « 99+ », vide à zéro
	Running  int    `json:"running"` // sessions qui travaillent
	Waiting  int    `json:"waiting"` // sessions qui attendent une réponse
	// Activity : « waiting » (au moins une attend), « running » (au moins
	// une travaille), « idle » ; anime la mascotte du fournisseur.
	Activity string `json:"activity"`
}

// Tool : un outil d'agent suivi (voir display.ToolView).
type Tool struct {
	Tool string `json:"tool"` // « claude-code »
	Name string `json:"name"` // « Claude Code »
	// Providers : fournisseurs dont la page de l'outil montre les quotas.
	Providers []string `json:"providers"`
	Running   int      `json:"running"`
	Waiting   int      `json:"waiting"`
}

// Session : une carte de session. Project, Title, Name, Model, Branch et
// Context restent vides sans la rubrique session_details.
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
	Context    string     `json:"context"` // « 84 846 tokens · 42 % » ; vide : inconnu
	// ContextPercent : part du contexte utilisée ; -1 : inconnue ou sans la
	// rubrique session_details.
	ContextPercent int    `json:"context_percent"`
	Duration       string `json:"duration"`   // « 1 h 05 »
	DurationS      int    `json:"duration_s"` // -1 : inconnue
	// Via : « via Copilot » quand la session passe par un autre fournisseur
	// que celui que son outil évoque ; vide sinon.
	Via string `json:"via"`
	// Recent : au repos depuis moins de 10 min (display.Recent) ; le CrowPanel
	// la liste encore, en gris.
	Recent bool `json:"recent"`
}

// Request : une demande en attente. Session et Project restent vides sans
// la rubrique session_details.
type Request struct {
	ID          string    `json:"id"`
	SessionID   string    `json:"session_id"`
	Kind        core.Kind `json:"kind"`    // permission, question
	Title       string    `json:"title"`   // « Autorisation demandée »
	Session     string    `json:"session"` // nom de la session
	Project     string    `json:"project"`
	Label       string    `json:"label"` // « Claude · Terminal »
	Text        string    `json:"text"`  // commande exacte ou question
	Description string    `json:"description"`
	// Answers : réponses que cet afficheur peut envoyer ; vide : montrée
	// seulement (question, source qui ne sait pas répondre, afficheur sans
	// boutons).
	Answers    []core.Answer `json:"answers"`
	SinceText  string        `json:"since_text"` // « depuis 3 min »
	SinceS     int           `json:"since_s"`
	RemainingS int           `json:"remaining_s"` // avant que le serveur rende la main
}

// Notice : une notification de la file. Session et Project restent vides
// sans la rubrique session_details.
type Notice struct {
	ID       string          `json:"id"` // à renvoyer dans Dismiss
	Seq      uint64          `json:"seq"`
	Kind     core.NoticeKind `json:"kind"`  // permission, question, failed, done
	Title    string          `json:"title"` // « Autorisation demandée »
	Session  string          `json:"session"`
	Project  string          `json:"project"`
	Label    string          `json:"label"`
	Tool     string          `json:"tool"`
	Provider string          `json:"provider"`
	// SessionID : session de la notification (détail de session du CrowPanel).
	SessionID string `json:"session_id"`
	RequestID string `json:"request_id"` // vide pour une fin
	SinceText string `json:"since_text"` // « depuis 3 min », « il y a 5 min »
	SinceS    int    `json:"since_s"`
	New       bool   `json:"new"` // apparue depuis l'instantané précédent
}

// Input : ce que le serveur sait au moment d'un instantané.
type Input struct {
	Core    core.Snapshot
	Quotas  []core.Quota // mesures ; un fournisseur connu sans mesure est montré « en attente »
	Server  string       // version du serveur
	Message string       // message plein écran ; vide : aucun
	// ContextWindows : tailles de contexte par préfixe de modèle (config
	// context.windows), pour context_percent ; nil : pas de pourcentage.
	ContextWindows map[string]int
	// Samples : mesures gardées d'un fournisseur depuis from, pour la rubrique
	// quota_history ; nil : courbes sans mesure (-1).
	Samples func(provider string, from time.Time) []display.Sample
	Now     time.Time
	// Focus : détail de la session ouverte par l'écran ; nil : aucune.
	Focus *FocusInput
}

// Settings : ce qu'une liaison envoie. Sections : les rubriques envoyées
// (cochées dans la fiche et annoncées par l'écran, voir Offered) ; MaxBytes :
// taille maximale d'un instantané encodé, saut de ligne compris (ramenée
// comme dans Hello.Limit) ; CanReply : les demandes portent leurs réponses ;
// Sounds : l'instantané dit quoi faire sonner.
type Settings struct {
	Sections map[Section]bool
	MaxBytes int
	CanReply bool
	Sounds   bool
}

// AllSettings : une fiche fictive, tout le catalogue coché, 16 Kio, réponses
// et sons (aperçu de la page).
func AllSettings() Settings {
	s := Settings{Sections: map[Section]bool{}, MaxBytes: DefaultMaxBytes, CanReply: true, Sounds: true}
	for _, sec := range Catalog {
		s.Sections[sec] = true
	}
	return s
}

// Stream : la suite des instantanés d'une liaison, qui en tient le numéro,
// les notifications déjà vues (pour New et Sound) et le dernier envoyé. Une
// liaison neuve (nouveau Hello) prend un Stream neuf.
type Stream struct {
	settings Settings
	seq      uint64
	seen     uint64 // plus grand numéro de notification déjà envoyé
	started  bool
	last     Snapshot
}

// NewStream : une liaison avec ces réglages (copiés, taille ramenée).
func NewStream(s Settings) *Stream {
	s.Sections = maps.Clone(s.Sections)
	s.MaxBytes = limit(s.MaxBytes)
	return &Stream{settings: s}
}

// Next : l'instantané suivant de la liaison ; une fois encodé, il ne
// dépasse jamais la taille maximale des réglages.
func (st *Stream) Next(in Input) Snapshot {
	st.seq++
	snap := build(in, st.settings, st.seq, st.seen, st.started)
	for _, n := range in.Core.Notifications {
		st.seen = max(st.seen, n.Seq)
	}
	st.started = true
	st.last = snap
	return snap
}

// SetSettings : de nouveaux réglages (fiche modifiée dans la page), copiés,
// taille ramenée, sans recommencer la liaison : seq continue et les
// notifications déjà vues ne sonnent pas de nouveau.
func (st *Stream) SetSettings(s Settings) {
	s.Sections = maps.Clone(s.Sections)
	s.MaxBytes = limit(s.MaxBytes)
	st.settings = s
}

// Last : le dernier instantané rendu par Next (zéro avant le premier) ; la
// liaison s'en sert pour n'accepter une décision ou un acquittement que sur
// ce que l'écran a reçu.
func (st *Stream) Last() Snapshot { return st.last }

// Preview : l'instantané qu'un afficheur de ces réglages recevrait en se
// connectant maintenant (page de suivi, exemples).
func Preview(in Input, s Settings) Snapshot { return NewStream(s).Next(in) }

// Providers : fournisseurs connus, toujours montrés, dans cet ordre.
var Providers = []string{"claude", "copilot"}

// Listes que la réduction peut raccourcir.
const (
	listSessions = iota
	listRequests
	listNotices
	listFocus // pas de réduction du focus (index : le pas)
)

// removal : un élément que la réduction peut retirer, par sa place dans la
// liste de l'instantané complet.
type removal struct{ list, index int }

func build(in Input, s Settings, seq, seen uint64, started bool) Snapshot {
	on := s.Sections
	details := on[SectionSessionDetails]
	now := in.Now
	a := display.Build(in.Core, now, in.ContextWindows)
	snap := Snapshot{
		Type: TypeSnapshot, Seq: seq, Server: Fit(in.Server, MaxShort), Paused: in.Core.Paused, Message: Fit(in.Message, MaxMessage),
		Quotas: []Quota{}, Agents: []Agent{}, Tools: []Tool{}, Sessions: []Session{}, Requests: []Request{}, Notifications: []Notice{},
		ClockS: -1,
	}
	if !now.IsZero() {
		snap.ClockS = display.ClockSeconds(now)
	}
	// detail : le texte si la rubrique session_details est envoyée.
	detail := func(v string, max int) string {
		if !details {
			return ""
		}
		return Fit(v, max)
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
	if on[SectionQuotas] {
		for _, p := range providers {
			snap.Quotas = append(snap.Quotas, quota(display.Quota(p, quotas[p], now)))
		}
		for _, p := range others {
			if q := quotas[p]; q != nil {
				snap.Quotas = append(snap.Quotas, quota(display.Quota(p, q, now)))
			}
		}
		if on[SectionQuotaHistory] {
			for i := range snap.Quotas {
				q := &snap.Quotas[i]
				var samples []display.Sample
				if in.Samples != nil {
					samples = in.Samples(q.Provider, now.Add(-display.HistoryPoints*display.HistoryStep))
				}
				for j := range q.Windows {
					q.Windows[j].History = display.History(samples, q.Windows[j].Name, now)
				}
			}
		}
	}
	counts := display.ProviderCounts(in.Core.Sessions)
	if on[SectionAgents] {
		for _, p := range append(providers, others...) {
			c := counts[p]
			n := c.Running + c.Waiting
			snap.Agents = append(snap.Agents, Agent{
				Provider: p, Name: Fit(display.ProviderName(p), MaxShort), Count: n, Badge: display.Badge(n),
				Running: c.Running, Waiting: c.Waiting, Activity: c.Activity(),
			})
		}
	}

	if on[SectionTools] {
		for _, t := range display.Tools(in.Core) {
			providers := slices.Clone(t.Providers)
			for i := range providers {
				providers[i] = Fit(providers[i], MaxShort)
			}
			snap.Tools = append(snap.Tools, Tool{Tool: Fit(t.Tool, MaxShort), Name: Fit(t.Name, MaxShort), Providers: providers, Running: t.Running, Waiting: t.Waiting})
		}
	}

	// Détail de la session ouverte : réduit avant de retirer la moindre
	// session, et sa session n'est jamais retirée (D81).
	var plan []removal
	pinned := ""
	if on[SectionSessionFocus] && in.Focus != nil {
		active := false
		for _, x := range in.Core.Sessions {
			if x.ID == in.Focus.SessionID {
				active = x.State == core.Running || x.State == core.Waiting
			}
		}
		snap.Focus = buildFocus(*in.Focus, active, now)
		pinned = in.Focus.SessionID
		for step := range focusStub { // le dernier pas vient après les sessions
			plan = append(plan, removal{listFocus, step})
		}
	}
	if on[SectionSessions] {
		// Qui attend, puis qui travaille, puis les fins ; à rang égal, la plus
		// ancienne d'abord (les cartes ne sautent pas d'une place à l'autre à
		// chaque mise à jour).
		sessions := slices.Clone(a.Sessions)
		slices.SortStableFunc(sessions, func(x, y display.SessionView) int {
			return cmp.Or(cmp.Compare(stateRank(x.State), stateRank(y.State)), x.Session.Started.Compare(y.Session.Started))
		})
		for _, s := range sessions {
			snap.Sessions = append(snap.Sessions, Session{
				ID: s.ID, Tool: s.Tool, Label: Fit(s.Label, MaxShort), Provider: s.Provider,
				Project: detail(s.Project, MaxShort), Title: detail(s.Title, MaxName), Name: detail(s.Name, MaxName),
				Model: detail(s.Model, MaxShort), Branch: detail(s.Branch, MaxBranch),
				State: s.State, StateLabel: s.StateLabel, Autonomous: s.Autonomous,
				Context: detail(s.Context, MaxShort), ContextPercent: pctIf(details, s.ContextPercent), Duration: s.Duration, DurationS: s.DurationS,
				Via:    Fit(display.Via(s.Tool, s.Provider), MaxShort),
				Recent: display.Recent(s.Session, in.Now),
			})
		}
		// Retrait : au repos, puis actives, la plus ancienne d'abord.
		order := make([]int, len(sessions))
		for i := range order {
			order[i] = i
		}
		slices.SortStableFunc(order, func(i, j int) int {
			return cmp.Or(cmp.Compare(resting(sessions[j].State), resting(sessions[i].State)), sessions[i].Session.Started.Compare(sessions[j].Session.Started))
		})
		for _, i := range order {
			if sessions[i].ID != pinned {
				plan = append(plan, removal{listSessions, i})
			}
		}
	}
	if snap.Focus != nil {
		// Dernier pas du focus : « trop grand », jamais au prix d'une demande (D81).
		plan = append(plan, removal{listFocus, focusStub})
	}

	projects := map[string]string{}
	tools := map[string]string{}
	for _, s := range in.Core.Sessions {
		projects[s.ID], tools[s.ID] = s.Project, s.Tool
	}
	if on[SectionRequests] {
		for _, r := range a.Requests {
			answers := []core.Answer{}
			if s.CanReply && r.Kind == core.Permission {
				answers = append(answers, r.Answers...)
			}
			snap.Requests = append(snap.Requests, Request{
				ID: r.ID, SessionID: r.SessionID, Kind: r.Kind, Title: r.Title,
				Session: detail(r.Session, MaxName), Project: detail(projects[r.SessionID], MaxShort), Label: Fit(r.Label, MaxShort),
				Text: Fit(r.Text, MaxText), Description: Fit(r.Description, MaxDescription),
				Answers: answers, SinceText: r.SinceText, SinceS: r.SinceS, RemainingS: r.RemainingS,
			})
		}
		// Retrait : la plus ancienne d'abord.
		order := make([]int, len(a.Requests))
		for i := range order {
			order[i] = i
		}
		slices.SortStableFunc(order, func(i, j int) int { return a.Requests[i].Created.Compare(a.Requests[j].Created) })
		for _, i := range order {
			plan = append(plan, removal{listRequests, i})
		}
	}

	if on[SectionNotifications] {
		var sound core.NoticeKind
		for _, n := range a.Notices {
			fresh := started && n.Seq > seen
			if fresh && s.Sounds && (sound == "" || n.Kind.Rank() < sound.Rank()) {
				sound = n.Kind
			}
			snap.Notifications = append(snap.Notifications, Notice{
				ID: n.ID, Seq: n.Seq, Kind: n.Kind, Title: n.Title,
				Session: detail(n.Session, MaxName), Project: detail(projects[n.SessionID], MaxShort),
				Label: Fit(n.Label, MaxShort), Tool: tools[n.SessionID], Provider: n.Provider,
				SessionID: n.SessionID, RequestID: n.RequestID, SinceText: n.SinceText, SinceS: n.SinceS, New: fresh,
			})
		}
		snap.Sound = string(sound)
		snap.More = a.More
		// Retrait : la moins prioritaire d'abord ; la première reste.
		for i := len(a.Notices) - 1; i >= 1; i-- {
			plan = append(plan, removal{listNotices, i})
		}
	}
	return reduce(snap, s.MaxBytes, plan)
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

// resting : 1 pour une session au repos (terminée ou en échec), 0 sinon.
func resting(s core.State) int {
	if s == core.Done || s == core.Failed {
		return 1
	}
	return 0
}

func quota(v display.QuotaView) Quota {
	q := Quota{
		Provider: v.Provider, Name: Fit(v.Name, MaxShort), Title: Fit(v.Title, MaxShort), Detail: Fit(v.Detail, MaxShort),
		Windows: []Window{}, Refresh: Fit(v.Refresh, MaxShort), AgeS: v.AgeS, NextInS: v.NextInS, Stale: v.Stale, Test: v.Test,
	}
	for _, w := range v.Windows {
		q.Windows = append(q.Windows, Window{
			Name: w.Name, Caption: Fit(w.Caption, MaxShort), Level: w.Level, Percent: w.Percent, Arc: w.Arc,
			Value: w.Value, Reset: Fit(w.Reset, MaxShort), ResetInS: w.ResetInS, Count: w.Count, History: []int{},
		})
	}
	return q
}

// fits : l'instantané encodé, saut de ligne compris, tient dans max octets.
func fits(snap Snapshot, max int) bool {
	data, err := encode(snap)
	return err == nil && len(data) <= max
}

// reduce : l'instantané ramené à max octets. Retire les éléments du plan
// dans l'ordre (le moins d'éléments possible, cherché par dichotomie : une
// centaine de sessions coûte quelques encodages), en les comptant dans les
// champs …_more. Si tout le plan ne suffit pas, raccourcit les textes de ce
// qui reste (squeeze).
func reduce(full Snapshot, max int, plan []removal) Snapshot {
	if fits(full, max) {
		return full
	}
	// Les courbes des quotas partent d'abord : décoration, jamais au prix
	// d'une demande ou d'une notification.
	full = withoutHistory(full)
	if fits(full, max) {
		return full
	}
	best := apply(full, plan, len(plan))
	if !fits(best, max) {
		return squeeze(best, max)
	}
	lo, hi := 0, len(plan) // lo ne tient pas, hi tient
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		if c := apply(full, plan, mid); fits(c, max) {
			hi, best = mid, c
		} else {
			lo = mid
		}
	}
	return best
}

// apply : l'instantané complet sans les k premiers éléments du plan.
func apply(full Snapshot, plan []removal, k int) Snapshot {
	drop := [3][]bool{make([]bool, len(full.Sessions)), make([]bool, len(full.Requests)), make([]bool, len(full.Notifications))}
	steps := 0
	for _, r := range plan[:k] {
		if r.list == listFocus {
			steps++
			continue
		}
		drop[r.list][r.index] = true
	}
	out := full
	out.Focus = reduceFocus(full.Focus, steps)
	var n [3]int
	out.Sessions, n[listSessions] = keep(full.Sessions, drop[listSessions])
	out.Requests, n[listRequests] = keep(full.Requests, drop[listRequests])
	out.Notifications, n[listNotices] = keep(full.Notifications, drop[listNotices])
	out.SessionsMore += n[listSessions]
	out.RequestsMore += n[listRequests]
	out.NotificationsMore += n[listNotices]
	return out
}

// keep : les éléments non retirés, dans leur ordre, et le nombre de retirés.
func keep[T any](xs []T, drop []bool) ([]T, int) {
	out := make([]T, 0, len(xs))
	for i, x := range xs {
		if !drop[i] {
			out = append(out, x)
		}
	}
	return out, len(xs) - len(out)
}

// squeeze : cas pathologique, ce qui reste toujours (quotas, agents,
// première notification, message) dépasse max. Les textes sont raccourcis
// de plus en plus ; si cela ne suffit pas, les derniers quotas et agents
// partent, puis tout sauf l'en-tête : l'instantané ne dépasse jamais max.
func squeeze(snap Snapshot, max int) Snapshot {
	for _, n := range []int{100, 40, 20, 10, 5, 1} {
		snap = shorten(snap, n)
		if fits(snap, max) {
			return snap
		}
	}
	snap = withoutHistory(snap)
	if fits(snap, max) {
		return snap
	}
	for (len(snap.Quotas) > 0 || len(snap.Agents) > 0 || len(snap.Tools) > 0) && !fits(snap, max) {
		if len(snap.Tools) > 0 {
			snap.Tools = snap.Tools[:len(snap.Tools)-1]
		} else if len(snap.Quotas) >= len(snap.Agents) {
			snap.Quotas = snap.Quotas[:len(snap.Quotas)-1]
		} else {
			snap.Agents = snap.Agents[:len(snap.Agents)-1]
		}
	}
	if fits(snap, max) {
		return snap
	}
	return Snapshot{
		Type: TypeSnapshot, Seq: snap.Seq, Paused: snap.Paused, ClockS: snap.ClockS,
		Quotas: []Quota{}, Agents: []Agent{}, Tools: []Tool{}, Sessions: []Session{}, Requests: []Request{}, Notifications: []Notice{},
		SessionsMore: snap.SessionsMore + len(snap.Sessions), RequestsMore: snap.RequestsMore + len(snap.Requests),
		NotificationsMore: snap.NotificationsMore + len(snap.Notifications),
		Focus:             tooBig(snap.Focus),
	}
}

// shorten : une copie dont les textes de ce qui reste sont coupés à n
// caractères (les identifiants jamais : un geste doit pouvoir les renvoyer).
func shorten(snap Snapshot, n int) Snapshot {
	fit := func(s *string) { *s = Fit(*s, n) }
	fit(&snap.Server)
	fit(&snap.Message)
	snap.Focus = shortenFocus(snap.Focus, n)
	snap.Quotas = slices.Clone(snap.Quotas)
	for i := range snap.Quotas {
		q := &snap.Quotas[i]
		fit(&q.Name)
		fit(&q.Title)
		fit(&q.Detail)
		fit(&q.Refresh)
		q.Windows = slices.Clone(q.Windows)
		for j := range q.Windows {
			w := &q.Windows[j]
			fit(&w.Caption)
			fit(&w.Value)
			fit(&w.Reset)
			fit(&w.Count)
		}
	}
	snap.Agents = slices.Clone(snap.Agents)
	for i := range snap.Agents {
		fit(&snap.Agents[i].Name)
	}
	snap.Tools = slices.Clone(snap.Tools)
	for i := range snap.Tools {
		fit(&snap.Tools[i].Name)
	}
	snap.Requests = slices.Clone(snap.Requests)
	for i := range snap.Requests {
		r := &snap.Requests[i]
		fit(&r.Text)
		fit(&r.Description)
		fit(&r.Session)
		fit(&r.Label)
	}
	snap.Notifications = slices.Clone(snap.Notifications)
	for i := range snap.Notifications {
		x := &snap.Notifications[i]
		fit(&x.Title)
		fit(&x.Session)
		fit(&x.Project)
		fit(&x.Label)
		fit(&x.SinceText)
	}
	return snap
}

// pctIf : le pourcentage de contexte si la rubrique session_details est
// envoyée, -1 sinon.
func pctIf(details bool, pct int) int {
	if !details {
		return -1
	}
	return pct
}

// withoutHistory : une copie sans les courbes des quotas (les premières à
// partir quand l'instantané ne tient pas, avant les onglets).
func withoutHistory(snap Snapshot) Snapshot {
	snap.Quotas = slices.Clone(snap.Quotas)
	for i := range snap.Quotas {
		snap.Quotas[i].Windows = slices.Clone(snap.Quotas[i].Windows)
		for j := range snap.Quotas[i].Windows {
			snap.Quotas[i].Windows[j].History = []int{}
		}
	}
	return snap
}
