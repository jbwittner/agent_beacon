package claude

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

const (
	// DefaultInterval : une mesure par minute, premier essai demandé par #14
	// (pas un SLA).
	DefaultInterval = time.Minute
	// TokenMargin : un jeton qui expire dans moins de 60 s fait relire le
	// stockage de Claude Code avant l'appel (décision JB).
	TokenMargin = 60 * time.Second
	// MaxBackoff borne l'attente après un 429 sans Retry-After.
	MaxBackoff = 10 * time.Minute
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
}

// Run mesure tout de suite, puis à chaque intervalle, et dès le réveil de
// l'ordinateur, jusqu'à l'annulation de ctx.
func (s *Source) Run(ctx context.Context) {
	check := time.NewTicker(wakeCheck)
	defer check.Stop()
	for {
		next := time.NewTimer(s.Poll(ctx))
		more := waitNext(ctx, next.C, check.C)
		next.Stop()
		if !more {
			return
		}
	}
}

const (
	// wakeCheck : fréquence à laquelle Run regarde si l'ordinateur sort de veille.
	wakeCheck = 5 * time.Second
	// wakeGap : avance de l'heure murale sur l'horloge monotone au-delà de
	// laquelle l'ordinateur est considéré comme sorti de veille.
	wakeGap = 30 * time.Second
)

// waitNext attend la prochaine mesure. Les minuteurs de Go suivent l'horloge
// monotone, arrêtée pendant la veille : sans ce contrôle, la mesure d'avant
// la veille resterait la dernière jusqu'à la fin de l'intervalle, compté en
// temps éveillé. Faux si ctx est annulé.
func waitNext(ctx context.Context, next, check <-chan time.Time) bool {
	last := time.Now()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-next:
			return true
		case <-check:
			now := time.Now()
			if slept(now.Round(0).Sub(last.Round(0)), now.Sub(last)) {
				return true
			}
			last = now
		}
	}
}

// slept dit si l'ordinateur a dormi entre deux relevés : l'heure murale a
// avancé nettement plus que l'horloge monotone. Un recalage NTP vers l'avant
// peut aussi le déclencher : une mesure en plus, sans conséquence.
func slept(wall, monotonic time.Duration) bool {
	return wall-monotonic > wakeGap
}

// Poll fait une mesure et rend l'attente avant la suivante.
func (s *Source) Poll(ctx context.Context) time.Duration {
	snap, warnings, err := s.measure(ctx)

	s.mu.Lock()
	defer s.mu.Unlock()
	// Un même avertissement à chaque mesure ne se journalise qu'une fois.
	if !slices.Equal(warnings, s.lastWarnings) {
		s.warnings = append(s.warnings, warnings...)
		s.lastWarnings = warnings
	}
	s.err = err

	var limited *RateLimitError
	switch {
	case errors.As(err, &limited):
		s.backoff = s.nextBackoff(limited.RetryAfter)
		s.err = fmt.Errorf("%w ; prochaine mesure dans %s", err, s.backoff)
		return s.backoff
	case err != nil:
		s.backoff = 0
		return s.interval()
	}
	s.backoff = 0
	if !sameValues(s.current, snap) {
		s.changed = true
	}
	s.current = snap
	return s.interval()
}

// nextBackoff : Retry-After s'il est donné, sinon le double de l'attente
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
func (s *Source) measure(ctx context.Context) (*quota.Snapshot, []string, error) {
	var warnings []string
	now := s.Now()
	if !s.hasCreds || !s.creds.ExpiresAt.IsZero() && s.creds.ExpiresAt.Sub(now) < TokenMargin {
		w, err := s.reload(ctx, now)
		warnings = append(warnings, w...)
		if err != nil {
			return nil, warnings, err
		}
	}

	body, err := s.Client.Fetch(ctx, s.creds.AccessToken)
	if errors.Is(err, ErrUnauthorized) {
		w, reloadErr := s.reload(ctx, s.Now())
		warnings = append(warnings, w...)
		if reloadErr != nil {
			return nil, warnings, reloadErr
		}
		body, err = s.Client.Fetch(ctx, s.creds.AccessToken)
		if errors.Is(err, ErrUnauthorized) {
			return nil, warnings, &quota.UnavailableError{Status: quota.AuthRefused, Err: ErrAuthRefused}
		}
		if err != nil {
			return nil, warnings, err
		}
	}
	if errors.Is(err, ErrForbidden) {
		return nil, warnings, &quota.UnavailableError{Status: quota.AuthRefused, Err: err}
	}
	if err != nil {
		return nil, warnings, err
	}

	// Daté de la réponse réussie, pas de la retransmission.
	snap, w, err := ParseUsage(body, s.Now())
	return snap, append(warnings, w...), err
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
