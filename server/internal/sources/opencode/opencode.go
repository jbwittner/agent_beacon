// Package opencode est la source « opencode » : elle suit le service local
// d'opencode (opencode serve --service, lancé par opencode Desktop ou la
// TUI, auxquels se connectent tous les clients) par son flux d'événements
// SSE (GET /api/event) et son API REST, et y exécute les décisions :
//
//	service.json      adresse et mot de passe, relus à chaque (re)connexion
//	GET /api/event    flux, filtré aux événements utiles
//	GET /api/session…  état initial à chaque connexion : sessions récentes,
//	                  sessions en cours, permissions et questions en attente
//	POST /api/session/{id}/permission/{req}/reply   once ou reject (+ message)
//
// Les sous-agents (parentID) ne sont pas des sessions à part : leur
// activité et leurs demandes vont à leur session racine. Une session
// opencode ne se ferme jamais : elle est suivie tant qu'elle travaille, a
// une demande ouverte, ou a bougé depuis moins de Keep ; archivée ou
// supprimée, elle est fermée. Voir docs/sources.md.
package opencode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// Name : nom de la source.
const Name = "opencode"

// Valeurs par défaut.
const (
	// Keep : une session racine sans activité depuis ce délai n'est plus
	// suivie (celle d'opencode ne se ferme jamais) ; c'est aussi la durée de
	// vie d'une notification de fin (core.EndKeep).
	Keep = core.EndKeep
	// recentLimit : sessions racines relues à chaque connexion, les plus
	// récentes d'abord.
	recentLimit = 50
	maxBackoff  = 30 * time.Second
	pruneEvery  = time.Minute
)

// Source : la source opencode. Valeur zéro utilisable (ServiceFile par
// défaut).
type Source struct {
	// ServiceFile : chemin de service.json ; vide : ServiceFile().
	ServiceFile string
	Log         *log.Logger      // nil : rien
	Now         func() time.Time // nil : time.Now
	// Backoff : première attente avant de réessayer une connexion
	// (doublée jusqu'à 30 s) ; zéro : 1 s.
	Backoff time.Duration

	mu        sync.Mutex
	sink      core.Sink
	cl        *client // service de la connexion en cours ; nil : aucun
	sessions  map[string]*session
	requests  map[string]*request
	branches  map[string]string         // dossier → branche courante
	limits    map[string]map[string]int // dossier → « fournisseur/modèle » → tokens de contexte
	published map[string]core.Session
	asked     map[string]string             // demande publiée → session racine
	lostAt    time.Time                     // liaison perdue depuis ; zéro : branchée ou jamais branchée
	details   map[string]cached             // détail calculé par session racine (Detail), detailCache
	good      map[string]core.SessionDetail // dernier détail calculé sans erreur, rendu sur une erreur passagère
	lastErr   string                        // dernière erreur loguée (pas de répétition)
}

// session : une session opencode (racine ou sous-agent).
type session struct {
	id, parent string
	title, dir string
	model      modelRef
	running    bool
	outcome    string // succeeded, failed, interrupted ; vide : jamais fini
	archived   bool
	created    time.Time
	updated    time.Time
	context    int // tokens de contexte de la dernière étape
}

type modelRef struct {
	ID         string `json:"id"`
	ProviderID string `json:"providerID"`
}

// request : une permission ou une question en attente.
type request struct {
	id, session string // session qui demande (peut être un sous-agent)
	dir         string
	kind        core.Kind
	text, desc  string
}

func (s *Source) logf(format string, args ...any) {
	if s.Log != nil {
		s.Log.Printf("opencode : "+format, args...)
	}
}

func (s *Source) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Name : nom de la source.
func (s *Source) Name() string { return Name }

// Capabilities : opencode exécute les décisions sur ses permissions.
func (s *Source) Capabilities() core.Capabilities {
	return core.Capabilities{ReplyPermission: true, Detail: true}
}

