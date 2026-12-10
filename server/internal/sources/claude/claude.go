// Package claude est la source Claude Code : elle reçoit les hooks de
// Claude Code (CLI, Desktop, autonome) relayés par beacon-hook sur
// POST /hook/claude, en tient les sessions et les demandes, et répond aux
// permissions.
//
//   - PermissionRequest est synchrone : la requête reste ouverte jusqu'à une
//     décision (réponse hookSpecificOutput allow ou deny), le délai du
//     serveur (réponse vide : le dialogue de Claude reste seul juge), ou la
//     coupure de la connexion (Claude a tué le hook : répondue dans le
//     terminal ou dans Desktop, session fermée), qui retire la demande.
//   - Questions (AskUserQuestion) et plans (ExitPlanMode) passent aussi par
//     PermissionRequest : montrés, jamais décidés ; Claude ne coupe pas leur
//     hook, ils sont retirés à l'activité suivante de leur session.
//   - Les outils internes de Claude Desktop (mcp__ccd_*) ne font pas de
//     demande.
//   - Les autres événements donnent l'état des sessions ; une session
//     inconnue qui envoie un événement est créée.
//   - Le transcript de chaque session (transcript_path) est relu par
//     morceaux après chaque événement et à chaque relevé : titre, modèle,
//     branche, origine exacte, contexte, début.
//   - Relevé périodique de ~/.claude/sessions/<pid>.json : sessions ouvertes
//     avant le serveur (ou sans hooks) amorcées, sessions dont le processus
//     est mort sans SessionEnd fermées.
//
// Constats de l'essai : docs/essais/hooks-claude.md. Voir docs/sources.md.
package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// Name : nom de la source dans le cœur.
const Name = "claude-code"

// Tool : outil des sessions, pour le logo.
const Tool = "claude-code"

// EntrypointHeader : en-tête où beacon-hook recopie CLAUDE_CODE_ENTRYPOINT
// (cli, claude-desktop, sdk-cli…), d'où l'origine de la session.
const EntrypointHeader = "X-Beacon-Entrypoint"

// MaxEvent : taille maximale d'un événement (un Write porte le fichier
// entier dans tool_input).
const MaxEvent = 16 << 20

// MaxText : longueur maximale du texte d'une demande, en caractères.
const MaxText = 2000

// Message envoyé avec un refus sans message.
const defaultDenyMessage = "Refusé depuis Agent Beacon."

// Erreurs de Decide.
var (
	ErrGone     = errors.New("le hook n'attend plus (demande répondue ailleurs ou abandonnée)")
	ErrNotReady = errors.New("source arrêtée")
)

// Source : la source Claude Code. Sa valeur zéro est prête ; elle reçoit
// les événements par ServeHTTP, à brancher derrière le jeton local.
type Source struct {
	Log *log.Logger // nil : rien
	// Closed : raison pour laquelle les hooks ne peuvent pas arriver (point
	// d'écoute fermé) ; non vide, la source se dit en erreur.
	Closed string
	// ClaudeDir : dossier de Claude Code (ConfigDir) ; vide : pas de relevé
	// de sessions/<pid>.json, et pas de transcript sans hook qui le donne.
	ClaudeDir string
	// Alive dit si un processus vit encore ; nil : processAlive.
	Alive func(pid int) bool
	// Every : intervalle du relevé (sessions/<pid>.json, transcripts) ;
	// 0 : DefaultEvery.
	Every time.Duration

	mu       sync.Mutex
	sink     core.Sink // nil hors de Run
	sessions map[string]*session
	pending  map[string]*pending
	seq      int
	dirty    map[string]bool      // transcripts à relire au plus tôt
	ended    map[string]time.Time // sessions finies (SessionEnd) : pas réamorcées
	wake     chan struct{}        // réveille la boucle (transcripts à relire)

	readers map[string]*transcript // par session ; boucle seulement, sans verrou
}

