// Package feed relie la source des quotas au protocole : il décide de ce qui
// part à chaque émission et journalise les changements (nouvel instantané,
// mesure périmée, source en erreur) une seule fois chacun.
package feed

import (
	"fmt"
	"log"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/protocol"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

// Source : ce dont le feed a besoin d'une source de quotas. Le magasin de
// l'API de test (api.Store) l'implémente ; la récupération réelle des quotas
// Claude (#14) en fournira une autre.
type Source interface {
	Refresh(now time.Time) (changed bool, warnings []string, err error)
	Current() *quota.Snapshot
}

// Feed implémente link.Feed.
type Feed struct {
	src     Source
	name    string // pour les logs : « API de test »
	maxAge  time.Duration
	log     *log.Logger
	state   protocol.State
	started bool
	lastErr string
	notes   string
}

// New prépare un feed ; `maxAge` est l'âge au-delà duquel une mesure n'est
// plus présentée comme actuelle.
func New(src Source, name string, maxAge time.Duration, logger *log.Logger) *Feed {
	return &Feed{src: src, name: name, maxAge: maxAge, log: logger}
}

// Refresh relit la source. Vrai quand ce qui doit être affiché a changé :
// nouvel instantané, ou mesure devenue périmée (le Beacon doit cesser de
// l'afficher sans attendre le prochain battement).
func (f *Feed) Refresh(now time.Time) bool {
	changed, warnings, err := f.src.Refresh(now)
	switch {
	case err != nil:
		if err.Error() != f.lastErr {
			f.log.Printf("%s : %v (la dernière mesure valide est conservée)", f.name, err)
			f.lastErr = err.Error()
		}
	case changed:
		f.lastErr = ""
	}
	for _, w := range warnings {
		f.log.Printf("%s : %s", f.name, w)
	}
	if changed {
		f.log.Printf("%s : nouvel instantané, %s", f.name, Describe(f.src.Current()))
	}

	_, state, _ := protocol.Message(f.src.Current(), now, f.maxAge)
	stateChanged := f.started && state != f.state
	if !f.started || stateChanged {
		f.logState(state, now)
	}
	f.state, f.started = state, true
	return changed || stateChanged
}

// Line rend la ligne à émettre maintenant.
func (f *Feed) Line(now time.Time) string {
	line, _, notes := protocol.Message(f.src.Current(), now, f.maxAge)
	if text := fmt.Sprint(notes); len(notes) > 0 && text != f.notes {
		for _, n := range notes {
			f.log.Printf("%s : %s", f.name, n)
		}
		f.notes = text
	}
	return line
}

func (f *Feed) logState(state protocol.State, now time.Time) {
	switch state {
	case protocol.NoData:
		f.log.Printf("aucune mesure valide : battements seuls (Beacon « En attente de données »)")
	case protocol.Fresh:
		f.log.Printf("mesure à jour : quotas transmis")
	case protocol.Stale:
		age := f.src.Current().Age(now).Round(time.Second)
		f.log.Printf("mesure périmée (%s, limite %s) : fenêtres envoyées absentes", age, f.maxAge)
	}
}

// Describe résume un instantané pour les logs.
func Describe(s *quota.Snapshot) string {
	if s == nil {
		return "aucun"
	}
	text := fmt.Sprintf("mesuré le %s", s.AcquiredAt.Local().Format("2006-01-02 15:04:05"))
	if s.Test {
		text += ", données de test"
	}
	return text + ", 5 h " + describeWindow(s.FiveHour) + ", 7 jours " + describeWindow(s.SevenDay)
}

func describeWindow(w *quota.Window) string {
	if w == nil {
		return "absente"
	}
	text := fmt.Sprintf("used=%g", w.Used)
	if w.ResetKnown() {
		text += " reset " + w.ResetsAt.Local().Format("2006-01-02 15:04")
	}
	return text
}