// Run : se connecte au service, relit l'état, suit le flux ; reconnexion
// avec une attente croissante (1 s à 30 s), service.json relu à chaque fois.
func (s *Source) Run(ctx context.Context, sink core.Sink) error {
	s.mu.Lock()
	s.sink = sink
	s.reset()
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.cl, s.sink = nil, nil
		s.mu.Unlock()
	}()
	path := s.ServiceFile
	if path == "" {
		p, err := ServiceFile()
		if err != nil {
			sink.Health(core.Health{State: core.Error, Reason: err.Error()})
			<-ctx.Done()
			return nil
		}
		path = p
	}
	first := max(s.Backoff, 10*time.Millisecond)
	if s.Backoff == 0 {
		first = time.Second
	}
	delay := first
	filtered := true
	for ctx.Err() == nil {
		start := time.Now()
		err := s.connect(ctx, path, filtered)
		if ctx.Err() != nil {
			break
		}
		if errors.Is(err, errFilterRefused) {
			s.logf("le service refuse le filtre des événements : flux complet")
			filtered = false
			continue
		}
		s.mu.Lock()
		s.cl = nil
		s.lost(time.Now())
		s.mu.Unlock()
		if msg := err.Error(); msg != s.lastErr {
			s.logf("%v", err)
			s.lastErr = msg
		}
		sink.Health(core.Health{State: core.Error, Reason: err.Error()})
		if time.Since(start) > time.Minute {
			delay = first // la liaison a tenu : on repart vite
		}
		select {
		case <-ctx.Done():
		case <-time.After(delay):
		}
		delay = min(delay*2, maxBackoff)
	}
	return nil
}

// reset : rien de suivi. Verrou pris.
func (s *Source) reset() {
	s.sessions = map[string]*session{}
	s.requests = map[string]*request{}
	s.branches = map[string]string{}
	s.limits = map[string]map[string]int{}
	s.published = map[string]core.Session{}
	s.asked = map[string]string{}
}

// connect : une connexion, jusqu'à sa perte.
func (s *Source) connect(ctx context.Context, path string, filtered bool) error {
	info, base, err := readService(path)
	if err != nil {
		return err
	}
	cl := newClient(base, info.Password)
	defer cl.http.CloseIdleConnections()
	prune := time.NewTicker(pruneEvery)
	defer prune.Stop()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-prune.C:
				s.mu.Lock()
				s.sync()
				s.mu.Unlock()
			}
		}
	}()
	return cl.stream(ctx, filtered, func(ev envelope) {
		if ev.Type == "server.connected" {
			if err := s.load(ctx, cl); err != nil {
				s.logf("état initial : %v", err)
				cancel() // reconnexion
				return
			}
			s.mu.Lock()
			s.cl = cl
			s.lostAt, s.lastErr = time.Time{}, ""
			s.mu.Unlock()
			reason := "service opencode " + info.Version + " sur " + base.Host
			s.logf("branchée : %s", reason)
			s.sink.Health(core.Health{State: core.OK, Reason: reason})
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.apply(ctx, cl, ev)
		s.sync()
	})
}

// sessionInfo : GET /api/session/{id} et les éléments de GET /api/session.
type sessionInfo struct {
	ID       string    `json:"id"`
	ParentID string    `json:"parentID"`
	Title    string    `json:"title"`
	Outcome  string    `json:"outcome"`
	Model    *modelRef `json:"model"`
	Location struct {
		Directory string `json:"directory"`
	} `json:"location"`
	Time struct {
		Created  float64 `json:"created"`
		Updated  float64 `json:"updated"`
		Archived float64 `json:"archived"`
	} `json:"time"`
}

func millis(ms float64) time.Time {
	if ms <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(int64(ms))
}

func (x sessionInfo) session() *session {
	out := &session{
		id: x.ID, parent: x.ParentID, title: x.Title, dir: x.Location.Directory, outcome: x.Outcome,
		archived: x.Time.Archived > 0, created: millis(x.Time.Created), updated: millis(x.Time.Updated),
	}
	if x.Model != nil {
		out.model = *x.Model
	}
	return out
}

