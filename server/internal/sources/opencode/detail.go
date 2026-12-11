package opencode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// Détail d'une session à la demande (S35) : rien n'est demandé au service
// tant que Detail n'est pas appelé, c'est-à-dire tant qu'aucune vue n'a
// ouvert la session ; une réponse sert detailCache aux appels suivants.

// detailCache : durée pendant laquelle un détail calculé est rendu sans
// redemander au service.
const detailCache = 2 * time.Second

// Bornes, comme le détail de Claude Code.
const (
	detailActions  = 8
	detailMessages = 50  // messages lus d'abord
	detailMore     = 200 // relus si aucun prompt n'est dans les premiers
	detailTasks    = 50
	detailFiles    = 10
	detailText     = 1000 // octets du prompt et de la dernière phrase
	detailArg      = 512  // octets de l'argument d'une action
)

type cached struct {
	at time.Time
	d  core.SessionDetail
}

// ocMessage : un message de GET /api/session/{id}/message.
type ocMessage struct {
	Type     string `json:"type"`
	Agent    string `json:"agent"`
	Text     string `json:"text"`
	Metadata struct {
		DisplayText string `json:"displayText"`
	} `json:"metadata"`
	Content []ocPart `json:"content"`
	Time    ocTime   `json:"time"`
}

type ocPart struct {
	Type  string `json:"type"`
	Text  string `json:"text"`
	Name  string `json:"name"`
	State *struct {
		Status string          `json:"status"`
		Input  json.RawMessage `json:"input"`
	} `json:"state"`
	Time ocTime `json:"time"`
}

type ocTime struct {
	Created   float64 `json:"created"`
	Ran       float64 `json:"ran"`
	Completed float64 `json:"completed"`
}

