package claude

import (
	"context"
	"errors"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

// TokenMargin : un jeton qui expire dans moins de 60 s fait relire le
// stockage de Claude Code avant l'appel (décision JB).
const TokenMargin = 60 * time.Second

// ErrTokenExpired : le jeton relu est expiré. Claude Code le renouvellera à
// sa prochaine utilisation ; aucune requête n'est faite avec un jeton expiré.
var ErrTokenExpired = errors.New("jeton Claude Code expiré : ouvrir Claude Code pour le renouveler")

// ErrAuthRefused : un 401 persiste après relecture des identifiants.
var ErrAuthRefused = errors.New("jeton refusé par Anthropic (401) même après relecture des identifiants")

// Fetcher rend le corps de la réponse de l'endpoint des quotas (Client).
type Fetcher interface {
	Fetch(ctx context.Context, token string) ([]byte, error)
}

// Meter mesure les quotas Claude (poll.Meter) : jeton de Claude Code, puis
// requête chez Anthropic. La planification (intervalle, 429, état sur
// disque) est celle de poll.Source.
//
// Une erreur qui demande une action de l'utilisateur (jeton expiré, refusé,
// identifiants absents) est rendue sous forme de *quota.UnavailableError.
type Meter struct {
	Store  CredentialStore
	Client Fetcher
	Now    func() time.Time

	// Utilisés par la seule goroutine de mesure.
	creds    Credentials // jeton en mémoire seulement
	hasCreds bool
}

// Measure applique le cycle de vie du jeton décidé par JB : relecture du
// stockage si le jeton manque ou expire dans moins de TokenMargin, pas de
// requête avec un jeton expiré, et après un 401 une seule relecture suivie
// d'un seul nouvel essai.
func (m *Meter) Measure(ctx context.Context) (snap *quota.Snapshot, warnings []string, requested bool, err error) {
	now := m.Now()
	if !m.hasCreds || !m.creds.ExpiresAt.IsZero() && m.creds.ExpiresAt.Sub(now) < TokenMargin {
		w, err := m.reload(ctx, now)
		warnings = append(warnings, w...)
		if err != nil {
			return nil, warnings, false, err
		}
	}

	requested = true
	body, err := m.Client.Fetch(ctx, m.creds.AccessToken)
	if errors.Is(err, ErrUnauthorized) {
		w, reloadErr := m.reload(ctx, m.Now())
		warnings = append(warnings, w...)
		if reloadErr != nil {
			return nil, warnings, requested, reloadErr
		}
		body, err = m.Client.Fetch(ctx, m.creds.AccessToken)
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
	snap, w, err := ParseUsage(body, m.Now().Round(0))
	return snap, append(warnings, w...), requested, err
}

// reload relit le stockage de Claude Code. Un jeton relu déjà expiré rend
// ErrTokenExpired.
func (m *Meter) reload(ctx context.Context, now time.Time) ([]string, error) {
	creds, warnings, err := m.Store.Read(ctx)
	if err != nil {
		m.creds, m.hasCreds = Credentials{}, false
		return warnings, &quota.UnavailableError{Status: quota.NoCredentials, Err: err}
	}
	m.creds, m.hasCreds = creds, true
	if creds.Expired(now) {
		return warnings, &quota.UnavailableError{Status: quota.TokenExpired, Err: ErrTokenExpired}
	}
	return warnings, nil
}
