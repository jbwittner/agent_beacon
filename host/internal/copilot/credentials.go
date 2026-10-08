// Package copilot récupère les crédits premium de GitHub Copilot : jeton
// GitHub lu dans le stockage d'OpenCode, puis `GET /copilot_internal/user`
// chez GitHub.
//
// Mêmes règles que pour Claude :
//   - le jeton est lu là où OpenCode le range, en lecture seule. Jamais
//     d'écriture : OpenCode reste seul à le gérer ;
//   - le jeton ne vit qu'en mémoire, ne part que vers api.github.com (TLS
//     vérifié, sans redirection) et n'apparaît dans aucun log ni message.
package copilot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// Erreurs de lecture des identifiants. Aucune ne reprend le contenu lu.
var (
	ErrNoCredentials      = errors.New("jeton Copilot d'OpenCode introuvable (Copilot est-il connecté dans OpenCode ?)")
	ErrCredentialsDenied  = errors.New("accès aux identifiants d'OpenCode refusé")
	ErrCredentialsCorrupt = errors.New("identifiants d'OpenCode illisibles")
)

// Credentials : le jeton GitHub qu'OpenCode a obtenu pour Copilot.
type Credentials struct {
	Token string
}

// String et GoString masquent le jeton si la structure est un jour formatée.
func (c Credentials) String() string   { return "Credentials{Token: <masqué>}" }
func (c Credentials) GoString() string { return c.String() }

// CredentialStore lit le jeton GitHub de Copilot.
type CredentialStore interface {
	// Read relit le stockage. `warnings` signale ce qui ne bloque pas la
	// lecture (permissions trop larges).
	Read(ctx context.Context) (creds Credentials, warnings []string, err error)
	// Present dit si les identifiants sont là, sans lire le secret
	// (vérification au démarrage).
	Present(ctx context.Context) (bool, error)
	// Describe dit où le jeton est lu, pour les logs.
	Describe() string
}

// File lit le fichier d'identifiants d'OpenCode (auth.json).
type File struct {
	Path string
}

// DefaultStore : $XDG_DATA_HOME/opencode/auth.json, sinon
// ~/.local/share/opencode/auth.json (aussi sous macOS, comme OpenCode).
func DefaultStore() (*File, error) {
	dir := os.Getenv("XDG_DATA_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("dossier personnel introuvable : %w", err)
		}
		dir = filepath.Join(home, ".local", "share")
	}
	return &File{Path: filepath.Join(dir, "opencode", "auth.json")}, nil
}

func (f *File) Describe() string { return "fichier " + f.Path }

// Present dit si le fichier contient l'entrée github-copilot, sans en
// copier le jeton : son contenu n'est pas décodé.
func (f *File) Present(context.Context) (bool, error) {
	data, err := os.ReadFile(f.Path)
	defer clear(data)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("%w : %s", ErrCredentialsDenied, f.Path)
	}
	var raw struct {
		Copilot *struct{} `json:"github-copilot"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return false, fmt.Errorf("%w : JSON invalide", ErrCredentialsCorrupt)
	}
	return raw.Copilot != nil, nil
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

// Format stocké par OpenCode. Pour Copilot, `refresh` est le jeton GitHub
// (OAuth, durable) ; `access` est un jeton Copilot de courte durée, inutile
// ici et jamais copié.
type rawAuth struct {
	Copilot *struct {
		Refresh *string `json:"refresh"`
	} `json:"github-copilot"`
}

// parseCredentials décode le jeton. Les erreurs sont fixes : un message de
// décodage JSON pourrait citer un morceau du secret.
func parseCredentials(data []byte) (Credentials, error) {
	var raw rawAuth
	if err := json.Unmarshal(data, &raw); err != nil {
		return Credentials{}, fmt.Errorf("%w : JSON invalide", ErrCredentialsCorrupt)
	}
	if raw.Copilot == nil {
		return Credentials{}, fmt.Errorf("%w : github-copilot absent", ErrNoCredentials)
	}
	if raw.Copilot.Refresh == nil || *raw.Copilot.Refresh == "" {
		return Credentials{}, fmt.Errorf("%w : github-copilot.refresh absent", ErrCredentialsCorrupt)
	}
	return Credentials{Token: *raw.Copilot.Refresh}, nil
}
