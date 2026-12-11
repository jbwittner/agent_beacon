package protocol

import (
	"errors"
	"slices"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/display"
)

// Détail de la session ouverte par l'écran (message focus, rubrique
// session_focus, S35).

// FocusInput : ce que la liaison sait du détail de sa session ouverte.
// Loading : demandé, pas encore reçu ; Err : pas de détail (session fermée,
// source sans détail, outil injoignable).
type FocusInput struct {
	SessionID string
	Detail    core.SessionDetail
	Err       error
	Loading   bool
}

// Focus : le détail de la session ouverte, prêt à afficher. Available
// faux : rien d'autre que Reason. Listes jamais null.
type Focus struct {
	SessionID string        `json:"session_id"`
	Available bool          `json:"available"`
	Reason    string        `json:"reason"` // « chargement… », « session fermée »… ; vide si Available
	Mode      string        `json:"mode"`   // « plan », « éditions acceptées »… ; vide : rien à signaler
	ModeAlert bool          `json:"mode_alert"`
	Prompt    string        `json:"prompt"` // dernier prompt
	Said      string        `json:"said"`   // dernière phrase de l'agent
	Actions   []FocusAction `json:"actions"`
	Tasks     FocusTasks    `json:"tasks"`
	Agents    []FocusAgent  `json:"agents"`
	Files     FocusFiles    `json:"files"`
}

// FocusAction : une action, de la plus ancienne à la plus récente. Status :
// running, ok, error, unknown (jamais terminée, session au repos).
// Duration : durée d'une action finie ; SinceS : secondes écoulées d'une
// action en cours au moment de l'instantané (l'écran les fait avancer),
// -1 sinon.
type FocusAction struct {
	Tool     string `json:"tool"`
	Arg      string `json:"arg"`
	Status   string `json:"status"`
	Duration string `json:"duration"`
	SinceS   int    `json:"since_s"`
}

// FocusTasks : la liste de tâches de l'agent. Listed faux : il n'en a pas ;
// Progress : « 3/7 » ; More : tâches non envoyées.
type FocusTasks struct {
	Listed   bool        `json:"listed"`
	Progress string      `json:"progress"`
	Items    []FocusTask `json:"items"`
	More     int         `json:"more"`
}

// FocusTask : une tâche ; Status : todo, active, done.
type FocusTask struct {
	Text   string `json:"text"`
	Status string `json:"status"`
}

// FocusAgent : un sous-agent en cours ; SinceS : secondes depuis son début.
type FocusAgent struct {
	Description string `json:"description"`
	Kind        string `json:"kind"`
	SinceS      int    `json:"since_s"`
}

// FocusFiles : fichiers touchés : Count au total, Items les derniers.
type FocusFiles struct {
	Count int         `json:"count"`
	Items []FocusFile `json:"items"`
}

// FocusFile : un fichier ; Change : « +12 −3 », vide si inconnu.
type FocusFile struct {
	Path   string `json:"path"`
	Change string `json:"change"`
}

// focusPath : longueur d'un chemin de fichier sur un écran.
const focusPath = 90 // une page du détail a toute la largeur

// focusShort : longueur du prompt et de la phrase au dernier pas de
// réduction.
const focusShort = 60

// focusTiny : longueur des autres textes du focus à l'avant-dernier pas.
const focusTiny = 40

// Pas de réduction du focus, dans l'ordre (index de removal listFocus).
const (
	focusNoFiles = iota
	focusFewTasks
	focusFewActions
	focusShortTexts
	focusTinyTexts // textes des actions, tâches et sous-agents à 40 caractères, un seul sous-agent
	focusStub      // plus que « trop grand » : placé après les sessions, avant les demandes
	focusSteps
)

