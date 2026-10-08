// Package dashboard sert le tableau de bord de beacon-host : une page web
// locale qui montre ce que le Beacon affiche (quotas de chaque fournisseur,
// agents en cours) et l'état de la liaison, sans la carte ; plus la santé de
// beacon-host, sa configuration effective et ses derniers logs.
//
//	GET /           la page (intégrée au programme)
//	GET /v1/state   la page à afficher maintenant, textes compris (Page)
//
// Lecture seule, boucle locale uniquement, aucun secret : seulement les
// valeurs déjà envoyées au Beacon, les réglages et les logs (qui ne portent
// jamais de jeton).
package dashboard

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/api"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/feed"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/link"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/logtail"
)

//go:embed index.html
var indexHTML []byte

// contentSecurity : la page ne charge rien d'ailleurs et n'appelle que
// beacon-host ; ses données sont placées en texte, jamais en HTML.
const contentSecurity = "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; " +
	"img-src data:; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// Server répond aux requêtes du tableau de bord.
type Server struct {
	Latest  *feed.Latest
	Monitor *link.Monitor
	Now     func() time.Time
	Info    *HostInfo     // facultatif : sections « Santé » et « Configuration »
	Logs    *logtail.Tail // facultatif : section « Journal »
}

// Handler rend le routeur HTTP du tableau de bord.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.index)
	mux.HandleFunc("GET /v1/state", s.state)
	return api.LocalOnly(mux)
}

func (s *Server) index(w http.ResponseWriter, _ *http.Request) {
	header := w.Header()
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Content-Security-Policy", contentSecurity)
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Referrer-Policy", "no-referrer")
	w.Write(indexHTML)
}

func (s *Server) state(w http.ResponseWriter, _ *http.Request) {
	reports, _ := s.Latest.Get()
	status, now := s.Monitor.Status(), s.Now()
	page := Build(reports, status, now)
	if s.Info != nil {
		page.Health = buildHealth(*s.Info, reports, status, s.Latest.AgentsError(), now)
		page.Config = buildConfig(*s.Info)
	}
	if s.Logs != nil {
		page.Logs = s.Logs.Lines()
	}
	header := w.Header()
	header.Set("Content-Type", "application/json; charset=utf-8")
	header.Set("Cache-Control", "no-store")
	header.Set("X-Content-Type-Options", "nosniff")
	json.NewEncoder(w).Encode(page)
}
