package quotas

import (
	"context"
	"errors"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/display"
)

const (
	// Tick : fréquence à laquelle Run compare l'heure murale à l'échéance.
	// Les minuteurs de Go s'arrêtent pendant la veille de l'ordinateur : une
	// mesure due part dans les 5 s du réveil, aucune si elle n'est pas due.
	Tick = 5 * time.Second
	// Recheck : réessai quand aucune requête n'est arrivée chez le
	// fournisseur (identifiants absents ou expirés, réseau injoignable) :
	// réessayer vite ne risque pas de 429.
	Recheck = time.Minute
	// KeychainRecheck : attente minimale après un accès au trousseau macOS
	// refusé ou resté sans réponse (au moins l'intervalle) : macOS ne retient
	// pas le refus et redemanderait l'autorisation à chaque lecture.
	KeychainRecheck = 30 * time.Minute
	// MaxBackoff borne l'attente doublée après des 429 sans Retry-After
	// (jamais moins que l'intervalle).
	MaxBackoff = 30 * time.Minute
	// MaxStateAge : une mesure gardée plus vieille n'est pas reprise.
	MaxStateAge = 24 * time.Hour
	// defaultInterval : l'endpoint de Claude renvoie des 429 persistants
	// quand on l'interroge chaque minute ; ces pourcentages bougent
	// lentement.
	defaultInterval = 10 * time.Minute
)

// Poller planifie les mesures d'un fournisseur, dans sa propre goroutine
// (Run) : échéance en heure murale, aléa de ±10 %, attente après un 429,
// état gardé sur disque entre deux lancements. Il publie chaque résultat
// dans le cœur (Publish) et garde chaque mesure réussie (History).
//
// Une mesure en échec ne remplace pas la dernière mesure réussie et ne la
// rajeunit pas. Un planificateur ne mesure que de vraies données : rien
// n'est jamais marqué Test.
//
// Configure et Details peuvent être appelés depuis d'autres goroutines
// pendant Run ; Poll, lui, n'est appelé que par une goroutine à la fois.
type Poller struct {
	Provider  string
	Meter     Meter
	StatePath string   // "" : rien gardé
	History   *History // nil : rien gardé
	Publish   func(core.Quota)
	Log       *log.Logger
	Now       func() time.Time
	Jitter    func(time.Duration) time.Duration // nil : ±10 %

	tick time.Duration // 0 : Tick (tests)

	// pubMu range les publications dans l'ordre des changements d'état ;
	// pris avant mu, et jamais pendant une mesure.
	pubMu sync.Mutex

	mu         sync.Mutex
	interval   time.Duration // 0 : defaultInterval
	staleAfter time.Duration // 0 : display.StaleAfter
	next       time.Time     // prochaine mesure, heure murale ; zéro : tout de suite
	backoff    time.Duration // dernière attente après 429, gardée pour la doubler jusqu'à une réussite
	measure    *savedMeasure // dernière mesure réussie
	status     core.QuotaStatus
	incident   *Incident
	published  bool
	runs       int    // Run en cours (compteur) : Configure peut republier
	logStatus  string // statut de la dernière ligne de journal ("" : ok)
	warnings   []string
	stateErr   string
}

// Details : l'état du planificateur, pour l'onglet Quotas (hors du modèle
// du cœur).
type Details struct {
	Provider string
	Origin   string // Meter.Describe()
	Interval time.Duration
	Enabled  bool             // rempli par le gestionnaire
	Stopped  string           // raison quand arrêté ; vide sinon
	NextAt   time.Time        // zéro : tout de suite
	Status   core.QuotaStatus // dernier statut publié ; vide avant la première mesure
	Backoff  time.Duration    // attente après 429 en cours ; 0 sinon
	Incident *Incident
}

