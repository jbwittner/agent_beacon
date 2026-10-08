// Package poll planifie les mesures d'une source de quotas réelle (Claude,
// Copilot) : intervalle avec jitter, backoff après un 429, échéance en heure
// murale, état gardé sur disque entre deux lancements. La mesure elle-même
// (identifiants, requête, lecture de la réponse) est fournie par un Meter.
package poll

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"slices"
	"sync"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

const (
	// DefaultInterval : une mesure toutes les 10 min. L'endpoint de Claude
	// renvoie des 429 persistants quand on l'interroge chaque minute
	// (problème connu chez Claude Code) ; ces pourcentages bougent lentement.
	DefaultInterval = 10 * time.Minute
	// MaxBackoff borne l'attente après des 429 sans Retry-After.
	MaxBackoff = 30 * time.Minute
	// CredentialRecheck : tant que les identifiants sont expirés ou
	// introuvables, ils sont relus à ce rythme pour reprendre vite après leur
	// renouvellement. Même rythme quand le réseau est injoignable (réveil de
	// l'ordinateur, Wi-Fi pas encore revenu) : aucune requête n'est arrivée
	// chez le fournisseur, réessayer vite ne risque pas de 429.
	CredentialRecheck = time.Minute
	// schedulerTick : fréquence à laquelle Run compare l'heure à l'échéance.
	schedulerTick = 5 * time.Second
)

// Meter fait une mesure. `requested` dit si une requête est partie chez le
// fournisseur (faux : identifiants absents ou expirés, relus seulement).
// Une erreur qui demande une action de l'utilisateur est une
// *quota.UnavailableError ; un 429, une *quota.RateLimitError.
type Meter interface {
	Measure(ctx context.Context) (snap *quota.Snapshot, warnings []string, requested bool, err error)
}

// Source mesure les quotas à intervalle régulier, dans sa propre goroutine
// (Run), et implémente feed.Source : la liaison USB lit le dernier résultat
// sans jamais attendre le réseau.
//
// Une mesure en échec ne remplace pas la dernière mesure réussie et ne la
// rajeunit pas (#7).
type Source struct {
	Meter Meter
	// Provider : fournisseur mesuré, pour la mesure relue sur disque.
	Provider string
	Interval time.Duration
	Now      func() time.Time
	// StatePath : fichier où garder l'échéance, le backoff et la dernière
	// mesure entre deux lancements ("" : rien n'est gardé).
	StatePath string
	// Jitter remplace le ±10 % (tests).
	Jitter func(time.Duration) time.Duration

	backoff time.Duration // utilisé par la seule goroutine de mesure

	mu           sync.Mutex
	current      *quota.Snapshot
	changed      bool
	warnings     []string
	lastWarnings []string
	err          error
	next         time.Time // prochaine mesure prévue, heure murale
	saveErr      string
}