var reminderRe = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>`)

// Detail : le détail de la session racine id, demandé au service (messages
// récents, fichiers modifiés), gardé detailCache. Session inconnue ou
// sous-agent : core.ErrUnknownSession.
func (s *Source) Detail(ctx context.Context, id string) (core.SessionDetail, error) {
	now := s.now()
	s.mu.Lock()
	for k, c := range s.details {
		if now.Sub(c.at) >= detailCache {
			delete(s.details, k)
		}
	}
	for k := range s.good {
		if s.sessions[k] == nil {
			delete(s.good, k) // session partie
		}
	}
	x := s.sessions[id]
	if x == nil || x.parent != "" {
		delete(s.details, id)
		delete(s.good, id)
		s.mu.Unlock()
		return core.SessionDetail{}, core.ErrUnknownSession
	}
	if c, ok := s.details[id]; ok {
		s.mu.Unlock()
		return c.d, nil
	}
	cl := s.cl
	last, hasLast := s.good[id]
	var agents []core.SubAgent
	for cid, c := range s.sessions {
		if cid != id && c.running && s.root(cid) == id {
			agents = append(agents, core.SubAgent{Description: cutBytes(oneLine(c.title), detailArg), Started: c.created})
		}
	}
	s.mu.Unlock()
	if cl == nil {
		return core.SessionDetail{}, errors.New("service opencode injoignable")
	}

	msgs, err := s.messages(ctx, cl, id, detailMessages)
	if err != nil {
		if hasLast {
			return last, nil // erreur passagère : le dernier bon détail
		}
		return core.SessionDetail{}, err
	}
	if !slices.ContainsFunc(msgs, func(m ocMessage) bool { return m.Type == "user" }) {
		if more, err := s.messages(ctx, cl, id, detailMore); err == nil {
			msgs = more
		}
	}
	d := detailOf(msgs)
	slices.SortFunc(agents, func(a, b core.SubAgent) int { return a.Started.Compare(b.Started) })
	d.Agents = agents
	var diff struct {
		Data []struct {
			File      string `json:"file"`
			Additions int    `json:"additions"`
			Deletions int    `json:"deletions"`
		} `json:"data"`
	}
	if err := cl.get(ctx, "/api/session/"+url.PathEscape(id)+"/diff", nil, &diff); err == nil {
		d.FilesCount = len(diff.Data)
		for i, f := range diff.Data {
			if i == detailFiles {
				break
			}
			d.Files = append(d.Files, core.File{Path: f.File, Added: f.Additions, Removed: f.Deletions})
		}
	} else if hasLast {
		d.Files, d.FilesCount = last.Files, last.FilesCount // /diff en panne : les fichiers d'avant
	}

	s.mu.Lock()
	if s.details == nil {
		s.details = map[string]cached{}
	}
	s.details[id] = cached{at: now, d: d}
	if s.good == nil {
		s.good = map[string]core.SessionDetail{}
	}
	s.good[id] = d
	s.mu.Unlock()
	return d, nil
}

// messages : les n derniers messages de la session, du plus ancien au plus
// récent.
func (s *Source) messages(ctx context.Context, cl *client, id string, n int) ([]ocMessage, error) {
	var out struct {
		Data []ocMessage `json:"data"`
	}
	q := url.Values{"limit": {strconv.Itoa(n)}, "order": {"desc"}}
	if err := cl.get(ctx, "/api/session/"+url.PathEscape(id)+"/message", q, &out); err != nil {
		return nil, err
	}
	slices.Reverse(out.Data)
	return out.Data, nil
}

// detailOf : le détail tiré des messages (du plus ancien au plus récent).
func detailOf(msgs []ocMessage) core.SessionDetail {
	var d core.SessionDetail
	var actions []core.Action
	for _, m := range msgs {
		for _, t := range []float64{m.Time.Created, m.Time.Completed} {
			if at := millisTime(t); at.After(d.Updated) {
				d.Updated = at
			}
		}
		switch m.Type {
		case "user":
			text := strings.TrimSpace(m.Metadata.DisplayText)
			if text == "" {
				text = strings.TrimSpace(reminderRe.ReplaceAllString(m.Text, ""))
			}
			if v := oneLine(cutBytes(text, detailText)); v != "" {
				d.Prompt = v
			}
		case "assistant":
			if m.Agent != "" {
				d.Mode = m.Agent
			}
			for _, p := range m.Content {
				switch p.Type {
				case "text":
					if v := lastParagraph(p.Text); v != "" {
						d.Said = cutBytes(v, detailText)
					}
				case "tool":
					var input json.RawMessage
					status := ""
					if p.State != nil {
						input, status = p.State.Input, p.State.Status
					}
					if p.Name == "todowrite" {
						if tasks, ok := todos(input); ok {
							d.Tasks = tasks
						}
					}
					if hiddenTool(p.Name) {
						continue
					}
					actions = append(actions, action(p, input, status))
				}
			}
		}
	}
	if len(actions) > detailActions {
		actions = actions[len(actions)-detailActions:]
	}
	d.Actions = actions
	return d
}

// hiddenTool : outils jamais montrés dans les actions (la liste de tâches
// les montre ; une question est déjà une demande).
func hiddenTool(name string) bool {
	return name == "todowrite" || name == "todoread" || name == "question"
}

// action : une part d'outil en action.
func action(p ocPart, input json.RawMessage, status string) core.Action {
	a := core.Action{Tool: p.Name, Arg: cutBytes(oneLine(argOf(p.Name, input)), detailArg)}
	a.Started = millisTime(p.Time.Ran)
	if a.Started.IsZero() {
		a.Started = millisTime(p.Time.Created)
	}
	switch {
	case status == "completed":
		a.Status = core.ActionOK
	case status == "error":
		a.Status = core.ActionError
	default:
		a.Status = core.ActionRunning
	}
	if a.Status != core.ActionRunning {
		a.Ended = millisTime(p.Time.Completed)
	}
	return a
}

// argOf : argument court d'un outil d'opencode.
func argOf(name string, input json.RawMessage) string {
	var in map[string]json.RawMessage
	json.Unmarshal(input, &in)
	str := func(keys ...string) string {
		for _, k := range keys {
			var s string
			if json.Unmarshal(in[k], &s) == nil && s != "" {
				return s
			}
		}
		return ""
	}
	switch name {
	case "shell", "bash":
		return str("command")
	case "read", "edit", "write":
		if p := str("path", "filePath"); p != "" {
			return filepath.Base(p)
		}
		return ""
	case "grep", "glob":
		return str("pattern")
	case "subagent", "task":
		return str("description")
	case "skill":
		return str("id", "name")
	case "webfetch":
		if u, err := url.Parse(str("url")); err == nil {
			return u.Hostname()
		}
		return ""
	}
	return firstString(input)
}

// todos : la liste d'un appel todowrite.
func todos(input json.RawMessage) ([]core.Task, bool) {
	var in struct {
		Todos []struct {
			Content string `json:"content"`
			Status  string `json:"status"`
		} `json:"todos"`
	}
	if json.Unmarshal(input, &in) != nil || in.Todos == nil {
		return nil, false
	}
	tasks := []core.Task{}
	for _, t := range in.Todos {
		if len(tasks) == detailTasks {
			break
		}
		st := core.TaskTodo
		switch t.Status {
		case "in_progress":
			st = core.TaskActive
		case "completed", "cancelled":
			st = core.TaskDone
		}
		tasks = append(tasks, core.Task{Text: cutBytes(oneLine(t.Content), detailArg), Status: st})
	}
	return tasks, true
}

// millisTime : une heure en millisecondes Unix ; 0 : zéro.
func millisTime(ms float64) time.Time {
	if ms <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(int64(ms))
}

// firstString : la première valeur texte d'un objet JSON, dans l'ordre des
// clés.
func firstString(input json.RawMessage) string {
	dec := json.NewDecoder(bytes.NewReader(input))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return ""
	}
	for dec.More() {
		if _, err := dec.Token(); err != nil {
			return ""
		}
		var v json.RawMessage
		if dec.Decode(&v) != nil {
			return ""
		}
		var s string
		if len(v) > 0 && v[0] == '"' && json.Unmarshal(v, &s) == nil && s != "" {
			return s
		}
	}
	return ""
}

// lastParagraph : le dernier paragraphe non vide d'un texte, sur une ligne.
func lastParagraph(text string) string {
	parts := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n\n")
	for i := len(parts) - 1; i >= 0; i-- {
		if s := oneLine(strings.TrimSpace(parts[i])); s != "" {
			return s
		}
	}
	return ""
}

// oneLine remplace les caractères de contrôle par des espaces.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
}

// cutBytes coupe s à n octets au plus, sur une frontière de caractère.
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
