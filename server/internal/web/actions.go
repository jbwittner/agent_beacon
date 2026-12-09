package web

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strings"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/protocol"
)

// Actions de la page (S14) : boutons Autoriser / Refuser, Acquitter, Pause,
// hooks de Claude Code, envoyés par htmx (hx-post). Chacune exige, en plus du
// Host local vérifié pour toute requête :
//
//   - l'en-tête Origin de la page elle-même (http://127.0.0.1:<port> ou
//     http://localhost:<port>) : un navigateur le met à toute requête POST,
//     et un site tiers ne peut pas le falsifier ;
//   - Sec-Fetch-Site same-origin quand le navigateur l'envoie ;
//   - le jeton de la page dans l'en-tête X-Beacon-Token : tiré au hasard à
//     chaque démarrage, distinct du jeton d'acces.json, il n'est écrit que
//     dans la page HTML (attribut hx-headers), qu'un autre site ne peut pas
//     lire (même origine, Host vérifié, aucun en-tête CORS, pas de cadre).
//     Un formulaire d'un autre site ne peut pas poser d'en-tête ;
//   - un corps de formulaire (application/x-www-form-urlencoded), 16 Kio au
//     plus.
//
// Réponse : un petit morceau HTML (« Demande refusée. », ou pourquoi pas)
// placé dans la zone #retour ; l'état lui-même arrive par le flux SSE.

// Routes des actions de la page.
const (
	ActionDecision = "/action/decision" // request_id, answer (allow_once | deny), message
	ActionDismiss  = "/action/dismiss"  // id
	ActionPause    = "/action/pause"    // paused (true | false)
	ActionHooks    = "/action/hooks"    // install (true | false)
	// PageTokenHeader : en-tête qui porte le jeton de la page.
	PageTokenHeader = "X-Beacon-Token"
	// FromPage : origine des décisions prises sur la page, pour le journal.
	FromPage = "page"
)

// pageActions : routes POST de la page, derrière withPage.
var pageActions = map[string]bool{ActionDecision: true, ActionDismiss: true, ActionPause: true, ActionHooks: true, ActionConfig: true, ActionDisplay: true}

// maxForm : corps d'une action (le message de refus fait 1 000 caractères au
// plus).
const maxForm = 16 << 10

// withPage : les vérifications communes aux actions de la page.
func (s *Server) withPage(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		site := r.Header.Get("Sec-Fetch-Site")
		switch {
		case s.PageToken == "":
			s.actionError(w, r, http.StatusForbidden, "actions fermées")
		case !s.sameOrigin(origin):
			s.actionError(w, r, http.StatusForbidden, fmt.Sprintf("origine %q refusée", origin))
		case site != "" && site != "same-origin":
			s.actionError(w, r, http.StatusForbidden, fmt.Sprintf("Sec-Fetch-Site %q refusé", site))
		case subtle.ConstantTimeCompare([]byte(r.Header.Get(PageTokenHeader)), []byte(s.PageToken)) != 1:
			s.actionError(w, r, http.StatusForbidden, "jeton de la page absent ou faux")
		case !strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded"):
			s.actionError(w, r, http.StatusUnsupportedMediaType, "formulaire attendu")
		default:
			r.Body = http.MaxBytesReader(w, r.Body, maxForm)
			if err := r.ParseForm(); err != nil {
				s.actionError(w, r, http.StatusBadRequest, "formulaire illisible")
				return
			}
			next(w, r)
		}
	})
}

// sameOrigin : origin est celle de la page.
func (s *Server) sameOrigin(origin string) bool {
	port := fmt.Sprint(s.Port)
	o := strings.ToLower(origin)
	return o == "http://127.0.0.1:"+port || o == "http://localhost:"+port
}

// actionError : action refusée avant d'être lue (journal + morceau HTML).
func (s *Server) actionError(w http.ResponseWriter, r *http.Request, code int, why string) {
	s.logf("page de suivi : action %s refusée, %s", r.URL.Path, why)
	reply(w, code, false, "Action refusée : "+why+".")
}

var replyTmpl = template.Must(template.New("retour").Parse(`<p class="retour {{if .OK}}ok{{else}}erreur{{end}}">{{.Text}}</p>`))

// reply : le morceau HTML placé dans #retour.
func reply(w http.ResponseWriter, code int, ok bool, text string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	replyTmpl.Execute(w, struct {
		OK   bool
		Text string
	}{ok, text})
}

