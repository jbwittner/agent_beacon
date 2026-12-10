package web

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/display"
	"github.com/jbwittner/agent_beacon/server/internal/protocol"
	"github.com/jbwittner/agent_beacon/server/internal/quotas"
	"github.com/jbwittner/agent_beacon/server/internal/ressources"
	"github.com/jbwittner/agent_beacon/server/internal/usb"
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
	// Active : sessions qui travaillent ou attendent une réponse (celles
	// des pastilles d'agents) ; Idle : au repos ou en échec.
	Active      []sessionView
	Idle        []sessionView
	ActiveTable sessionTable
	IdleTable   sessionTable
	// Notices : la file montrée aux afficheurs, la plus urgente d'abord ;
	// More : « +N » derrière la première ; Dismissed : les acquittées.
	Notices   []noticeView
	More      string
	Dismissed []noticeView
	Agents    []agentView // pastille d'agents par fournisseur
	// Afficheurs (S19, afficheurs.go) : une carte par fiche d'écran (reliée
	// ou non) ; CardsVersion : version d'afficheurs.json que la page détient
	// (409 si le fichier a changé à la main depuis) ; CardsBroken : le fichier
	// est à corriger (rien n'est modifiable) ; CardsEdit : formulaires et
	// boutons des fiches et des ports montrés ; LinkEdit : boutons Libérer /
	// Reprendre / Réessayer montrés. Fictive : l'instantané d'une fiche
	// fictive « tout coché, 16 Kio ». Excluded : ports exclus non branchés ;
	// ExtraUSB : VID:PID essayés en plus des deux connus.
	Cards        []cardView
	CardsVersion string
	CardsBroken  string
	CardsEdit    bool
	LinkEdit     bool
	Fictive      *displayView
	Excluded     []excludedPort
	ExtraUSB     []string
	KnownUSB     []string // VID:PID des modèles connus
	// Linked : noms des écrans reliés (pastille de l'onglet) ; DisplaysLine :
	// ligne « Afficheurs » de l'onglet Statut.
	Linked       []string
	DisplaysLine string
	// Ports : ports série USB relevés, avec leur sort (liaison) ; Plugged :
	// ce qu'il en est quand ils ne sont pas lisibles ou qu'aucun n'est d'un
	// modèle connu, une phrase avec sa raison.
	Ports    []portView
	PortsErr string
	Plugged  string
	// Journal : dernières lignes, la plus récente d'abord.
	Journal      []journalLine
	JournalTotal uint64
	// Quotas : par fournisseur (Claude, Copilot toujours) ; QuotaAlert :
	// le plus proche de sa limite, au seuil d'alerte.
	Quotas     []display.QuotaView
	QuotaAlert *display.Alert
	// QuotaCards : onglet Quotas, Claude et Copilot toujours ; QuotaLines :
	// planificateurs (onglet Statut ; vide sans Server.Quotas) ; QuotasTo :
	// fin des graphes, à la minute.
	QuotaCards []quotaCard
	QuotaLines []quotaLine
	QuotasTo   string
	// Reprise : bilan de la reprise de beacon-host (onglet Statut) ; nil : aucune.
	Reprise *repriseView
	// Period : période des graphes (/quotas?periode=, flux /events?periode=) ;
	// Periods : sa rangée de boutons (vide sans Server.Quotas : pas de graphe).
	Period  period
	Periods []periodLink
	// Config : onglet Réglages (page complète seulement) ; nil : lecture
	// seule.
	Config *configView
	// Detail : panneau de détail d'une session (/?session=, flux
	// /events?session=) ; fermé sans le paramètre.
	Detail detailView
}

type serverView struct {
	Info
	Started  when     // démarrage
	Uptime   string   // durée de marche
	Usage    []string // consommation, une ligne par processus
	UsageErr string   // dernier relevé raté
	Hooks    *Check   // hooks de Claude Code dans settings.json ; nil : non montrés
}

type sourceView struct {
	core.SourceInfo
	Since      when
	StateLabel string // « branchée », « en erreur »…
}

