package claude

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"sync"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

const (
	// DefaultInterval : une mesure toutes les 10 min. L'endpoint renvoie des 429
	// persistants quand on l'interroge chaque minute (problème connu chez
	// Claude Code) ; ces pourcentages bougent lentement.
	DefaultInterval = 10 * time.Minute
	// TokenMargin : un jeton qui expire dans moins de 60 s fait relire le
	// stockage de Claude Code avant l'appel (décision JB).
	TokenMargin = 60 * time.Second
	// MaxBackoff borne l'attente après des 429 sans Retry-After.
	MaxBackoff = 30 * time.Minute
	// CredentialRecheck : tant que le jeton est expiré ou introuvable, le
	// stockage est relu à ce rythme (sans requête) pour reprendre vite après
	// son renouvellement par Claude Code.
	CredentialRecheck = time.Minute
	// schedulerTick : fréquence à laquelle Run compare l'heure à l'échéance.
	schedulerTick = 5 * time.Second
)

// ErrTokenExpired : le jeton relu est expiré. Claude Code le renouvellera à
// sa prochaine utilisation ; aucune requête n'est faite avec un jeton expiré.
var ErrTokenExpired = errors.New("jeton Claude Code expiré : ouvrir Claude Code pour le renouveler")

// ErrAuthRefused : un 401 persiste après relecture des identifiants.
var ErrAuthRefused = errors.New("jeton refusé par Anthropic (401) même après relecture des identifiants")

// Fetcher rend le corps de la réponse de l'endpoint des quotas (Client).
type Fetcher interface {
	Fetch(ctx context.Context, token string) ([]byte, error)
}

// Source mesure les quotas Claude à intervalle régulier, dans sa propre
// goroutine (Run), et implémente feed.Source : la liaison USB lit le dernier
// résultat sans jamais attendre le réseau.
//
// Une mesure en échec ne remplace pas la dernière mesure réussie et ne la
// rajeunit pas (#7). Une erreur qui demande une action de l'utilisateur
// (jeton expiré, refusé, identifiants absents) est rendue sous forme de
// *quota.UnavailableError.
type Source struct {
	Store    CredentialStore
	Client   Fetcher
	Interval time.Duration
	Now      func() time.Time
	// StatePath : fichier où garder l'échéance, le backoff et la dernière
	// mesure entre deux lancements ("" : rien n'est gardé).
	StatePath string
	// Jitter remplace le ±10 % (tests).
	Jitter func(time.Duration) time.Duration

	// Utilisés par la seule goroutine de mesure.
	creds    Credentials // jeton en mémoire seulement
	hasCreds bool
	backoff  time.Duration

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
//   - sans requête (jeton expiré ou introuvable) : CredentialRecheck. Le
//     stockage est relu, Anthropic n'est pas appelé.
func (s *Source) Poll(ctx context.Context) time.Duration {
	snap, warnings, requested, err := s.measure(ctx)

	s.mu.Lock()
	defer s.mu.Unlock()
	// Un même avertissement à chaque mesure ne se journalise qu'une fois.
	if !slices.Equal(warnings, s.lastWarnings) {
		s.warnings = append(s.warnings, warnings...)
		s.lastWarnings = warnings
	}
	s.err = err

	var wait time.Duration
	var limited *RateLimitError
	switch {
	case errors.As(err, &limited):
		s.backoff = s.nextBackoff(limited.RetryAfter)
		wait = s.jitter(s.backoff)
		s.err = fmt.Errorf("%w ; prochaine mesure dans %s", err, wait.Round(time.Second))
	case !requested:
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

// jitter : ±10 %, pour ne pas toujours interroger à la même seconde.
func (s *Source) jitter(d time.Duration) time.Duration {
	if s.Jitter != nil {
		return s.Jitter(d)
	}
	return time.Duration(float64(d) * (0.9 + 0.2*rand.Float64()))
}

// nextBackoff : Retry-After s'il est donné (une valeur nulle, fréquente sur cet
// endpoint, ne veut rien dire et est ignorée), sinon le double de l'attente
// précédente, jamais moins que l'intervalle ni plus que MaxBackoff.
func (s *Source) nextBackoff(retryAfter time.Duration) time.Duration {
	if retryAfter > 0 {
		return max(retryAfter, s.interval())
	}
	if s.backoff == 0 {
		return min(2*s.interval(), MaxBackoff)
	}
	return min(2*s.backoff, MaxBackoff)
}

// measure applique le cycle de vie du jeton décidé par JB : relecture du
// stockage si le jeton manque ou expire dans moins de TokenMargin, pas de
// requête avec un jeton expiré, et après un 401 une seule relecture suivie
// d'un seul nouvel essai.
func (s *Source) measure(ctx context.Context) (snap *quota.Snapshot, warnings []string, requested bool, err error) {
	now := s.Now()
	if !s.hasCreds || !s.creds.ExpiresAt.IsZero() && s.creds.ExpiresAt.Sub(now) < TokenMargin {
		w, err := s.reload(ctx, now)
		warnings = append(warnings, w...)
		if err != nil {
			return nil, warnings, false, err
		}
	}

	requested = true
	body, err := s.Client.Fetch(ctx, s.creds.AccessToken)
	if errors.Is(err, ErrUnauthorized) {
		w, reloadErr := s.reload(ctx, s.Now())
		warnings = append(warnings, w...)
		if reloadErr != nil {
			return nil, warnings, requested, reloadErr
		}
		body, err = s.Client.Fetch(ctx, s.creds.AccessToken)
		if errors.Is(err, ErrUnauthorized) {
			return nil, warnings, requested, &quota.UnavailableError{Status: quota.AuthRefused, Err: ErrAuthRefused}
		}
	}
	if errors.Is(err, ErrForbidden) {
		return nil, warnings, requested, &quota.UnavailableError{Status: quota.AuthRefused, Err: err}
	}
	if err != nil {
		return nil, warnings, requested, err
	}

	// Daté de la réponse réussie, pas de la retransmission. Heure murale :
	// l'âge doit compter le temps passé en veille.
	snap, w, err := ParseUsage(body, s.Now().Round(0))
	return snap, append(warnings, w...), requested, err
}

// reload relit le stockage de Claude Code. Un jeton relu déjà expiré rend
// ErrTokenExpired.
func (s *Source) reload(ctx context.Context, now time.Time) ([]string, error) {
	creds, warnings, err := s.Store.Read(ctx)
	if err != nil {
		s.creds, s.hasCreds = Credentials{}, false
		return warnings, &quota.UnavailableError{Status: quota.NoCredentials, Err: err}
	}
	s.creds, s.hasCreds = creds, true
	if creds.Expired(now) {
		return warnings, &quota.UnavailableError{Status: quota.TokenExpired, Err: ErrTokenExpired}
	}
	return warnings, nil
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
	return a.Test == b.Test && sameWindow(a.FiveHour, b.FiveHour) && sameWindow(a.SevenDay, b.SevenDay)
}

func sameWindow(a, b *quota.Window) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Used == b.Used && a.ResetsAt.Equal(b.ResetsAt)
}

func (s *Source) interval() time.Duration {
	if s.Interval <= 0 {
		return DefaultInterval
	}
	return s.Interval
}
