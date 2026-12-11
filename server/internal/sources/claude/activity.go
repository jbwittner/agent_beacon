package claude

import (
	"bytes"
	"encoding/json"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// Bornes du résumé d'activité : sa taille ne dépend pas de la longueur de
// la session.
const (
	maxActions = 8    // actions gardées (terminées et en cours confondues à l'affichage) : la page « fil » du CrowPanel
	maxPending = 64   // appels sans résultat gardés ; au-delà, les plus anciens oubliés
	maxTasks   = 50   // éléments de la liste de tâches
	maxAgents  = 16   // sous-agents en cours
	maxFiles   = 1000 // chemins retenus ; au-delà, FilesCount compte seul
	lastFiles  = 10   // derniers fichiers montrés (page « fichiers » du CrowPanel)
	maxText    = 1000 // octets gardés du prompt et de la dernière phrase
	maxArg     = 512  // octets gardés de l'argument d'une action
)

// activity : ce que le transcript dit de l'activité d'une session (détail
// à la demande). Tenu par la lecture existante du transcript, dans la
// boucle de la source : pas de verrou ; detail() en tire une copie.
type activity struct {
	cwd        string
	prompt     string // dernier last-prompt
	userPrompt string // à défaut : dernier texte de l'utilisateur
	mode       string
	said       string
	updated    time.Time

	done    []core.Action           // dernières actions terminées, au plus maxActions
	pending map[string]*pendingCall // appels sans résultat, par identifiant
	order   []string                // identifiants de pending, du plus ancien au plus récent
	agents  map[string]agentAt      // sous-agents en cours, par identifiant d'appel

	tasks    []taskEntry
	hasTasks bool

	files      map[string]*fileCount // au plus maxFiles
	recent     []string              // derniers chemins touchés, le plus récent d'abord
	filesCount int

	dirty bool
}

// pendingCall : un appel d'outil en attente de son résultat.
type pendingCall struct {
	action core.Action
	name   string
	input  json.RawMessage
	hidden bool
}

type agentAt struct {
	sub   core.SubAgent
	async bool // lancé en fond : fini à sa <task-notification>
}

type taskEntry struct {
	id string // identifiant TaskCreate ; vide pour update_plan / TodoWrite
	core.Task
}

type fileCount struct{ added, removed int }

// block : un bloc de contenu de message.
type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
}

// hiddenTool : outils jamais montrés dans les actions : outils internes de
// Claude Desktop (la liste de tâches montre déjà le plan), recherche
// d'outils, outils de la liste de tâches.
func hiddenTool(name string) bool {
	switch name {
	case "ToolSearch", "TaskCreate", "TaskUpdate", "TaskList", "TaskGet", "TodoWrite":
		return true
	}
	return strings.HasPrefix(name, "mcp__ccd_")
}

