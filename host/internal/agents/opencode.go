package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	ctx      context.Context // délai du relevé entier ; nil : aucun
}

// scanTimeout : un relevé complet (plusieurs requêtes par session en cours)
// ne retient pas la boucle d'émission plus longtemps.
const scanTimeout = 1500 * time.Millisecond

// openCodeScan : un relevé du service.
type openCodeScan struct {
	counts   map[string]int // sessions en cours par fournisseur du Beacon
	observed []observation  // pour les notifications
}

// openCodeSession : GET /api/session/<id>.
type openCodeSession struct {
	ParentID string `json:"parentID"`
	Title    string `json:"title"`
	Outcome  string `json:"outcome"` // succeeded, failed, interrupted ; vide : jamais fini
	Model    *struct {
		ProviderID string `json:"providerID"`
	} `json:"model"`
	Location struct {
		Directory string `json:"directory"`
	} `json:"location"`
	Time struct {
		Updated float64 `json:"updated"` // ms
		Idle    float64 `json:"idle"`    // ms, fin du dernier tour
	} `json:"time"`
}

// openCodeEnds : issue d'un tour (`outcome`) → notification. Interrompu :
// l'utilisateur l'a fait lui-même, rien à signaler.
var openCodeEnds = map[string]Kind{
	"succeeded":   Done,
	"failed":      Failed,
	"interrupted": noEnd,
}

// scan relève les sessions en cours : leur nombre par fournisseur du Beacon
// (quota.Claude, quota.Copilot), sous-agents exclus (ils travaillent pour une
// session déjà comptée), et ce qu'elles attendent :
//
//	GET <url>/api/session/<id>/permission   autorisations en attente
//	GET <url>/api/session/<id>/form         questions en attente
//
// L'attente d'un sous-agent est celle de sa session racine (même titre,
// même dossier). `follow` : sessions suivies (identifiants) ; celles qui ne
// sont plus en cours sont relues pour savoir comment leur tour a fini
// (`outcome`) ; supprimées, elles sont oubliées. Service absent : rien, sans
// erreur.
func (o *OpenCode) scan(follow []string) (openCodeScan, error) {
	out := openCodeScan{counts: map[string]int{}}
	s, err := o.connect()
	if s == nil || err != nil {
		return out, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), scanTimeout)
	defer cancel()
	s.ctx = ctx

	var active struct {
		Data map[string]struct {
			Type string `json:"type"`
		} `json:"data"`
	}
	if err := s.get(&active, "api", "session", "active"); err != nil {
		var opErr *net.OpError
		if errors.As(err, &opErr) && opErr.Op == "dial" {
			return out, nil // service arrêté entre-temps
		}
		return out, err
	}
	if active.Data == nil {
		return out, errors.New("service OpenCode : réponse illisible")
	}
	failed := func(err error) (openCodeScan, error) {
		return openCodeScan{counts: map[string]int{}}, err
	}

	sessions := map[string]*openCodeSession{} // nil : supprimée
	session := func(id string) (*openCodeSession, error) {
		if info, ok := sessions[id]; ok {
			return info, nil
		}
		var resp struct {
			Data *openCodeSession `json:"data"`
		}
		err := s.get(&resp, "api", "session", id)
		if errors.Is(err, httpError{http.StatusNotFound}) {
			sessions[id] = nil // terminée et supprimée entre les deux requêtes
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if resp.Data == nil {
			return nil, errors.New("service OpenCode : réponse illisible")
		}
		sessions[id] = resp.Data
		return resp.Data, nil
	}
	// root : session racine de `id` (elle-même sans parent).
	root := func(id string) (string, *openCodeSession, error) {
		for range 8 {
			info, err := session(id)
			if info == nil || err != nil || info.ParentID == "" {
				return id, info, err
			}
			id = info.ParentID
		}
		return id, nil, nil // chaîne trop longue : ignorée
	}

	type wait struct{ permissions, forms []string }
	running := map[string]*wait{} // par session racine
	ids := slices.Sorted(maps.Keys(active.Data))
	for _, id := range ids {
		if active.Data[id].Type != "running" {
			continue
		}
		info, err := session(id)
		if err != nil {
			return failed(err)
		}
		if info == nil {
			continue
		}
		rootID, rootInfo, err := root(id)
		if err != nil {
			return failed(err)
		}
		if rootInfo == nil {
			continue
		}
		if info.ParentID == "" && info.Model != nil {
			if provider, ok := openCodeProviders[info.Model.ProviderID]; ok {
				out.counts[provider]++
			}
		}
		w := running[rootID]
		if w == nil {
			w = &wait{}
			running[rootID] = w
		}
		permissions, err := pending(s, id, "permission")
		if err != nil {
			return failed(err)
		}
		forms, err := pending(s, id, "form")
		if err != nil {
			return failed(err)
		}
		w.permissions = append(w.permissions, permissions...)
		w.forms = append(w.forms, forms...)
	}

	observe := func(id string, info *openCodeSession) (observation, bool) {
		if info.Model == nil {
			return observation{}, false
		}
		provider, ok := openCodeProviders[info.Model.ProviderID]
		if !ok {
			return observation{}, false
		}
		return observation{
			key:      openCodePrefix + id,
			provider: provider,
			project:  projectName(info.Location.Directory),
			session:  info.Title,
		}, true
	}
	for _, id := range slices.Sorted(maps.Keys(running)) {
		o, ok := observe(id, sessions[id])
		if !ok {
			continue
		}
		w := running[id]
		switch {
		case len(w.permissions) > 0:
			o.state, o.wait, o.marker = waiting, Permission, strings.Join(slices.Sorted(slices.Values(w.permissions)), ",")
		case len(w.forms) > 0:
			o.state, o.wait, o.marker = waiting, Question, strings.Join(slices.Sorted(slices.Values(w.forms)), ",")
		default:
			o.state = working
		}
		out.observed = append(out.observed, o)
	}
	for _, id := range follow {
		if running[id] != nil {
			continue
		}
		info, err := session(id)
		if err != nil {
			return failed(err)
		}
		if info == nil {
			continue
		}
		o, ok := observe(id, info)
		if !ok {
			continue
		}
		o.state, o.end = idle, noEnd
		if end, ok := openCodeEnds[info.Outcome]; ok {
			o.end = end
		}
		if ended := max(info.Time.Idle, info.Time.Updated); ended > 0 {
			o.since = time.UnixMilli(int64(ended))
		}
		out.observed = append(out.observed, o)
	}
	return out, nil
}

// pending : identifiants des demandes en attente d'une session
// (`kind` : permission, form). Session supprimée entre-temps : aucune.
func pending(s *service, id, kind string) ([]string, error) {
	var resp struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	err := s.get(&resp, "api", "session", id, kind)
	if errors.Is(err, httpError{http.StatusNotFound}) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(resp.Data))
	for _, d := range resp.Data {
		ids = append(ids, d.ID)
	}
	return ids, nil
}

// Running dit si le service tourne d'après son fichier (présent, processus
// vivant), sans requête.
func (o *OpenCode) Running() (bool, error) {
	s, err := o.connect()
	return s != nil, err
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
	ctx := s.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base.JoinPath(path...).String(), nil)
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
