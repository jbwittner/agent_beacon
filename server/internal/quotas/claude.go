package quotas

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

const (
	// ClaudeUsageURL : celui qu'interroge /usage dans Claude Code.
	ClaudeUsageURL = "https://api.anthropic.com/api/oauth/usage"
	// ClaudeBeta : valeur de l'en-tête anthropic-beta exigée par l'endpoint.
	ClaudeBeta = "oauth-2025-04-20"
	// KeychainService : élément du trousseau macOS où Claude Code range ses
	// identifiants.
	KeychainService = "Claude Code-credentials"

	// claudeMaxBody : la réponse fait quelques centaines d'octets.
	claudeMaxBody = 64 << 10
	// keychainReadTimeout : au premier accès, macOS peut demander
	// l'autorisation ; la lecture attend la réponse.
	keychainReadTimeout = 30 * time.Second
	// keychainPresenceTimeout : sans lecture du secret, macOS ne demande rien.
	keychainPresenceTimeout = 5 * time.Second
	// securityItemNotFound : code de sortie de `security` quand l'élément
	// n'existe pas (errSecItemNotFound).
	securityItemNotFound = 44
)

// Erreurs de Claude, à texte fixe : aucune ne reprend ce qui a été lu.
var (
	errClaudeMissing = errors.New("identifiants Claude Code introuvables (Claude Code est-il connecté ?)")
	errClaudeDenied  = errors.New("accès aux identifiants Claude Code refusé")
	// errKeychainDenied : `security -w` a échoué autrement que par l'absence
	// de l'élément, ou n'a pas répondu à temps : en pratique, la fenêtre
	// d'autorisation de macOS refusée ou laissée sans réponse.
	errKeychainDenied  = errors.New("accès au trousseau refusé : autorise agent-beacon dans la fenêtre de macOS, ou désactive quotas.claude.enabled")
	errClaudeCorrupt   = errors.New("identifiants Claude Code illisibles")
	errClaudeExpired   = errors.New("jeton Claude Code expiré : lance claude dans un terminal pour le renouveler (Claude Desktop ne le renouvelle pas)")
	errClaudeRefused   = errors.New("jeton refusé par Anthropic (401) même après relecture des identifiants : reconnecte Claude Code")
	errClaudeForbidden = errors.New("accès aux quotas refusé par Anthropic (403) : reconnecte Claude Code")
)

// ClaudeCreds : ce qui sert des identifiants de Claude Code. Le refresh
// token n'est jamais lu.
type ClaudeCreds struct {
	AccessToken string
	ExpiresAt   time.Time // zéro : expiration inconnue
}

// String et GoString masquent le jeton si la structure est un jour formatée.
func (c ClaudeCreds) String() string   { return "ClaudeCreds{<masqué>}" }
func (c ClaudeCreds) GoString() string { return c.String() }

// expired : le jeton est expiré à `now` (expiration inconnue : non).
func (c ClaudeCreds) expired(now time.Time) bool {
	return !c.ExpiresAt.IsZero() && !now.Before(c.ExpiresAt)
}

// ClaudeStore lit les identifiants de Claude Code.
type ClaudeStore interface {
	// Read relit le stockage ; les avertissements ne bloquent pas la lecture.
	Read(ctx context.Context) (ClaudeCreds, []string, error)
	// Present dit si les identifiants sont là, sans lire le secret.
	Present(ctx context.Context) (bool, error)
	// Describe dit où les identifiants sont lus.
	Describe() string
}

// Keychain lit les identifiants dans le trousseau macOS par le binaire
// `security`.
type Keychain struct {
	Service string
	// Run exécute `security` et rend sa sortie standard et son code ;
	// nil : /usr/bin/security.
	Run func(ctx context.Context, args ...string) (out []byte, code int, err error)
}

func (k *Keychain) Describe() string { return fmt.Sprintf("trousseau macOS (« %s »)", k.Service) }

func (k *Keychain) run(ctx context.Context, timeout time.Duration, args ...string) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if k.Run != nil {
		return k.Run(ctx, args...)
	}
	return runSecurity(ctx, args...)
}