// DefaultEvery : intervalle du relevé par défaut.
const DefaultEvery = 5 * time.Second

// endedKeep : durée pendant laquelle une session finie n'est pas réamorcée
// depuis un sessions/<pid>.json pas encore retiré.
const endedKeep = 10 * time.Minute

type session struct {
	core.Session
	base core.State // état hors demandes ouvertes

	// Ce que disent les hooks, sessions/<pid>.json et le transcript ; les
	// champs publiés en sont tirés par derive.
	hookEntry, hookModel string
	hookAt               time.Time // dernier événement de hook reçu
	pid                  int
	pidFile              pidFile
	transcriptPath       string
	info                 transcriptInfo
	// detail : copie du détail tiré du transcript, lue par Detail.
	detail core.SessionDetail
}

type pending struct {
	req   core.Request
	reply chan reply // une seule réponse, posée verrou pris
	// tool, input : outil et arguments (JSON canonique), pour reconnaître
	// son PostToolUse quand on a répondu dans le dialogue de Claude.
	tool, input string
}

// reply : ce que le hook doit recopier (vide : sans décision) ; done, s'il
// n'est pas nil, reçoit le résultat de l'écriture (Decide l'attend).
type reply struct {
	body []byte
	done chan error
	// closeInCore : la demande est encore dans le cœur, à retirer.
	closeInCore bool
	after       core.State // état de la session ensuite ; vide : inchangé
}

func (s *Source) logf(format string, args ...any) {
	if s.Log != nil {
		s.Log.Printf(format, args...)
	}
}

// Name : nom de la source.
func (s *Source) Name() string { return Name }

// Capabilities : répond aux permissions, donne le détail des sessions.
func (s *Source) Capabilities() core.Capabilities {
	return core.Capabilities{ReplyPermission: true, Detail: true}
}

// Detail : le détail de la session id, tiré de son transcript par la
// lecture habituelle (aucune lecture de plus) ; ErrUnknownSession si elle
// n'est pas suivie.
func (s *Source) Detail(ctx context.Context, id string) (core.SessionDetail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, ok := s.sessions[id]
	if !ok {
		return core.SessionDetail{}, core.ErrUnknownSession
	}
	return x.detail, nil
}

// Run publie les sessions et demandes connues, puis relève sessions et
// transcripts jusqu'à l'annulation.
func (s *Source) Run(ctx context.Context, sink core.Sink) error {
	s.mu.Lock()
	s.init()
	s.sink = sink
	if s.Closed != "" {
		sink.Health(core.Health{State: core.Error, Reason: s.Closed})
	} else {
		sink.Health(core.Health{State: core.OK})
	}
	for _, x := range s.sessions {
		s.publish(x)
	}
	for id, p := range s.pending {
		if err := sink.Request(p.req); err != nil {
			s.logf("claude-code : demande %s non republiée, rendue sans décision : %v", id, err)
			select {
			case p.reply <- reply{}:
			default:
			}
		}
	}
	wake := s.wake
	s.mu.Unlock()

	s.loop(ctx, wake)
	s.mu.Lock()
	if s.sink == sink { // pas un lancement plus récent
		s.sink = nil
	}
	s.mu.Unlock()
	return nil
}

func (s *Source) init() {
	if s.sessions == nil {
		s.sessions = map[string]*session{}
		s.pending = map[string]*pending{}
		s.dirty = map[string]bool{}
		s.ended = map[string]time.Time{}
		s.wake = make(chan struct{}, 1)
	}
}