var (
	reminderRe = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>`)
	toolUseRe  = regexp.MustCompile(`<tool-use-id>([^<]*)</tool-use-id>`)
)

// apply tient compte d'une ligne du transcript (ts : son horodatage, zéro
// s'il n'en a pas).
func (a *activity) apply(rec *record, ts time.Time) {
	if rec.IsSidechain {
		return
	}
	if rec.Cwd != "" {
		a.cwd = rec.Cwd
	}
	if ts.After(a.updated) {
		a.updated = ts
	}
	switch rec.Type {
	case "queue-operation":
		a.notified(rec.Content)
	case "attachment":
		if rec.Attachment.Type == "queued_command" {
			a.notified(rec.Attachment.Prompt)
		}
	case "last-prompt":
		if v := oneLine(cutBytes(strings.TrimSpace(rec.LastPrompt), maxText)); v != "" && v != a.prompt {
			a.prompt, a.dirty = v, true
		}
	case "user":
		if m := strings.TrimSpace(rec.PermissionMode); m != "" && m != a.mode {
			a.mode, a.dirty = m, true
		}
		a.user(rec, ts)
	case "assistant":
		if strings.HasPrefix(rec.Message.Model, "<") {
			return // message produit par Claude Code lui-même
		}
		for _, b := range blocks(rec.Message.Content) {
			switch b.Type {
			case "text":
				if s := lastParagraph(b.Text); s != "" {
					a.said, a.dirty = cutBytes(s, maxText), true
				}
			case "tool_use":
				a.call(b, ts)
			}
		}
	}
}

// user : prompt, résultats d'outil, notification de fin d'un sous-agent.
func (a *activity) user(rec *record, ts time.Time) {
	content := rec.Message.Content
	var text string
	if len(content) > 0 && content[0] == '"' {
		json.Unmarshal(content, &text)
	} else {
		for _, b := range blocks(content) {
			switch b.Type {
			case "tool_result":
				a.result(b, rec.ToolUseResult, ts)
			case "text":
				text += b.Text
			}
		}
	}
	if text == "" {
		return
	}
	if a.notified(text) {
		return
	}
	if rec.IsMeta {
		return
	}
	if v := oneLine(cutBytes(strings.TrimSpace(reminderRe.ReplaceAllString(text, "")), maxText)); v != "" {
		a.userPrompt, a.dirty = v, true
	}
}

// call : un appel d'outil.
func (a *activity) call(b block, ts time.Time) {
	if b.ID == "" || b.Name == "" {
		return
	}
	tool, arg := summary(b.Name, b.Input)
	c := &pendingCall{action: core.Action{Tool: tool, Arg: arg, Status: core.ActionRunning, Started: ts}, name: b.Name, input: b.Input, hidden: hiddenTool(b.Name)}
	if a.pending == nil {
		a.pending = map[string]*pendingCall{}
	}
	if _, ok := a.pending[b.ID]; !ok {
		a.order = append(a.order, b.ID)
	}
	a.pending[b.ID] = c
	for len(a.order) > maxPending {
		delete(a.pending, a.order[0])
		a.order = a.order[1:]
	}
	switch b.Name {
	case "Agent", "Task":
		var in struct {
			Description  string `json:"description"`
			SubagentType string `json:"subagent_type"`
		}
		json.Unmarshal(b.Input, &in)
		if a.agents == nil {
			a.agents = map[string]agentAt{}
		}
		a.agents[b.ID] = agentAt{sub: core.SubAgent{Description: cutBytes(oneLine(in.Description), maxArg), Kind: in.SubagentType, Started: ts}}
		a.trimAgents()
	}
	if !c.hidden {
		a.dirty = true
	}
}

// result : le résultat d'un appel connu ; un résultat sans appel est
// ignoré.
func (a *activity) result(b block, tur json.RawMessage, ts time.Time) {
	c, ok := a.pending[b.ToolUseID]
	if !ok {
		return
	}
	delete(a.pending, b.ToolUseID)
	if i := slices.Index(a.order, b.ToolUseID); i >= 0 {
		a.order = slices.Delete(a.order, i, i+1)
	}
	var r struct {
		Interrupted     bool   `json:"interrupted"`
		IsAsync         bool   `json:"isAsync"`
		Type            string `json:"type"`    // « create » : fichier créé par Write
		Content         string `json:"content"` // son contenu
		StructuredPatch *[]struct {
			Lines []string `json:"lines"`
		} `json:"structuredPatch"`
		Task struct {
			ID      string `json:"id"`
			Subject string `json:"subject"`
		} `json:"task"`
	}
	if len(tur) > 0 && tur[0] == '{' {
		json.Unmarshal(tur, &r)
	}
	failed := b.IsError || r.Interrupted
	c.action.Ended = ts
	c.action.Status = core.ActionOK
	if failed {
		c.action.Status = core.ActionError
	}
	switch c.name {
	case "Agent", "Task":
		if ag, ok := a.agents[b.ToolUseID]; ok {
			if r.IsAsync && !failed {
				ag.async = true
				a.agents[b.ToolUseID] = ag
			} else {
				delete(a.agents, b.ToolUseID)
			}
		}
	case "Edit", "Write", "NotebookEdit", "MultiEdit":
		if !failed {
			added, removed := -1, -1
			if r.Type == "create" && c.name == "Write" {
				added, removed = lineCount(r.Content), 0
			} else if r.StructuredPatch != nil {
				added, removed = 0, 0
				for _, h := range *r.StructuredPatch {
					for _, l := range h.Lines {
						switch {
						case strings.HasPrefix(l, "+"):
							added++
						case strings.HasPrefix(l, "-"):
							removed++
						}
					}
				}
			}
			a.file(filePath(c.input), added, removed)
		}
	// Listes de tâches : appliquées au résultat réussi seulement (un appel
	// refusé ou en échec ne change rien).
	case "mcp__ccd_turn__update_plan":
		if !failed {
			a.plan(c.input)
		}
	case "TodoWrite":
		if !failed {
			a.todoWrite(c.input)
		}
	case "TaskUpdate":
		if !failed {
			a.taskUpdate(c.input)
		}
	case "TaskCreate":
		if !failed && r.Task.ID != "" {
			var in struct {
				Subject string `json:"subject"`
			}
			json.Unmarshal(c.input, &in)
			text := first(in.Subject, r.Task.Subject)
			a.hasTasks = true
			if len(a.tasks) < maxTasks {
				a.tasks = append(a.tasks, taskEntry{id: r.Task.ID, Task: core.Task{Text: cutBytes(oneLine(text), maxArg), Status: core.TaskTodo}})
			}
		}
	}
	if !c.hidden {
		a.done = append(a.done, c.action)
		if len(a.done) > maxActions {
			a.done = a.done[len(a.done)-maxActions:]
		}
	}
	a.dirty = true
}

func (a *activity) trimAgents() {
	for len(a.agents) > maxAgents {
		oldest := ""
		for id, ag := range a.agents {
			if oldest == "" || ag.sub.Started.Before(a.agents[oldest].sub.Started) {
				oldest = id
			}
		}
		delete(a.agents, oldest)
	}
}

// file : un fichier touché avec succès.
func (a *activity) file(path string, added, removed int) {
	if path == "" {
		return
	}
	if a.files == nil {
		a.files = map[string]*fileCount{}
	}
	f, known := a.files[path]
	switch {
	case known:
		if f.added < 0 || added < 0 {
			f.added, f.removed = -1, -1
		} else {
			f.added += added
			f.removed += removed
		}
	case len(a.files) < maxFiles:
		a.files[path] = &fileCount{added, removed}
		a.filesCount++
	default:
		a.filesCount++ // au-delà du plafond : compté sans être retenu
	}
	if i := slices.Index(a.recent, path); i >= 0 {
		a.recent = slices.Delete(a.recent, i, i+1)
	}
	a.recent = slices.Insert(a.recent, 0, path)
	if len(a.recent) > lastFiles {
		a.recent = a.recent[:lastFiles]
	}
}

// plan rejoue un appel de mcp__ccd_turn__update_plan (Claude Desktop) :
// items remplace la liste ; advance, done (numéros à partir de 1) et
// start la font avancer. Hors bornes : ignoré.
func (a *activity) plan(input json.RawMessage) {
	var in struct {
		Items []struct {
			Content string `json:"content"`
			Status  string `json:"status"`
		} `json:"items"`
		Advance bool  `json:"advance"`
		Done    []int `json:"done"`
		Start   int   `json:"start"`
	}
	if json.Unmarshal(input, &in) != nil {
		return
	}
	if in.Items != nil {
		a.tasks = a.tasks[:0]
		for _, it := range in.Items {
			if len(a.tasks) == maxTasks {
				break
			}
			a.tasks = append(a.tasks, taskEntry{Task: core.Task{Text: cutBytes(oneLine(it.Content), maxArg), Status: taskStatus(it.Status)}})
		}
		a.hasTasks = true
	}
	if in.Advance {
		for i := range a.tasks {
			if a.tasks[i].Status == core.TaskActive {
				a.tasks[i].Status = core.TaskDone
				for j := i + 1; j < len(a.tasks); j++ {
					if a.tasks[j].Status == core.TaskTodo {
						a.tasks[j].Status = core.TaskActive
						break
					}
				}
				break
			}
		}
	}
	for _, n := range in.Done {
		if n >= 1 && n <= len(a.tasks) {
			a.tasks[n-1].Status = core.TaskDone
		}
	}
	if in.Start >= 1 && in.Start <= len(a.tasks) {
		a.tasks[in.Start-1].Status = core.TaskActive
	}
	a.dirty = true
}

// todoWrite : TodoWrite remplace toute la liste.
func (a *activity) todoWrite(input json.RawMessage) {
	var in struct {
		Todos []struct {
			Content string `json:"content"`
			Status  string `json:"status"`
		} `json:"todos"`
	}
	if json.Unmarshal(input, &in) != nil {
		return
	}
	a.tasks = a.tasks[:0]
	for _, it := range in.Todos {
		if len(a.tasks) == maxTasks {
			break
		}
		a.tasks = append(a.tasks, taskEntry{Task: core.Task{Text: cutBytes(oneLine(it.Content), maxArg), Status: taskStatus(it.Status)}})
	}
	a.hasTasks = true
	a.dirty = true
}

// taskUpdate : TaskUpdate change l'état d'une tâche créée par TaskCreate
// (deleted la retire) ; une tâche inconnue est ignorée.
func (a *activity) taskUpdate(input json.RawMessage) {
	var in struct {
		TaskID string `json:"taskId"`
		Status string `json:"status"`
	}
	if json.Unmarshal(input, &in) != nil || in.TaskID == "" {
		return
	}
	i := slices.IndexFunc(a.tasks, func(x taskEntry) bool { return x.id == in.TaskID })
	if i < 0 {
		return
	}
	if in.Status == "deleted" {
		a.tasks = slices.Delete(a.tasks, i, i+1)
	} else if in.Status != "" {
		a.tasks[i].Status = taskStatus(in.Status)
	}
	a.dirty = true
}

func taskStatus(s string) core.TaskStatus {
	switch s {
	case "in_progress":
		return core.TaskActive
	case "completed":
		return core.TaskDone
	}
	return core.TaskTodo
}

// changed : le résumé a changé depuis le dernier detail().
func (a *activity) changed() bool { return a.dirty }

// detail : copie du résumé (rien de partagé avec a) ; remet changed à faux.
func (a *activity) detail() core.SessionDetail {
	a.dirty = false
	d := core.SessionDetail{Prompt: first(a.prompt, a.userPrompt), Said: a.said, Mode: a.mode, Updated: a.updated, FilesCount: a.filesCount}
	actions := slices.Clone(a.done)
	for _, id := range a.order {
		if c := a.pending[id]; !c.hidden {
			actions = append(actions, c.action)
		}
	}
	slices.SortStableFunc(actions, func(x, y core.Action) int { return x.Started.Compare(y.Started) })
	if len(actions) > maxActions {
		actions = actions[len(actions)-maxActions:]
	}
	if len(actions) > 0 {
		d.Actions = actions
	}
	if a.hasTasks {
		d.Tasks = make([]core.Task, 0, len(a.tasks))
		for _, x := range a.tasks {
			d.Tasks = append(d.Tasks, x.Task)
		}
	}
	for _, ag := range a.agents {
		d.Agents = append(d.Agents, ag.sub)
	}
	slices.SortFunc(d.Agents, func(x, y core.SubAgent) int { return x.Started.Compare(y.Started) })
	for _, p := range a.recent {
		f := core.File{Path: a.rel(p), Added: -1, Removed: -1}
		if c, ok := a.files[p]; ok {
			f.Added, f.Removed = c.added, c.removed
		}
		d.Files = append(d.Files, f)
	}
	return d
}

// rel : chemin relatif au dossier de la session quand il est dedans.
func (a *activity) rel(p string) string {
	if a.cwd == "" {
		return p
	}
	r, err := filepath.Rel(a.cwd, p)
	if err != nil || r == ".." || strings.HasPrefix(r, "../") {
		return p
	}
	return r
}

// blocks : les blocs d'un contenu de message (vide pour une chaîne).
func blocks(content json.RawMessage) []block {
	if len(content) == 0 || content[0] != '[' {
		return nil
	}
	var bs []block
	json.Unmarshal(content, &bs)
	return bs
}

// summary : nom montré et argument court d'un appel d'outil.
func summary(name string, input json.RawMessage) (tool, arg string) {
	var in map[string]json.RawMessage
	json.Unmarshal(input, &in)
	str := func(k string) string {
		var s string
		json.Unmarshal(in[k], &s)
		return s
	}
	tool = name
	switch name {
	case "Bash":
		arg = str("command")
	case "Read", "Edit", "Write", "MultiEdit":
		arg = filepath.Base(str("file_path"))
	case "NotebookEdit":
		arg = filepath.Base(str("notebook_path"))
	case "Grep", "Glob":
		arg = str("pattern")
	case "Agent", "Task":
		arg = str("description")
	case "WebFetch":
		if u, err := url.Parse(str("url")); err == nil {
			arg = u.Hostname()
		}
	case "WebSearch":
		arg = str("query")
	case "Skill":
		arg = str("skill")
	default:
		if rest, ok := strings.CutPrefix(name, "mcp__"); ok {
			if _, t, ok := strings.Cut(rest, "__"); ok {
				return t, ""
			}
		}
		arg = firstString(input)
	}
	if arg == "." {
		arg = ""
	}
	return tool, cutBytes(oneLine(arg), maxArg)
}

// filePath : chemin du fichier d'un appel Edit / Write / NotebookEdit.
func filePath(input json.RawMessage) string {
	var in struct {
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
	}
	json.Unmarshal(input, &in)
	return first(in.FilePath, in.NotebookPath)
}

// firstString : la première valeur texte d'un objet JSON, dans l'ordre des
// clés.
func firstString(input json.RawMessage) string {
	dec := json.NewDecoder(bytes.NewReader(input))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return ""
	}
	for dec.More() {
		if _, err := dec.Token(); err != nil { // clé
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

// lastParagraph : le dernier paragraphe non vide d'un texte.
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

// notified : text est une <task-notification> (fin d'une tâche de fond,
// reçue comme message, ligne queue-operation ou pièce jointe) ; les
// sous-agents qu'elle cite sont finis.
func (a *activity) notified(text string) bool {
	if !strings.HasPrefix(text, "<task-notification>") {
		return false
	}
	for _, m := range toolUseRe.FindAllStringSubmatch(text, -1) {
		if _, ok := a.agents[m[1]]; ok {
			delete(a.agents, m[1])
			a.dirty = true
		}
	}
	return true
}

// lineCount : nombre de lignes d'un texte (la dernière sans saut de ligne
// comptée).
func lineCount(s string) int {
	n := strings.Count(s, "\n")
	if s != "" && !strings.HasSuffix(s, "\n") {
		n++
	}
	return n
}