// decideCode : code HTTP d'une décision refusée par le cœur.
func decideCode(err error) int {
	switch {
	case errors.Is(err, core.ErrUnknownRequest):
		return http.StatusNotFound
	case errors.Is(err, core.ErrDeciding), errors.Is(err, core.ErrNotDecidable), errors.Is(err, core.ErrPaused):
		return http.StatusConflict
	case errors.Is(err, core.ErrBadAnswer):
		return http.StatusBadRequest
	}
	return http.StatusBadGateway // la source n'a pas pu l'exécuter
}

func (s *Server) actionDecision(w http.ResponseWriter, r *http.Request) {
	answer := core.Answer(r.PostFormValue("answer"))
	msg := strings.TrimSpace(r.PostFormValue("message"))
	if answer == core.AllowOnce {
		msg = "" // le message ne va qu'avec un refus
	}
	id := r.PostFormValue("request_id")
	err := s.Core.Decide(r.Context(), core.Decision{RequestID: id, Answer: answer, Message: msg, From: FromPage})
	if err != nil {
		reply(w, decideCode(err), false, protocol.ResultText(err))
		return
	}
	text := "Demande autorisée une fois."
	if answer == core.Deny {
		text = "Demande refusée."
		if msg != "" {
			text = "Demande refusée, avec le message."
		}
	}
	reply(w, http.StatusOK, true, text)
}

func (s *Server) actionDismiss(w http.ResponseWriter, r *http.Request) {
	id := r.PostFormValue("id")
	if err := s.Core.Dismiss(id); err != nil {
		reply(w, http.StatusNotFound, false, protocol.ResultText(err))
		return
	}
	text := "Notification acquittée."
	for _, x := range s.Core.Snapshot().Requests {
		if x.ID == id {
			text = "Notification acquittée : la demande reste en attente, sans être refusée."
		}
	}
	reply(w, http.StatusOK, true, text)
}

func (s *Server) actionPause(w http.ResponseWriter, r *http.Request) {
	switch r.PostFormValue("paused") {
	case "true":
		s.Core.SetPaused(true)
		s.logf("pause demandée depuis la page")
		reply(w, http.StatusOK, true, "En pause : aucune décision n'est acceptée, la surveillance continue.")
	case "false":
		s.Core.SetPaused(false)
		s.logf("fin de pause demandée depuis la page")
		reply(w, http.StatusOK, true, "Pause levée : les décisions sont de nouveau acceptées.")
	default:
		reply(w, http.StatusBadRequest, false, "Pause : valeur attendue true ou false.")
	}
}

func (s *Server) actionHooks(w http.ResponseWriter, r *http.Request) {
	if s.HooksAction == nil {
		reply(w, http.StatusNotFound, false, "Hooks de Claude Code : action indisponible.")
		return
	}
	var install bool
	switch r.PostFormValue("install") {
	case "true":
		install = true
	case "false":
	default:
		reply(w, http.StatusBadRequest, false, "Hooks : valeur attendue true ou false.")
		return
	}
	text, err := s.HooksAction(install)
	if err != nil {
		s.logf("hooks de Claude Code depuis la page : %v", err)
		reply(w, http.StatusInternalServerError, false, "Hooks de Claude Code : "+err.Error())
		return
	}
	s.logf("hooks de Claude Code depuis la page : %s", text)
	s.notifyPage()
	reply(w, http.StatusOK, true, text)
}

// Refresh fait renvoyer les morceaux de la page à chaque flux ouvert : un
// état qui ne vient pas du cœur a changé (ports USB, hooks, réglages).
func (s *Server) Refresh() { s.notifyPage() }

// notifyPage : voir Refresh.
func (s *Server) notifyPage() {
	s.kmu.Lock()
	defer s.kmu.Unlock()
	for ch := range s.kicks {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// kicked : un canal prévenu par notifyPage, à rendre par la fonction
// renvoyée.
func (s *Server) kicked() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	s.kmu.Lock()
	if s.kicks == nil {
		s.kicks = map[chan struct{}]struct{}{}
	}
	s.kicks[ch] = struct{}{}
	s.kmu.Unlock()
	return ch, func() {
		s.kmu.Lock()
		delete(s.kicks, ch)
		s.kmu.Unlock()
	}
}