// Decide transmet la décision au hook qui attend, et attend qu'elle soit
// écrite.
func (s *Source) Decide(ctx context.Context, id string, answer core.Answer, message string) error {
	body, err := decisionBody(answer, message)
	if err != nil {
		return err
	}
	done := make(chan error, 1)
	s.mu.Lock()
	p, ok := s.pending[id]
	if !ok {
		s.mu.Unlock()
		return ErrGone
	}
	select {
	case p.reply <- reply{body: body, done: done, after: core.Running}:
	default:
		s.mu.Unlock()
		return ErrGone // déjà une réponse en route (délai, activité)
	}
	s.mu.Unlock()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	// Abandon : la décision est reprise si le hook ne l'a pas encore prise
	// (rien n'est décidé), sinon elle part : on attend son écriture, pour ne
	// jamais dire « échec » d'une décision que Claude applique.
	select {
	case <-p.reply:
		return ctx.Err()
	default:
		return <-done
	}
}

// Release rend la main au hook sans décision (délai du serveur).
func (s *Source) Release(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.pending[id]; ok {
		select {
		case p.reply <- reply{after: core.Waiting}: // le dialogue de Claude attend encore
		default:
		}
	}
}

// decisionBody : la sortie du hook pour une décision.
func decisionBody(answer core.Answer, message string) ([]byte, error) {
	type decision struct {
		Behavior string `json:"behavior"`
		Message  string `json:"message,omitempty"`
	}
	d := decision{}
	switch answer {
	case core.AllowOnce:
		d.Behavior = "allow"
	case core.Deny:
		d.Behavior, d.Message = "deny", message
		if d.Message == "" {
			d.Message = defaultDenyMessage
		}
	default:
		return nil, fmt.Errorf("réponse %q", answer)
	}
	return json.Marshal(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName": "PermissionRequest",
		"decision":      d,
	}})
}

// event : les champs lus d'un événement de hook ; les autres sont ignorés.
type event struct {
	Name           string          `json:"hook_event_name"`
	SessionID      string          `json:"session_id"`
	TranscriptPath string          `json:"transcript_path"`
	Cwd            string          `json:"cwd"`
	Model          json.RawMessage `json:"model"` // texte, ou objet selon les versions
	Source         string          `json:"source"`
	ToolName       string          `json:"tool_name"`
	ToolInput      json.RawMessage `json:"tool_input"`
	Type           string          `json:"notification_type"`
	Message        string          `json:"message"`
}

var validID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

// ServeHTTP reçoit un événement de hook (corps : l'entrée du hook telle
// quelle) et répond ce que le hook doit recopier sur sa sortie (vide : rien).
func (s *Source) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxEvent))
	if err != nil {
		http.Error(w, "événement illisible ou trop gros", http.StatusRequestEntityTooLarge)
		return
	}
	var ev event
	if err := json.Unmarshal(data, &ev); err != nil {
		http.Error(w, "événement illisible", http.StatusBadRequest)
		return
	}
	if !validID.MatchString(ev.SessionID) || ev.Name == "" {
		http.Error(w, "événement sans session", http.StatusBadRequest)
		return
	}
	entry := r.Header.Get(EntrypointHeader)
	if ev.Name == "PermissionRequest" {
		s.permission(r.Context(), w, ev, entry)
		return
	}
	s.event(ev, entry)
	w.WriteHeader(http.StatusOK)
}