// portView : un port série USB, l'afficheur probable derrière et son sort
// (état de la liaison, raison, depuis) avec les boutons qui s'y appliquent.
type portView struct {
	Path, ID, Product, Model string
	State, Reason, Screen    string // Screen : écran relié ou dernier annoncé sur ce port
	Since                    when
	StateClass               string
	Exclude, Allow, Try      bool // Ne jamais ouvrir, Autoriser, Essayer ce port
	Retry                    bool // Réessayer
	Resume                   bool // Reprendre (port libéré, avec ou sans écran reconnu)
	Sim                      bool // simulateur d'afficheur (pty), pas un port USB
}

// journalLine : une ligne du journal, son heure à part.
type journalLine struct {
	Time  string
	Text  string
	Alert bool // erreur, refus, échec : mise en évidence
}

type requestView struct {
	display.RequestView
	Created when
	MsgID   string // id du champ « message », stable d'un rendu à l'autre (hx-preserve)
	// DeadlineMS : délai du serveur en millisecondes Unix : la page décompte
	// seule les secondes restantes, sans renvoi du morceau.
	DeadlineMS int64
}

type sessionView struct {
	display.SessionView
	Started when
	Updated when
	// Activity : dernière activité dans l'outil, ou à défaut dernier
	// changement vu par le serveur (ActivitySeen) ; ActivityAgo :
	// « il y a 3 min ».
	Activity     when
	ActivityAgo  string
	ActivitySeen bool
	// ProviderName : abonnement qui paie le modèle (« Claude », « Copilot ») ;
	// vide : inconnu.
	ProviderName string
}

// sessionTable : un tableau de sessions ; Nom : clé du tri et du filtre
// (page.js).
type sessionTable struct {
	Nom    string
	Lignes []sessionView
	Open   string // session dont le détail est ouvert (ligne marquée)
}

type noticeView struct {
	display.NoticeView
	Since when // apparition
}