// Read lit le secret (`-w`). Ni la sortie de `security` ni ses messages ne
// remontent dans les erreurs : seulement le code de sortie. Tout échec autre
// que l'élément absent (44), délai de 30 s compris, est un accès refusé
// (errKeychainDenied) : macOS a demandé l'autorisation sans l'obtenir.
func (k *Keychain) Read(ctx context.Context) (ClaudeCreds, []string, error) {
	out, code, err := k.run(ctx, keychainReadTimeout, "find-generic-password", "-s", k.Service, "-w")
	defer clear(out)
	switch {
	case code == securityItemNotFound:
		return ClaudeCreds{}, nil, fmt.Errorf("%w : « %s » absent du trousseau", errClaudeMissing, k.Service)
	case err != nil:
		return ClaudeCreds{}, nil, fmt.Errorf("%w (security : code %d)", errKeychainDenied, code)
	}
	creds, err := parseClaudeCreds(out)
	return creds, nil, err
}

// Present cherche l'élément sans `-w` : `security` ne rend que ses
// attributs (ignorés), sans demande d'autorisation.
func (k *Keychain) Present(ctx context.Context) (bool, error) {
	out, code, err := k.run(ctx, keychainPresenceTimeout, "find-generic-password", "-s", k.Service)
	clear(out)
	switch {
	case code == securityItemNotFound:
		return false, nil
	case err != nil:
		return false, fmt.Errorf("%w : security a échoué (code %d)", errClaudeDenied, code)
	}
	return true, nil
}

func runSecurity(ctx context.Context, args ...string) ([]byte, int, error) {
	out, err := exec.CommandContext(ctx, "/usr/bin/security", args...).Output()
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		return out, exit.ExitCode(), err
	case err != nil:
		return out, -1, err
	}
	return out, 0, nil
}

// ClaudeFile lit le fichier d'identifiants de Claude Code (Linux, CI).
type ClaudeFile struct {
	Path string
}

func (f *ClaudeFile) Describe() string { return "fichier " + f.Path }

// Present dit si le fichier existe, sans le lire.
func (f *ClaudeFile) Present(context.Context) (bool, error) {
	return statPresent(f.Path, errClaudeDenied)
}

func (f *ClaudeFile) Read(context.Context) (ClaudeCreds, []string, error) {
	data, warnings, err := readCredentialFile(f.Path, fileErrors{missing: errClaudeMissing, denied: errClaudeDenied})
	defer clear(data)
	if err != nil {
		return ClaudeCreds{}, warnings, err
	}
	creds, err := parseClaudeCreds(data)
	return creds, warnings, err
}

// claudeCredentialsPath : $CLAUDE_CONFIG_DIR/.credentials.json, sinon
// ~/.claude/.credentials.json ; vide si le dossier personnel est inconnu.
func claudeCredentialsPath() string {
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".claude")
	}
	return filepath.Join(dir, ".credentials.json")
}

// Format stocké par Claude Code ; seuls les champs utiles sont décodés.
type rawClaudeCreds struct {
	OAuth *struct {
		AccessToken *string         `json:"accessToken"`
		ExpiresAt   json.RawMessage `json:"expiresAt"`
	} `json:"claudeAiOauth"`
}

// parseClaudeCreds décode les identifiants. Erreurs à texte fixe : un
// message de décodage JSON pourrait citer un morceau du secret.
func parseClaudeCreds(data []byte) (ClaudeCreds, error) {
	var raw rawClaudeCreds
	if err := json.Unmarshal(data, &raw); err != nil {
		return ClaudeCreds{}, fmt.Errorf("%w : JSON invalide", errClaudeCorrupt)
	}
	if raw.OAuth == nil {
		return ClaudeCreds{}, fmt.Errorf("%w : claudeAiOauth absent", errClaudeCorrupt)
	}
	if raw.OAuth.AccessToken == nil || *raw.OAuth.AccessToken == "" {
		return ClaudeCreds{}, fmt.Errorf("%w : claudeAiOauth.accessToken absent", errClaudeCorrupt)
	}
	creds := ClaudeCreds{AccessToken: *raw.OAuth.AccessToken}
	// Expiration absente ou illisible : inconnue ; le jeton est essayé, un
	// 401 fera relire.
	if n, err := strconv.ParseFloat(string(raw.OAuth.ExpiresAt), 64); err == nil && n > 0 {
		creds.ExpiresAt = epoch(int64(n))
	}
	return creds, nil
}