// event applique un événement asynchrone à sa session.
func (s *Source) event(ev event, entry string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.init()
	if ev.Name == "SessionEnd" {
		s.answered(ev, func(*pending) bool { return true })
		s.ended[ev.SessionID] = time.Now()
		s.close(ev.SessionID)
		return
	}
	if _, ok := s.ended[ev.SessionID]; ok {
		if ev.Name != "SessionStart" {
			return // arrivé après SessionEnd (hooks asynchrones) : ne recrée pas la session
		}
		delete(s.ended, ev.SessionID) // reprise (claude --resume)
	}
	x := s.ensure(ev, entry)
	if validTranscript(ev.TranscriptPath) && x.transcriptPath != ev.TranscriptPath {
		x.transcriptPath = ev.TranscriptPath
	}
	if x.transcriptPath != "" {
		s.dirty[x.ID] = true
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
	switch ev.Name {
	case "SessionStart":
		x.base = core.Done // attend le premier message
	case "UserPromptSubmit", "PreToolUse", "PostToolUse", "PostToolUseFailure", "PermissionDenied":
		x.base = core.Running
	case "Stop":
		x.base = core.Done
	case "StopFailure":
		x.base = core.Failed
	case "Notification":
		if ev.Type == "idle_prompt" {
			x.base = core.Done
		}
	}
	// Demandes répondues dans Claude (son dialogue, le terminal, Desktop) :
	// Claude ne coupe pas toujours le hook qui attend, on le déduit de
	// l'activité qui suit. Les événements asynchrones peuvent arriver dans le
	// désordre (PreToolUse d'un outil après sa PermissionRequest) : seuls
	// comptent l'exécution du même appel et la fin du tour.
	switch ev.Name {
	case "UserPromptSubmit", "Stop", "StopFailure":
		// Tour fini ou nouveau message : plus rien n'attend dans cette session
		// (un refus dans le dialogue ne laisse pas d'autre trace).
		s.answered(ev, func(*pending) bool { return true })
	case "PostToolUse", "PostToolUseFailure":
		// L'appel a tourné : permission accordée (même outil, mêmes
		// arguments), question ou plan répondu (même outil : Claude ajoute les
		// réponses aux arguments).
		input := canonical(ev.ToolInput)
		s.answered(ev, func(p *pending) bool {
			return p.tool == ev.ToolName && (p.input == input || p.req.Kind == core.Question)
		})
	}
	s.publish(x)
}

// ensure : la session de ev, créée si inconnue, mise à jour (projet,
// origine, modèle). Verrou pris.
func (s *Source) ensure(ev event, entry string) *session {
	x, ok := s.sessions[ev.SessionID]
	if !ok {
		x = &session{Session: core.Session{ID: ev.SessionID, Tool: Tool, Provider: "claude"}, base: core.Running}
		s.sessions[ev.SessionID] = x
	}
	if ev.Cwd != "" {
		x.Project = filepath.Base(ev.Cwd)
	}
	if entry != "" {
		x.hookEntry = entry
	}
	if m := model(ev.Model); m != "" {
		x.hookModel = m
	}
	x.hookAt = time.Now()
	x.derive()
	return x
}

// close retire une session de la source et du cœur. Verrou pris.
func (s *Source) close(id string) {
	if _, ok := s.sessions[id]; !ok {
		return
	}
	delete(s.sessions, id)
	delete(s.dirty, id)
	if s.sink != nil {
		s.sink.SessionClosed(id)
	}
}

// derive tire les champs publiés de ce que disent le transcript,
// sessions/<pid>.json et les hooks, dans cet ordre de confiance : le
// transcript donne l'origine exacte (CLAUDE_CODE_ENTRYPOINT, recopié par
// beacon-hook, est hérité par un claude lancé depuis une autre session).
func (x *session) derive() {
	ti, pf := x.info, x.pidFile
	x.Title = first(ti.CustomTitle, pf.Name, ti.AgentName, ti.Summary)
	x.Model = first(ti.Model, x.hookModel)
	x.Branch = ti.Branch
	x.ContextTokens = ti.Context
	entry := first(ti.Entrypoint, pf.Entrypoint, x.hookEntry)
	x.Origin = origin(entry)
	x.Autonomous = strings.HasPrefix(entry, "sdk-") || !pf.interactive()
	// Début : le plus tardif de ce qu'on sait. Session reprise (--resume) :
	// son transcript commence avant le processus ; après /clear, le
	// processus a démarré avant le nouveau transcript.
	x.Started = ti.Started
	if st := pf.started(); st.After(x.Started) {
		x.Started = st
	}
	// Dernière activité : le plus récent du transcript et des hooks.
	x.Activity = ti.Last
	if x.hookAt.After(x.Activity) {
		x.Activity = x.hookAt
	}
}

// origin : libellé de l'origine selon CLAUDE_CODE_ENTRYPOINT.
func origin(entry string) string {
	switch entry {
	case "":
		return ""
	case "cli":
		return "Terminal"
	case "claude-desktop":
		return "Desktop"
	case "sdk-cli", "sdk-ts", "sdk-py":
		return "Autonome"
	}
	if validID.MatchString(entry) {
		return entry
	}
	return ""
}

// model : le modèle de SessionStart, en texte ou en objet {id, display_name}.
func model(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var o struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(raw, &o) == nil {
		return o.ID
	}
	return ""
}

// publish envoie la session au cœur : en attente tant qu'une demande est
// ouverte. Verrou pris.
func (s *Source) publish(x *session) {
	if s.sink == nil {
		return
	}
	x.State = s.state(x)
	if err := s.sink.Session(x.Session); err != nil {
		s.logf("claude-code : session %s : %v", x.ID, err)
	}
}

// state : l'état publié de x. En attente tant qu'une demande est ouverte ;
// tour fini (Stop, idle_prompt) alors que Claude se dit encore « busy »
// dans sessions/<pid>.json : un sous-agent lancé en tâche de fond travaille
// encore, la session reste en cours jusqu'à ce que Claude repasse « idle »
// (une simple commande de fond, elle, le laisse « idle »). Verrou pris.
func (s *Source) state(x *session) core.State {
	for _, p := range s.pending {
		if p.req.SessionID == x.ID {
			return core.Waiting
		}
	}
	if x.base == core.Done && x.pidFile.Status == "busy" {
		return core.Running
	}
	return x.base
}

// answered retire les demandes de la session que match désigne, répondues
// dans Claude : retirées du cœur tout de suite, et le hook qui attend encore
// reçoit une réponse vide (sans effet, Claude a déjà appliqué la réponse).
// Verrou pris.
func (s *Source) answered(ev event, match func(*pending) bool) {
	for id, p := range s.pending {
		if p.req.SessionID != ev.SessionID || !match(p) {
			continue
		}
		select {
		case p.reply <- reply{}:
		default:
			continue // une réponse est déjà en route (décision, délai)
		}
		delete(s.pending, id)
		s.logf("claude-code : demande %s : répondue dans Claude (%s)", id, ev.Name)
		if s.sink != nil {
			s.sink.RequestClosed(id)
		}
	}
}

// canonical : raw réécrit en JSON compact, clés triées ; illisible : tel quel.
func canonical(raw json.RawMessage) string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return string(raw)
	}
	out, _ := json.Marshal(v)
	return string(out)
}

