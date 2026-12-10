package web

import (
	"fmt"
	"html/template"
	"strings"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/charts"
	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/display"
	"github.com/jbwittner/agent_beacon/server/internal/quotas"
)

// Onglet Quotas (/quotas) et lignes des planificateurs de l'onglet Statut.
//
// Rendu à chaque changement du cœur et toutes les 15 s, comme le reste de la
// page : il ne lit que le cœur et Server.Quotas
// (le code des Quotas n'ajoute aucune lecture de la configuration, et
// QuotaDetails ne doit jamais attendre liveConfig : l'enregistrement des
// réglages tient son verrou pendant qu'un planificateur publie peut-être un
// quota ; core.notify ne bloquant jamais, le Config.Form() existant de
// view() ne peut pas s'interbloquer). Les dates sont à
// la minute près, et les graphes s'arrêtent à la minute : le morceau n'est
// renvoyé que si la minute ou les données changent.

// QuotaDetails : le détail des planificateurs de quotas et l'historique des
// mesures, que *quotas.Manager et *quotas.Demo savent donner.
type QuotaDetails interface {
	Details() []quotas.Details
	Since(provider string, from time.Time) []quotas.Point
}

// quotaCard : la carte d'un fournisseur dans l'onglet Quotas.
type quotaCard struct {
	Provider string
	Name     string
	Test     bool
	// State : statut en clair (« À jour », « Périmé », « Jeton expiré : ouvre
	// Claude Code »…) ; StateClass : classe de son badge.
	State      string
	StateClass string
	// Key : clé qui désactive ce fournisseur, quand il l'est ; vide sinon.
	Key         string
	Measured    when
	MeasuredAgo string
	Next        when   // prochaine mesure ; zéro : inconnue ou sans objet
	NextIn      string // « dans 8 min », « en cours »
	Windows     []quotaWindow
	Origin      string // origine des identifiants
	Interval    string // « toutes les 10 min »
	Backoff     *when  // fin de l'attente après 429 en cours ; nil : pas d'attente
	Incident    *incidentView
	Chart       template.HTML // graphe SVG ; vide : pas d'historique
}

// quotaWindow : une fenêtre, et sa réinitialisation en date.
type quotaWindow struct {
	display.WindowView
	ResetAt when
}

// incidentView : la dernière mesure en échec.
type incidentView struct {
	At    when
	Text  string
	Retry when
}

// quotaLine : la ligne d'un planificateur dans l'onglet Statut.
type quotaLine struct {
	Name    string
	Running bool
	Text    string // « mesure toutes les 10 min », « arrêtée : désactivée (…) »
	Until   *when  // « en attente après 429 jusqu'à … » ; nil : pas d'attente
	Next    when   // prochaine mesure
}

// chartSeries : les courbes du graphe d'un fournisseur (fenêtre, légende).
type chartSeries []struct{ key, caption string }

var chartSpecs = map[string]chartSeries{
	quotas.Claude:  {{core.WindowFiveHour, "5 h"}, {core.WindowSevenDay, "7 jours"}},
	quotas.Copilot: {{core.WindowMonth, "crédits du mois"}},
}

// period : la période des graphes de l'onglet Quotas, la même pour tous,
// choisie par /quotas?periode=<Value>.
type period struct {
	Value string
	Span  time.Duration
	Title string
}

// periods : la rangée de l'onglet, dans l'ordre ; 7 j par défaut.
var periods = []period{
	{"35j", 35 * 24 * time.Hour, "35 derniers jours"},
	{"7j", 7 * 24 * time.Hour, "7 derniers jours"},
	{"48h", 48 * time.Hour, "48 dernières heures"},
	{"24h", 24 * time.Hour, "24 dernières heures"},
	{"3h", 3 * time.Hour, "3 dernières heures"},
	{"1h", time.Hour, "Dernière heure"},
}

var defaultPeriod = periods[1]

// parsePeriod : la période de cette valeur ; absente ou inconnue : 7 j.
func parsePeriod(value string) period {
	for _, p := range periods {
		if p.Value == value {
			return p
		}
	}
	return defaultPeriod
}

// Label : le texte du bouton, « 35 j », « 1 h » (espace insécable).
func (p period) Label() string {
	n := strings.TrimRight(p.Value, "jh")
	return n + "\u00a0" + p.Value[len(n):]
}

// periodLink : un bouton de la rangée.
type periodLink struct {
	period
	Current bool
}