// Incident : la dernière mesure en échec. Gardé après une réussite (c'est le
// « dernier incident ») et dans le fichier d'état.
type Incident struct {
	At      time.Time `json:"at"`
	Text    string    `json:"text"` // français, sans secret
	RetryAt time.Time `json:"retry_at"`
	// RateLimited : l'incident est un 429 ; tant qu'il est le dernier, une
	// attente après 429 est en cours (Details.Backoff).
	RateLimited bool `json:"rate_limited,omitempty"`
}

// Configure change à chaud l'intervalle et le seuil « périmé » (zéro :
// inchangé). Un intervalle raccourci ramène l'échéance au plus à maintenant
// + maxWait (intervalle, dernière attente après 429, attente après un
// trousseau refusé) : il n'écourte jamais ces attentes ; un intervalle
// allongé ne les repousse pas. Le quota
// déjà publié est republié si l'échéance ou le seuil change, et seulement
// pendant Run : arrêté (désactivé), le cœur garde ce que le gestionnaire y
// a mis.
func (p *Poller) Configure(interval, staleAfter time.Duration) {
	p.pubMu.Lock()
	defer p.pubMu.Unlock()
	p.mu.Lock()
	changed := false
	if interval > 0 && interval != p.interval {
		p.interval = interval
		if limit := p.now().Add(p.maxWait()); !p.next.IsZero() && p.next.After(limit) {
			p.next = limit
			p.saveState()
			changed = true
		}
	}
	if staleAfter > 0 && staleAfter != p.staleAfter {
		p.staleAfter = staleAfter
		changed = true
	}
	republish := changed && p.published && p.runs > 0
	q := p.quota()
	p.mu.Unlock()
	if republish {
		p.publish(q)
	}
}

