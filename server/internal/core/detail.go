package core

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Détail d'une session : ce qu'elle fait, demandé seulement quand une vue
// l'a ouverte (page de suivi, afficheur). Le cœur ne le garde pas : il route
// la demande vers la source, comme une décision.

// ErrNoDetail : la source de la session ne donne pas de détail.
var ErrNoDetail = errors.New("pas de détail pour cette session")

// ActionStatus : état d'une action (appel d'outil) d'une session.
type ActionStatus string

// États d'une action.
const (
	ActionRunning ActionStatus = "running"
	ActionOK      ActionStatus = "ok"
	ActionError   ActionStatus = "error"
)

// Action : un appel d'outil. Arg : argument court sur une ligne (commande,
// fichier, motif…). Ended zéro : en cours.
type Action struct {
	Tool    string       `json:"tool"`
	Arg     string       `json:"arg"`
	Status  ActionStatus `json:"status"`
	Started time.Time    `json:"started"`
	Ended   time.Time    `json:"ended"`
}

// TaskStatus : état d'une tâche de la liste de l'agent.
type TaskStatus string

// États d'une tâche.
const (
	TaskTodo   TaskStatus = "todo"
	TaskActive TaskStatus = "active"
	TaskDone   TaskStatus = "done"
)

// Task : une tâche de la liste de l'agent.
type Task struct {
	Text   string     `json:"text"`
	Status TaskStatus `json:"status"`
}

// SubAgent : un sous-agent en cours. Kind : sa sorte (subagent_type,
// agent opencode).
type SubAgent struct {
	Description string    `json:"description"`
	Kind        string    `json:"kind"`
	Started     time.Time `json:"started"`
}

// File : un fichier touché. Path : relatif au dossier de la session quand
// il est dedans. Added, Removed : lignes ajoutées et retirées, -1 inconnu.
type File struct {
	Path    string `json:"path"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
}

// SessionDetail : le détail d'une session, sans texte d'affichage (les
// conclusions sont calculées par internal/display).
//
// Prompt : dernier prompt de l'utilisateur ; Said : dernière phrase de
// l'agent ; Mode : valeur brute de l'outil (default, plan, acceptEdits,
// auto, bypassPermissions, agent opencode). Actions : les dernières, de la
// plus ancienne à la plus récente. Tasks : nil, l'agent n'a pas de liste ;
// vide, liste vidée. Agents : sous-agents en cours. Files : les plus
// récemment touchés d'abord ; FilesCount : nombre total de fichiers.
type SessionDetail struct {
	Prompt     string     `json:"prompt"`
	Said       string     `json:"said"`
	Mode       string     `json:"mode"`
	Actions    []Action   `json:"actions"`
	Tasks      []Task     `json:"tasks"`
	Agents     []SubAgent `json:"agents"`
	Files      []File     `json:"files"`
	FilesCount int        `json:"files_count"`
	Updated    time.Time  `json:"updated"`
}

// Detailer : capacité optionnelle d'une source (Capabilities.Detail) : le
// détail d'une de ses sessions (identifiant de la source, sans préfixe).
// Appelable depuis n'importe quelle goroutine, rapide ; une session
// inconnue rend ErrUnknownSession.
// Les tranches du détail rendu peuvent être partagées avec la source :
// lecture seule pour l'appelant.
type Detailer interface {
	Detail(ctx context.Context, id string) (SessionDetail, error)
}

// Detail : le détail de la session id (identifiant du cœur,
// « <source>/<id> »), demandé à sa source hors du verrou du cœur.
// ErrUnknownSession : session inconnue ou fermée ; ErrNoDetail : sa source
// ne donne pas de détail.
func (c *Core) Detail(ctx context.Context, id string) (SessionDetail, error) {
	c.mu.Lock()
	s, ok := c.sessions[id]
	var e *entry
	var native string
	if ok {
		e, native = s.entry, s.native
	}
	c.mu.Unlock()
	if !ok {
		return SessionDetail{}, fmt.Errorf("%w : %s", ErrUnknownSession, id)
	}
	d, can := e.src.(Detailer)
	if !e.caps.Detail || !can {
		return SessionDetail{}, ErrNoDetail
	}
	return d.Detail(ctx, native)
}