// epoch lit une date Unix en millisecondes (format de Claude Code) ou, par
// prudence, en secondes : 10^12 ms tombe en 2001, 10^12 s dans 30 000 ans.
func epoch(n int64) time.Time {
	if n >= 1e12 {
		return time.UnixMilli(n)
	}
	return time.Unix(n, 0)
}

// ClaudeMeter mesure les quotas Claude. Cycle du jeton : relu s'il manque
// ou expire dans moins de TokenMargin ; jamais de requête avec un jeton
// expiré ; après un 401, une seule relecture et un seul nouvel essai.
type ClaudeMeter struct {
	Store     ClaudeStore
	URL       string
	HTTP      *http.Client // nil : client par défaut
	UserAgent string
	Now       func() time.Time // nil : time.Now

	// creds : jeton en mémoire seulement ; nil : à lire. Derrière un pointeur :
	// fmt n'appelle pas String sur un champ non exporté, mais n'affiche
	// qu'une adresse pour un pointeur imbriqué.
	creds *ClaudeCreds
}

// NewClaudeMeter : trousseau macOS sous darwin, fichier ailleurs.
func NewClaudeMeter(version string) *ClaudeMeter {
	var store ClaudeStore = &ClaudeFile{Path: claudeCredentialsPath()}
	if runtime.GOOS == "darwin" {
		store = &Keychain{Service: KeychainService}
	}
	return &ClaudeMeter{Store: store, URL: ClaudeUsageURL, HTTP: newHTTPClient(), UserAgent: userAgent(version)}
}

// String et GoString : un mesureur formaté ne montre jamais le jeton.
func (m ClaudeMeter) String() string   { return "ClaudeMeter{<masqué>}" }
func (m ClaudeMeter) GoString() string { return m.String() }

func (m *ClaudeMeter) Present(ctx context.Context) (bool, error) { return m.Store.Present(ctx) }
func (m *ClaudeMeter) Describe() string                          { return m.Store.Describe() }

func (m *ClaudeMeter) Measure(ctx context.Context) (Result, error) {
	var res Result
	now := wallClock(m.Now)
	if m.creds == nil || !m.creds.ExpiresAt.IsZero() && m.creds.ExpiresAt.Sub(now) < TokenMargin {
		if err := m.reload(ctx, now, &res); err != nil {
			return res, err
		}
	}

	res.Requested = true
	r, err := m.fetch(ctx)
	if err == nil && r.code == http.StatusUnauthorized {
		if err := m.reload(ctx, wallClock(m.Now), &res); err != nil {
			return res, err
		}
		r, err = m.fetch(ctx)
		if err == nil && r.code == http.StatusUnauthorized {
			return res, &Unavailable{Status: core.QuotaAuthRefused, Err: errClaudeRefused}
		}
	}
	if err != nil {
		return res, err
	}
	switch r.code {
	case http.StatusOK:
	case http.StatusForbidden:
		return res, &Unavailable{Status: core.QuotaAuthRefused, Err: errClaudeForbidden}
	case http.StatusTooManyRequests:
		return res, &RateLimited{RetryAfter: retryAfter(r.header.Get("Retry-After"), wallClock(m.Now))}
	default:
		return res, &statusError{provider: "Anthropic", code: r.code}
	}

	at := wallClock(m.Now).Round(0)
	windows, warnings, err := ParseClaudeUsage(r.body, at)
	res.Warnings = append(res.Warnings, warnings...)
	if err != nil {
		return res, err
	}
	res.Windows, res.MeasuredAt = windows, at
	return res, nil
}

