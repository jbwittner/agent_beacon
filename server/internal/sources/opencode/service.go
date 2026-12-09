package opencode

import (
	"bufio"
	"bytes"
	"context"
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
	"strings"
	"sync/atomic"
	"time"
)

// ServiceFile : $XDG_STATE_HOME/opencode/service.json, sinon
// ~/.local/state/opencode/service.json (chemin d'opencode sur toutes les
// plateformes, macOS compris).
func ServiceFile() (string, error) {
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

// serviceInfo : le contenu utile de service.json. Le mot de passe reste en
// mémoire : il ne part que vers la boucle locale, n'apparaît dans aucun log
// ni aucune erreur.
type serviceInfo struct {
	URL      string `json:"url"`
	Password string `json:"password"`
	Version  string `json:"version"`
	PID      int    `json:"pid"`
}

// errNoService : service.json absent, opencode n'a pas de service lancé.
var errNoService = errors.New("service opencode arrêté (service.json absent) : ouvrir opencode ou opencode Desktop")

// maxServiceFile : service.json fait une centaine d'octets.
const maxServiceFile = 64 << 10

// readService lit service.json, en lecture seule, et vérifie que l'adresse
// est en boucle locale.
func readService(path string) (serviceInfo, *url.URL, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return serviceInfo{}, nil, errNoService
	}
	if err != nil {
		return serviceInfo{}, nil, fmt.Errorf("service.json illisible : %w", err)
	}
	defer f.Close()
	var info serviceInfo
	if err := json.NewDecoder(io.LimitReader(f, maxServiceFile)).Decode(&info); err != nil {
		return serviceInfo{}, nil, errors.New("service.json illisible : JSON invalide")
	}
	base, err := url.Parse(info.URL)
	if err != nil || base.Scheme != "http" || base.User != nil || base.Host == "" {
		return serviceInfo{}, nil, errors.New("service.json : adresse du service invalide")
	}
	if ip := net.ParseIP(base.Hostname()); !(base.Hostname() == "localhost" || (ip != nil && ip.IsLoopback())) {
		return serviceInfo{}, nil, fmt.Errorf("service.json : adresse %s hors de la boucle locale, refusée", base.Host)
	}
	if info.Password == "" {
		return serviceInfo{}, nil, errors.New("service.json : mot de passe absent")
	}
	return info, base, nil
}

// client : requêtes vers le service, avec l'adresse et le mot de passe du
// moment.
type client struct {
	base     *url.URL
	password string
	http     *http.Client // sans redirection
}

var errRedirect = errors.New("redirection refusée")

func newClient(base *url.URL, password string) *client {
	// Transport propre à la connexion : ses liaisons gardées ouvertes sont
	// fermées avec elle (le service peut avoir changé de port).
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil // boucle locale : jamais par un proxy
	return &client{base: base, password: password, http: &http.Client{
		Transport:     tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return errRedirect },
	}}
}

// requestTimeout : le service répond en quelques millisecondes.
const requestTimeout = 5 * time.Second

// httpError : réponse du service hors 2xx.
type httpError struct {
	code int
	path string
}

func (e httpError) Error() string {
	if e.code == http.StatusUnauthorized {
		return "service opencode : mot de passe refusé (HTTP 401)"
	}
	return fmt.Sprintf("service opencode : %s : HTTP %d", e.path, e.code)
}

func (c *client) url(path string, query url.Values) string {
	u := *c.base
	u.Path = strings.TrimSuffix(u.Path, "/") + path
	u.RawQuery = query.Encode()
	return u.String()
}

// location : le paramètre location[directory] des routes d'opencode.
func location(dir string) url.Values {
	q := url.Values{}
	if dir != "" {
		q.Set("location[directory]", dir)
	}
	return q
}

func (c *client) do(ctx context.Context, method, path string, query url.Values, body any, out any) error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	var rd io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.url(path, query), rd)
	if err != nil {
		return err
	}
	req.SetBasicAuth("opencode", c.password)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return cleanErr(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return httpError{resp.StatusCode, path}
	}
	if out == nil {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(out); err != nil {
		return fmt.Errorf("service opencode : %s : réponse illisible", path)
	}
	return nil
}

// maxBody : plus grande réponse lue (liste de 50 sessions, quelques Mo au
// pire avec leurs règles de permission).
const maxBody = 32 << 20

func (c *client) get(ctx context.Context, path string, query url.Values, out any) error {
	return c.do(ctx, http.MethodGet, path, query, nil, out)
}

// cleanErr : l'erreur réseau sans l'adresse complète (qui ne porte jamais
// le mot de passe : il passe en en-tête, mais l'erreur reste courte).
func cleanErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		return errors.New("service opencode injoignable (connexion refusée)")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("service opencode : pas de réponse")
	}
	return fmt.Errorf("service opencode : %v", err)
}

