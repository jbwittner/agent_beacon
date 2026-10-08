package copilot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

const (
	// UserURL : endpoint qu'interrogent les extensions Copilot pour afficher
	// les quotas. Non documenté par GitHub : son format peut changer.
	UserURL = "https://api.github.com/copilot_internal/user"
	// RequestTimeout borne une mesure (connexion, réponse, lecture du corps).
	RequestTimeout = 10 * time.Second
	// maxBodyBytes : la réponse fait quelques kilo-octets.
	maxBodyBytes = 256 << 10
	// DefaultInterval : une mesure toutes les 2 min (décision JB). Les crédits
	// bougent à chaque requête premium ; l'endpoint de GitHub, contrairement
	// à celui de Claude, supporte ce rythme.
	DefaultInterval = 2 * time.Minute
)

// Erreurs HTTP de l'endpoint.
var (
	ErrUnauthorized = errors.New("jeton refusé par GitHub (401)")
	ErrForbidden    = errors.New("accès refusé par GitHub (403)")
	ErrNoCopilot    = errors.New("pas d'accès Copilot pour ce compte GitHub (404)")
	errRedirect     = errors.New("redirection refusée")
)

// StatusError : autre réponse HTTP inattendue (5xx…). Le corps n'est pas
// repris.
type StatusError struct {
	Code int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("réponse HTTP %d de GitHub", e.Code)
}

// Client interroge l'endpoint de l'utilisateur Copilot.
type Client struct {
	URL  string
	HTTP *http.Client
}

// NewClient prépare le client. `transport` nil : transport par défaut de Go
// (TLS vérifié). Les redirections sont refusées : le jeton ne doit jamais
// partir ailleurs que vers l'origine prévue.
func NewClient(transport http.RoundTripper) *Client {
	return &Client{
		URL: UserURL,
		HTTP: &http.Client{
			Transport:     transport,
			Timeout:       RequestTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return errRedirect },
		},
	}
}

// Fetch rend le corps d'une réponse 200. Les erreurs ne contiennent ni le
// jeton, ni les en-têtes, ni le corps.
//
// User-Agent propre à beacon-host : GitHub l'accepte, et se faire passer pour
// une extension Copilot n'est pas nécessaire.
func (c *Client) Fetch(ctx context.Context, token string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL, nil)
	if err != nil {
		return nil, fmt.Errorf("requête Copilot : %w", err)
	}
	req.Header.Set("Authorization", "token "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "beacon-host (agent_beacon)")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("requête Copilot : %w", err)
	}
	defer resp.Body.Close()
	defer io.Copy(io.Discard, io.LimitReader(resp.Body, maxBodyBytes))

	// GitHub signale aussi ses limites par un 403 avec Retry-After ou un
	// quota de requêtes épuisé.
	limited := resp.StatusCode == http.StatusTooManyRequests ||
		resp.StatusCode == http.StatusForbidden && (resp.Header.Get("Retry-After") != "" || resp.Header.Get("X-RateLimit-Remaining") == "0")
	switch {
	case resp.StatusCode == http.StatusOK:
	case limited:
		return nil, &quota.RateLimitError{RetryAfter: retryAfter(resp.Header, time.Now())}
	case resp.StatusCode == http.StatusUnauthorized:
		return nil, ErrUnauthorized
	case resp.StatusCode == http.StatusForbidden:
		return nil, ErrForbidden
	case resp.StatusCode == http.StatusNotFound:
		return nil, ErrNoCopilot
	default:
		return nil, &StatusError{Code: resp.StatusCode}
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("lecture de la réponse : %w", err)
	}
	if len(body) > maxBodyBytes {
		return nil, fmt.Errorf("réponse de plus de %d octets", maxBodyBytes)
	}
	return body, nil
}

// retryAfter : Retry-After en secondes, sinon l'heure de remise à zéro des
// limites de GitHub (X-RateLimit-Reset, secondes Unix).
func retryAfter(h http.Header, now time.Time) time.Duration {
	if seconds, err := strconv.Atoi(h.Get("Retry-After")); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	if reset, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64); err == nil {
		if at := time.Unix(reset, 0); at.After(now) {
			return at.Sub(now)
		}
	}
	return 0
}

// Seuls les champs utiles de la réponse sont décodés (elle contient aussi le
// login, les organisations… qui ne sont jamais lus).
type rawUser struct {
	ResetDateUTC   *string                    `json:"quota_reset_date_utc"`
	ResetDate      *string                    `json:"quota_reset_date"`
	QuotaSnapshots map[string]json.RawMessage `json:"quota_snapshots"`
}

