package protocol

import (
	"time"
	"unicode/utf8"
)

// Sortes de notification (`notif.kind`), par priorité décroissante.
const (
	NoticePermission = "permission" // autorisation demandée
	NoticeQuestion   = "question"   // question posée
	NoticeFailed     = "failed"     // tour en échec
	NoticeDone       = "done"       // tour terminé
)

// Longueurs maximales, en octets UTF-8, des textes d'une notification : le
// Beacon les range dans des tampons de 48 et 64 octets.
const (
	MaxNoticeProject = 40
	MaxNoticeSession = 60
)

// Par ligne, au plus : notifications apparues (`notif`) et levées
// (`notif_clear`) ; le Beacon ignore les suivantes.
const (
	MaxNotices      = 4
	MaxNoticeClears = 16
)

// Notice : notification d'agent apparue, un élément de la clé `notif`.
type Notice struct {
	Kind    string    // NoticePermission…
	Project string    // dossier de la session (nom seul) ; vide : inconnu
	Session string    // nom ou titre de la session ; vide : inconnu
	Since   time.Time // début de l'attente, ou fin du tour
	Seq     uint32    // numéro propre à cette notification : sa levée le reprend
}

// Extra : clés à la racine d'une ligne, en plus des quotas.
type Extra struct {
	Agents  *int     // agents en cours ; nil : non comptés
	Notices []Notice // apparues depuis la ligne précédente ; MaxNotices au plus
	Cleared []uint32 // numéros des levées depuis la ligne précédente ; MaxNoticeClears au plus
}

type wireNotice struct {
	Kind    string `json:"kind"`
	Project string `json:"project,omitempty"`
	Session string `json:"session,omitempty"`
	SinceS  int64  `json:"since_s"`
	Seq     uint32 `json:"seq"`
}

// wireNotices : les MaxNotices premières (l'appelant n'en donne pas plus),
// `since_s` recalculé à chaque envoi (arrondi vers le bas, borné à 32 jours),
// textes réduits à ce que le Beacon sait afficher. Aucune : nil, la clé est
// omise.
func wireNotices(notices []Notice, now time.Time) []*wireNotice {
	var out []*wireNotice
	for _, n := range notices[:min(len(notices), MaxNotices)] {
		since := *seconds(now.Round(0).Sub(n.Since.Round(0)))
		out = append(out, &wireNotice{
			Kind:    n.Kind,
			Project: Displayable(n.Project, MaxNoticeProject),
			Session: Displayable(n.Session, MaxNoticeSession),
			SinceS:  min(since, int64(MaxResetIn/time.Second)),
			Seq:     max(n.Seq, 1),
		})
	}
	return out
}

// Displayable : `text` réduit à ce que les polices du Beacon couvrent (ASCII
// et Latin-1) : tout autre caractère, et les caractères de contrôle,
// deviennent « ? ». Coupé à `limit` octets UTF-8 sans couper un caractère.
func Displayable(text string, limit int) string {
	out := make([]byte, 0, min(len(text), limit))
	for _, r := range text {
		if r < 0x20 || (r >= 0x7F && r < 0xA0) || r > 0xFF {
			r = '?'
		}
		if len(out)+utf8.RuneLen(r) > limit {
			break
		}
		out = utf8.AppendRune(out, r)
	}
	return string(out)
}