// displayView : une fiche d'écran et l'instantané du protocole qu'il
// recevrait.
type displayView struct {
	Name     string // « Fiche fictive »
	Settings string // réglages de la fiche, en clair
	Summary  string // ce que porte l'instantané
	JSON     string // l'instantané, indenté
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

// view : l'état mis en forme ; per : période des graphes de l'onglet Quotas
// (seul le morceau « quotas-detail » en dépend).
func (s *Server) view(snap core.Snapshot, per period) view {
	now := s.now()
	v := view{Version: s.Version, Updated: clock(now), Paused: snap.Paused, Actions: s.PageToken != ""}
	v.HooksButton = v.Actions && s.HooksAction != nil
	v.Server = serverView{Info: s.Info, Started: stamp(s.Info.Started, now)}
	if s.IconStatus != nil {
		v.Server.Icon = s.IconStatus()
	}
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
		v.Sources = append(v.Sources, sourceView{SourceInfo: x, Since: stamp(x.Health.Since, now), StateLabel: healthLabel(x.Health.State)})
		v.Alert = v.Alert || x.Health.State == core.Error
	}
	if s.Config != nil {
		v.Server.Settings = nil
		for _, f := range s.Config.Form().Fields {
			v.Server.Settings = append(v.Server.Settings, [2]string{f.Key, f.Value})
		}
	}
	s.ports(&v)
	if s.Journal != nil {
		v.JournalTotal = s.Journal.Count()
		lines := s.Journal.Lines()
		for i := len(lines) - 1; i >= 0; i-- {
			v.Journal = append(v.Journal, journalEntry(lines[i]))
		}
	}
	// Abonnements selon l'usage : ceux d'une session suivie ou d'une mesure
	// de quota. Une carte de quota pour chacun qui a une mesure, ou dont la
	// mesure est prévue (Claude, Copilot : « En attente de données »).
	used := usedProviders(snap)
	for _, p := range used {
		if q := quotaOf(snap, p); q != nil || measured[p] {
			v.Quotas = append(v.Quotas, display.Quota(p, q, now))
		}
	}
	if a, ok := display.QuotaAlert(snap.Quotas, now); ok {
		v.QuotaAlert = &a
	}
	var details map[string]quotas.Details
	if s.Quotas != nil {
		ds := s.Quotas.Details()
		details = map[string]quotas.Details{}
		for _, d := range ds {
			details[d.Provider] = d
		}
		v.QuotaLines = quotaLines(ds, now)
	}
	v.Reprise = s.repriseView(now)
	v.QuotaCards = s.quotaCards(snap, details, per, now)
	if s.Quotas != nil {
		for _, p := range periods {
			v.Periods = append(v.Periods, periodLink{period: p, Current: p == per})
		}
	}
	v.Period = per
	v.QuotasTo = chartsTo(now).Local().Format("15:04")

	a := display.Build(snap, now, s.windows())
	for _, x := range a.Sessions {
		sv := sessionView{SessionView: x, Started: stamp(x.Session.Started, now), Updated: stamp(x.Session.Updated, now)}
		if p := x.Session.Provider; p != "" {
			sv.ProviderName = display.ProviderName(p)
		}
		act := x.Session.Activity
		if act.IsZero() {
			act, sv.ActivitySeen = x.Session.Updated, true
		}
		sv.Activity, sv.ActivityAgo = stamp(act, now), ago(act, now)
		v.Sessions = append(v.Sessions, sv)
		if x.Session.State == core.Running || x.Session.State == core.Waiting {
			v.Active = append(v.Active, sv)
		} else {
			v.Idle = append(v.Idle, sv)
		}
	}
	v.ActiveTable = sessionTable{Nom: "sessions", Lignes: v.Active}
	v.IdleTable = sessionTable{Nom: "repos", Lignes: v.Idle}
	for _, x := range a.Requests {
		v.Requests = append(v.Requests, requestView{RequestView: x, Created: stamp(x.Request.Created, now), MsgID: fieldID("message", x.ID), DeadlineMS: x.Request.Deadline.UnixMilli()})
	}
	for _, x := range a.Notices {
		v.Notices = append(v.Notices, noticeView{NoticeView: x, Since: stamp(x.Notification.Since, now)})
	}
	for _, x := range a.Dismissed {
		v.Dismissed = append(v.Dismissed, noticeView{NoticeView: x, Since: stamp(x.Notification.Since, now)})
	}
	v.More = a.More
	// Pastilles : chaque abonnement utilisé (pastille vide à zéro).
	for _, p := range used {
		v.Agents = append(v.Agents, agentView{Name: display.ProviderName(p), Count: a.Agents[p], Badge: display.Badge(a.Agents[p])})
	}
	s.displaysView(&v, snap, now)
	return v
}

// healthLabel : l'état d'une source en français.
func healthLabel(st core.HealthState) string {
	switch st {
	case core.OK:
		return "branchée"
	case core.Error:
		return "en erreur"
	case core.Starting:
		return "démarrage"
	case core.Stopped:
		return "arrêtée"
	}
	return string(st)
}

// ports : les ports série USB relevés et, quand aucun n'est d'un modèle
// connu ou qu'ils sont illisibles, la phrase qui le dit. Le sort de chaque
// port (liaison) est ajouté par displaysView ; le modèle et le firmware
// prouvés viennent du hello de l'écran.
func (s *Server) ports(v *view) {
	if s.USB == nil {
		return
	}
	ports, err, at := s.USB.Ports()
	switch {
	case at.IsZero():
		v.Plugged = "Ports USB pas encore relevés."
		return
	case err != nil:
		v.PortsErr = err.Error()
		v.Plugged = "Ports USB illisibles : " + err.Error()
		return
	}
	var probable []string
	for _, p := range ports {
		pv := portView{Path: p.Path, ID: p.ID(), Product: p.Product, Model: usb.Guess(p), Sim: p.Sim != ""}
		v.Ports = append(v.Ports, pv)
		if pv.Model != "" {
			probable = append(probable, pv.Model+" sur "+pv.Path)
		}
	}
	if len(probable) == 0 {
		v.Plugged = "Aucun afficheur branché : aucun port série USB d'un modèle connu (" + strings.Join(knownIDs(), ", ") + ")."
		return
	}
	v.Plugged = "Afficheur probable : " + strings.Join(probable, ", ") + "."
}

