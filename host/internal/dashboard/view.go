package dashboard

import (
	"fmt"
	"math"
	"strings"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/feed"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/link"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/protocol"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

// Mêmes règles que l'écran du Beacon (firmware/src/core/view_model.cpp,
// docs/decisions.md) : la page et la carte ne se contredisent jamais.
const (
	// StaleAfter : au-delà, les valeurs restent affichées mais grisées
	// (kStaleAfterS).
	StaleAfter = 20 * time.Minute
	// WarningPercent, CriticalPercent : seuils de couleur, évalués sur le
	// pourcentage affiché, arrondi (kWarningPercent, kCriticalPercent).
	WarningPercent  = 80
	CriticalPercent = 95
)

// Tons d'une fenêtre ; la page en tire la couleur de l'anneau.
const (
	ToneNormal   = "normal"   // couleur de la fenêtre
	ToneWarning  = "warning"  // jaune
	ToneCritical = "critical" // rouge
	ToneStale    = "stale"    // valeur gardée, grisée
	ToneAbsent   = "absent"   // pas de valeur (absente, reset atteint)
)

// Page : tout ce que la page affiche, textes compris. La page ne décide de
// rien : elle place ces valeurs.
type Page struct {
	Link      LinkView       `json:"link"`
	Providers []ProviderView `json:"providers"`
	Sessions  SessionsView   `json:"sessions"`
	Health    []HealthRow    `json:"health"`
	Config    ConfigView     `json:"config"`
	Logs      []string       `json:"logs"` // de la plus ancienne à la plus récente
}

// LinkView : la liaison avec le Beacon.
type LinkView struct {
	Connected bool   `json:"connected"`
	Title     string `json:"title"`
	Detail    string `json:"detail"`
}

// ProviderView : la carte d'un fournisseur.
type ProviderView struct {
	Provider string       `json:"provider"` // quota.Claude, quota.Copilot
	Name     string       `json:"name"`
	Agents   string       `json:"agents"` // pastille ; vide : cachée
	Test     bool         `json:"test"`   // bandeau « données de test »
	Status   *StatusView  `json:"status"` // non nil : remplace les fenêtres
	Windows  []WindowView `json:"windows"`
	Footer   string       `json:"footer"`   // « Maj : 7 min », âge d'une mesure ancienne
	Measured string       `json:"measured"` // « mesuré à 14:32 »
	Error    string       `json:"error"`    // erreur passagère, dernière mesure gardée
}

// StatusView : état qui remplace les quotas (attente, jeton expiré…).
type StatusView struct {
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

// WindowView : une fenêtre de quota.
type WindowView struct {
	Key     string `json:"key"` // five_hour, seven_day, month : couleur propre
	Caption string `json:"caption"`
	Value   string `json:"value"` // « 62 % », « -- »
	Arc     int    `json:"arc"`   // remplissage de l'anneau, 0 à 100
	Tone    string `json:"tone"`
	Reset   string `json:"reset"` // « reset dans 2 h 05 · 16:40 »
	Count   string `json:"count"` // « 2 371 / 6 000 » ; vide : non fourni
}

// Build calcule la page à `now`. Les heures sont écrites dans le fuseau de
// `now`.
func Build(reports []feed.Report, status link.Status, now time.Time) Page {
	page := Page{Link: buildLink(status), Providers: []ProviderView{}, Sessions: SessionsView{List: []SessionView{}}, Health: []HealthRow{}, Logs: []string{}}
	for _, r := range reports {
		page.Providers = append(page.Providers, buildProvider(r, now))
	}
	return page
}

func buildLink(status link.Status) LinkView {
	if !status.Connected {
		return LinkView{Title: "Beacon non branché", Detail: "Les quotas restent mesurés ici"}
	}
	view := LinkView{Connected: true, Title: "Beacon connecté", Detail: status.Port}
	// « # pret (protocole 5, firmware 1a2b3c4d) » : la version de la carte.
	if board := strings.TrimSpace(strings.TrimPrefix(status.Board, "#")); board != "" {
		view.Detail += " · " + board
	}
	return view
}

func buildProvider(r feed.Report, now time.Time) ProviderView {
	view := ProviderView{Provider: r.Provider, Name: providerName(r.Provider), Windows: []WindowView{}}
	if r.Agents != nil && *r.Agents > 0 {
		view.Agents = fmt.Sprint(*r.Agents)
		if *r.Agents > 99 {
			view.Agents = "99+"
		}
	}
	if r.Status != "" {
		view.Status = statusTexts(r.Provider, r.Status)
		if r.Status != quota.Disabled {
			view.Error = r.Error
		}
		return view
	}

	snap := r.Snapshot
	if snap == nil {
		view.Status = &StatusView{Title: "En attente de données", Detail: waitingDetail(r.NextAt, now)}
		view.Error = r.Error
		return view
	}

	view.Test = snap.Test
	view.Error = r.Error
	view.Measured = "mesuré " + clock(snap.AcquiredAt, now)
	age := snap.Age(now)
	stale := age > StaleAfter
	// Au-delà de -max-age, le Beacon ne reçoit plus les fenêtres : la page
	// non plus ne les présente pas comme valeurs.
	expired := r.State == protocol.Stale
	window := func(key, caption string, w *quota.Window) WindowView {
		if expired {
			w = nil
		}
		return buildWindow(key, caption, w, stale, now)
	}
	if r.Provider == quota.Copilot {
		view.Windows = append(view.Windows, window("month", "crédits du mois · utilisé", snap.Month))
	} else {
		view.Windows = append(view.Windows,
			window("five_hour", "5 h · utilisé", snap.FiveHour),
			window("seven_day", "7 jours · utilisé", snap.SevenDay))
	}
	view.Footer = footer(age, stale, r.NextAt, now)
	return view
}

func providerName(provider string) string {
	if provider == quota.Copilot {
		return "Copilot"
	}
	return "Claude"
}

// statusTexts : mêmes textes que l'écran d'état du Beacon, propres à chaque
// fournisseur.
func statusTexts(provider string, status quota.Status) *StatusView {
	claude := provider == quota.Claude
	switch {
	case status == quota.Disabled:
		return &StatusView{"Désactivé", "Réactiver dans config.json"}
	case status == quota.TokenExpired && claude:
		return &StatusView{"En veille", "Ouvre Claude Code"}
	case status == quota.AuthRefused && claude:
		return &StatusView{"Accès Claude refusé", "Reconnecte Claude Code"}
	case status == quota.AuthRefused:
		return &StatusView{"Accès Copilot refusé", "Reconnecte OpenCode"}
	case status == quota.NoCredentials && claude:
		return &StatusView{"Claude Code introuvable", "Connecte-toi à Claude Code"}
	case status == quota.NoCredentials:
		return &StatusView{"Copilot introuvable", "Connecte-toi dans OpenCode"}
	}
	return &StatusView{"Quotas indisponibles", "Voir les logs de beacon-host"}
}

func waitingDetail(next, now time.Time) string {
	switch {
	case next.IsZero():
		return "Aucune mesure prévue"
	case !now.Before(next):
		return "Mesure en cours"
	}
	return "Mesure dans " + Duration(next.Sub(now))
}

// buildWindow : comme le Beacon, une fenêtre absente ou dont le reset est
// passé n'a pas de valeur ; une mesure ancienne garde la sienne, grisée.
func buildWindow(key, caption string, w *quota.Window, stale bool, now time.Time) WindowView {
	view := WindowView{Key: key, Caption: caption, Value: "--", Tone: ToneAbsent}
	switch {
	case w == nil:
		view.Reset = "donnée absente"
		return view
	case w.ResetKnown() && !now.Before(w.ResetsAt):
		view.Reset = "reset atteint"
		return view
	}
	percent := int(math.Round(w.Used * 100))
	view.Value = fmt.Sprintf("%d %%", percent)
	view.Arc = min(max(percent, 0), 100)
	switch {
	case stale:
		view.Tone = ToneStale
	case percent >= CriticalPercent:
		view.Tone = ToneCritical
	case percent >= WarningPercent:
		view.Tone = ToneWarning
	default:
		view.Tone = ToneNormal
	}
	if w.ResetKnown() {
		view.Reset = "reset dans " + Duration(w.ResetsAt.Sub(now)) + " · " + clock(w.ResetsAt, now)
	} else {
		view.Reset = "reset inconnu"
	}
	if w.Count != nil {
		view.Count = thousands(w.Count.Used) + " / " + thousands(w.Count.Limit)
	}
	return view
}

// footer : prochaine mesure, précédée de l'âge pour une mesure ancienne.
func footer(age time.Duration, stale bool, next, now time.Time) string {
	refresh := ""
	switch {
	case next.IsZero():
	case !now.Before(next):
		refresh = "Maj : en cours"
	default:
		refresh = "Maj : " + Duration(next.Sub(now))
	}
	if !stale {
		return refresh
	}
	if refresh == "" {
		return "mesuré il y a " + Duration(age)
	}
	return "il y a " + Duration(age) + " · " + refresh
}

// Duration écrit une durée comme le Beacon : « 3 j 4 h », « 2 h 05 »,
// « 12 min », « < 1 min ».
func Duration(d time.Duration) string {
	seconds := max(int64(d/time.Second), 0)
	minutes := seconds / 60
	hours := minutes / 60
	days := hours / 24
	switch {
	case days > 0 && hours%24 == 0:
		return fmt.Sprintf("%d j", days)
	case days > 0:
		return fmt.Sprintf("%d j %d h", days, hours%24)
	case hours > 0:
		return fmt.Sprintf("%d h %02d", hours, minutes%60)
	case minutes > 0:
		return fmt.Sprintf("%d min", minutes)
	}
	return "< 1 min"
}

// clock : « à 14:32 » le jour même, sinon « le 09/10 à 14:32 ».
func clock(t, now time.Time) string {
	t = t.In(now.Location())
	y1, m1, d1 := t.Date()
	y2, m2, d2 := now.Date()
	if y1 == y2 && m1 == m2 && d1 == d2 {
		return t.Format("à 15:04")
	}
	return t.Format("le 02/01 à 15:04")
}

// thousands : « 6 000 », « 12 345 678 ».
func thousands(n int64) string {
	if n < 0 {
		return "-" + thousands(-n)
	}
	text := fmt.Sprint(n)
	for i := len(text) - 3; i > 0; i -= 3 {
		text = text[:i] + " " + text[i:]
	}
	return text
}
