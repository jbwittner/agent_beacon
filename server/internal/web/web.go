// Package web sert la page de suivi du serveur, sur 127.0.0.1 uniquement :
// l'état du cœur (sources, demandes, sessions, pause) rendu en HTML par le
// serveur et poussé en direct par SSE, et le même état en JSON
// (/api/etat, /api/events) pour les clients locaux comme l'icône de barre
// des menus. Les routes de lecture sont ouvertes à la boucle locale ; les
// seules routes qui agissent (POST /hook/claude, les hooks de Claude Code ;
// POST /api/decision, une décision) exigent le jeton local (paquet access),
// que seuls les programmes de l'utilisateur peuvent lire. Les actions de la
// page elle-même arrivent en S14.
//
// Sécurité : l'en-tête Host doit nommer la boucle locale et le port de la
// page (un site tiers qui ferait pointer son nom sur 127.0.0.1 ne peut rien
// lire), seules GET et HEAD sont acceptées hors des routes à jeton (qui
// refusent aussi toute requête portant un en-tête Origin, donc venue d'un
// navigateur), la politique de contenu
// n'autorise que les fichiers de la page (pas de script en ligne, pas de
// cadre, aucun CDN : tout est embarqué, htmx compris, configuré sans eval). Voir docs/interface.md.
package web

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/access"
	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/ressources"
)

//go:embed page.html static
var files embed.FS

var page = template.Must(template.New("page.html").ParseFS(files, "page.html"))

// Info : ce que le serveur sait de lui-même au démarrage, montré dans le bloc
// « Serveur » de la page. Champs vides : non montrés.
type Info struct {
	Started  time.Time
	PID      int
	Config   string      // fichier de configuration lu, ou « absent, valeurs par défaut »
	Settings [][2]string // clé, valeur effective
	Log      string      // fichier du journal
	Tools    []Check     // vérification des outils
	Icon     string      // icône de barre des menus au démarrage
}

// Check : une ligne de vérification, réussie ou non ; Optional : son échec
// n'empêche rien (montré sans alarme).
type Check struct {
	OK       bool
	Optional bool
	Text     string
}

// Server : la page de suivi.
type Server struct {
	Core    *core.Core
	Version string
	Info    Info
	Port    int                 // port d'écoute sur 127.0.0.1
	Log     *log.Logger         // nil : rien
	Now     func() time.Time    // nil : time.Now
	Usage   *ressources.Monitor // consommation du serveur et de l'icône ; nil : non montrée
	// Hooks : état des hooks de Claude Code dans settings.json (OK :
	// installés ; Optional : absents ; ni l'un ni l'autre : à revoir) ; nil :
	// non montré.
	Hooks func() Check

	// Token : jeton local des routes qui agissent ; vide : elles sont
	// fermées. Claude : reçoit les hooks de Claude Code (POST /hook/claude) ;
	// nil : route absente.
	Token  string
	Claude http.Handler
}

const (
	refreshEvery = time.Second      // rendu tant qu'une demande décompte son délai
	pingEvery    = 15 * time.Second // au repos : rendu (page, pour la durée de marche) ou commentaire SSE (JSON)
)

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Server) logf(format string, args ...any) {
	if s.Log != nil {
		s.Log.Printf(format, args...)
	}
}

// Addr : adresse d'écoute.
func (s *Server) Addr() string { return net.JoinHostPort("127.0.0.1", strconv.Itoa(s.Port)) }

// URL : adresse de la page dans le navigateur.
func (s *Server) URL() string { return "http://" + s.Addr() + "/" }

// Run écoute jusqu'à l'annulation de ctx. Port pris : erreur immédiate.
func (s *Server) Run(ctx context.Context) error {
	ln, err := s.Listen()
	if err != nil {
		return err
	}
	return s.Serve(ctx, ln)
}

// Listen prend le port ; séparé de Serve pour n'écrire le fichier d'accès
// (et son jeton) qu'une fois le port à nous.
func (s *Server) Listen() (net.Listener, error) { return net.Listen("tcp", s.Addr()) }

// Serve sert sur ln jusqu'à l'annulation de ctx.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	srv := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx }, // ferme les flux SSE à l'arrêt
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	stop, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := srv.Shutdown(stop); err != nil {
		srv.Close()
	}
	if err := <-done; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Handler : les routes de la page, derrière les vérifications communes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.servePage)
	mux.HandleFunc("GET /statut", s.serveStatus)
	mux.HandleFunc("GET /etat", s.serveState)
	mux.HandleFunc("GET /events", s.serveEvents)
	mux.HandleFunc("GET /api/etat", s.serveAPIState)
	mux.HandleFunc("GET /api/events", s.serveAPIEvents)
	static, _ := fs.Sub(files, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	if s.Claude != nil {
		mux.Handle("POST "+HookPath, s.withToken(s.Claude))
	}
	mux.Handle("POST "+DecisionPath, s.withToken(http.HandlerFunc(s.serveDecision)))
	mux.Handle("POST "+DismissPath, s.withToken(http.HandlerFunc(s.serveDismiss)))
	return s.guard(mux)
}

