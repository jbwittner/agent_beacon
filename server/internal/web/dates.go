package web

import (
	"fmt"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/display"
)

// when : une date montrée sur la page. Text dit le jour quand ce n'est pas
// aujourd'hui (« 22:31:14 », « hier 22:31 », « lun. 22:31 », « 7 déc. 22:31 »,
// « 7 déc. 2025 ») ; Full est la date complète, en bulle d'aide ; Unix
// (millisecondes) sert de clé de tri. Zéro : date inconnue, tout est vide.
type when struct {
	Text string
	Full string
	Unix int64
}

// String : le texte court, pour {{.Champ}} dans les gabarits.
func (w when) String() string { return w.Text }

var (
	jours      = []string{"dimanche", "lundi", "mardi", "mercredi", "jeudi", "vendredi", "samedi"}
	joursCourt = []string{"dim.", "lun.", "mar.", "mer.", "jeu.", "ven.", "sam."}
	mois       = []string{"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"}
	moisCourt  = []string{"janv.", "févr.", "mars", "avr.", "mai", "juin", "juil.", "août", "sept.", "oct.", "nov.", "déc."}
)

// stamp : t vu depuis now, à l'heure locale.
func stamp(t, now time.Time) when {
	if t.IsZero() {
		return when{}
	}
	t, now = t.Local(), now.Local()
	w := when{
		Unix: t.UnixMilli(),
		Full: fmt.Sprintf("%s %d %s %d à %s", jours[t.Weekday()], t.Day(), mois[t.Month()-1], t.Year(), t.Format("15:04:05")),
	}
	day := func(x time.Time) time.Time { return time.Date(x.Year(), x.Month(), x.Day(), 0, 0, 0, 0, time.Local) }
	days := int(day(now).Sub(day(t)).Round(time.Hour).Hours() / 24)
	hm := t.Format("15:04")
	switch {
	case days == 0:
		w.Text = t.Format("15:04:05")
	case days == 1:
		w.Text = "hier " + hm
	case days > 1 && days < 7:
		w.Text = joursCourt[t.Weekday()] + " " + hm
	case t.Year() == now.Year():
		w.Text = fmt.Sprintf("%d %s %s", t.Day(), moisCourt[t.Month()-1], hm)
	default:
		w.Text = fmt.Sprintf("%d %s %d", t.Day(), moisCourt[t.Month()-1], t.Year())
	}
	return w
}

// ago : « à l'instant » sous une minute, sinon « il y a 3 min », « il y a
// 2 j 4 h » ; vide pour une date inconnue.
func ago(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	if d < time.Minute {
		return "à l'instant"
	}
	return "il y a " + display.FormatDuration(d)
}