// quotaCards : Claude et Copilot toujours, puis tout autre fournisseur qui a
// une mesure dans le cœur.
func (s *Server) quotaCards(snap core.Snapshot, details map[string]quotas.Details, per period, now time.Time) []quotaCard {
	providers := []string{quotas.Claude, quotas.Copilot}
	for _, p := range usedProviders(snap) {
		if !measured[p] && quotaOf(snap, p) != nil {
			providers = append(providers, p)
		}
	}
	to := chartsTo(now)
	var out []quotaCard
	for _, p := range providers {
		q := quotaOf(snap, p)
		d, hasDetails := details[p]
		qv := display.Quota(p, q, now)
		c := quotaCard{Provider: p, Name: qv.Name, Test: qv.Test}
		disabled := (q != nil && q.Status == core.QuotaDisabled) || (hasDetails && !d.Enabled)
		c.State, c.StateClass = quotaState(p, q, qv, disabled)
		if disabled && measured[p] {
			c.Key = "quotas." + p + ".enabled"
		}
		if q != nil {
			c.Measured, c.MeasuredAgo = stamp(q.MeasuredAt, now), ago(q.MeasuredAt, now)
		}
		for _, w := range qv.Windows {
			qw := quotaWindow{WindowView: w}
			for _, x := range q.Windows { // qv.Windows vide sans quota : q non nil ici
				if x.Name == w.Name {
					qw.ResetAt = stamp(x.ResetAt, now)
				}
			}
			c.Windows = append(c.Windows, qw)
		}
		if !disabled {
			next := time.Time{}
			if q != nil {
				next = q.NextAt
			}
			if next.IsZero() && hasDetails {
				next = d.NextAt
			}
			if !next.IsZero() {
				c.Next, c.NextIn = stamp(next, now), nextIn(next, now)
			}
		}
		if hasDetails {
			c.Origin = d.Origin
			if d.Enabled {
				c.Interval = every(d.Interval)
				if u, ok := backoffUntil(d); ok {
					w := stamp(u, now)
					c.Backoff = &w
				}
			}
			if i := d.Incident; i != nil && !oldIncident(*i, q, now) {
				c.Incident = &incidentView{At: stamp(i.At, now), Text: i.Text, Retry: stamp(i.RetryAt, now)}
			}
		}
		if series, ok := chartSpecs[p]; ok && s.Quotas != nil {
			c.Chart = template.HTML(charts.SVG(chartOf(series, per, s.Quotas.Since(p, to.Add(-per.Span)), to)))
		}
		out = append(out, c)
	}
	return out
}

// quotaLines : une ligne par planificateur, pour l'onglet Statut.
func quotaLines(details []quotas.Details, now time.Time) []quotaLine {
	var out []quotaLine
	for _, d := range details {
		l := quotaLine{Name: display.ProviderName(d.Provider), Running: d.Enabled}
		if !d.Enabled {
			l.Text = "arrêtée : " + d.Stopped
			out = append(out, l)
			continue
		}
		if d.Origin == quotas.DemoOrigin {
			l.Text = "données de test, aucune mesure"
			out = append(out, l)
			continue
		}
		l.Text = "mesure " + every(d.Interval)
		if d.Status == core.QuotaKeychainDenied {
			l.Text = "mesure suspendue : accès au trousseau refusé, " + keychainAdvice
		}
		if u, ok := backoffUntil(d); ok {
			w := stamp(u, now)
			l.Until = &w
		} else {
			l.Next = stamp(d.NextAt, now)
		}
		out = append(out, l)
	}
	return out
}

// quotaState : le statut en clair, suivant display.StatusTexts mais en une
// phrase qui dit quoi faire, et la classe de son badge.
func quotaState(provider string, q *core.Quota, qv display.QuotaView, disabled bool) (string, string) {
	claude := provider == quotas.Claude
	switch {
	case disabled:
		return "Désactivé dans les réglages", "stopped"
	case q == nil:
		return "En attente de données", "starting"
	}
	switch q.Status {
	case core.QuotaOK:
		if qv.Stale {
			return "Périmé", "stopped"
		}
		return "À jour", "ok"
	case core.QuotaTokenExpired:
		if claude {
			const s = "Jeton expiré : lance claude dans un terminal (Claude Desktop ne le renouvelle pas)"
			if display.KeepsValues(*q) {
				return s + ", dernière mesure gardée", "stopped"
			}
			return s, "error"
		}
	case core.QuotaAuthRefused:
		if claude {
			return "Accès refusé : reconnecte Claude Code", "error"
		}
		return "Accès refusé : reconnecte Copilot dans opencode", "error"
	case core.QuotaNoCredentials:
		if claude {
			return "Identifiants introuvables : connecte-toi à Claude Code", "stopped"
		}
		return "Identifiants introuvables : connecte Copilot dans opencode", "stopped"
	case core.QuotaKeychainDenied:
		if claude {
			return "Accès au trousseau refusé : " + keychainAdvice, "error"
		}
	}
	return "Quotas indisponibles : voir le dernier incident et le journal", "error"
}