// Run planifie les mesures jusqu'à l'annulation de ctx. L'échéance est en
// heure murale et comparée toutes les 5 s : après une veille de l'ordinateur
// (pendant laquelle les minuteurs de Go s'arrêtent), une mesure due part dans
// les 5 s du réveil, sans requête en trop si elle n'est pas due. L'état gardé
// sur disque (StatePath) fait respecter l'échéance après un redémarrage.
func (s *Source) Run(ctx context.Context) {
	s.loadState()
	tick := time.NewTicker(schedulerTick)
	defer tick.Stop()
	for {
		if !s.Now().Round(0).Before(s.NextAt()) {
			s.Poll(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// NextAt rend l'heure de la prochaine mesure prévue (zéro : tout de suite).
func (s *Source) NextAt() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.next
}

// Poll fait une mesure, planifie la suivante et rend l'attente choisie :
//   - après une requête : l'intervalle, ±10 % ;
//   - après des 429 : Retry-After s'il est non nul, sinon un backoff doublé
//     à chaque fois, de 2 × l'intervalle jusqu'à MaxBackoff, ±10 % ;
//   - sans requête (identifiants expirés ou introuvables), ou requête restée
//     sur le PC (réseau injoignable) : CredentialRecheck. Les identifiants
//     sont relus, le fournisseur n'est pas appelé ;
//   - mesure interrompue par l'arrêt (ctx annulé) : rien n'est changé,
//     l'échéance gardée sur disque reste celle d'avant.
func (s *Source) Poll(ctx context.Context) time.Duration {
	snap, warnings, requested, err := s.Meter.Measure(ctx)
	if ctx.Err() != nil {
		return 0
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	// Un même avertissement à chaque mesure ne se journalise qu'une fois.
	if !slices.Equal(warnings, s.lastWarnings) {
		s.warnings = append(s.warnings, warnings...)
		s.lastWarnings = warnings
	}
	s.err = err

	var wait time.Duration
	var limited *quota.RateLimitError
	switch {
	case errors.As(err, &limited):
		s.backoff = s.nextBackoff(limited.RetryAfter)
		wait = s.jitter(s.backoff)
		s.err = fmt.Errorf("%w ; prochaine mesure dans %s", err, wait.Round(time.Second))
	case !requested || unreached(err) || waitsForCredentials(err):
		wait = CredentialRecheck
	default:
		s.backoff = 0
		wait = s.jitter(s.interval())
	}
	if err == nil {
		if !sameValues(s.current, snap) {
			s.changed = true
		}
		s.current = snap
	}
	s.next = s.Now().Round(0).Add(wait)
	s.saveState()
	return wait
}

// unreached : la requête n'a pas quitté le PC (nom introuvable, réseau
// injoignable, connexion refusée). Une erreur après la connexion (délai,
// TLS, réponse coupée) a pu être comptée par le fournisseur : elle attend
// l'intervalle.
func unreached(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial"
}

// waitsForCredentials : identifiants expirés ou introuvables, constatés
// après une requête (401 puis relecture). La mesure suivante les relit sans
// requête : autant la faire vite. Un jeton refusé (AuthRefused) attend
// l'intervalle, chaque essai étant une requête.
func waitsForCredentials(err error) bool {
	var unavailable *quota.UnavailableError
	return errors.As(err, &unavailable) && unavailable.Status != quota.AuthRefused
}

// jitter : ±10 %, pour ne pas toujours interroger à la même seconde.
func (s *Source) jitter(d time.Duration) time.Duration {
	if s.Jitter != nil {
		return s.Jitter(d)
	}
	return time.Duration(float64(d) * (0.9 + 0.2*rand.Float64()))
}

// nextBackoff : Retry-After s'il est donné (une valeur nulle, fréquente sur
// l'endpoint de Claude, ne veut rien dire et est ignorée), sinon le double de
// l'attente précédente, jamais moins que l'intervalle ni plus que MaxBackoff.
func (s *Source) nextBackoff(retryAfter time.Duration) time.Duration {
	if retryAfter > 0 {
		return max(retryAfter, s.interval())
	}
	if s.backoff == 0 {
		return min(2*s.interval(), MaxBackoff)
	}
	return min(2*s.backoff, MaxBackoff)
}

// Refresh implémente feed.Source : rend vrai une fois après chaque nouvelle
// valeur mesurée, les avertissements apparus depuis le dernier appel, et
// l'erreur de la dernière mesure (nil si elle a réussi).
func (s *Source) Refresh(time.Time) (bool, []string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed, warnings := s.changed, s.warnings
	s.changed, s.warnings = false, nil
	return changed, warnings, s.err
}

// Current rend la dernière mesure réussie, ou nil.
func (s *Source) Current() *quota.Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current
}

// sameValues : mêmes valeurs affichables (la date de mesure n'en fait pas
// partie : une mesure identique n'a pas à partir avant le prochain battement).
func sameValues(a, b *quota.Snapshot) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Test == b.Test && sameWindow(a.FiveHour, b.FiveHour) &&
		sameWindow(a.SevenDay, b.SevenDay) && sameWindow(a.Month, b.Month)
}

func sameWindow(a, b *quota.Window) bool {
	if a == nil || b == nil {
		return a == b
	}
	sameCount := a.Count == nil && b.Count == nil || a.Count != nil && b.Count != nil && *a.Count == *b.Count
	return a.Used == b.Used && a.ResetsAt.Equal(b.ResetsAt) && sameCount
}

func (s *Source) interval() time.Duration {
	if s.Interval <= 0 {
		return DefaultInterval
	}
	return s.Interval
}
