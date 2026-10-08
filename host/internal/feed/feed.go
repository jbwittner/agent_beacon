// Package feed relie les sources des quotas au protocole : il décide de ce
// qui part à chaque émission et journalise les changements (nouvel
// instantané, mesure périmée, source en erreur) une seule fois chacun. Un
// Feed par fournisseur ; Group les émet ensemble vers le Beacon.
package feed

import (
	"errors"
	"fmt"
	"log"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/protocol"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

// Source : ce dont le feed a besoin d'une source de quotas. Les mesures
// réelles (poll.Source) et le magasin de l'API de test (api.Store)
// l'implémentent.
type Source interface {
	Refresh(now time.Time) (changed bool, warnings []string, err error)
	Current() *quota.Snapshot
	// NextAt : heure de la prochaine mesure prévue ; zéro si la source n'en
	// prévoit pas (API de test).
	NextAt() time.Time
}

// Feed : les lignes d'un fournisseur.
type Feed struct {
	src      Source
	provider string // quota.Claude, quota.Copilot
	name     string // pour les logs : « Claude », « Copilot (API de test) »
	maxAge   time.Duration
	log      *log.Logger
	state    protocol.State
	started  bool
	lastErr  string
	blocked  quota.Status // non vide : la source attend une action de l'utilisateur
	next     time.Time    // dernière échéance de mesure transmise
	notes    string
	measured time.Time      // date de la dernière mesure journalisée
	extra    protocol.Extra // agents en cours et notifications de ce fournisseur
}

// New prépare le feed de `provider` ; `maxAge` est l'âge au-delà duquel une
// mesure n'est plus présentée comme actuelle.
func New(src Source, provider, name string, maxAge time.Duration, logger *log.Logger) *Feed {
	return &Feed{src: src, provider: provider, name: name, maxAge: maxAge, log: logger}
}

// Refresh relit la source. Vrai quand ce qui doit être affiché a changé :
// nouvel instantané, mesure devenue périmée (le Beacon doit cesser de
// l'afficher sans attendre le prochain battement), source bloquée ou débloquée.
func (f *Feed) Refresh(now time.Time) bool {
	changed, warnings, err := f.src.Refresh(now)
	var unavailable *quota.UnavailableError
	previouslyBlocked := f.blocked
	f.blocked = ""
	switch {
	case errors.As(err, &unavailable):
		f.blocked = unavailable.Status
		if err.Error() != f.lastErr {
			f.log.Printf("%s : %v", f.name, err)
			f.lastErr = err.Error()
		}
	case err != nil:
		if err.Error() != f.lastErr {
			f.log.Printf("%s : %v (la dernière mesure valide est conservée)", f.name, err)
			f.lastErr = err.Error()
		}
	case f.lastErr != "":
		f.log.Printf("%s : récupération rétablie", f.name)
		f.lastErr = ""
	}
	for _, w := range warnings {
		f.log.Printf("%s : %s", f.name, w)
	}
	// Chaque mesure a sa ligne, même aux mêmes valeurs : une source réelle
	// rajeunit alors seulement la date de mesure (AcquiredAt).
	snap := f.src.Current()
	switch {
	case changed:
		f.log.Printf("%s : nouvel instantané, %s%s", f.name, Describe(snap), describeNext(f.src.NextAt()))
	case snap != nil && !snap.AcquiredAt.Equal(f.measured):
		f.log.Printf("%s : mesure inchangée, %s%s", f.name, Describe(snap), describeNext(f.src.NextAt()))
	}
	if snap != nil {
		f.measured = snap.AcquiredAt
	}

	_, state, _ := f.message(now)
	stateChanged := f.started && (state != f.state || f.blocked != previouslyBlocked)
	// Nouvelle échéance (mesure faite, backoff) : le minuteur du Beacon doit la
	// suivre sans attendre le battement, mais ce n'est pas un changement à
	// journaliser.
	next := f.src.NextAt()
	scheduleChanged := !next.Equal(f.next)
	f.next = next
	if !f.started || stateChanged {
		f.logState(state, now)
	}
	f.state, f.started = state, true
	return changed || stateChanged || scheduleChanged
}

// Line rend la ligne à émettre maintenant.
func (f *Feed) Line(now time.Time) string {
	line, _, notes := f.message(now)
	if text := fmt.Sprint(notes); len(notes) > 0 && text != f.notes {
		for _, n := range notes {
			f.log.Printf("%s : %s", f.name, n)
		}
		f.notes = text
	}
	return line
}

// message : ligne à émettre et ce qu'elle transmet. Une source bloquée prime
// sur toute mesure, même récente.
func (f *Feed) message(now time.Time) (string, protocol.State, []string) {
	if f.blocked != "" {
		return protocol.UnavailableLine(f.provider, f.blocked, f.extra, now), protocol.Unavailable, nil
	}
	return protocol.Message(f.provider, f.src.Current(), now, f.maxAge, f.src.NextAt(), f.extra)
}

func (f *Feed) logState(state protocol.State, now time.Time) {
	switch state {
	case protocol.NoData:
		if f.src.NextAt().IsZero() {
			f.log.Printf("%s : aucune mesure valide, battements seuls (Beacon « En attente de données »)", f.name)
		} else {
			f.log.Printf("%s : aucune mesure valide, battements avec l'échéance de la mesure (Beacon « En attente de données — Mesure dans … »)", f.name)
		}
	case protocol.Fresh:
		f.log.Printf("%s : mesure à jour, quotas transmis", f.name)
	case protocol.Stale:
		age := f.src.Current().Age(now).Round(time.Second)
		f.log.Printf("%s : mesure périmée (%s, limite %s), fenêtres envoyées absentes", f.name, age, f.maxAge)
	case protocol.Unavailable:
		if f.blocked == quota.Disabled {
			f.log.Printf("%s : statut « disabled » transmis, le Beacon le retire de la rotation", f.name)
			return
		}
		f.log.Printf("%s : quotas illisibles (%s), état dédié transmis au Beacon", f.name, f.blocked)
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
	if s.Provider == quota.Copilot {
		return text + ", mois " + describeWindow(s.Month)
	}
	return text + ", 5 h " + describeWindow(s.FiveHour) + ", 7 jours " + describeWindow(s.SevenDay)
}

// describeNext : heure de la prochaine mesure prévue, pour les logs.
func describeNext(next time.Time) string {
	if next.IsZero() {
		return ""
	}
	return " ; prochaine à " + next.Local().Format("15:04:05")
}

func describeWindow(w *quota.Window) string {
	if w == nil {
		return "absente"
	}
	text := fmt.Sprintf("used=%g", w.Used)
	if w.Count != nil {
		text += fmt.Sprintf(" (%d/%d)", w.Count.Used, w.Count.Limit)
	}
	if w.ResetKnown() {
		text += " reset " + w.ResetsAt.Local().Format("2006-01-02 15:04")
	}
	return text
}

// Agents : le compte des agents en cours sur le PC et leurs notifications
// (agents.Counter).
type Agents interface {
	Refresh(now time.Time) (changed bool)
	Busy(provider string) int
	// TakeNotices : les événements de notification de `provider` pour sa
	// prochaine ligne, oubliés une fois rendus.
	TakeNotices(provider string) (added []protocol.Notice, cleared []uint32)
}

// Group émet les lignes de plusieurs fournisseurs ensemble (link.Feed) : à
// chaque émission, une ligne par fournisseur, dans l'ordre donné, avec les
// agents en cours de son outil et ses notifications si Agents est fourni.
type Group struct {
	Feeds   []*Feed
	Agents  Agents   // nil : pas de clé `agents`
	Latest  *Latest  // facultatif : état publié à chaque relecture (tableau de bord)
	History Recorder // facultatif : mesures gardées pour les courbes du tableau de bord
}

// Recorder garde les mesures (history.History). Record reçoit la mesure
// courante à chaque relecture : à lui d'ignorer celles qu'il a déjà, et les
// données de test.
type Recorder interface {
	Record(s *quota.Snapshot)
}

// Refresh relit toutes les sources et le compte des agents ; vrai si l'un a
// changé (une notification qui apparaît part tout de suite).
func (g Group) Refresh(now time.Time) bool {
	changed := false
	for _, f := range g.Feeds {
		changed = f.Refresh(now) || changed // toutes relues, sans court-circuit
		if g.History != nil {
			g.History.Record(f.src.Current())
		}
	}
	if g.Agents != nil {
		changed = g.Agents.Refresh(now) || changed
	}
	if g.Latest != nil {
		reports := make([]Report, len(g.Feeds))
		for i, f := range g.Feeds {
			reports[i] = f.report(g.busy(f.provider))
		}
		agentsErr := ""
		if e, ok := g.Agents.(interface{ LastError() string }); ok {
			agentsErr = e.LastError()
		}
		g.Latest.set(reports, agentsErr, now)
	}
	return changed
}

// Lines rend la ligne de chaque fournisseur, à envoyer : les événements de
// notification qu'elle porte ne repartiront pas.
func (g Group) Lines(now time.Time) []string {
	lines := make([]string, len(g.Feeds))
	for i, f := range g.Feeds {
		f.extra = protocol.Extra{Agents: g.busy(f.provider)}
		if g.Agents != nil {
			f.extra.Notices, f.extra.Cleared = g.Agents.TakeNotices(f.provider)
		}
		lines[i] = f.Line(now)
	}
	return lines
}

// busy : agents en cours pour `provider` ; nil sans comptage.
func (g Group) busy(provider string) *int {
	if g.Agents == nil {
		return nil
	}
	busy := g.Agents.Busy(provider)
	return &busy
}