// permissionInfo : une permission en attente (GET …/permission et
// l'événement permission.asked).
type permissionInfo struct {
	ID        string   `json:"id"`
	SessionID string   `json:"sessionID"`
	Action    string   `json:"action"`
	Resources []string `json:"resources"`
	Message   string   `json:"message"`
}

// formInfo : une question en attente (GET …/form, form.created).
type formInfo struct {
	ID        string            `json:"id"`
	SessionID string            `json:"sessionID"`
	Title     string            `json:"title"`
	Fields    []json.RawMessage `json:"fields"`
}

// load relit tout l'état à la connexion et remplace ce qui était suivi :
// les sessions et demandes disparues entre-temps sont fermées.
func (s *Source) load(ctx context.Context, cl *client) error {
	var recent struct {
		Data []sessionInfo `json:"data"`
	}
	q := url.Values{"parentID": {"null"}, "archived": {"false"}, "limit": {fmt.Sprint(recentLimit)}, "order": {"desc"}}
	if err := cl.get(ctx, "/api/session", q, &recent); err != nil {
		return err
	}
	var active struct {
		Data map[string]struct {
			Type string `json:"type"`
		} `json:"data"`
	}
	if err := cl.get(ctx, "/api/session/active", nil, &active); err != nil {
		return err
	}
	sessions := map[string]*session{}
	for _, x := range recent.Data {
		sessions[x.ID] = x.session()
	}
	fetch := func(id string) (*session, error) {
		if x, ok := sessions[id]; ok {
			return x, nil
		}
		var one struct {
			Data sessionInfo `json:"data"`
		}
		err := cl.get(ctx, "/api/session/"+url.PathEscape(id), nil, &one)
		var he httpError
		if errors.As(err, &he) && he.code == http.StatusNotFound {
			return nil, nil // supprimée entre les deux requêtes
		}
		if err != nil {
			return nil, err
		}
		x := one.Data.session()
		sessions[id] = x
		return x, nil
	}
	running := slices.Sorted(maps.Keys(active.Data))
	for _, id := range running {
		x, err := fetch(id)
		if err != nil {
			return err
		}
		if x == nil {
			continue
		}
		x.running = active.Data[id].Type == "running"
		// Ancêtres, pour rattacher un sous-agent à sa racine.
		for p, depth := x.parent, 0; p != "" && depth < 8; depth++ {
			px, err := fetch(p)
			if err != nil {
				return err
			}
			if px == nil {
				break
			}
			p = px.parent
		}
	}

	requests := map[string]*request{}
	for _, id := range running {
		x := sessions[id]
		if x == nil {
			continue
		}
		var perms struct {
			Data []permissionInfo `json:"data"`
		}
		if err := cl.get(ctx, "/api/session/"+url.PathEscape(id)+"/permission", nil, &perms); err != nil {
			return err
		}
		for _, p := range perms.Data {
			requests[p.ID] = permissionRequest(p, x.dir)
		}
		var forms struct {
			Data []formInfo `json:"data"`
		}
		if err := cl.get(ctx, "/api/session/"+url.PathEscape(id)+"/form", nil, &forms); err != nil {
			return err
		}
		for _, f := range forms.Data {
			requests[f.ID] = formRequest(f, x.dir)
		}
	}

	s.mu.Lock()
	s.sessions, s.requests = sessions, requests
	followed := s.followed()
	s.mu.Unlock()

	// Contexte et branche des sessions suivies : hors verrou, puis appliqués.
	contexts := map[string]int{}
	branches := map[string]string{}
	limits := map[string]map[string]int{}
	for _, id := range followed {
		x := sessions[id]
		var msgs struct {
			Data []struct {
				Tokens *tokens `json:"tokens"`
			} `json:"data"`
		}
		q := url.Values{"limit": {"1"}, "order": {"desc"}, "type": {"assistant"}}
		if err := cl.get(ctx, "/api/session/"+url.PathEscape(id)+"/message", q, &msgs); err == nil && len(msgs.Data) > 0 && msgs.Data[0].Tokens != nil {
			contexts[id] = msgs.Data[0].Tokens.context()
		}
		if _, ok := limits[x.dir]; !ok && x.dir != "" {
			limits[x.dir] = fetchLimits(ctx, cl, x.dir)
		}
		if _, ok := branches[x.dir]; !ok && x.dir != "" {
			var vcs struct {
				Data struct {
					Branch struct {
						Current string `json:"current"`
					} `json:"branch"`
				} `json:"data"`
			}
			if err := cl.get(ctx, "/api/vcs", location(x.dir), &vcs); err == nil {
				branches[x.dir] = vcs.Data.Branch.Current
			} else {
				branches[x.dir] = ""
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, n := range contexts {
		if x := s.sessions[id]; x != nil {
			x.context = n
		}
	}
	s.branches = branches
	s.limits = limits
	s.sync()
	return nil
}

// tokens : TokenUsage.Info d'opencode.
type tokens struct {
	Input float64 `json:"input"`
	Cache struct {
		Read  float64 `json:"read"`
		Write float64 `json:"write"`
	} `json:"cache"`
}

// context : tokens de contexte d'une étape (entrée, cache lu et écrit),
// comme pour Claude Code.
func (t tokens) context() int { return int(t.Input + t.Cache.Read + t.Cache.Write) }

// Descriptions des actions d'opencode qui demandent une permission.
var actions = map[string]string{
	"shell":              "Commande shell",
	"bash":               "Commande shell",
	"edit":               "Modification de fichier",
	"write":              "Écriture de fichier",
	"read":               "Lecture de fichier",
	"webfetch":           "Accès web",
	"websearch":          "Recherche web",
	"external_directory": "Accès hors du projet",
	"doom_loop":          "Boucle répétée",
}

func permissionRequest(p permissionInfo, dir string) *request {
	desc := actions[p.Action]
	if desc == "" {
		desc = p.Action
	}
	if p.Message != "" {
		desc = desc + " · " + p.Message
	}
	text := strings.Join(p.Resources, "\n")
	if strings.TrimSpace(text) == "" {
		text = p.Action
	}
	if text == "" {
		text = "permission"
	}
	return &request{id: p.ID, session: p.SessionID, dir: dir, kind: core.Permission, text: text, desc: desc}
}

func formRequest(f formInfo, dir string) *request {
	var labels []string
	for _, raw := range f.Fields {
		var fl struct {
			Label       string `json:"label"`
			Title       string `json:"title"`
			Description string `json:"description"`
		}
		if json.Unmarshal(raw, &fl) == nil {
			if l := cmpOr(fl.Label, fl.Title, fl.Description); l != "" {
				labels = append(labels, l)
			}
		}
	}
	text := cmpOr(f.Title, strings.Join(labels, " · "), "Question")
	desc := ""
	if f.Title != "" {
		desc = strings.Join(labels, " · ")
	}
	return &request{id: f.ID, session: f.SessionID, dir: dir, kind: core.Question, text: text, desc: desc}
}

func cmpOr(v ...string) string {
	for _, x := range v {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}

// apply : un événement du flux. Verrou pris.
func (s *Source) apply(ctx context.Context, cl *client, ev envelope) {
	at := millis(float64(ev.Created))
	if at.IsZero() {
		at = s.now()
	}
	var d struct {
		SessionID string    `json:"sessionID"`
		ParentID  string    `json:"parentID"`
		Title     string    `json:"title"`
		Model     *modelRef `json:"model"`
		Location  *struct {
			Directory string `json:"directory"`
		} `json:"location"`
		RequestID string    `json:"requestID"`
		ID        string    `json:"id"`
		Tokens    *tokens   `json:"tokens"`
		Branch    string    `json:"branch"`
		Form      *formInfo `json:"form"`
	}
	if json.Unmarshal(ev.Data, &d) != nil {
		return
	}
	touch := func(id string) *session {
		x := s.sessions[id]
		if x == nil {
			// Inconnue (créée avant la connexion, hors des récentes) : relue.
			x = s.fetchLocked(ctx, cl, id)
			if x == nil {
				return nil
			}
		}
		if at.After(x.updated) {
			x.updated = at
		}
		return x
	}
	switch ev.Type {
	case "session.created":
		x := &session{id: d.SessionID, parent: d.ParentID, title: d.Title, created: at, updated: at}
		if d.Location != nil {
			x.dir = d.Location.Directory
		}
		if d.Model != nil {
			x.model = *d.Model
		}
		s.sessions[x.id] = x
	case "session.renamed":
		if x := touch(d.SessionID); x != nil {
			x.title = d.Title
		}
	case "session.model.selected":
		if x := touch(d.SessionID); x != nil && d.Model != nil {
			x.model = *d.Model
		}
	case "session.moved":
		if x := touch(d.SessionID); x != nil && d.Location != nil {
			x.dir = d.Location.Directory
		}
	case "session.archived", "session.deleted":
		delete(s.sessions, d.SessionID)
		for id, r := range s.requests {
			if r.session == d.SessionID {
				delete(s.requests, id)
			}
		}
	case "session.unarchived":
		delete(s.sessions, d.SessionID)
		touch(d.SessionID)
	case "session.execution.started":
		if x := touch(d.SessionID); x != nil {
			x.running = true
		}
	case "session.execution.succeeded", "session.execution.failed", "session.execution.interrupted":
		if x := touch(d.SessionID); x != nil {
			x.running = false
			x.outcome = strings.TrimPrefix(ev.Type, "session.execution.")
		}
	case "session.step.ended":
		if x := touch(d.SessionID); x != nil && d.Tokens != nil {
			x.context = d.Tokens.context()
		}
	case "permission.asked":
		var p permissionInfo
		if json.Unmarshal(ev.Data, &p) != nil || p.ID == "" {
			return
		}
		x := touch(p.SessionID)
		if x == nil {
			return
		}
		s.requests[p.ID] = permissionRequest(p, x.dir)
	case "permission.replied":
		delete(s.requests, d.RequestID)
		touch(d.SessionID)
	case "form.created":
		if d.Form == nil || d.Form.ID == "" {
			return
		}
		x := touch(d.Form.SessionID)
		if x == nil {
			return
		}
		s.requests[d.Form.ID] = formRequest(*d.Form, x.dir)
	case "form.replied", "form.cancelled":
		delete(s.requests, d.ID)
		touch(d.SessionID)
	case "vcs.branch.updated":
		if ev.Location != nil && ev.Location.Directory != "" {
			s.branches[ev.Location.Directory] = d.Branch
		}
	}
	// Taille de contexte des modèles d'un dossier encore jamais lu.
	if x := s.sessions[d.SessionID]; x != nil {
		if _, ok := s.limits[x.dir]; !ok && x.dir != "" {
			s.limits[x.dir] = fetchLimits(ctx, cl, x.dir)
		}
	}
}

// fetchLocked : relit une session inconnue (et ses ancêtres). Verrou pris :
// les requêtes sont locales et courtes.
func (s *Source) fetchLocked(ctx context.Context, cl *client, id string) *session {
	var out *session
	for depth := 0; id != "" && depth < 8; depth++ {
		if x := s.sessions[id]; x != nil {
			return first(out, x)
		}
		var one struct {
			Data sessionInfo `json:"data"`
		}
		if err := cl.get(ctx, "/api/session/"+url.PathEscape(id), nil, &one); err != nil {
			return out
		}
		x := one.Data.session()
		if x.archived {
			return out
		}
		s.sessions[id] = x
		if out == nil {
			out = x
		}
		id = x.parent
	}
	return out
}

func first(a, b *session) *session {
	if a != nil {
		return a
	}
	return b
}

// root : la session racine de id ; "" si inconnue.
func (s *Source) root(id string) string {
	for depth := 0; depth < 8; depth++ {
		x := s.sessions[id]
		if x == nil {
			return ""
		}
		if x.parent == "" {
			return id
		}
		id = x.parent
	}
	return ""
}

// followed : les sessions racines suivies, triées. Verrou pris.
func (s *Source) followed() []string {
	busy := map[string]bool{}
	for id, x := range s.sessions {
		if x.running {
			busy[s.root(id)] = true
		}
	}
	for _, r := range s.requests {
		busy[s.root(r.session)] = true
	}
	now := s.now()
	var out []string
	for id, x := range s.sessions {
		if x.parent != "" || x.archived {
			continue
		}
		if busy[id] || now.Sub(x.updated) < Keep {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// providers : fournisseur d'opencode → abonnement du compteur d'agents et
// des quotas, quand ils diffèrent ; tout autre fournisseur (openai, google…)
// est gardé sous son nom (voir provider).
var providers = map[string]string{
	"github-copilot": "copilot",
	"anthropic":      "claude",
}

// provider : l'abonnement qui paie le modèle d'une session ; vide si
// opencode ne le dit pas.
func provider(id string) string {
	if p, ok := providers[id]; ok {
		return p
	}
	return id
}

// derive : la session vue du cœur. Verrou pris.
func (s *Source) derive(id string) core.Session {
	x := s.sessions[id]
	state := core.Done
	// Un sous-agent travaille pour sa racine : la racine est en cours tant
	// qu'elle ou l'un de ses sous-agents travaille — lancé en tâche de fond,
	// le sous-agent continue après la fin du tour de la racine (opencode
	// 2.4). Ses demandes et celles des sous-agents la font attendre.
	waiting, running := false, false
	for cid, c := range s.sessions {
		if c.running && s.root(cid) == id {
			running = true
		}
	}
	for _, r := range s.requests {
		if s.root(r.session) == id {
			waiting = true
		}
	}
	switch {
	case waiting:
		state = core.Waiting
	case running:
		state = core.Running
	case x.outcome == "failed":
		state = core.Failed
	}
	project := ""
	if x.dir != "" {
		project = filepath.Base(x.dir)
	}
	// Dernière activité : la plus récente de la racine et de ses sous-agents.
	activity := x.updated
	for cid, c := range s.sessions {
		if cid != id && c.updated.After(activity) && s.root(cid) == id {
			activity = c.updated
		}
	}
	return core.Session{
		ID: id, Tool: Name, Provider: provider(x.model.ProviderID),
		Project: project, Title: x.title, Model: x.model.ID, Branch: s.branches[x.dir],
		State: state, Interrupted: state == core.Done && x.outcome == "interrupted",
		ContextTokens: x.context, ContextLimit: s.limits[x.dir][x.model.ProviderID+"/"+x.model.ID], Started: x.created, Activity: activity,
	}
}

// sync publie ce qui a changé : sessions suivies, demandes, et ferme ce qui
// ne l'est plus. Oublie les sessions qui ne sont plus suivies. Verrou pris.
func (s *Source) sync() {
	if s.sink == nil {
		return
	}
	followed := s.followed()
	keep := map[string]bool{}
	for _, id := range followed {
		keep[id] = true
		cs := s.derive(id)
		if old, ok := s.published[id]; ok && old == cs {
			continue
		}
		if err := s.sink.Session(cs); err != nil {
			s.logf("session %s refusée : %v", id, err)
			continue
		}
		s.published[id] = cs
	}
	// Demandes : retirées d'abord, puis ajoutées (session publiée avant).
	for rid, root := range s.asked {
		r := s.requests[rid]
		if r == nil || s.root(r.session) != root || !keep[root] {
			s.sink.RequestClosed(rid)
			delete(s.asked, rid)
		}
	}
	for _, rid := range slices.Sorted(maps.Keys(s.requests)) {
		r := s.requests[rid]
		root := s.root(r.session)
		if _, ok := s.asked[rid]; ok || !keep[root] {
			continue
		}
		err := s.sink.Request(core.Request{ID: rid, SessionID: root, Kind: r.kind, Text: r.text, Description: r.desc})
		if err != nil {
			s.logf("demande %s refusée : %v", rid, err)
			continue
		}
		s.asked[rid] = root
	}
	for id := range s.published {
		if !keep[id] {
			s.sink.SessionClosed(id)
			delete(s.published, id)
		}
	}
	// Mémoire : on oublie les sessions sans lien avec une racine suivie.
	for id := range s.sessions {
		if !keep[s.root(id)] {
			delete(s.sessions, id)
		}
	}
}

// Decide : once (AllowOnce) ou reject (Deny, avec le message) ; jamais
// always.
func (s *Source) Decide(ctx context.Context, id string, answer core.Answer, message string) error {
	var decision string
	switch answer {
	case core.AllowOnce:
		decision, message = "once", ""
	case core.Deny:
		decision = "reject"
	default:
		return fmt.Errorf("réponse %q refusée", answer)
	}
	s.mu.Lock()
	r, cl := s.requests[id], s.cl
	s.mu.Unlock()
	switch {
	case cl == nil:
		return errors.New("service opencode non branché")
	case r == nil:
		return core.ErrUnknownRequest
	case r.kind != core.Permission:
		return core.ErrNotDecidable
	}
	body := map[string]any{"decision": decision}
	if message != "" {
		body["message"] = message
	}
	path := "/api/session/" + url.PathEscape(r.session) + "/permission/" + url.PathEscape(id) + "/reply"
	if err := cl.do(ctx, http.MethodPost, path, location(r.dir), body, nil); err != nil {
		var he httpError
		if errors.As(err, &he) && he.code == http.StatusNotFound {
			return errors.New("demande déjà répondue ou retirée dans opencode")
		}
		return err
	}
	s.logf("décision %s : %s", id, decision)
	return nil
}

// Release : rien à faire, la demande reste ouverte dans opencode, qui
// garde son propre dialogue.
func (s *Source) Release(id string) {
	s.logf("demande %s rendue à opencode sans décision", id)
}

// Grace : liaison perdue depuis moins longtemps, les sessions restent
// montrées (service qui redémarre) ; au-delà, elles sont fermées. Les
// demandes, elles, sont retirées dès la perte : plus personne ne peut les
// décider par le serveur.
const Grace = time.Minute

// lost : la liaison vient d'échouer. Verrou pris.
func (s *Source) lost(now time.Time) {
	if s.lostAt.IsZero() {
		s.lostAt = now
	}
	s.requests = map[string]*request{}
	if now.Sub(s.lostAt) >= Grace {
		s.sessions = map[string]*session{}
	}
	s.sync()
}

// fetchLimits : tailles de contexte des modèles qu'opencode connaît pour
// le dossier dir (`GET /api/model`), par « fournisseur/modèle » ; en échec,
// table vide (pas de pourcentage, rien d'autre ne change).
func fetchLimits(ctx context.Context, cl *client, dir string) map[string]int {
	var models struct {
		Data []struct {
			ID         string `json:"id"`
			ModelID    string `json:"modelID"`
			ProviderID string `json:"providerID"`
			Limit      struct {
				Context int `json:"context"`
			} `json:"limit"`
		} `json:"data"`
	}
	out := map[string]int{}
	if err := cl.get(ctx, "/api/model", location(dir), &models); err != nil {
		return out
	}
	for _, m := range models.Data {
		if m.Limit.Context <= 0 {
			continue
		}
		for _, id := range []string{m.ID, m.ModelID} {
			if id != "" {
				out[m.ProviderID+"/"+id] = m.Limit.Context
			}
		}
	}
	return out
}