// knownIDs : les VID:PID des modèles connus (« 303A:1001 »).
func knownIDs() []string {
	known := make([]string, len(usb.Known))
	for i, m := range usb.Known {
		known[i] = fmt.Sprintf("%04X:%04X", m.VID, m.PID)
	}
	return known
}

// journalEntry découpe une ligne du journal (« 2026/12/09 09:12:09 texte »).
func journalEntry(line string) journalLine {
	e := journalLine{Text: line}
	if len(line) > 20 && line[4] == '/' && line[10] == ' ' && line[19] == ' ' {
		e.Time, e.Text = line[11:19], line[20:]
	}
	low := strings.ToLower(e.Text)
	for _, w := range []string{"erreur", "refusé", "impossible", "échec", "panique", "introuvable", "injoignable", "illisible"} {
		if strings.Contains(low, w) {
			e.Alert = true
			break
		}
	}
	return e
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

// protocolInput : ce que le serveur sait, pour un instantané du protocole.
// Quotas : ceux du cœur (mesures des planificateurs, données de test avec -demo) ;
// un fournisseur sans mesure est montré « en attente ».
func (s *Server) protocolInput(snap core.Snapshot, now time.Time) protocol.Input {
	in := protocol.Input{Core: snap, Quotas: snap.Quotas, Server: s.Version, Now: now, ContextWindows: s.windows()}
	if s.Quotas != nil {
		in.Samples = func(provider string, from time.Time) []display.Sample {
			return quotas.Samples(s.Quotas.Since(provider, from))
		}
	}
	return in
}

// settingsText : « rubriques quotas, agents, … · répond aux permissions ·
// sons · 16 384 octets au plus ».
func settingsText(st protocol.Settings) string {
	var secs []string
	for _, sec := range protocol.Catalog {
		if st.Sections[sec] {
			secs = append(secs, string(sec))
		}
	}
	parts := []string{"rubriques " + strings.Join(secs, ", ")}
	if len(secs) == 0 {
		parts[0] = "aucune rubrique"
	}
	if st.CanReply {
		parts = append(parts, "répond aux permissions")
	} else {
		parts = append(parts, "ne répond pas aux permissions")
	}
	if st.Sounds {
		parts = append(parts, "sons")
	}
	return strings.Join(append(parts, display.Thousands(st.MaxBytes)+" octets au plus"), " · ")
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

// measured : abonnements dont les quotas sont mesurés (paquet quotas) :
// sans mesure encore, leur carte dit « En attente de données ».
var measured = map[string]bool{"claude": true, "copilot": true}

// usedProviders : les abonnements d'une session suivie (quel que soit son
// état) ou d'un quota qui compte (quotaCounts), Claude puis Copilot puis les
// autres par nom ; aucun n'est affiché d'office.
func usedProviders(snap core.Snapshot) []string {
	seen := map[string]bool{}
	for _, s := range snap.Sessions {
		if s.Provider != "" {
			seen[s.Provider] = true
		}
	}
	for _, q := range snap.Quotas {
		if quotaCounts(q) {
			seen[q.Provider] = true
		}
	}
	var out []string
	for _, p := range []string{"claude", "copilot"} {
		if seen[p] {
			out = append(out, p)
			delete(seen, p)
		}
	}
	rest := make([]string, 0, len(seen))
	for p := range seen {
		rest = append(rest, p)
	}
	slices.Sort(rest)
	return append(out, rest...)
}

// quotaCounts : un quota fait apparaître son fournisseur sans session qui
// l'utilise, sauf désactivé dans les réglages, ou sans identifiants et jamais
// mesuré (un abonnement facultatif que l'on n'a pas : Copilot est actif par
// défaut).
func quotaCounts(q core.Quota) bool {
	switch q.Status {
	case core.QuotaDisabled:
		return false
	case core.QuotaNoCredentials:
		return !q.MeasuredAt.IsZero()
	}
	return true
}

// windows : la table des tailles de contexte, nil sans réglage.
func (s *Server) windows() map[string]int {
	if s.ContextWindows == nil {
		return nil
	}
	return s.ContextWindows()
}
