// Package web sert la page de suivi du serveur, sur 127.0.0.1 uniquement :
// l'état du cœur (sources, demandes, sessions, pause) rendu en HTML par le
// serveur et poussé en direct par SSE, et le même état en JSON
// (/api/etat, /api/events) pour les clients locaux comme l'icône de barre
// des menus. Les routes de lecture sont ouvertes à la boucle locale ; les
// routes à jeton local (POST /hook/claude, /api/decision, /api/dismiss,
// /api/pause) exigent le jeton d'acces.json (paquet access), que seuls les
// programmes de l'utilisateur peuvent lire ; les boutons de la page
// (/action/…, actions.go, config.go, afficheurs.go) exigent l'origine de
// la page et son propre jeton.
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
	"sync"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/access"
	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/display"
	"github.com/jbwittner/agent_beacon/server/internal/logfile"
	"github.com/jbwittner/agent_beacon/server/internal/owl"
	"github.com/jbwittner/agent_beacon/server/internal/quotas"
	"github.com/jbwittner/agent_beacon/server/internal/ressources"
	"github.com/jbwittner/agent_beacon/server/internal/usb"
)

//go:embed page.html static
var files embed.FS

var page = template.Must(template.New("page.html").Funcs(template.FuncMap{"vals": vals}).ParseFS(files, "page.html"))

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

	// PageToken : jeton des actions de la page (boutons), tiré à chaque
	// démarrage et écrit seulement dans la page ; vide : pas de boutons, actions
	// fermées. HooksAction : installe (true) ou retire les hooks de Claude
	// Code, renvoie ce qui a été fait ; nil : pas de bouton.
	PageToken   string
	HooksAction func(install bool) (string, error)

	// Journal : dernières lignes du journal (onglet Journal) ; nil : onglet
	// vide. USB : ports série USB relevés (afficheurs branchés) ; nil : non
	// montrés.
	Journal *logfile.Recent
	USB     *usb.Watcher
	// Links : liaisons USB avec les afficheurs (état des ports, `displays` de
	// /api/etat, boutons Libérer / Reprendre / Réessayer) ; nil : aucun
	// afficheur. Displays : leurs fiches (afficheurs.json), montrées et
	// modifiées dans l'onglet Afficheurs ; nil : aucune fiche.
	Links    DisplayLinks
	Displays DisplayStore
	// Config : réglages modifiables depuis l'onglet Réglages ; nil : onglet
	// en lecture seule (Info.Settings).
	Config ConfigEditor
	// IconStatus : état de l'icône de barre des menus, relu à chaque rendu
	// (elle peut être lancée ou arrêtée en marche) ; nil : Info.Icon.
	IconStatus func() string
	// Quotas : détail des planificateurs de quotas et historique des mesures
	// (onglet Quotas, lignes de l'onglet Statut) ; nil : onglet sans détail ni
	// graphe (cartes du cœur seulement). Lu à chaque rendu : ne doit jamais
	// attendre la configuration (voir quotas.go).
	Quotas QuotaDetails
	// Reprise : bilan de la reprise de beacon-host lu au démarrage (ligne de
	// l'onglet Statut) ; nil : pas de ligne.
	Reprise *quotas.Reprise
	// ContextWindows : tailles de contexte par préfixe de modèle (config
	// context.windows, réglable à chaud), pour le contexte en % ; nil : pas de
	// pourcentage.
	ContextWindows func() map[string]int

	kmu   sync.Mutex
	kicks map[chan struct{}]struct{}
}

