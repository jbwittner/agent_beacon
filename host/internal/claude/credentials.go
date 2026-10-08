// Package claude récupère les quotas réels de Claude : jeton OAuth lu
// dans le stockage de Claude Code, puis `GET /api/oauth/usage` chez Anthropic.
//
// Règles :
//   - le jeton est lu là où Claude Code le range, en lecture seule. Jamais
//     d'écriture, jamais de refresh token : Claude Code reste seul à renouveler ;
//   - le jeton ne vit qu'en mémoire, ne part que vers api.anthropic.com
//     (TLS vérifié, sans redirection) et n'apparaît dans aucun log ni message.
package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"time"
)

// Erreurs de lecture des identifiants. Aucune ne reprend le contenu lu.
var (
	ErrNoCredentials      = errors.New("identifiants Claude Code introuvables (Claude Code est-il connecté ?)")
	ErrCredentialsDenied  = errors.New("accès aux identifiants Claude Code refusé")
	ErrCredentialsCorrupt = errors.New("identifiants Claude Code illisibles")
)

// Credentials : ce qui sert des identifiants de Claude Code. Le refresh token
// n'est jamais lu.
type Credentials struct {
	AccessToken string
	ExpiresAt   time.Time // zéro : expiration inconnue
}

// String et GoString masquent le jeton si la structure est un jour formatée.
func (c Credentials) String() string   { return "Credentials{AccessToken: <masqué>}" }
func (c Credentials) GoString() string { return c.String() }

// Expired dit si le jeton est expiré à `now`.
func (c Credentials) Expired(now time.Time) bool {
	return !c.ExpiresAt.IsZero() && !now.Before(c.ExpiresAt)
}

// CredentialStore lit les identifiants de Claude Code.
type CredentialStore interface {
	// Read relit le stockage. `warnings` signale ce qui ne bloque pas la
	// lecture (permissions trop larges).
	Read(ctx context.Context) (creds Credentials, warnings []string, err error)
	// Present dit si les identifiants sont là, sans lire le secret
	// (vérification au démarrage).
	Present(ctx context.Context) (bool, error)
	// Describe dit où les identifiants sont lus, pour les logs.
	Describe() string
}

// DefaultStore choisit le stockage utilisé par Claude Code sur cet OS :
// trousseau sous macOS, fichier ailleurs (Linux, Windows).
func DefaultStore() (CredentialStore, error) {
	if runtime.GOOS == "darwin" {
		return &Keychain{Service: KeychainService}, nil
	}
	path, err := credentialsPath()
	if err != nil {
		return nil, err
	}
	return &File{Path: path}, nil
}

// KeychainService : élément du trousseau macOS où Claude Code range ses
// identifiants (sans CLAUDE_CONFIG_DIR).
const KeychainService = "Claude Code-credentials"

// Keychain lit les identifiants dans le trousseau macOS, par le binaire
// `security`. Au premier accès, macOS peut demander l'autorisation : la
// lecture attend alors la réponse (dans la goroutine de mesure, sans bloquer
// l'émission USB).
type Keychain struct {
	Service string
	// run exécute `security` ; remplacé dans les tests.
	run func(ctx context.Context, args ...string) (stdout []byte, exitCode int, err error)
}

// keychainTimeout laisse le temps de répondre à la demande d'accès de macOS.
const keychainTimeout = 2 * time.Minute

// securityItemNotFound : code de sortie de `security` quand l'élément
// n'existe pas (errSecItemNotFound).
const securityItemNotFound = 44

func (k *Keychain) Describe() string { return fmt.Sprintf("trousseau macOS (« %s »)", k.Service) }

func (k *Keychain) Read(ctx context.Context) (Credentials, []string, error) {
	run := k.run
	if run == nil {
		run = runSecurity
	}
	ctx, cancel := context.WithTimeout(ctx, keychainTimeout)
	defer cancel()
	out, code, err := run(ctx, "find-generic-password", "-s", k.Service, "-w")
	defer clear(out)
	switch {
	case code == securityItemNotFound:
		return Credentials{}, nil, fmt.Errorf("%w : « %s » absent du trousseau", ErrNoCredentials, k.Service)
	case err != nil:
		// Ni la sortie standard (le secret) ni les messages de `security`
		// ne sont repris : seulement le code de sortie.
		return Credentials{}, nil, fmt.Errorf("%w : trousseau, security a échoué (code %d)", ErrCredentialsDenied, code)
	}
	creds, err := parseCredentials(out)
	return creds, nil, err
}