// streamTypes : événements suivis ; les autres (textes en cours, outils,
// fichiers…) ne sont pas demandés.
var streamTypes = []string{
	"session.created", "session.renamed", "session.model.selected", "session.moved",
	"session.archived", "session.unarchived", "session.deleted",
	"session.execution.started", "session.execution.succeeded", "session.execution.failed", "session.execution.interrupted",
	"session.step.ended",
	"permission.asked", "permission.replied",
	"form.created", "form.replied", "form.cancelled",
	"vcs.branch.updated",
}

// envelope : un événement du flux.
type envelope struct {
	Type     string `json:"type"`
	Created  int64  `json:"created"` // ms
	Location *struct {
		Directory string `json:"directory"`
	} `json:"location"`
	Data json.RawMessage `json:"data"`
}

// Limites de lecture du flux.
const (
	// maxEvent : un événement plus long est sauté (une permission
	// d'écriture porte le contenu du fichier dans ses métadonnées).
	maxEvent = 8 << 20
	// idleTimeout : le service envoie un commentaire « heartbeat »
	// régulièrement ; sans rien pendant ce délai, la liaison est
	// considérée perdue.
	idleTimeout = 90 * time.Second
)

// errFilterRefused : le service refuse le filtre des types (version qui
// n'en connaît pas un) ; on se reconnecte sans filtre.
var errFilterRefused = errors.New("filtre des événements refusé")

// stream ouvre GET /api/event et appelle handle pour chaque événement,
// jusqu'à une erreur ou l'annulation de ctx. filtered : avec le filtre des
// types.
func (c *client) stream(outer context.Context, filtered bool, handle func(envelope)) error {
	ctx, cancel := context.WithCancel(outer)
	defer cancel()
	q := url.Values{}
	if filtered {
		q["types"] = streamTypes
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url("/api/event", q), nil)
	if err != nil {
		return err
	}
	req.SetBasicAuth("opencode", c.password)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := c.http.Do(req)
	if err != nil {
		return cleanErr(err)
	}
	defer resp.Body.Close()
	if filtered && resp.StatusCode == http.StatusBadRequest {
		return errFilterRefused
	}
	if resp.StatusCode != http.StatusOK {
		return httpError{resp.StatusCode, "/api/event"}
	}

	// Chien de garde : rien reçu pendant idleTimeout → coupé.
	var idle atomic.Bool
	alive := make(chan struct{}, 1)
	go func() {
		t := time.NewTimer(idleTimeout)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-alive:
				t.Reset(idleTimeout)
			case <-t.C:
				idle.Store(true)
				cancel()
				return
			}
		}
	}()

	r := bufio.NewReaderSize(resp.Body, 64<<10)
	var data []byte
	skip := false
	for {
		line, err := readLine(r)
		if err != nil {
			switch {
			case outer.Err() != nil:
				return outer.Err()
			case idle.Load():
				return errors.New("service opencode : flux silencieux depuis 90 s, reconnexion")
			case errors.Is(err, io.EOF):
				return errors.New("service opencode : flux fermé par le service")
			}
			return cleanErr(err)
		}
		select {
		case alive <- struct{}{}:
		default:
		}
		switch {
		case line == nil: // trop longue
			skip = true
		case len(line) == 0: // fin d'un événement
			if !skip && len(data) > 0 {
				var ev envelope
				if json.Unmarshal(data, &ev) == nil && ev.Type != "" {
					handle(ev)
				}
			}
			data, skip = data[:0], false
		case bytes.HasPrefix(line, []byte("data:")):
			chunk := bytes.TrimPrefix(bytes.TrimPrefix(line, []byte("data:")), []byte(" "))
			if len(data)+len(chunk) > maxEvent {
				skip = true
				continue
			}
			if len(data) > 0 {
				data = append(data, '\n')
			}
			data = append(data, chunk...)
		}
		// Commentaires (« : heartbeat »), event:, id: : rien à faire.
	}
}

// readLine : une ligne sans son saut de ligne ; nil (sans erreur) si elle
// dépasse maxEvent (elle est consommée entièrement).
func readLine(r *bufio.Reader) ([]byte, error) {
	var out []byte
	long := false
	for {
		part, isPrefix, err := r.ReadLine()
		if err != nil {
			return nil, err
		}
		if !long {
			if len(out)+len(part) > maxEvent {
				long, out = true, nil
			} else {
				out = append(out, part...)
			}
		}
		if !isPrefix {
			if long {
				return nil, nil
			}
			if out == nil {
				out = []byte{}
			}
			return out, nil
		}
	}
}