type rawQuota struct {
	Unlimited        bool     `json:"unlimited"`
	Entitlement      *float64 `json:"entitlement"`
	Remaining        *float64 `json:"remaining"`       // arrondi à l'unité inférieure
	QuotaRemaining   *float64 `json:"quota_remaining"` // le même, avec ses décimales
	OverageCount     *float64 `json:"overage_count"`
	PercentRemaining *float64 `json:"percent_remaining"`
}

// premiumKey : quota des requêtes premium, le seul limité en offre Business
// (complétions et chat y sont illimités).
const premiumKey = "premium_interactions"

// ParseUser traduit la réponse en instantané réel, mesuré à `acquiredAt`.
//
// Crédits consommés = inclus − restants + dépassement ; part utilisée =
// consommés / inclus (peut dépasser 1 en dépassement). Sans les compteurs, la
// part vient de `percent_remaining`, sans compte. Un quota absent ou illimité
// rend la fenêtre absente, jamais 0 %. Seul un corps qui n'est pas un objet
// JSON est une erreur.
func ParseUser(body []byte, acquiredAt time.Time) (*quota.Snapshot, []string, error) {
	var raw rawUser
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, nil, fmt.Errorf("réponse illisible (objet JSON attendu) : %w", err)
	}
	snap := &quota.Snapshot{Provider: quota.Copilot, AcquiredAt: acquiredAt}
	var warnings []string
	snap.Month, warnings = premiumWindow(raw, warnings)
	return snap, warnings, nil
}

func premiumWindow(raw rawUser, warnings []string) (*quota.Window, []string) {
	data, ok := raw.QuotaSnapshots[premiumKey]
	if !ok || string(data) == "null" {
		return nil, append(warnings, "quota_snapshots."+premiumKey+" absent de la réponse")
	}
	var q rawQuota
	if err := json.Unmarshal(data, &q); err != nil {
		return nil, append(warnings, premiumKey+" n'est pas un objet : fenêtre ignorée")
	}
	if q.Unlimited {
		return nil, append(warnings, premiumKey+" illimité : rien à afficher")
	}

	// Les crédits se consomment par fractions : `quota_remaining` (3599.7)
	// est plus précis que `remaining` (3599), qui ferait compter un crédit
	// de trop.
	if q.QuotaRemaining != nil {
		q.Remaining = q.QuotaRemaining
	}

	var window *quota.Window
	switch {
	case q.Entitlement != nil && *q.Entitlement > 0 && q.Remaining != nil && *q.Remaining >= 0:
		used := *q.Entitlement - *q.Remaining
		if q.OverageCount != nil && *q.OverageCount > 0 {
			used += *q.OverageCount
		}
		// Crédits entiers consommés, arrondis vers le bas comme le
		// `credits_used` de GitHub (2400.3 → 2400).
		count := &quota.Count{Used: int64(math.Floor(max(used, 0))), Limit: int64(math.Round(*q.Entitlement))}
		window = &quota.Window{Used: max(used, 0) / *q.Entitlement, Count: count}
	case q.PercentRemaining != nil && *q.PercentRemaining >= 0 && *q.PercentRemaining <= 100:
		window = &quota.Window{Used: 1 - *q.PercentRemaining/100}
		warnings = append(warnings, premiumKey+" sans entitlement/remaining : pourcentage seul")
	default:
		return nil, append(warnings, premiumKey+" sans valeur exploitable : fenêtre ignorée")
	}

	at, warning := resetDate(raw)
	if warning != "" {
		warnings = append(warnings, warning)
	}
	window.ResetsAt = at
	return window, warnings
}

// resetDate : `quota_reset_date_utc` (RFC 3339), sinon `quota_reset_date`
// (jour, minuit UTC, heure du renouvellement mensuel de GitHub).
func resetDate(raw rawUser) (time.Time, string) {
	if raw.ResetDateUTC != nil {
		if at, err := time.Parse(time.RFC3339Nano, *raw.ResetDateUTC); err == nil {
			return at, ""
		}
	}
	if raw.ResetDate != nil {
		if at, err := time.Parse(time.DateOnly, *raw.ResetDate); err == nil {
			return at, ""
		}
	}
	return time.Time{}, "quota_reset_date absent ou illisible : reset inconnu"
}