const (
	refreshEvery = time.Second      // pas du compteur de silence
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
	mux.HandleFunc("GET /quotas", s.serveQuotas)
	mux.HandleFunc("GET /statut", s.serveStatus)
	mux.HandleFunc("GET /afficheurs", s.serveDisplays)
	mux.HandleFunc("GET /journal", s.serveJournal)
	mux.HandleFunc("GET /reglages", s.serveConfig)
	mux.HandleFunc("GET /api/instantane", s.serveSnapshot)
	mux.HandleFunc("GET /etat", s.serveState)
	mux.HandleFunc("GET /events", s.serveEvents)
	mux.HandleFunc("GET /api/etat", s.serveAPIState)
	mux.HandleFunc("GET /api/events", s.serveAPIEvents)
	static, _ := fs.Sub(files, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	mux.HandleFunc("GET /favicon.svg", serveFavicon)
	if s.Claude != nil {
		mux.Handle("POST "+HookPath, s.withToken(s.Claude))
	}
	mux.Handle("POST "+DecisionPath, s.withToken(http.HandlerFunc(s.serveDecision)))
	mux.Handle("POST "+DismissPath, s.withToken(http.HandlerFunc(s.serveDismiss)))
	mux.Handle("POST "+PausePath, s.withToken(http.HandlerFunc(s.servePause)))
	mux.Handle("POST "+DisplayPath, s.withToken(http.HandlerFunc(s.serveDisplay)))
	mux.Handle("POST "+ActionDecision, s.withPage(s.actionDecision))
	mux.Handle("POST "+ActionDismiss, s.withPage(s.actionDismiss))
	mux.Handle("POST "+ActionPause, s.withPage(s.actionPause))
	mux.Handle("POST "+ActionHooks, s.withPage(s.actionHooks))
	mux.Handle("POST "+ActionConfig, s.withPage(s.actionConfig))
	mux.Handle("POST "+ActionDisplay, s.withPage(s.actionDisplay))
	return s.guard(mux)
}

// Routes à jeton.
const (
	HookPath     = "/hook/claude" // hooks de Claude Code, relayés par beacon-hook
	DecisionPath = "/api/decision"
	DismissPath  = "/api/dismiss"   // acquitter une notification
	PausePath    = "/api/pause"     // mettre en pause ou reprendre (icône de barre des menus, agent-beacon pause)
	DisplayPath  = "/api/afficheur" // libérer ou reprendre un port d'afficheur (./dev.sh flash, agent-beacon afficheur)
)

// actions : les routes qui acceptent POST, derrière le jeton.
var actions = map[string]bool{HookPath: true, DecisionPath: true, DismissPath: true, PausePath: true, DisplayPath: true}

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

// servePause : POST /api/pause {"paused": true|false, "from": "icône"} ;
// réponse {"ok":true,"paused":…}. En pause, aucune décision n'est
// acceptée ; la surveillance continue.
func (s *Server) servePause(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Paused *bool  `json:"paused"`
		From   string `json:"from"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&p); err != nil || p.Paused == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": `pause illisible : {"paused": true} ou false attendu`})
		return
	}
	if p.From == "" {
		p.From = "commande"
	}
	s.Core.SetPaused(*p.Paused)
	if *p.Paused {
		s.logf("pause demandée par %s", p.From)
	} else {
		s.logf("fin de pause demandée par %s", p.From)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true, "paused": *p.Paused})
}

// serveDisplay : POST /api/afficheur {"op": "liberer"|"reprendre", "port": "/dev/cu.…"} ;
// réponse {"ok":true}. Libérer ferme ce qui tient le port et le bloque
// jusqu'à la reprise ou un rebranchement, pour qu'esptool puisse l'ouvrir.
func (s *Server) serveDisplay(w http.ResponseWriter, r *http.Request) {
	var d struct {
		Op   string `json:"op"`
		Port string `json:"port"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&d); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "demande illisible : {\"op\": \"liberer\" ou \"reprendre\", \"port\": …} attendu"})
		return
	}
	if d.Port == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "port manquant"})
		return
	}
	if s.Links == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "afficheurs non gérés par ce serveur"})
		return
	}
	var err error
	switch d.Op {
	case "liberer":
		err = s.Links.ReleasePort(d.Port)
	case "reprendre":
		err = s.Links.ResumePort(d.Port)
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("op %q inconnue : liberer ou reprendre", d.Op)})
		return
	}
	if err != nil {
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

// serveFavicon : le hibou, mascotte d'Agent Beacon (paquet owl), en favicon
// et en logo de l'en-tête ; il ne change qu'avec le binaire.
func serveFavicon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "max-age=86400")
	w.Write(owl.SVG())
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
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !(r.Method == http.MethodPost && (actions[r.URL.Path] || pageActions[r.URL.Path])) {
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
	tabActivity = "encours"       // demandes et sessions (/)
	tabQuotas   = "quotas-detail" // quotas en détail avec leurs graphes (/quotas) ; « quotas » est la section d'En cours
	tabStatus   = "statut"        // serveur et sources (/statut)
	tabDisplays = "afficheurs"    // afficheurs branchés et aperçu de l'instantané du protocole (/afficheurs)
	tabJournal  = "journal"       // dernières lignes du journal (/journal)
	tabConfig   = "reglages"      // configuration modifiable (/reglages), sans flux : le formulaire ne bouge pas
	navEvent    = "onglets"       // barre des onglets avec leurs compteurs, et la pause
)

