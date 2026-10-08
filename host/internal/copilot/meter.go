package copilot

import (
	"context"
	"errors"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

// ErrAuthRefused : un 401 persiste après relecture du jeton.
var ErrAuthRefused = errors.New("jeton Copilot refusé par GitHub (401) même après relecture : reconnecter Copilot dans OpenCode")

// Fetcher rend le corps de la réponse de l'endpoint (Client).
type Fetcher interface {
	Fetch(ctx context.Context, token string) ([]byte, error)
}

// Meter mesure les crédits Copilot (poll.Meter). La planification
// (intervalle, 429, état sur disque) est celle de poll.Source.
//
// Le jeton GitHub n'expire pas de lui-même : il est lu une fois, et relu
// seulement après un 401 (OpenCode a pu se reconnecter) ou tant qu'il est
// introuvable.
type Meter struct {
	Store  CredentialStore
	Client Fetcher
	Now    func() time.Time

	// Utilisés par la seule goroutine de mesure.
	creds    Credentials // jeton en mémoire seulement
	hasCreds bool
}

func (m *Meter) Measure(ctx context.Context) (snap *quota.Snapshot, warnings []string, requested bool, err error) {
	if !m.hasCreds {
		w, err := m.reload(ctx)
		warnings = append(warnings, w...)
		if err != nil {
			return nil, warnings, false, err
		}
	}

	requested = true
	body, err := m.Client.Fetch(ctx, m.creds.Token)
	if errors.Is(err, ErrUnauthorized) {
		w, reloadErr := m.reload(ctx)
		warnings = append(warnings, w...)
		if reloadErr != nil {
			return nil, warnings, requested, reloadErr
		}
		body, err = m.Client.Fetch(ctx, m.creds.Token)
		if errors.Is(err, ErrUnauthorized) {
			m.hasCreds = false // relu à la prochaine mesure
			return nil, warnings, requested, &quota.UnavailableError{Status: quota.AuthRefused, Err: ErrAuthRefused}
		}
	}
	if errors.Is(err, ErrForbidden) || errors.Is(err, ErrNoCopilot) {
		m.hasCreds = false
		return nil, warnings, requested, &quota.UnavailableError{Status: quota.AuthRefused, Err: err}
	}
	if err != nil {
		return nil, warnings, requested, err
	}

	// Daté de la réponse réussie ; heure murale (veille de l'ordinateur).
	snap, w, err := ParseUser(body, m.Now().Round(0))
	return snap, append(warnings, w...), requested, err
}

func (m *Meter) reload(ctx context.Context) ([]string, error) {
	creds, warnings, err := m.Store.Read(ctx)
	if err != nil {
		m.creds, m.hasCreds = Credentials{}, false
		return warnings, &quota.UnavailableError{Status: quota.NoCredentials, Err: err}
	}
	m.creds, m.hasCreds = creds, true
	return warnings, nil
}