// backoffUntil : la fin de l'attente après 429 en cours.
func backoffUntil(d quotas.Details) (time.Time, bool) {
	if d.Backoff <= 0 {
		return time.Time{}, false
	}
	if !d.NextAt.IsZero() {
		return d.NextAt, true
	}
	if d.Incident != nil && !d.Incident.RetryAt.IsZero() {
		return d.Incident.RetryAt, true
	}
	return time.Time{}, false
}

// every : « toutes les 10 min » (« toutes les 30 s » sous la minute).
func every(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("toutes les %d s", int(d/time.Second))
	}
	return fmt.Sprintf("toutes les %d min", int(d/time.Minute))
}

// nextIn : « dans 8 min », « en cours » quand l'échéance est passée.
func nextIn(t, now time.Time) string {
	if !t.After(now) {
		return "en cours"
	}
	return "dans " + display.FormatDuration(t.Sub(now))
}

// chartOf : le graphe d'un fournisseur, de to - per.Span à to ; chaque
// fenêtre mesurée devient un point de sa courbe (en %).
func chartOf(series chartSeries, per period, points []quotas.Point, to time.Time) charts.Chart {
	c := charts.Chart{Title: per.Title, From: to.Add(-per.Span), To: to}
	for _, sp := range series {
		serie := charts.Series{Key: sp.key, Caption: sp.caption}
		for _, p := range points {
			if v, ok := p.Windows[sp.key]; ok {
				serie.Points = append(serie.Points, charts.Point{At: p.At, Value: v.Used * 100})
			}
		}
		c.Series = append(c.Series, serie)
	}
	return c
}

// quotaOf : le quota de p dans le cœur ; nil : aucun.
func quotaOf(snap core.Snapshot, p string) *core.Quota {
	for i := range snap.Quotas {
		if snap.Quotas[i].Provider == p {
			return &snap.Quotas[i]
		}
	}
	return nil
}

// keychainAdvice : quoi faire quand l'accès au trousseau macOS a été refusé
// ou laissé sans réponse (le planificateur attend alors au moins 30 min
// avant de redemander).
const keychainAdvice = "autorise agent-beacon dans la fenêtre de macOS, ou désactive quotas.claude.enabled"

// chartsTo : le bord droit des graphes, la minute suivante : stable dans la
// minute (le morceau n'est renvoyé que si la minute ou les données
// changent), et une mesure toute fraîche est déjà sur la courbe.
func chartsTo(now time.Time) time.Time {
	return now.Truncate(time.Minute).Add(time.Minute)
}

// incidentMaxAge : au-delà, un incident suivi d'une mesure réussie n'est
// plus montré (il reste dans le fichier d'état).
const incidentMaxAge = 24 * time.Hour

// oldIncident : l'incident a plus de incidentMaxAge et une mesure a réussi
// depuis.
func oldIncident(i quotas.Incident, q *core.Quota, now time.Time) bool {
	return now.Sub(i.At) > incidentMaxAge && q != nil && i.At.Before(q.MeasuredAt)
}

// repriseView : la ligne « Reprise de beacon-host » de l'onglet Statut.
type repriseView struct {
	At       when
	Imported string   // « 6 011 mesures reprises »
	States   []string // « Claude : repris », « Copilot : absent »
}

// repriseView : le bilan lu au démarrage ; sans témoin : nil (la page ne montre rien).
func (s *Server) repriseView(now time.Time) *repriseView {
	r := s.Reprise
	if r == nil {
		return nil
	}
	v := &repriseView{At: stamp(r.At, now), Imported: display.Thousands(r.History.Imported) + " mesures reprises"}
	for _, p := range []string{quotas.Claude, quotas.Copilot} {
		if st, ok := r.State[p]; ok {
			v.States = append(v.States, display.ProviderName(p)+" : "+st)
		}
	}
	return v
}
