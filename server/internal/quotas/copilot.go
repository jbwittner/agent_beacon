package quotas

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

const (
	// CopilotUserURL : celui qu'interrogent les extensions Copilot pour
	// afficher les quotas.
	CopilotUserURL = "https://api.github.com/copilot_internal/user"

	// copilotMaxBody : la réponse fait quelques kilo-octets.
	copilotMaxBody = 256 << 10
	// copilotAdvice : ce que l'utilisateur doit faire quand Copilot est
	// bloqué.
	copilotAdvice = "reconnecte Copilot dans opencode"
	// premiumKey : quota des requêtes premium, le seul limité en offre
	// Business (complétions et chat y sont illimités).
	premiumKey = "premium_interactions"
)

// Erreurs de Copilot, à texte fixe : aucune ne reprend ce qui a été lu.
var (
	errCopilotMissing   = errors.New("jeton Copilot d'opencode introuvable")
	errCopilotDenied    = errors.New("accès aux identifiants d'opencode refusé")
	errCopilotCorrupt   = errors.New("identifiants d'opencode illisibles")
	errCopilotRefused   = errors.New("jeton Copilot refusé par GitHub (401) même après relecture : " + copilotAdvice)
	errCopilotForbidden = errors.New("accès Copilot refusé par GitHub (403) : " + copilotAdvice)
	errCopilotNone      = errors.New("pas d'accès Copilot pour ce compte GitHub (404) : " + copilotAdvice)
)

// CopilotCreds : le jeton GitHub qu'opencode a obtenu pour Copilot.
type CopilotCreds struct {
	Token string
}

// String et GoString masquent le jeton si la structure est un jour formatée.
func (c CopilotCreds) String() string   { return "CopilotCreds{<masqué>}" }
func (c CopilotCreds) GoString() string { return c.String() }

// CopilotStore lit le jeton GitHub de Copilot.
type CopilotStore interface {
	// Read relit le stockage ; les avertissements ne bloquent pas la lecture.
	Read(ctx context.Context) (CopilotCreds, []string, error)
	// Present dit si les identifiants sont là, sans décoder le secret.
	Present(ctx context.Context) (bool, error)
	// Describe dit où le jeton est lu.
	Describe() string
}

// CopilotFile lit le fichier d'identifiants d'opencode (auth.json).
type CopilotFile struct {
	Path string
}

func (f *CopilotFile) Describe() string { return "fichier " + f.Path }

var copilotFileErrors = fileErrors{missing: errCopilotMissing, denied: errCopilotDenied}