// permission garde la requête ouverte jusqu'à sa réponse.
func (s *Source) permission(ctx context.Context, w http.ResponseWriter, ev event, entry string) {
	if strings.HasPrefix(ev.ToolName, "mcp__ccd_") {
		w.WriteHeader(http.StatusOK) // outil interne de Claude Desktop
		return
	}
	kind, text, desc := describe(ev.ToolName, ev.ToolInput)

	s.mu.Lock()
	s.init()
	x := s.ensure(ev, entry)
	s.seq++
	id := "r" + strconv.Itoa(s.seq)
	p := &pending{
		req:   core.Request{ID: id, SessionID: x.ID, Kind: kind, Text: text, Description: desc},
		reply: make(chan reply, 1),
		tool:  ev.ToolName,
		input: canonical(ev.ToolInput),
	}
	s.pending[id] = p
	s.publish(x)
	if s.sink == nil {
		s.finish(id, p, reply{after: x.base})
		s.mu.Unlock()
		w.WriteHeader(http.StatusOK)
		return
	}
	if err := s.sink.Request(p.req); err != nil {
		s.logf("claude-code : demande refusée par le cœur : %v", err)
		s.finish(id, p, reply{after: x.base})
		s.mu.Unlock()
		w.WriteHeader(http.StatusOK)
		return
	}
	s.mu.Unlock()

	var rep reply
	select {
	case rep = <-p.reply:
	case <-ctx.Done():
		rep = reply{closeInCore: true, after: core.Running} // hook tué : répondue ailleurs
		s.logf("claude-code : demande %s : hook coupé par Claude", id)
	}

	var werr error
	if len(rep.body) > 0 {
		w.Header().Set("Content-Type", "application/json")
		_, werr = w.Write(rep.body)
		if werr == nil {
			werr = http.NewResponseController(w).Flush()
		}
		if werr == nil && ctx.Err() != nil {
			werr = ErrGone
		}
	} else {
		w.WriteHeader(http.StatusOK)
	}
	if rep.done != nil {
		rep.done <- werr
		if werr != nil {
			rep.closeInCore = true // décision perdue : le hook n'est plus là
		}
	}

	s.mu.Lock()
	s.finish(id, p, rep)
	s.mu.Unlock()
}

