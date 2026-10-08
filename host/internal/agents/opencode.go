package agents

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

// OpenCode compte les sessions actives du service OpenCode local (OpenCode
// 2.x, `opencode serve --service`, auquel se connectent les TUI), rangées
// par fournisseur du Beacon selon leur modèle :
//
//	GET <url>/api/session/active       sessions en cours
//	GET <url>/api/session/<id>         fournisseur du modèle, session parente
//
// Authentification Basic `opencode` + mot de passe du service. L'adresse et
// le mot de passe sont lus à chaque relevé, en lecture seule, dans le fichier
// du service (ils changent quand il redémarre). Le mot de passe reste en
// mémoire, ne part que vers la boucle locale, et n'apparaît dans aucun log ni
// aucune erreur.
type OpenCode struct {
	ServiceFile string       // ~/.local/state/opencode/service.json
	HTTP        *http.Client // nil : client par défaut (délai court, sans redirection)
}

// openCodeProviders : fournisseur OpenCode du modèle (`model.providerID`) →
// écran du Beacon. Une session d'un fournisseur absent d'ici n'est comptée
// nulle part : elle n'irait pas sur l'écran d'un autre. Ajouter un
// fournisseur au Beacon : ajouter sa ligne ici.
var openCodeProviders = map[string]string{
	"github-copilot": quota.Copilot,
}

// requestTimeout : le service répond en quelques millisecondes ; le relevé
// se fait dans la boucle d'émission, il ne doit pas la retenir.
const requestTimeout = 500 * time.Millisecond

var errRedirect = errors.New("redirection refusée")

// httpError : réponse du service autre que 200.
type httpError struct{ code int }

func (e httpError) Error() string { return fmt.Sprintf("service OpenCode : HTTP %d", e.code) }

var defaultClient = &http.Client{
	Timeout:       requestTimeout,
	CheckRedirect: func(*http.Request, []*http.Request) error { return errRedirect },
}

// OpenCodeServiceFile : $XDG_STATE_HOME/opencode/service.json, sinon
// ~/.local/state/opencode/service.json (chemin d'OpenCode, sur toutes les
// plateformes).
func OpenCodeServiceFile() (string, error) {
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("dossier personnel introuvable : %w", err)
		}
		state = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(state, "opencode", "service.json"), nil
}

// service : un relevé, avec l'adresse et le mot de passe du moment.
type service struct {
	base     *url.URL
	password string
	client   *http.Client
}

// Active rend le nombre de sessions en cours par fournisseur du Beacon
// (quota.Claude, quota.Copilot), sous-agents exclus (ils travaillent pour une
// session déjà comptée). Service absent : aucune, sans erreur.
func (o *OpenCode) Active() (map[string]int, error) {
	counts := map[string]int{}
	s, err := o.connect()
	if s == nil || err != nil {
		return counts, err
	}

	var active struct {
		Data map[string]struct {
			Type string `json:"type"`
		} `json:"data"`
	}
	if err := s.get(&active, "api", "session", "active"); err != nil {
		var opErr *net.OpError
		if errors.As(err, &opErr) && opErr.Op == "dial" {
			return counts, nil // service arrêté entre-temps
		}
		return counts, err
	}
	if active.Data == nil {
		return counts, errors.New("service OpenCode : réponse illisible")
	}
	for id, session := range active.Data {
		if session.Type != "running" {
			continue
		}
		var info struct {
			Data struct {
				ParentID string `json:"parentID"`
				Model    *struct {
					ProviderID string `json:"providerID"`
				} `json:"model"`
			} `json:"data"`
		}
		err := s.get(&info, "api", "session", id)
		if errors.Is(err, httpError{http.StatusNotFound}) {
			continue // terminée et supprimée entre les deux requêtes
		}
		if err != nil {
			return map[string]int{}, err
		}
		if info.Data.ParentID != "" || info.Data.Model == nil {
			continue
		}
		if provider, ok := openCodeProviders[info.Data.Model.ProviderID]; ok {
			counts[provider]++
		}
	}
	return counts, nil
}

// connect lit le fichier du service. nil sans erreur : pas de service.
func (o *OpenCode) connect() (*service, error) {
	data, err := os.ReadFile(o.ServiceFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("fichier du service illisible : %w", err)
	}
	var file struct {
		URL      string `json:"url"`
		PID      int    `json:"pid"`
		Password string `json:"password"`
	}
	if err := json.Unmarshal(data, &file); err != nil || file.URL == "" {
		return nil, errors.New("fichier du service illisible")
	}
	// Fichier resté après un arrêt brutal du service.
	if file.PID > 0 && !processAlive(file.PID) {
		return nil, nil
	}
	base, err := url.Parse(file.URL)
	if err != nil || base.Scheme != "http" || !isLoopback(base.Hostname()) {
		// Le mot de passe ne part jamais hors de la machine.
		return nil, errors.New("adresse du service hors de la boucle locale, ignorée")
	}
	client := o.HTTP
	if client == nil {
		client = defaultClient
	}
	return &service{base: base, password: file.Password, client: client}, nil
}

// get décode la réponse JSON de GET <base>/<path…>. Les erreurs ne
// reprennent ni l'adresse complète ni le mot de passe.
func (s *service) get(out any, path ...string) error {
	req, err := http.NewRequest(http.MethodGet, s.base.JoinPath(path...).String(), nil)
	if err != nil {
		return errors.New("adresse du service invalide")
	}
	req.SetBasicAuth("opencode", s.password)
	resp, err := s.client.Do(req)
	if err != nil {
		var opErr *net.OpError
		if errors.As(err, &opErr) && opErr.Op == "dial" {
			return opErr
		}
		return errors.New("service OpenCode injoignable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return httpError{resp.StatusCode}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out); err != nil {
		return errors.New("service OpenCode : réponse illisible")
	}
	return nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