// Run reprend l'état gardé (et publie la mesure reprise), puis mesure à
// chaque échéance jusqu'à l'annulation de ctx. Une mesure en cours est
// abandonnée sans rien changer.
func (p *Poller) Run(ctx context.Context) {
	p.addRun(1)
	defer p.addRun(-1)
	p.loadState()
	every := p.tick
	if every <= 0 {
		every = Tick
	}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		if p.due() {
			p.Poll(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Poll fait une mesure, planifie la suivante, publie le résultat et rend
// l'attente choisie :
//   - requête réussie, ou erreur après connexion (500, délai, accès
//     refusé…) : l'intervalle ± 10 % ; seule une réussite remet l'attente
//     après 429 à zéro (toute autre erreur la garde : un 429 suivant la
//     double) ;
//   - limité (429) : Retry-After s'il est non nul, tel quel mais jamais
//     moins que l'intervalle ; sinon l'attente doublée à chaque 429, de
//     2 × l'intervalle jusqu'à MaxBackoff, jamais moins que l'intervalle,
//     ± 10 % ;
//   - aucune requête (identifiants absents ou expirés), requête restée sur
//     le PC (erreur dial), identifiants perdus constatés après un 401 :
//     Recheck ;
//   - accès au trousseau macOS refusé ou sans réponse : max(intervalle,
//     KeychainRecheck), une seule demande d'autorisation par attente ;
//   - mesure coupée (ctx annulé) : rien ne change, rend 0.
func (p *Poller) Poll(ctx context.Context) time.Duration {
	res, err := p.Meter.Measure(ctx)
	if ctx.Err() != nil {
		return 0
	}

	p.pubMu.Lock()
	defer p.pubMu.Unlock()
	p.mu.Lock()
	now := p.now()
	interval := p.effectiveInterval()

	var wait time.Duration
	var limited *RateLimited
	switch {
	case errors.As(err, &limited):
		if limited.RetryAfter > 0 {
			p.backoff = max(limited.RetryAfter, interval)
			wait = p.backoff
		} else {
			p.backoff = max(min(max(2*p.backoff, 2*interval), MaxBackoff), interval)
			wait = p.jitter(p.backoff)
		}
	case keychainDenied(err):
		wait = max(interval, KeychainRecheck)
	case !res.Requested || unreached(err) || waitsForCredentials(err):
		wait = Recheck
	default:
		wait = p.jitter(interval)
	}
	p.next = now.Add(wait)

	p.logWarnings(res.Warnings)
	if err == nil {
		at := res.MeasuredAt
		if at.IsZero() {
			at = now
		}
		p.measure = &savedMeasure{MeasuredAt: at.Round(0), Windows: slices.Clone(res.Windows)}
		p.status = core.QuotaOK
		p.backoff = 0 // seule une réussite remet l'attente après 429 à zéro
		p.History.Record(p.Provider, at, res.Windows)
	} else {
		p.status = publishedStatus(err, p.measure != nil)
		p.incident = &Incident{At: now, Text: incidentText(err, p.next), RetryAt: p.next, RateLimited: limited != nil}
	}
	p.logOutcome(err)
	p.saveState()
	q := p.quota()
	p.mu.Unlock()
	p.publish(q)
	return wait
}

// Details rend l'état du planificateur ; ne bloque jamais sur une mesure.
func (p *Poller) Details() Details {
	p.mu.Lock()
	defer p.mu.Unlock()
	d := Details{Provider: p.Provider, Interval: p.effectiveInterval(), NextAt: p.next, Status: p.status}
	if p.incident != nil && p.incident.RateLimited {
		d.Backoff = p.backoff // 0 après une réussite
	}
	if p.Meter != nil {
		// Describe ne lit que des champs fixés à la construction : sans
		// risque pendant une mesure.
		d.Origin = p.Meter.Describe()
	}
	if p.incident != nil {
		inc := *p.incident
		d.Incident = &inc
	}
	return d
}

// publishedStatus : statut publié après une erreur. Une action de l'utilisateur
// donne son statut ; une erreur passagère garde « ok » s'il reste une
// mesure (elle deviendra périmée), « unavailable » sinon.
func publishedStatus(err error, hasMeasure bool) core.QuotaStatus {
	var unavailable *Unavailable
	switch {
	case errors.As(err, &unavailable):
		return unavailable.Status
	case hasMeasure:
		return core.QuotaOK
	}
	return core.QuotaUnavailable
}

// incidentText : texte français de l'erreur, sans secret (les erreurs des
// mesureurs ne citent ni le jeton ni le corps des réponses). Un 429 dit
// quand part la prochaine tentative.
func incidentText(err error, next time.Time) string {
	var limited *RateLimited
	var unavailable *Unavailable
	switch {
	case errors.As(err, &limited):
		return err.Error() + " ; prochaine tentative à " + next.Format("15:04")
	case errors.As(err, &unavailable):
		return err.Error()
	}
	return "mesure impossible : " + err.Error()
}

// unreached : la requête n'a pas quitté le PC (nom introuvable, réseau
// injoignable, connexion refusée). Une erreur après la connexion (délai,
// TLS, réponse coupée) a pu être comptée par le fournisseur : elle attend
// l'intervalle.
func unreached(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial"
}

// waitsForCredentials : identifiants expirés ou introuvables constatés après
// une requête (401 puis relecture) ; la mesure suivante les relit sans
// requête. Un jeton refusé attend l'intervalle : chaque essai est une
// requête.
func waitsForCredentials(err error) bool {
	var unavailable *Unavailable
	return errors.As(err, &unavailable) && unavailable.Status != core.QuotaAuthRefused
}

// keychainDenied : la fenêtre d'autorisation du trousseau macOS a été
// refusée ou laissée sans réponse ; la relire tout de suite la ferait
// réapparaître.
func keychainDenied(err error) bool {
	var unavailable *Unavailable
	return errors.As(err, &unavailable) && unavailable.Status == core.QuotaKeychainDenied
}

// logOutcome : une ligne à chaque 429 (avec la prochaine tentative), une au
// changement de statut (sous mu).
func (p *Poller) logOutcome(err error) {
	status := ""
	var limited *RateLimited
	switch {
	case err == nil:
	case errors.As(err, &limited):
		status = "rate_limited"
	default:
		status = string(publishedStatus(err, false))
	}
	switch {
	case status == "rate_limited":
		p.logf("%s", p.incident.Text)
	case status == p.logStatus:
	case status == "":
		p.logf("mesure rétablie")
	default:
		p.logf("%s", p.incident.Text)
	}
	p.logStatus = status
}

// logWarnings : les avertissements d'une mesure, une fois tant qu'ils se
// répètent (sous mu).
func (p *Poller) logWarnings(warnings []string) {
	if slices.Equal(warnings, p.warnings) {
		return
	}
	for _, w := range warnings {
		if !slices.Contains(p.warnings, w) {
			p.logf("%s", w)
		}
	}
	p.warnings = slices.Clone(warnings)
}

func (p *Poller) logf(format string, args ...any) {
	logger := p.Log
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	logger.Printf("quotas "+p.Provider+" : "+format, args...)
}

// quota : ce que voit le cœur (sous mu).
func (p *Poller) quota() core.Quota {
	stale := p.staleAfter
	if stale <= 0 {
		stale = display.StaleAfter
	}
	q := core.Quota{Provider: p.Provider, Status: p.status, NextAt: p.next, StaleAfterS: int(stale / time.Second)}
	if q.Status == "" {
		q.Status = core.QuotaOK
	}
	if p.measure != nil {
		q.Windows, q.MeasuredAt = slices.Clone(p.measure.Windows), p.measure.MeasuredAt
	}
	return q
}

// publish envoie q au cœur (sous pubMu, hors de mu).
func (p *Poller) publish(q core.Quota) {
	if p.Publish == nil {
		return
	}
	p.Publish(q)
	p.mu.Lock()
	p.published = true
	p.mu.Unlock()
}

func (p *Poller) addRun(n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.runs += n
}

// due dit si la mesure est due. L'échéance est d'abord ramenée au plus à
// maintenant + longestWait (comme au démarrage) : une horloge reculée en
// marche ne suspend pas la mesure pendant le temps reculé. L'échéance ramenée
// est enregistrée et republiée.
func (p *Poller) due() bool {
	p.pubMu.Lock()
	defer p.pubMu.Unlock()
	p.mu.Lock()
	now := p.now()
	clamped := false
	if limit := now.Add(p.longestWait()); p.next.After(limit) {
		p.next = limit
		p.saveState()
		clamped = true
	}
	due := !now.Before(p.next)
	republish := clamped && p.published
	q := p.quota()
	p.mu.Unlock()
	if republish {
		p.publish(q)
	}
	return due
}

// maxWait : la plus longue attente que Poll peut choisir dans l'état
// présent, sans l'aléa : intervalle, attente après 429, et KeychainRecheck
// après un trousseau refusé (sous mu).
func (p *Poller) maxWait() time.Duration {
	wait := max(p.effectiveInterval(), p.backoff)
	if p.status == core.QuotaKeychainDenied {
		wait = max(wait, KeychainRecheck)
	}
	return wait
}

// longestWait : maxWait, aléa de 10 % compris (sous mu).
func (p *Poller) longestWait() time.Duration {
	return time.Duration(float64(p.maxWait()) * 1.1)
}

func (p *Poller) effectiveInterval() time.Duration {
	if p.interval <= 0 {
		return defaultInterval
	}
	return p.interval
}

// now : heure murale (Round(0) : sans horloge monotone, qui s'arrête en
// veille).
func (p *Poller) now() time.Time {
	if p.Now != nil {
		return p.Now().Round(0)
	}
	return time.Now().Round(0)
}

// jitter : ±10 %, pour ne pas toujours interroger à la même seconde.
func (p *Poller) jitter(d time.Duration) time.Duration {
	if p.Jitter != nil {
		return p.Jitter(d)
	}
	return time.Duration(float64(d) * (0.9 + 0.2*rand.Float64()))
}
