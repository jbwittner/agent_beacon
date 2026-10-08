package agents

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// État d'une session dans la liste du tableau de bord, par priorité
// décroissante (l'ordre de la liste).
const (
	SessionPermission = "permission" // autorisation demandée
	SessionQuestion   = "question"   // question posée
	SessionFailed     = "failed"     // tour en échec, pas encore repris
	SessionDone       = "done"       // tour terminé, pas encore repris
	SessionBusy       = "busy"       // l'agent travaille
	SessionIdle       = "idle"       // au repos, rien à signaler
)

var sessionRank = []string{SessionPermission, SessionQuestion, SessionFailed, SessionDone, SessionBusy, SessionIdle}

// Session : une session d'agent vue au dernier relevé. Pour le tableau de
// bord seulement : le Beacon ne reçoit que le compte et les notifications.
type Session struct {
	Tool     string    // « Claude Code », « OpenCode »
	Provider string    // écran du Beacon : quota.Claude, quota.Copilot
	Project  string    // dossier de travail, sans son chemin ; vide : inconnu
	Name     string    // nom ou titre de la session ; vide : sans nom
	State    string    // SessionPermission… SessionIdle
	Since    time.Time // début de cet état (au plus tôt : première fois vu)

	key string // "cc:<pid>", "oc:<id>"
}

// Sessions rend les sessions du dernier relevé, la plus urgente d'abord.
// Sûr depuis une autre goroutine que celle de Refresh.
func (c *Counter) Sessions() []Session {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.sessions)
}

// list : la liste des sessions vues à ce relevé, leur notification en cours
// comprise. Une session OpenCode au repos sans notification n'est plus
// suivie : elle n'y figure pas (OpenCode ne ferme jamais ses sessions).
func (c *Counter) list(seen []observation, now time.Time) {
	c.mu.Lock()
	previous := c.sessions
	c.mu.Unlock()
	since := map[string]time.Time{} // par session et état : début gardé d'un relevé à l'autre
	for _, s := range previous {
		since[s.key+"\x00"+s.State] = s.Since
	}

	sessions := make([]Session, 0, len(seen))
	for _, o := range seen {
		s := Session{key: o.key, Tool: "Claude Code", Provider: o.provider, Project: o.project, Name: o.session, Since: o.since}
		if strings.HasPrefix(o.key, openCodePrefix) {
			s.Tool = "OpenCode"
		}
		var n *notice
		if tr := c.tracker.tracks[o.key]; tr != nil {
			n = tr.notice
		}
		switch {
		case n != nil:
			s.State = [...]string{SessionPermission, SessionQuestion, SessionFailed, SessionDone}[n.kind]
			s.Since = n.since
		case o.state == working:
			s.State = SessionBusy
		case o.state == idle && s.Tool == "OpenCode":
			continue
		default: // au repos, ou session non interactive qui attend (personne ne répond)
			s.State = SessionIdle
		}
		if s.Since.IsZero() || s.Since.After(now) {
			s.Since = now
			if t, ok := since[s.key+"\x00"+s.State]; ok {
				s.Since = t
			}
		}
		sessions = append(sessions, s)
	}
	slices.SortStableFunc(sessions, func(a, b Session) int {
		return cmp.Or(
			cmp.Compare(slices.Index(sessionRank, a.State), slices.Index(sessionRank, b.State)),
			a.Since.Compare(b.Since),
			cmp.Compare(a.Project, b.Project),
			cmp.Compare(a.Name, b.Name))
	})
	c.mu.Lock()
	c.sessions = sessions
	c.mu.Unlock()
}