// finish retire la demande de la source (et du cœur si besoin), répond
// ErrGone à une décision arrivée trop tard, et republie la session. Verrou
// pris.
func (s *Source) finish(id string, p *pending, rep reply) {
	delete(s.pending, id)
	select {
	case late := <-p.reply:
		if late.done != nil {
			late.done <- ErrGone
		}
	default:
	}
	if rep.closeInCore && s.sink != nil {
		s.sink.RequestClosed(id)
	}
	if x, ok := s.sessions[p.req.SessionID]; ok {
		if rep.after.Valid() {
			x.base = rep.after
		}
		s.publish(x)
	}
}

// describe : sorte, texte et description d'une demande selon l'outil.
func describe(tool string, raw json.RawMessage) (core.Kind, string, string) {
	var in map[string]any
	json.Unmarshal(raw, &in)
	str := func(k string) string {
		v, _ := in[k].(string)
		return v
	}
	switch tool {
	case "AskUserQuestion":
		text, desc := "question", tool
		if qs, ok := in["questions"].([]any); ok && len(qs) > 0 {
			if q, ok := qs[0].(map[string]any); ok {
				if v, _ := q["question"].(string); v != "" {
					text = v
				}
				if h, _ := q["header"].(string); h != "" {
					desc += " · " + h
				}
			}
			if len(qs) > 1 {
				desc += fmt.Sprintf(" · %d questions", len(qs))
			}
		}
		return core.Question, clip(text), desc
	case "ExitPlanMode":
		return core.Question, clip(firstLine(str("plan"), "plan à approuver")), "ExitPlanMode · plan à approuver"
	case "Bash":
		return core.Permission, clip(or(str("command"), tool)), join(tool, str("description"))
	case "Write", "Edit", "MultiEdit", "Read":
		return core.Permission, clip(or(str("file_path"), tool)), tool
	case "NotebookEdit":
		return core.Permission, clip(or(str("notebook_path"), tool)), tool
	case "WebFetch":
		return core.Permission, clip(or(str("url"), tool)), tool
	case "WebSearch":
		return core.Permission, clip(or(str("query"), tool)), tool
	}
	args := strings.TrimSpace(string(raw))
	if args == "" || args == "null" || args == "{}" {
		return core.Permission, clip(or(tool, "outil")), ""
	}
	return core.Permission, clip(or(tool, "outil") + " " + args), ""
}

func or(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func join(a, b string) string {
	if b == "" {
		return a
	}
	return a + " · " + b
}

// firstLine : première ligne non vide, sans les « # » d'un titre Markdown.
func firstLine(s, def string) string {
	for line := range strings.Lines(s) {
		if l := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#")); l != "" {
			return l
		}
	}
	return def
}

// clip coupe à MaxText caractères.
func clip(s string) string {
	if utf8.RuneCountInString(s) <= MaxText {
		return s
	}
	r := []rune(s)
	return string(r[:MaxText-1]) + "…"
}