// buildFocus : le focus de l'instantané depuis f ; active : la session
// travaille ou attend.
func buildFocus(f FocusInput, active bool, now time.Time) *Focus {
	out := &Focus{SessionID: f.SessionID, Actions: []FocusAction{}, Agents: []FocusAgent{}, Tasks: FocusTasks{Items: []FocusTask{}}, Files: FocusFiles{Items: []FocusFile{}}}
	switch {
	case f.Loading:
		out.Reason = "chargement…"
		return out
	case errors.Is(f.Err, core.ErrUnknownSession):
		out.Reason = "session fermée"
		return out
	case errors.Is(f.Err, core.ErrNoDetail):
		out.Reason = "pas de détail pour cette source"
		return out
	case f.Err != nil:
		out.Reason = "détail indisponible"
		return out
	}
	v := display.Detail(f.Detail, now, active)
	out.Available = true
	out.Mode, out.ModeAlert, out.Prompt, out.Said = v.Mode, v.ModeAlert, v.Prompt, v.Said
	nowMS := now.UnixMilli()
	for _, a := range v.Actions {
		fa := FocusAction{Tool: a.Tool, Arg: a.Arg, Status: a.Status, Duration: a.Duration, SinceS: -1}
		if a.StartMS != 0 {
			fa.SinceS = int(max(nowMS-a.StartMS, 0) / 1000)
		}
		out.Actions = append(out.Actions, fa)
	}
	out.Tasks = FocusTasks{Listed: v.HasTasks, Progress: v.Progress, Items: []FocusTask{}, More: v.TasksMore}
	for _, t := range v.Tasks {
		out.Tasks.Items = append(out.Tasks.Items, FocusTask{Text: t.Text, Status: t.Status})
	}
	for _, a := range v.Agents {
		fa := FocusAgent{Description: a.Description, Kind: a.Kind, SinceS: -1}
		if a.StartMS != 0 {
			fa.SinceS = int(max(nowMS-a.StartMS, 0) / 1000)
		}
		out.Agents = append(out.Agents, fa)
	}
	out.Files.Count = v.FilesCount
	for i, f := range f.Detail.Files {
		out.Files.Items = append(out.Files.Items, FocusFile{Path: display.CutPath(f.Path, focusPath), Change: v.Files[i].Change})
	}
	return out
}

// reduceFocus : une copie de f après les steps premiers pas de réduction.
func reduceFocus(f *Focus, steps int) *Focus {
	if f == nil || steps == 0 {
		return f
	}
	c := *f
	if steps > focusNoFiles {
		c.Files.Items = []FocusFile{}
	}
	if steps > focusFewTasks && len(c.Tasks.Items) > 3 {
		c.Tasks.More += len(c.Tasks.Items) - 3
		c.Tasks.Items = slices.Clone(c.Tasks.Items[:3])
	}
	if steps > focusFewActions && len(c.Actions) > 2 {
		c.Actions = slices.Clone(c.Actions[len(c.Actions)-2:])
	}
	if steps > focusShortTexts {
		c.Prompt, c.Said = Fit(c.Prompt, focusShort), Fit(c.Said, focusShort)
	}
	if steps > focusTinyTexts {
		c = *shortenFocus(&c, focusTiny)
		if len(c.Agents) > 1 {
			c.Agents = c.Agents[:1]
		}
	}
	if steps > focusStub {
		return tooBig(&c)
	}
	return &c
}

// shortenFocus : une copie de f dont les textes sont coupés à n caractères.
func shortenFocus(f *Focus, n int) *Focus {
	if f == nil {
		return nil
	}
	c := *f
	c.Reason, c.Mode, c.Prompt, c.Said = Fit(c.Reason, n), Fit(c.Mode, n), Fit(c.Prompt, n), Fit(c.Said, n)
	c.Actions = slices.Clone(c.Actions)
	for i := range c.Actions {
		c.Actions[i].Tool, c.Actions[i].Arg = Fit(c.Actions[i].Tool, n), Fit(c.Actions[i].Arg, n)
	}
	c.Tasks.Items = slices.Clone(c.Tasks.Items)
	for i := range c.Tasks.Items {
		c.Tasks.Items[i].Text = Fit(c.Tasks.Items[i].Text, n)
	}
	c.Agents = slices.Clone(c.Agents)
	for i := range c.Agents {
		c.Agents[i].Description, c.Agents[i].Kind = Fit(c.Agents[i].Description, n), Fit(c.Agents[i].Kind, n)
	}
	c.Files.Items = slices.Clone(c.Files.Items)
	for i := range c.Files.Items {
		c.Files.Items[i].Path = Fit(c.Files.Items[i].Path, n)
	}
	return &c
}

// tooBig : le focus du dernier repli, quand rien d'autre ne tient.
func tooBig(f *Focus) *Focus {
	if f == nil {
		return nil
	}
	return &Focus{SessionID: f.SessionID, Reason: "trop grand", Actions: []FocusAction{}, Agents: []FocusAgent{}, Tasks: FocusTasks{Items: []FocusTask{}}, Files: FocusFiles{Items: []FocusFile{}}}
}