// presenceTimeout : sans lecture du secret, macOS ne demande rien.
const presenceTimeout = 5 * time.Second

// Present dit si l'élément existe dans le trousseau, sans lire le secret :
// sans -w, `security` ne rend que ses attributs (ignorés), sans demande
// d'autorisation.
func (k *Keychain) Present(ctx context.Context) (bool, error) {
	run := k.run
	if run == nil {
		run = runSecurity
	}
	ctx, cancel := context.WithTimeout(ctx, presenceTimeout)
	defer cancel()
	out, code, err := run(ctx, "find-generic-password", "-s", k.Service)
	clear(out)
	switch {
	case code == securityItemNotFound:
		return false, nil
	case err != nil:
		return false, fmt.Errorf("%w : trousseau, security a échoué (code %d)", ErrCredentialsDenied, code)
	}
	return true, nil
}

func runSecurity(ctx context.Context, args ...string) ([]byte, int, error) {
	cmd := exec.CommandContext(ctx, "/usr/bin/security", args...)
	out, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return out, exit.ExitCode(), err
	}
	if err != nil {
		return out, -1, err
	}
	return out, 0, nil
}

// File lit les identifiants dans le fichier de Claude Code (Linux, Windows).
type File struct {
	Path string
}

func (f *File) Describe() string { return "fichier " + f.Path }

// Present dit si le fichier existe, sans le lire.
func (f *File) Present(context.Context) (bool, error) {
	_, err := os.Stat(f.Path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("%w : %s", ErrCredentialsDenied, f.Path)
	}
	return true, nil
}

func (f *File) Read(context.Context) (Credentials, []string, error) {
	data, err := os.ReadFile(f.Path)
	defer clear(data)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return Credentials{}, nil, fmt.Errorf("%w : %s absent", ErrNoCredentials, f.Path)
	case errors.Is(err, fs.ErrPermission):
		return Credentials{}, nil, fmt.Errorf("%w : %s", ErrCredentialsDenied, f.Path)
	case err != nil:
		return Credentials{}, nil, fmt.Errorf("%w : %s illisible", ErrCredentialsDenied, f.Path)
	}
	var warnings []string
	if runtime.GOOS != "windows" { // sous Windows, les ACL du profil protègent le fichier
		if info, err := os.Stat(f.Path); err == nil && info.Mode().Perm()&0o077 != 0 {
			warnings = append(warnings, fmt.Sprintf("%s lisible par d'autres comptes (%04o, attendu 0600)", f.Path, info.Mode().Perm()))
		}
	}
	creds, err := parseCredentials(data)
	return creds, warnings, err
}

// ConfigDir : dossier de Claude Code, $CLAUDE_CONFIG_DIR, sinon ~/.claude
// (%USERPROFILE%\.claude sous Windows). Créé au premier lancement.
func ConfigDir() (string, error) {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("dossier personnel introuvable : %w", err)
	}
	return filepath.Join(home, ".claude"), nil
}

// credentialsPath : .credentials.json dans le dossier de Claude Code.
func credentialsPath() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, ".credentials.json"), nil
}

// Format stocké par Claude Code. Seuls les champs utiles sont décodés : le
// refresh token n'est jamais copié.
type rawCredentials struct {
	OAuth *struct {
		AccessToken *string         `json:"accessToken"`
		ExpiresAt   json.RawMessage `json:"expiresAt"`
	} `json:"claudeAiOauth"`
}

// parseCredentials décode les identifiants. Les erreurs sont fixes : un
// message de décodage JSON pourrait citer un morceau du secret.
func parseCredentials(data []byte) (Credentials, error) {
	var raw rawCredentials
	if err := json.Unmarshal(data, &raw); err != nil {
		return Credentials{}, fmt.Errorf("%w : JSON invalide", ErrCredentialsCorrupt)
	}
	if raw.OAuth == nil {
		return Credentials{}, fmt.Errorf("%w : claudeAiOauth absent", ErrCredentialsCorrupt)
	}
	if raw.OAuth.AccessToken == nil || *raw.OAuth.AccessToken == "" {
		return Credentials{}, fmt.Errorf("%w : claudeAiOauth.accessToken absent", ErrCredentialsCorrupt)
	}
	creds := Credentials{AccessToken: *raw.OAuth.AccessToken}
	// Expiration absente ou illisible : inconnue. Le jeton est alors essayé,
	// et un 401 déclenche la relecture.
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
