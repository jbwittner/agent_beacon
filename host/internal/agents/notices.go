package agents

import (
	"maps"
	"slices"
	"strings"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/protocol"
)

// Kind : sorte de notification, par priorité décroissante (l'ordre compte).
type Kind int

const (
	Permission Kind = iota // autorisation demandée
	Question               // question posée
	Failed                 // tour en échec
	Done                   // tour terminé

	noEnd Kind = -1 // fin sans notification (tour interrompu)
)

func (k Kind) wire() string {
	return [...]string{protocol.NoticePermission, protocol.NoticeQuestion, protocol.NoticeFailed, protocol.NoticeDone}[k]
}

func (k Kind) String() string {
	return [...]string{"autorisation demandée", "question posée", "échec", "tour terminé"}[k]
}

// noticeRetention : un tour terminé ou en échec que personne ne reprend est
// oublié au bout de ce délai. Une session OpenCode n'est jamais fermée : sans
// limite, ses fins s'accumuleraient dans le compte « +N ».
const noticeRetention = 12 * time.Hour

// state : ce qu'un relevé dit d'une session.
type state int

const (
	working state = iota // l'agent travaille
	waiting              // l'agent attend l'utilisateur (wait)
	idle                 // tour fini, l'agent attend un nouveau message
)

// observation : une session vue à un relevé.
type observation struct {
	key      string // "cc:<pid>", "oc:<id>"
	provider string // écran du Beacon
	project  string
	session  string
	state    state
	wait     Kind      // waiting : Permission ou Question
	marker   string    // waiting : identifie l'attente ; une autre attente est une nouvelle notification
	end      Kind      // idle : notification de fin (Done, Failed, noEnd)
	since    time.Time // début de l'attente ou fin du tour ; zéro : maintenant
	focused  bool      // l'app de la session est au premier plan : rien sur le Beacon
}

// change : une notification qui apparaît (`added`) ou qui est levée.
type change struct {
	obs    observation // la session
	notice notice
	added  bool
}

// notice : une notification en cours.
type notice struct {
	kind  Kind
	since time.Time
	seq   uint32
}

// track : ce que l'hôte sait d'une session entre deux relevés.
type track struct {
	obs    observation // dernière observation
	notice *notice
}

// tracker : les notifications de toutes les sessions suivies.
type tracker struct {
	tracks map[string]*track
	seq    uint32
}

// nextSeq : numéros croissants, partis de l'heure Unix pour le rester après
// un redémarrage de l'hôte (le Beacon ne garde pas deux fois le même).
func (t *tracker) nextSeq(now time.Time) uint32 {
	t.seq = max(t.seq+1, uint32(now.Unix()))
	return t.seq
}

// update applique les observations d'une source (sessions de préfixe
// `prefix`). Une session suivie absente du relevé est oubliée, sa
// notification avec. Rend les notifications apparues et levées : une
// notification remplacée (autre attente de la même session) est levée,
// la nouvelle apparaît.
func (t *tracker) update(prefix string, observed []observation, now time.Time) (changes []change) {
	if t.tracks == nil {
		t.tracks = map[string]*track{}
	}
	seen := map[string]bool{}
	for _, o := range observed {
		seen[o.key] = true
		if o.since.IsZero() || o.since.After(now) {
			o.since = now
		}
		tr := t.tracks[o.key]
		first := tr == nil
		if first {
			tr = &track{}
			t.tracks[o.key] = tr
		}
		previous := tr.obs.state
		had := tr.notice
		switch o.state {
		case working:
			tr.notice = nil
		case waiting:
			if tr.notice == nil || tr.notice.kind != o.wait || tr.obs.marker != o.marker {
				tr.notice = &notice{kind: o.wait, since: o.since, seq: t.nextSeq(now)}
			}
		case idle:
			// Fin observée par l'hôte : rien pour une session déjà au repos à
			// son premier relevé, ni après une attente (l'utilisateur vient de
			// répondre ou d'annuler).
			switch {
			case !first && previous == working && o.end != noEnd:
				tr.notice = &notice{kind: o.end, since: o.since, seq: t.nextSeq(now)}
			case !first && previous == working:
				tr.notice = nil
			case tr.notice != nil && tr.notice.kind < Failed:
				tr.notice = nil // l'attente est finie
			case tr.notice != nil && now.Sub(tr.notice.since) > noticeRetention:
				tr.notice = nil
			}
		}
		// Au premier plan : l'utilisateur voit déjà la session. Rien n'est
		// poussé, ce qui est affiché est levé ; une attente encore en cours
		// réapparaît s'il passe à autre chose.
		if o.focused {
			tr.notice = nil
		}
		tr.obs = o
		if tr.notice != had {
			if had != nil {
				changes = append(changes, change{o, *had, false})
			}
			if tr.notice != nil {
				changes = append(changes, change{o, *tr.notice, true})
			}
		}
		// Au repos sans notification : plus rien à suivre.
		if o.state == idle && tr.notice == nil {
			delete(t.tracks, o.key)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(t.tracks)) {
		tr := t.tracks[key]
		if strings.HasPrefix(key, prefix) && !seen[key] {
			if tr.notice != nil {
				changes = append(changes, change{tr.obs, *tr.notice, false})
			}
			delete(t.tracks, key)
		}
	}
	return changes
}

// keys : sessions suivies de préfixe `prefix`, sans lui.
func (t *tracker) keys(prefix string) []string {
	var out []string
	for key := range t.tracks {
		if len(key) > len(prefix) && strings.HasPrefix(key, prefix) {
			out = append(out, key[len(prefix):])
		}
	}
	slices.Sort(out)
	return out
}
