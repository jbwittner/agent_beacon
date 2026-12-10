package display

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// Textes du détail d'une session (S34), tirés de core.SessionDetail.

// Bornes d'affichage du détail.
const (
	DetailText  = 300 // caractères du prompt et de la dernière phrase
	DetailArg   = 120 // caractères de l'argument d'une action
	DetailPath  = 60  // caractères d'un chemin de fichier (page)
	DetailTasks = 10  // tâches montrées, le reste compté
	DetailSubs  = 4   // sous-agents montrés
)

// ModeText : le mode de permission en clair ; vide quand il n'y a rien à
// signaler (mode normal, agent opencode build). alert : mode à montrer en
// alerte (aucune permission demandée).
func ModeText(mode string) (text string, alert bool) {
	switch mode {
	case "", "default", "build":
		return "", false
	case "plan":
		return "plan", false
	case "acceptEdits":
		return "éditions acceptées", false
	case "auto":
		return "auto", false
	case "bypassPermissions":
		return "sans permission", true
	}
	return mode, false
}

// ActionDuration : durée d'une action : « 0,2 s » sous 10 s (dixième
// tronqué), « 12 s » sous la minute, « 1:20 » sous l'heure, puis
// FormatDuration. Négatif : comme zéro.
func ActionDuration(d time.Duration) string {
	d = max(d, 0)
	switch {
	case d < 10*time.Second:
		tenths := int64(d / (100 * time.Millisecond))
		return fmt.Sprintf("%d,%d s", tenths/10, tenths%10)
	case d < time.Minute:
		return fmt.Sprintf("%d s", int64(d/time.Second))
	case d < time.Hour:
		s := int64(d / time.Second)
		return fmt.Sprintf("%d:%02d", s/60, s%60)
	}
	return FormatDuration(d)
}

// TaskProgress : « 3/7 » (tâches faites sur le total) ; vide sans tâche.
func TaskProgress(tasks []core.Task) string {
	if len(tasks) == 0 {
		return ""
	}
	done := 0
	for _, t := range tasks {
		if t.Status == core.TaskDone {
			done++
		}
	}
	return fmt.Sprintf("%d/%d", done, len(tasks))
}

// CutText : s sur une ligne (caractères de contrôle et espaces répétés
// réduits à une espace), au plus n caractères, « … » final s'il est coupé.
func CutText(s string, n int) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

// CutPath : chemin coupé par le début (« …/core/model.go ») pour tenir
// en n caractères, par dossiers entiers tant que possible.
func CutPath(p string, n int) string {
	if utf8.RuneCountInString(p) <= n {
		return p
	}
	parts := strings.Split(p, "/")
	for i := 1; i < len(parts); i++ {
		if s := "…/" + strings.Join(parts[i:], "/"); utf8.RuneCountInString(s) <= n {
			return s
		}
	}
	r := []rune(p)
	return "…" + string(r[len(r)-(n-1):])
}

// DetailView : le détail d'une session prêt à afficher.
type DetailView struct {
	Prompt, Said, Mode string
	ModeAlert          bool
	Actions            []ActionView
	Progress           string // « 3/7 », vide sans liste
	Tasks              []TaskView
	TasksMore          int
	HasTasks           bool // l'agent a une liste (même vide)
	Agents             []AgentView
	Files              []FileView
	FilesCount         int
}

// ActionView : une action. Status : running, ok, error, unknown (jamais
// terminée, session au repos). Duration : vide pour une action en cours,
// dont StartMS (ms Unix) donne le début à décompter.
type ActionView struct {
	Tool, Arg, Status, Duration string
	StartMS                     int64
}

// TaskView : une tâche. Status : todo, active, done.
type TaskView struct{ Text, Status string }

// AgentView : un sous-agent en cours ; StartMS : son début (ms Unix), à
// décompter.
type AgentView struct {
	Description, Kind string
	StartMS           int64
}

// FileView : un fichier touché. Change : « +12 −3 », vide si inconnu.
type FileView struct{ Path, Change string }

// Detail : les textes du détail d'une session à l'instant now ; active :
// la session travaille ou attend. Une durée qui court (action en cours,
// sous-agent) n'est pas dans le texte mais dans StartMS, décomptée par la
// page : le rendu ne change pas d'une seconde à l'autre (un morceau
// remplacé sous le pointeur perd le clic). Session au repos : une action
// jamais terminée (outil arrêté pendant l'appel) est « unknown », et aucun
// sous-agent n'est montré.
func Detail(d core.SessionDetail, now time.Time, active bool) DetailView {
	v := DetailView{Prompt: CutText(d.Prompt, DetailText), Said: CutText(d.Said, DetailText), FilesCount: d.FilesCount, HasTasks: d.Tasks != nil}
	v.Mode, v.ModeAlert = ModeText(d.Mode)
	for _, a := range d.Actions {
		av := ActionView{Tool: CutText(a.Tool, DetailArg), Arg: CutText(a.Arg, DetailArg), Status: string(a.Status)}
		switch {
		case a.Status == core.ActionRunning && !active:
			av.Status = "unknown"
		case a.Started.IsZero():
			// Heure de début inconnue : ni durée ni décompte.
		case a.Status == core.ActionRunning:
			av.StartMS = a.Started.UnixMilli()
		default:
			end := a.Ended
			if end.IsZero() {
				end = now
			}
			av.Duration = ActionDuration(end.Sub(a.Started))
		}
		v.Actions = append(v.Actions, av)
	}
	v.Progress = TaskProgress(d.Tasks)
	for i, t := range d.Tasks {
		if i == DetailTasks {
			v.TasksMore = len(d.Tasks) - DetailTasks
			break
		}
		v.Tasks = append(v.Tasks, TaskView{Text: CutText(t.Text, DetailArg), Status: string(t.Status)})
	}
	for i, s := range d.Agents {
		if i == DetailSubs || !active {
			break
		}
		v.Agents = append(v.Agents, AgentView{Description: CutText(s.Description, DetailArg), Kind: s.Kind, StartMS: unixMilli(s.Started)})
	}
	for _, f := range d.Files {
		fv := FileView{Path: CutPath(f.Path, DetailPath)}
		if f.Added >= 0 && f.Removed >= 0 {
			fv.Change = fmt.Sprintf("+%d −%d", f.Added, f.Removed)
		}
		v.Files = append(v.Files, fv)
	}
	return v
}

// unixMilli : t en millisecondes Unix ; 0 pour une heure inconnue.
func unixMilli(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}