// Routes à jeton.
const (
	HookPath     = "/hook/claude" // hooks de Claude Code, relayés par beacon-hook
	DecisionPath = "/api/decision"
	DismissPath  = "/api/dismiss" // acquitter une notification
)

// actions : les routes qui acceptent POST, derrière le jeton.
var actions = map[string]bool{HookPath: true, DecisionPath: true, DismissPath: true}

// withToken : jeton local exigé, pas d'en-tête Origin (un navigateur en
// met un à toute requête POST), corps JSON.
func (s *Server) withToken(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Origin") != "":
			s.logf("page de suivi : %s refusée, en-tête Origin %q", r.URL.Path, r.Header.Get("Origin"))
			http.Error(w, "origine refusée", http.StatusForbidden)
		case !access.Valid(r, s.Token):
			s.logf("page de suivi : %s refusée, jeton absent ou faux", r.URL.Path)
			http.Error(w, "jeton refusé", http.StatusUnauthorized)
		case !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json"):
			http.Error(w, "JSON attendu", http.StatusUnsupportedMediaType)
		default:
			next.ServeHTTP(w, r)
		}
	})
}

// decisionRequest : corps de POST /api/decision.
type decisionRequest struct {
	RequestID string      `json:"request_id"`
	Answer    core.Answer `json:"answer"`
	Message   string      `json:"message"`
	From      string      `json:"from"` // vide : « commande »
}

// serveDecision exécute une décision (agent-beacon decide, et plus tard les
// afficheurs et la page). Réponse : {"ok":true} ou {"error":"…"}.
func (s *Server) serveDecision(w http.ResponseWriter, r *http.Request) {
	var d decisionRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&d); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "décision illisible"})
		return
	}
	if d.From == "" {
		d.From = "commande"
	}
	err := s.Core.Decide(r.Context(), core.Decision{RequestID: d.RequestID, Answer: d.Answer, Message: d.Message, From: d.From})
	if err == nil {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	code := http.StatusBadGateway // la source n'a pas pu l'exécuter
	switch {
	case errors.Is(err, core.ErrUnknownRequest):
		code = http.StatusNotFound
	case errors.Is(err, core.ErrDeciding), errors.Is(err, core.ErrNotDecidable), errors.Is(err, core.ErrPaused):
		code = http.StatusConflict
	case errors.Is(err, core.ErrBadAnswer):
		code = http.StatusBadRequest
	}
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

// serveDismiss : POST /api/dismiss {"id": "…"}, acquitte une notification
// (une permission acquittée reste en attente).
func (s *Server) serveDismiss(w http.ResponseWriter, r *http.Request) {
	var d struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&d); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "acquittement illisible"})
		return
	}
	if err := s.Core.Dismiss(d.ID); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	data, _ := json.Marshal(v)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	w.Write(append(data, '\n'))
}

