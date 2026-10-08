package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

const (
	// UsageURL : endpoint choisi par JB (#14), celui qu'utilise /usage dans
	// Claude Code. Non documenté par Anthropic : son format peut changer.
	UsageURL = "https://api.anthropic.com/api/oauth/usage"
	// BetaHeader : valeur de l'en-tête anthropic-beta exigée par l'endpoint.
	BetaHeader = "oauth-2025-04-20"
	// RequestTimeout borne une mesure (connexion, réponse, lecture du corps).
	RequestTimeout = 10 * time.Second
	// maxBodyBytes : la réponse fait quelques centaines d'octets.
	maxBodyBytes = 64 << 10
)

// Erreurs HTTP de l'endpoint.
var (
	ErrUnauthorized = errors.New("jeton refusé par Anthropic (401)")
	ErrForbidden    = errors.New("accès aux quotas refusé par Anthropic (403)")
	errRedirect     = errors.New("redirection refusée")
)

// RateLimitError : Anthropic demande de ralentir (429).
type RateLimitError struct {
	RetryAfter time.Duration // zéro : non précisé
}

func (e *RateLimitError) Error() string {
	if e.RetryAfter > 0 {
		return fmt.Sprintf("trop de requêtes (429), nouvel essai demandé dans %s", e.RetryAfter)
	}
	return "trop de requêtes (429)"
}

// StatusError : autre réponse HTTP inattendue (5xx…). Le corps n'est pas
// repris.
type StatusError struct {
	Code int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("réponse HTTP %d d'Anthropic", e.Code)
}

// Client interroge l'endpoint des quotas.
type Client struct {
	URL  string
	HTTP *http.Client
}

// NewClient prépare le client. `transport` nil : transport par défaut de Go
// (TLS vérifié). Les redirections sont refusées : le jeton ne doit jamais
// partir ailleurs que vers l'origine prévue.
func NewClient(transport http.RoundTripper) *Client {
	return &Client{
		URL: UsageURL,
		HTTP: &http.Client{
			Transport:     transport,
			Timeout:       RequestTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return errRedirect },
		},
	}
}

// Fetch rend le corps d'une réponse 200. Les erreurs ne contiennent ni le
// jeton, ni les en-têtes, ni le corps.
func (c *Client) Fetch(ctx context.Context, token string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL, nil)
	if err != nil {
		return nil, fmt.Errorf("requête quotas Claude : %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("anthropic-beta", BetaHeader)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "beacon-host (agent_beacon)")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("requête quotas Claude : %w", err)
	}
	defer resp.Body.Close()
	defer io.Copy(io.Discard, io.LimitReader(resp.Body, maxBodyBytes))

	switch {
	case resp.StatusCode == http.StatusOK:
	case resp.StatusCode == http.StatusUnauthorized:
		return nil, ErrUnauthorized
	case resp.StatusCode == http.StatusForbidden:
		return nil, ErrForbidden
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, &RateLimitError{RetryAfter: retryAfter(resp.Header.Get("Retry-After"), time.Now())}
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

// retryAfter lit l'en-tête Retry-After : des secondes ou une date HTTP.
func retryAfter(value string, now time.Time) time.Duration {
	if value == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(value); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil && at.After(now) {
		return at.Sub(now)
	}
	return 0
}

// Fenêtres retenues pour #4. Les autres clés de la réponse (extra_usage,
// variantes par modèle…) sont ignorées : elles ne sont pas le quota global.
type rawUsage struct {
	FiveHour json.RawMessage `json:"five_hour"`
	SevenDay json.RawMessage `json:"seven_day"`
}

type rawUsageWindow struct {
	Utilization json.RawMessage `json:"utilization"`
	ResetsAt    json.RawMessage `json:"resets_at"`
}

// ParseUsage traduit la réponse de l'endpoint en instantané réel, mesuré à
// `acquiredAt`.
//
// `utilization` est un pourcentage (3.0 = 3 %) : divisé par 100. Une fenêtre
// absente, null ou dont l'utilisation est invalide devient absente, jamais
// zéro. Un reset absent ou invalide devient inconnu sans faire perdre la
// valeur. Seul un corps qui n'est pas un objet JSON est une erreur.
func ParseUsage(body []byte, acquiredAt time.Time) (*quota.Snapshot, []string, error) {
	var raw rawUsage
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, nil, fmt.Errorf("réponse illisible (objet JSON attendu) : %w", err)
	}
	snap := &quota.Snapshot{Provider: quota.Provider, AcquiredAt: acquiredAt}
	var warnings []string
	snap.FiveHour, warnings = usageWindow("five_hour", raw.FiveHour, warnings)
	snap.SevenDay, warnings = usageWindow("seven_day", raw.SevenDay, warnings)
	return snap, warnings, nil
}

func usageWindow(key string, data json.RawMessage, warnings []string) (*quota.Window, []string) {
	if data == nil {
		return nil, append(warnings, key+" absente de la réponse")
	}
	if string(data) == "null" {
		return nil, warnings // Anthropic ne fournit pas cette fenêtre
	}
	var raw rawUsageWindow
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, append(warnings, key+" n'est pas un objet : fenêtre ignorée")
	}
	var used float64
	if err := json.Unmarshal(raw.Utilization, &used); raw.Utilization == nil || string(raw.Utilization) == "null" || err != nil || used < 0 {
		return nil, append(warnings, key+".utilization absent ou invalide : fenêtre ignorée")
	}
	window := &quota.Window{Used: used / 100}

	if raw.ResetsAt == nil || string(raw.ResetsAt) == "null" {
		return window, warnings
	}
	var text string
	if err := json.Unmarshal(raw.ResetsAt, &text); err != nil {
		return window, append(warnings, key+".resets_at n'est pas une date : reset inconnu")
	}
	at, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return window, append(warnings, fmt.Sprintf("%s.resets_at illisible (%q) : reset inconnu", key, text))
	}
	window.ResetsAt = at
	return window, warnings
}
