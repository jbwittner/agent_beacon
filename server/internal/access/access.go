// Package access tient le jeton local du serveur et le fichier qui permet
// aux programmes du poste de le joindre : acces.json, dans le dossier de
// cache, droits 0600 (lisible par l'utilisateur seul). Il contient l'adresse
// du serveur (http://127.0.0.1:<web.port>/) et un jeton tiré au hasard à
// chaque démarrage. beacon-hook (hooks de Claude Code) et les commandes
// comme « agent-beacon decide » le lisent pour poster au serveur ; un site
// ouvert dans le navigateur ne peut pas le lire, donc ne peut rien
// déclencher. Le fichier n'est écrit qu'une fois le port pris par le
// serveur (sinon le jeton partirait chez un autre programme), et retiré à
// l'arrêt. Voir docs/interface.md.
package access

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// FileName : nom du fichier d'accès, dans le dossier de cache.
const FileName = "acces.json"

// Access : comment joindre le serveur.
type Access struct {
	URL   string `json:"url"`   // http://127.0.0.1:<port>/
	Token string `json:"token"` // 64 caractères hexadécimaux
}

// NewToken tire un jeton de 32 octets au hasard.
func NewToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Write écrit a dans path (0600, dossier 0700), par un fichier temporaire
// renommé : un lecteur voit l'ancien ou le nouveau, jamais un morceau.
func Write(path string, a Access) error {
	if err := a.validate(); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil { // dossier déjà là, peut-être plus ouvert
		return err
	}
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, FileName+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Read lit path. Refusé : lien symbolique, fichier d'un autre utilisateur,
// ou lisible par d'autres (le jeton ne vaut plus rien s'il a pu fuir).
func Read(path string) (Access, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return Access{}, err
	}
	if !info.Mode().IsRegular() {
		return Access{}, fmt.Errorf("%s : pas un fichier ordinaire", path)
	}
	if !ownedByMe(info) {
		return Access{}, fmt.Errorf("%s : n'appartient pas à l'utilisateur", path)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return Access{}, fmt.Errorf("%s : droits %v trop ouverts (0600 attendu)", path, info.Mode().Perm())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Access{}, err
	}
	var a Access
	if err := json.Unmarshal(data, &a); err != nil {
		return Access{}, fmt.Errorf("%s : %v", path, err)
	}
	if err := a.validate(); err != nil {
		return Access{}, fmt.Errorf("%s : %v", path, err)
	}
	return a, nil
}

// Remove retire path s'il contient encore token (un autre serveur a pu le
// réécrire entre-temps).
func Remove(path, token string) error {
	a, err := Read(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if a.Token != token {
		return nil
	}
	return os.Remove(path)
}

// validate : adresse en boucle locale et jeton de 64 caractères
// hexadécimaux.
func (a Access) validate() error {
	u, err := url.Parse(a.URL)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" {
		return fmt.Errorf("adresse %q : http://127.0.0.1:<port>/ attendu", a.URL)
	}
	if len(a.Token) != 64 || strings.Trim(a.Token, "0123456789abcdef") != "" {
		return errors.New("jeton invalide")
	}
	return nil
}

// Endpoint : l'adresse de path sur le serveur (« hook/claude »…).
func (a Access) Endpoint(path string) string {
	return strings.TrimSuffix(a.URL, "/") + "/" + strings.TrimPrefix(path, "/")
}

// Header : nom et valeur de l'en-tête qui porte le jeton.
const Header = "Authorization"

// Set met le jeton dans la requête.
func (a Access) Set(r *http.Request) { r.Header.Set(Header, "Bearer "+a.Token) }

// Valid : la requête porte token (comparaison en temps constant). token
// vide : jamais valide.
func Valid(r *http.Request, token string) bool {
	got, ok := strings.CutPrefix(r.Header.Get(Header), "Bearer ")
	return ok && token != "" && subtle.ConstantTimeCompare([]byte(got), []byte(token)) == 1
}