// guard : Host local, GET ou HEAD (POST sur les routes à jeton), en-têtes
// de sécurité.
func (s *Server) guard(next http.Handler) http.Handler {
	port := strconv.Itoa(s.Port)
	allowed := map[string]bool{"127.0.0.1:" + port: true, "localhost:" + port: true}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		if !allowed[strings.ToLower(r.Host)] {
			s.logf("page de suivi : requête refusée, Host %q", r.Host)
			http.Error(w, "hôte refusé", http.StatusMisdirectedRequest)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !(r.Method == http.MethodPost && actions[r.URL.Path]) {
			h.Set("Allow", "GET, HEAD")
			http.Error(w, "lecture seule", http.StatusMethodNotAllowed)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Onglets de la page : chacun a son adresse et son événement SSE, du même nom
// que son gabarit.
const (
	tabActivity = "encours" // demandes et sessions (/)
	tabStatus   = "statut"  // serveur et sources (/statut)
	navEvent    = "onglets" // barre des onglets avec leurs compteurs, et la pause
)

// htmlEvents : les morceaux poussés à chaque rendu, dans l'ordre.
var htmlEvents = []string{navEvent, tabActivity, tabStatus}

func (s *Server) servePage(w http.ResponseWriter, r *http.Request) {
	s.render(w, "page.html", tabActivity)
}

func (s *Server) serveStatus(w http.ResponseWriter, r *http.Request) {
	s.render(w, "page.html", tabStatus)
}

// serveState : tous les morceaux à la suite (débogage, tests).
func (s *Server) serveState(w http.ResponseWriter, r *http.Request) {
	s.render(w, "etat", "")
}

func (s *Server) render(w http.ResponseWriter, name, tab string) {
	var buf bytes.Buffer
	v := s.view(s.Core.Snapshot())
	v.Tab = tab
	if err := page.ExecuteTemplate(&buf, name, v); err != nil {
		s.logf("page de suivi : rendu : %v", err)
		http.Error(w, "erreur de rendu", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(buf.Bytes())
}

// serveEvents pousse les morceaux HTML (événements « onglets », « encours »,
// « statut » : chaque onglet ne prend que le sien) à chaque changement du
// cœur, et chaque seconde tant qu'une demande décompte son délai.
func (s *Server) serveEvents(w http.ResponseWriter, r *http.Request) {
	s.stream(w, r, true, func(snap core.Snapshot) ([]event, error) {
		v := s.view(snap)
		out := make([]event, 0, len(htmlEvents))
		for _, name := range htmlEvents {
			var buf bytes.Buffer
			if err := page.ExecuteTemplate(&buf, name, v); err != nil {
				return nil, err
			}
			out = append(out, event{name, buf.String()})
		}
		return out, nil
	})
}

// event : un événement SSE.
type event struct{ name, data string }

// serveAPIState : l'état du cœur en JSON (core.Snapshot), pour les clients
// locaux comme l'icône de barre des menus.
func (s *Server) serveAPIState(w http.ResponseWriter, r *http.Request) {
	data, err := json.Marshal(s.apiState(s.Core.Snapshot()))
	if err != nil {
		http.Error(w, "erreur", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(data)
}

// serveAPIEvents pousse l'état en JSON (événement « etat », une ligne) à
// chaque changement du cœur.
func (s *Server) serveAPIEvents(w http.ResponseWriter, r *http.Request) {
	s.stream(w, r, false, func(snap core.Snapshot) ([]event, error) {
		data, err := json.Marshal(s.apiState(snap))
		return []event{{"etat", string(data)}}, err
	})
}

// stream : flux SSE, les événements rendus par render à la connexion puis à
// chaque changement ; countdown : aussi chaque seconde tant qu'une
// demande est ouverte, et toutes les 15 s au repos (sinon un commentaire
// garde la liaison).
func (s *Server) stream(w http.ResponseWriter, r *http.Request, countdown bool, render func(core.Snapshot) ([]event, error)) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "flux impossible", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("X-Accel-Buffering", "no")
	changes, cancel := s.Core.Subscribe()
	defer cancel()

	pending := false
	send := func() error {
		snap := s.Core.Snapshot()
		pending = countdown && len(snap.Requests) > 0
		events, err := render(snap)
		if err != nil {
			return err
		}
		for _, e := range events {
			if err := writeEvent(w, e.name, e.data); err != nil {
				return err
			}
		}
		flusher.Flush()
		return nil
	}
	if err := send(); err != nil {
		return
	}
	tick := time.NewTicker(refreshEvery)
	defer tick.Stop()
	quiet := time.Duration(0)
	for {
		var err error
		select {
		case <-r.Context().Done():
			return
		case <-changes:
			err, quiet = send(), 0
		case <-tick.C:
			quiet += refreshEvery
			switch {
			case pending:
				err, quiet = send(), 0
			case quiet >= pingEvery && countdown:
				err, quiet = send(), 0
			case quiet >= pingEvery:
				_, err = io.WriteString(w, ": ping\n\n")
				flusher.Flush()
				quiet = 0
			}
		}
		if err != nil {
			return
		}
	}
}

// writeEvent écrit un événement SSE ; chaque ligne de data devient une
// ligne « data: » (le navigateur les rejoint par des sauts de ligne).
func writeEvent(w io.Writer, name, data string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "event: %s\n", name)
	for line := range strings.SplitSeq(data, "\n") {
		fmt.Fprintf(&b, "data: %s\n", strings.TrimSuffix(line, "\r"))
	}
	b.WriteString("\n")
	_, err := io.WriteString(w, b.String())
	return err
}

// apiState : ce que servent /api/etat et /api/events, l'état du cœur
// (champs de core.Snapshot au premier niveau) et la consommation des
// processus d'Agent Beacon. Dans /api/events, la consommation est celle du
// moment de l'envoi : elle ne déclenche pas d'envoi à elle seule.
type apiState struct {
	core.Snapshot
	Resources []ressources.Stat `json:"resources,omitempty"`
}

func (s *Server) apiState(snap core.Snapshot) apiState {
	st := apiState{Snapshot: snap}
	if s.Usage != nil {
		st.Resources = s.Usage.Stats()
	}
	return st
}