// Present dit si le fichier contient l'entrée github-copilot, sans en
// décoder le contenu.
func (f *CopilotFile) Present(context.Context) (bool, error) {
	data, _, err := readCredentialFile(f.Path, copilotFileErrors)
	defer clear(data)
	switch {
	case errors.Is(err, errCopilotMissing):
		return false, nil
	case err != nil:
		return false, err
	}
	var raw struct {
		Copilot *struct{} `json:"github-copilot"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return false, fmt.Errorf("%w : JSON invalide", errCopilotCorrupt)
	}
	return raw.Copilot != nil, nil
}

func (f *CopilotFile) Read(context.Context) (CopilotCreds, []string, error) {
	data, warnings, err := readCredentialFile(f.Path, copilotFileErrors)
	defer clear(data)
	if err != nil {
		return CopilotCreds{}, warnings, err
	}
	creds, err := parseCopilotCreds(data)
	return creds, warnings, err
}

// copilotAuthPath : $XDG_DATA_HOME/opencode/auth.json, sinon
// ~/.local/share/opencode/auth.json (aussi sous macOS, comme opencode) ;
// vide si le dossier personnel est inconnu.
func copilotAuthPath() string {
	dir := os.Getenv("XDG_DATA_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(dir, "opencode", "auth.json")
}

// Format stocké par opencode. Pour Copilot, `refresh` est le jeton GitHub
// (OAuth, durable) ; `access`, jeton Copilot de courte durée, n'est jamais
// copié.
type rawOpencodeAuth struct {
	Copilot *struct {
		Refresh *string `json:"refresh"`
	} `json:"github-copilot"`
}

// parseCopilotCreds décode le jeton. Erreurs à texte fixe : un message de
// décodage JSON pourrait citer un morceau du secret.
func parseCopilotCreds(data []byte) (CopilotCreds, error) {
	var raw rawOpencodeAuth
	if err := json.Unmarshal(data, &raw); err != nil {
		return CopilotCreds{}, fmt.Errorf("%w : JSON invalide", errCopilotCorrupt)
	}
	if raw.Copilot == nil {
		return CopilotCreds{}, fmt.Errorf("%w : entrée github-copilot absente", errCopilotMissing)
	}
	if raw.Copilot.Refresh == nil || *raw.Copilot.Refresh == "" {
		return CopilotCreds{}, fmt.Errorf("%w : github-copilot.refresh absent", errCopilotCorrupt)
	}
	return CopilotCreds{Token: *raw.Copilot.Refresh}, nil
}

// CopilotMeter mesure les crédits Copilot. Le jeton GitHub n'expire pas de
// lui-même : lu une fois, relu après un 401 (opencode a pu se reconnecter),
// après un 403 ou un 404, ou tant qu'il manque.
type CopilotMeter struct {
	Store     CopilotStore
	URL       string
	HTTP      *http.Client // nil : client par défaut
	UserAgent string
	Now       func() time.Time // nil : time.Now

	// creds : jeton en mémoire seulement ; nil : à lire (voir ClaudeMeter).
	creds *CopilotCreds
}

// NewCopilotMeter : auth.json d'opencode.
func NewCopilotMeter(version string) *CopilotMeter {
	return &CopilotMeter{Store: &CopilotFile{Path: copilotAuthPath()}, URL: CopilotUserURL, HTTP: newHTTPClient(), UserAgent: userAgent(version)}
}

// String et GoString : un mesureur formaté ne montre jamais le jeton.
func (m CopilotMeter) String() string   { return "CopilotMeter{<masqué>}" }
func (m CopilotMeter) GoString() string { return m.String() }

func (m *CopilotMeter) Present(ctx context.Context) (bool, error) { return m.Store.Present(ctx) }
func (m *CopilotMeter) Describe() string                          { return m.Store.Describe() }

func (m *CopilotMeter) Measure(ctx context.Context) (Result, error) {
	var res Result
	if m.creds == nil {
		if err := m.reload(ctx, &res); err != nil {
			return res, err
		}
	}

	res.Requested = true
	r, err := m.fetch(ctx)
	if err == nil && r.code == http.StatusUnauthorized {
		if err := m.reload(ctx, &res); err != nil {
			return res, err
		}
		r, err = m.fetch(ctx)
		if err == nil && r.code == http.StatusUnauthorized {
			m.creds = nil // relu à la prochaine mesure
			return res, &Unavailable{Status: core.QuotaAuthRefused, Err: errCopilotRefused}
		}
	}
	if err != nil {
		return res, err
	}
	// GitHub signale aussi ses limites par un 403 avec Retry-After ou un
	// quota de requêtes épuisé.
	limited := r.code == http.StatusTooManyRequests ||
		r.code == http.StatusForbidden && (r.header.Get("Retry-After") != "" || r.header.Get("X-RateLimit-Remaining") == "0")
	switch {
	case r.code == http.StatusOK:
	case limited:
		return res, &RateLimited{RetryAfter: githubRetryAfter(r.header, wallClock(m.Now))}
	case r.code == http.StatusForbidden:
		m.creds = nil
		return res, &Unavailable{Status: core.QuotaAuthRefused, Err: errCopilotForbidden}
	case r.code == http.StatusNotFound:
		m.creds = nil
		return res, &Unavailable{Status: core.QuotaAuthRefused, Err: errCopilotNone}
	default:
		return res, &statusError{provider: "GitHub", code: r.code}
	}

	at := wallClock(m.Now).Round(0)
	windows, warnings, err := ParseCopilotUser(r.body, at)
	res.Warnings = append(res.Warnings, warnings...)
	if err != nil {
		return res, err
	}
	res.Windows, res.MeasuredAt = windows, at
	return res, nil
}

func (m *CopilotMeter) fetch(ctx context.Context) (reply, error) {
	header := http.Header{}
	header.Set("Authorization", "token "+m.creds.Token)
	header.Set("Accept", "application/json")
	header.Set("User-Agent", m.UserAgent)
	return get(ctx, m.HTTP, m.URL, header, copilotMaxBody)
}

func (m *CopilotMeter) reload(ctx context.Context, res *Result) error {
	creds, warnings, err := m.Store.Read(ctx)
	res.Warnings = append(res.Warnings, warnings...)
	if err != nil {
		m.creds = nil
		return &Unavailable{Status: core.QuotaNoCredentials, Err: fmt.Errorf("%w ; %s", err, copilotAdvice)}
	}
	m.creds = &creds
	return nil
}

// githubRetryAfter : Retry-After (secondes ou date), sinon l'heure de remise
// à zéro des limites de GitHub (X-RateLimit-Reset, secondes Unix) ;
// au plus MaxRetryAfter.
func githubRetryAfter(h http.Header, now time.Time) time.Duration {
	if d := retryAfter(h.Get("Retry-After"), now); d > 0 {
		return d
	}
	if reset, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64); err == nil {
		// Comparé en secondes : time.Unix déborde pour un reset énorme.
		switch nowS := now.Unix(); {
		case reset <= nowS:
			return 0
		case reset-nowS >= int64(MaxRetryAfter/time.Second):
			return MaxRetryAfter
		}
		return untilCapped(time.Unix(reset, 0), now)
	}
	return 0
}

// Seuls les champs utiles de la réponse sont décodés (elle contient aussi le
// login, les organisations… jamais lus).
type rawCopilotUser struct {
	ResetDateUTC   *string                    `json:"quota_reset_date_utc"`
	ResetDate      *string                    `json:"quota_reset_date"`
	QuotaSnapshots map[string]json.RawMessage `json:"quota_snapshots"`
}

type rawCopilotQuota struct {
	Unlimited        bool     `json:"unlimited"`
	Entitlement      *float64 `json:"entitlement"`
	Remaining        *float64 `json:"remaining"`       // arrondi à l'unité inférieure
	QuotaRemaining   *float64 `json:"quota_remaining"` // le même, avec ses décimales
	OverageCount     *float64 `json:"overage_count"`
	PercentRemaining *float64 `json:"percent_remaining"`
}

// ParseCopilotUser lit la réponse : une fenêtre month (crédits premium).
// Consommés = inclus − restants + dépassement ; part = consommés / inclus
// (peut dépasser 1) ; compte entier arrondi vers le bas (comme le
// `credits_used` de GitHub), inclus arrondi. Sans les compteurs, la part
// vient de `percent_remaining`, sans compte. Quota absent ou illimité :
// Known=false, jamais 0 %. Seul un corps qui n'est pas un objet JSON est une
// erreur. `at` (heure de la réponse) ne sert pas au décodage.
func ParseCopilotUser(body []byte, at time.Time) ([]core.QuotaWindow, []string, error) {
	var raw *rawCopilotUser
	if err := json.Unmarshal(body, &raw); err != nil || raw == nil {
		return nil, nil, errors.New("réponse de GitHub illisible (objet JSON attendu)")
	}
	window, warnings := premiumWindow(raw)
	return []core.QuotaWindow{window}, warnings, nil
}

func premiumWindow(raw *rawCopilotUser) (core.QuotaWindow, []string) {
	window := core.QuotaWindow{Name: core.WindowMonth}
	data, ok := raw.QuotaSnapshots[premiumKey]
	if !ok || string(data) == "null" {
		return window, []string{"quota_snapshots." + premiumKey + " absent de la réponse"}
	}
	var q rawCopilotQuota
	if err := json.Unmarshal(data, &q); err != nil {
		return window, []string{premiumKey + " n'est pas un objet : fenêtre ignorée"}
	}
	if q.Unlimited {
		return window, []string{premiumKey + " illimité : rien à afficher"}
	}
	// Les crédits se consomment par fractions : `quota_remaining` (3599.7)
	// est plus précis que `remaining` (3599), qui ferait compter un crédit
	// de trop.
	if q.QuotaRemaining != nil {
		q.Remaining = q.QuotaRemaining
	}

	var warnings []string
	switch {
	case q.Entitlement != nil && *q.Entitlement > 0 && q.Remaining != nil && *q.Remaining >= 0:
		used := *q.Entitlement - *q.Remaining
		if q.OverageCount != nil && *q.OverageCount > 0 {
			used += *q.OverageCount
		}
		used = max(used, 0)
		window.Known, window.Used = true, used / *q.Entitlement
		window.Count, window.Limit = int(math.Floor(used)), int(math.Round(*q.Entitlement))
	case q.PercentRemaining != nil && *q.PercentRemaining >= 0 && *q.PercentRemaining <= 100:
		window.Known, window.Used = true, 1-*q.PercentRemaining/100
		warnings = append(warnings, premiumKey+" sans entitlement/remaining : pourcentage seul")
	default:
		return window, []string{premiumKey + " sans valeur exploitable : fenêtre ignorée"}
	}

	reset, ok := copilotReset(raw)
	if !ok {
		warnings = append(warnings, "quota_reset_date absent ou illisible : reset inconnu")
	}
	window.ResetAt = reset
	return window, warnings
}

// copilotReset : `quota_reset_date_utc` (RFC 3339), sinon `quota_reset_date`
// (jour seul, minuit UTC : heure du renouvellement mensuel de GitHub).
func copilotReset(raw *rawCopilotUser) (time.Time, bool) {
	if raw.ResetDateUTC != nil {
		if at, err := time.Parse(time.RFC3339Nano, *raw.ResetDateUTC); err == nil {
			return at, true
		}
	}
	if raw.ResetDate != nil {
		if at, err := time.Parse(time.DateOnly, *raw.ResetDate); err == nil {
			return at, true
		}
	}
	return time.Time{}, false
}
