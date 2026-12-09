package core

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
)

// File de notifications : voir Notification. Les notifications de
// permission et de question sont tirées des demandes ouvertes à chaque
// instantané (elles ne peuvent pas leur survivre) ; seules les fins (échec,
// terminé) sont gardées à part, une par session.

// nextSeq : numéro de notification suivant, parti de l'heure Unix pour
// rester croissant d'un lancement du serveur à l'autre. Verrou pris.
func (c *Core) nextSeq(now time.Time) uint64 {
	c.seq = max(c.seq+1, uint64(max(now.Unix(), 0)))
	return c.seq
}

func (c *Core) enabled(k NoticeKind) bool { return !c.opts.Disabled[k] }

// sessionNotice tient la notification de fin d'une session qui change
// d'état. Verrou pris.
func (c *Core) sessionNotice(old, x Session, now time.Time) {
	switch x.State {
	case Running, Waiting:
		if n, ok := c.ends[x.ID]; ok {
			delete(c.ends, x.ID) // la session a repris
			c.log.Printf("notification %s : levée (session reprise)", n.ID)
		}
		return
	}
	// Une fin n'est notifiée que si le tour travaillait : rien pour une
	// session vue pour la première fois au repos, ni après une attente
	// (l'utilisateur était là : il vient de refuser ou d'interrompre).
	if old.State != Running || old.State == x.State {
		return
	}
	kind := NoticeDone
	if x.State == Failed {
		kind = NoticeFailed
	} else if x.Autonomous {
		return // personne devant la session
	} else if x.Interrupted {
		return // arrêté sans finir : rien à signaler
	}
	if !c.enabled(kind) {
		return
	}
	seq := c.nextSeq(now)
	n := &Notification{ID: fmt.Sprintf("%s#%d", x.ID, seq), Seq: seq, Kind: kind, Source: x.Source, SessionID: x.ID, Since: now}
	c.ends[x.ID] = n
	c.log.Printf("notification %s : %s", n.ID, kind)
}

// notifications : la file triée. Verrou pris.
func (c *Core) notifications() []Notification {
	out := []Notification{}
	for _, r := range c.requests {
		kind := NoticePermission
		if r.Kind == Question {
			kind = NoticeQuestion
		}
		if !c.enabled(kind) {
			continue
		}
		out = append(out, Notification{
			ID: r.ID, Seq: r.seq, Kind: kind, Source: r.Source, SessionID: r.SessionID,
			RequestID: r.ID, Since: r.Created, Dismissed: r.dismissed,
		})
	}
	for _, n := range c.ends {
		out = append(out, *n)
	}
	slices.SortFunc(out, func(a, b Notification) int {
		return cmp.Or(
			cmp.Compare(a.Kind.Rank(), b.Kind.Rank()),
			a.Since.Compare(b.Since),
			cmp.Compare(a.Seq, b.Seq),
			strings.Compare(a.ID, b.ID))
	})
	return out
}

// Dismiss acquitte une notification (appui sur un afficheur, bouton de
// l'interface) : une fin disparaît ; une permission ou une question n'est
// plus montrée aux afficheurs, mais sa demande reste ouverte et décidable
// (acquitter ne refuse jamais). Acquitter deux fois ne fait rien ; une
// notification inconnue ou déjà levée donne ErrUnknownNotice.
func (c *Core) Dismiss(id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if r, ok := c.requests[id]; ok {
		if !r.dismissed {
			r.dismissed = true
			c.log.Printf("notification %s : acquittée (la demande reste ouverte)", id)
			c.notify()
		}
		return nil
	}
	for sid, n := range c.ends {
		if n.ID == id {
			delete(c.ends, sid)
			c.log.Printf("notification %s : acquittée", id)
			c.notify()
			return nil
		}
	}
	return fmt.Errorf("%w : %s", ErrUnknownNotice, id)
}