// htmlEvents : les morceaux poussés à chaque rendu, dans l'ordre.
var htmlEvents = []string{navEvent, "notifications", "quotas", tabQuotas, "demandes", tabActivity, "detail", tabStatus, tabDisplays, tabJournal}

func (s *Server) servePage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "page.html", tabActivity)
}

func (s *Server) serveQuotas(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "page.html", tabQuotas)
}

func (s *Server) serveStatus(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "page.html", tabStatus)
}

func (s *Server) serveDisplays(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "page.html", tabDisplays)
}

func (s *Server) serveJournal(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "page.html", tabJournal)
}

func (s *Server) serveConfig(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "page.html", tabConfig)
}

// serveState : tous les morceaux à la suite (débogage, tests).
func (s *Server) serveState(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "etat", "")
}

// render : la page complète d'un onglet (ou tous les morceaux pour /etat) ;
// ?periode= ne change que les graphes de l'onglet Quotas.
func (s *Server) render(w http.ResponseWriter, r *http.Request, name, tab string) {
	var buf bytes.Buffer
	snap := s.Core.Snapshot()
	v := s.view(snap, parsePeriod(r.URL.Query().Get("periode")))
	if tab == tabActivity {
		s.openDetail(r.Context(), &v, r.URL.Query().Get("session"), snap)
	}
	v.Tab = tab
	if tab != "" {
		v.Token = s.PageToken // page complète seulement
		if tab == tabConfig {
			v.Config = s.configView()
		}
	}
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
// cœur, et chaque seconde tant qu'une demande décompte son délai. ?periode=
// (onglet Quotas) : période des graphes du morceau « quotas-detail ».
func (s *Server) serveEvents(w http.ResponseWriter, r *http.Request) {
	per := parsePeriod(r.URL.Query().Get("periode"))
	session := r.URL.Query().Get("session")
	every := time.Duration(0)
	if session != "" {
		every = detailEvery // le détail change sans réveiller le cœur
	}
	title := "" // nom de la session ouverte, gardé quand elle se ferme
	s.stream(w, r, true, every, func(snap core.Snapshot) ([]event, error) {
		v := s.view(snap, per)
		s.openDetail(r.Context(), &v, session, snap)
		if v.Detail.Open && v.Detail.Closed && title != "" {
			v.Detail.Title = title
		} else if v.Detail.Open && v.Detail.Title != session {
			title = v.Detail.Title
		}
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
	s.stream(w, r, false, 0, func(snap core.Snapshot) ([]event, error) {
		data, err := json.Marshal(s.apiState(snap))
		return []event{{"etat", string(data)}}, err
	})
}

// stream : flux SSE, les événements rendus par render à la connexion puis à
// chaque changement ; periodic : aussi toutes les 15 s (durées, « depuis
// 3 min ») ; every > 0 : aussi à ce rythme (détail ouvert). Un événement identique au dernier envoyé sur ce flux n'est pas
// renvoyé : un morceau de la page (les boutons d'une demande) n'est
// remplacé que s'il change. Sans rien à envoyer pendant 15 s, un
// commentaire garde la liaison.
func (s *Server) stream(w http.ResponseWriter, r *http.Request, periodic bool, every time.Duration, render func(core.Snapshot) ([]event, error)) {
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
	kicks, unkick := s.kicked()
	defer unkick()
	var journal <-chan struct{} // flux HTML seulement : l'onglet Journal
	if periodic && s.Journal != nil {
		ch, cancel := s.Journal.Subscribe()
		defer cancel()
		journal = ch
	}

	last := map[string]string{}
	send := func() (bool, error) {
		events, err := render(s.Core.Snapshot())
		if err != nil {
			return false, err
		}
		wrote := false
		for _, e := range events {
			if old, ok := last[e.name]; ok && old == e.data {
				continue
			}
			if err := writeEvent(w, e.name, e.data); err != nil {
				return false, err
			}
			last[e.name], wrote = e.data, true
		}
		if wrote {
			flusher.Flush()
		}
		return wrote, nil
	}
	if _, err := send(); err != nil {
		return
	}
	tick := time.NewTicker(refreshEvery)
	defer tick.Stop()
	var fast <-chan time.Time // cadence du détail ouvert ; nil : aucune
	if every > 0 {
		ft := time.NewTicker(every)
		defer ft.Stop()
		fast = ft.C
	}
	quiet := time.Duration(0)
	for {
		var err error
		wrote := false
		select {
		case <-r.Context().Done():
			return
		case <-changes:
			wrote, err = send()
		case <-kicks:
			wrote, err = send()
		case <-journal:
			wrote, err = send()
		case <-fast:
			wrote, err = send()
		case <-tick.C:
			quiet += refreshEvery
			if quiet < pingEvery {
				break
			}
			if periodic {
				wrote, err = send()
			}
			if err == nil && !wrote {
				_, err = io.WriteString(w, ": ping\n\n")
				flusher.Flush()
			}
			quiet = 0
		}
		if wrote {
			quiet = 0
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
	// QuotaAlert : le quota le plus proche de sa limite, si l'un passe le
	// seuil d'alerte (règles d'affichage) ; absent sinon. L'icône se colore
	// d'après lui, sans recalculer les seuils.
	QuotaAlert *display.Alert `json:"quota_alert,omitempty"`
	// QuotaLines : une ligne par fenêtre de quota de chaque fournisseur, textes
	// et niveaux des règles d'affichage ; le menu de l'icône les montre tels quels.
	QuotaLines []display.QuotaLine `json:"quota_lines"`
	// Displays : les écrans connus sur un port (reliés ou non), pour l'icône ;
	// jamais null.
	Displays []DisplayState `json:"displays"`
}

func (s *Server) apiState(snap core.Snapshot) apiState {
	st := apiState{Snapshot: snap, QuotaLines: display.QuotaLines(snap.Quotas, s.now()), Displays: s.displayStates()}
	if a, ok := display.QuotaAlert(snap.Quotas, s.now()); ok {
		st.QuotaAlert = &a
	}
	if s.Usage != nil {
		st.Resources = s.Usage.Stats()
	}
	return st
}

// DisplayState : un écran vu sur un port, dans /api/etat. State : l'état du
// port en français (« relié », « libéré », « figé, nouvel essai à … »…).
type DisplayState struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Model string `json:"model"`
	State string `json:"state"`
	Port  string `json:"port"`
}

// displayStates : les ports où un écran s'est annoncé (hello), triés par
// chemin ; une liste vide, jamais nil.
func (s *Server) displayStates() []DisplayState {
	out := []DisplayState{}
	if s.Links == nil {
		return out
	}
	for _, st := range s.Links.Status() {
		if st.ID == "" {
			continue
		}
		out = append(out, DisplayState{ID: st.ID, Name: st.Name, Model: st.Model, State: st.State, Port: st.Port})
	}
	return out
}