func (m *ClaudeMeter) fetch(ctx context.Context) (reply, error) {
	header := http.Header{}
	header.Set("Authorization", "Bearer "+m.creds.AccessToken)
	header.Set("anthropic-beta", ClaudeBeta)
	header.Set("Accept", "application/json")
	header.Set("User-Agent", m.UserAgent)
	return get(ctx, m.HTTP, m.URL, header, claudeMaxBody)
}

// reload relit le stockage ; un jeton relu déjà expiré rend token_expired.
func (m *ClaudeMeter) reload(ctx context.Context, now time.Time, res *Result) error {
	creds, warnings, err := m.Store.Read(ctx)
	res.Warnings = append(res.Warnings, warnings...)
	if err != nil {
		m.creds = nil
		if errors.Is(err, errKeychainDenied) {
			return &Unavailable{Status: core.QuotaKeychainDenied, Err: err}
		}
		return &Unavailable{Status: core.QuotaNoCredentials, Err: err}
	}
	m.creds = &creds
	if creds.expired(now) {
		return &Unavailable{Status: core.QuotaTokenExpired, Err: errClaudeExpired}
	}
	return nil
}

// Fenêtres lues ; les autres clés (variantes par modèle, extra_usage…) ne
// sont pas le quota global.
type rawClaudeUsage struct {
	FiveHour json.RawMessage `json:"five_hour"`
	SevenDay json.RawMessage `json:"seven_day"`
}

type rawClaudeWindow struct {
	Utilization json.RawMessage `json:"utilization"`
	ResetsAt    json.RawMessage `json:"resets_at"`
}

// ParseClaudeUsage lit la réponse de l'endpoint : five_hour puis seven_day.
// `utilization` est un pourcentage (3.0 = 3 %), divisé par 100. Une fenêtre
// absente, null ou d'utilisation invalide est rendue Known=false, jamais
// 0 % ; un reset absent ou illisible devient inconnu sans perdre la valeur.
// Seul un corps qui n'est pas un objet JSON est une erreur. `at` (heure de
// la réponse) ne sert pas au décodage : les dates de reset sont absolues.
func ParseClaudeUsage(body []byte, at time.Time) ([]core.QuotaWindow, []string, error) {
	var raw *rawClaudeUsage
	if err := json.Unmarshal(body, &raw); err != nil || raw == nil {
		return nil, nil, errors.New("réponse d'Anthropic illisible (objet JSON attendu)")
	}
	var warnings []string
	five, warnings := claudeWindow(core.WindowFiveHour, raw.FiveHour, warnings)
	seven, warnings := claudeWindow(core.WindowSevenDay, raw.SevenDay, warnings)
	return []core.QuotaWindow{five, seven}, warnings, nil
}

func claudeWindow(name string, data json.RawMessage, warnings []string) (core.QuotaWindow, []string) {
	window := core.QuotaWindow{Name: name}
	if data == nil {
		return window, append(warnings, name+" absente de la réponse")
	}
	if string(data) == "null" {
		return window, warnings // Anthropic ne fournit pas cette fenêtre
	}
	var raw rawClaudeWindow
	if err := json.Unmarshal(data, &raw); err != nil {
		return window, append(warnings, name+" n'est pas un objet : fenêtre ignorée")
	}
	var used float64
	if raw.Utilization == nil || string(raw.Utilization) == "null" || json.Unmarshal(raw.Utilization, &used) != nil || used < 0 {
		return window, append(warnings, name+".utilization absent ou invalide : fenêtre ignorée")
	}
	window.Known, window.Used = true, used/100

	if raw.ResetsAt == nil || string(raw.ResetsAt) == "null" {
		return window, warnings
	}
	var text string
	if err := json.Unmarshal(raw.ResetsAt, &text); err != nil {
		return window, append(warnings, name+".resets_at n'est pas une date : reset inconnu")
	}
	reset, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return window, append(warnings, name+".resets_at illisible : reset inconnu")
	}
	window.ResetAt = reset
	return window, warnings
}
