package link

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/displays"
	"github.com/jbwittner/agent_beacon/server/internal/protocol"
	"github.com/jbwittner/agent_beacon/server/internal/serial"
	"github.com/jbwittner/agent_beacon/server/internal/sims"
	"github.com/jbwittner/agent_beacon/server/internal/usb"
)

// États d'un port (Status.State), en français, montrés tels quels.
const (
	StateLinked     = "relié"
	StateOpening    = "ouverture du port"
	StateOpenStuck  = "ouverture bloquée"
	StateWaitHello  = "attente du hello"
	StateNoHello    = "aucun afficheur (pas de hello)"
	StateProtocol   = "refusé (protocole)"
	StateDuplicate  = "refusé (identifiant déjà relié)"
	StateReleased   = "libéré"
	StateExcluded   = "exclu"
	StateFrozen     = "figé, nouvel essai à"                 // suivi de l'heure
	StateOpenFailed = "ouverture impossible, nouvel essai à" // suivi de l'heure
	StateLost       = "perdu, rouvert à la prochaine détection"
	StateUnknown    = "inconnu (pas un afficheur connu)"
	StateDisabled   = "désactivé (displays.enabled)"
	StateBroken     = "afficheurs.json à corriger"
	StateCandidate  = "candidat"
)

// Core : ce que la liaison utilise du cœur.
type Core interface {
	Snapshot() core.Snapshot
	Subscribe() (<-chan struct{}, func())
	Decide(context.Context, core.Decision) error
	Dismiss(string) error
}

// Status : l'état d'un port vu au dernier relevé USB.
type Status struct {
	Port                         string
	ID, Name, Model, Firmware    string // écran relié (ou dernier relié, ou libéré)
	State                        string
	Since                        time.Time
	Reason                       string // détail : erreur, délai…
	LastBytes, MaxBytes, Dropped int    // dernier instantané : taille, maximum, éléments retirés
	// Hello : le dernier hello de l'écran relié (rubriques proposées, réponses,
	// sons, taille), gardé une fois libéré ; zéro avant le premier.
	Hello protocol.Hello
	// Expected : le firmware compilé sur ce poste pour ce modèle, quand
	// l'écran en annonce un autre (F45) ; vide sinon, et toujours pour un
	// simulateur. Calculé à chaque Status (Manager.Expected).
	Expected string
}

// set : change l'état (Since seulement s'il change vraiment).
func (s *Status) set(state, reason string, now time.Time) {
	if s.State != state {
		s.Since = now
	}
	s.State, s.Reason = state, reason
}

// Manager : les liaisons de tous les ports. Champs réglés avant Run ; la
// valeur zéro des autres convient (affichage activé).
type Manager struct {
	Core    Core
	Store   *displays.Store
	Version string           // version du serveur, dans les instantanés
	Log     *log.Logger      // nil : rien
	Now     func() time.Time // nil : time.Now
	// Open ouvre un port ; nil : serial.Open (les tests le remplacent).
	Open func(path string) (serial.Port, error)
	// Input construit l'entrée d'un instantané (quotas, message) ; nil :
	// cœur seul, quotas du cœur.
	Input func(core.Snapshot, time.Time) protocol.Input
	// OnChange est appelée (depuis Run, hors verrou) quand l'état d'un port
	// change : la page et l'icône se rafraîchissent sans attendre leur
	// prochain rendu. nil : rien.
	OnChange func()
	// Expected donne le firmware compilé sur ce poste pour un modèle d'écran
	// (displays.ReadExpected) ; vide ou nil : pas de comparaison.
	Expected func(model string) string
	// Detail donne le détail d'une session (core.Detail) pour le focus d'un
	// écran ; nil : message focus ignoré.
	Detail func(ctx context.Context, id string) (core.SessionDetail, error)

	writeDelay time.Duration // tests ; zéro : serial.WriteTimeoutFor

	mu       sync.Mutex
	ctx      context.Context // nil avant Run
	disabled bool
	broken   string                // raison affichée la dernière fois qu'afficheurs.json était invalide
	seen     map[string]*portState // ports du dernier relevé, par chemin
	links    map[string]*link      // liaisons ouvertes ou en fermeture, par chemin
	ids      map[string]*link      // liaisons reliées, par identifiant d'écran
	wg       sync.WaitGroup
	changed  chan struct{} // un état a changé : OnChange à appeler
	shown    string        // empreinte des états à la dernière annonce
}

// OpenStuckAfter : une ouverture qui n'a pas rendu la main après ce délai est
// montrée « ouverture bloquée » : le pilote USB-série est coincé (vu avec le
// CH340K du CrowPanel sous macOS), seul un rebranchement le débloque.
const OpenStuckAfter = 5 * time.Second

// ReasonOpenStuck : raison montrée pour une ouverture bloquée.
const ReasonOpenStuck = "le pilote ne rend pas la main : débrancher et rebrancher la carte"

// portState : un port du relevé et ce qu'on a le droit d'en faire.
type portState struct {
	usb     usb.Port
	block   string    // pas rouvert avant Retry, Resume ou rebranchement ; vide : libre
	retryAt time.Time // pas rouvert avant
	st      Status
	// refused : st montre un refus (désactivé, fiches à corriger, exclu…) ;
	// held : l'état de blocage ou d'attente à remontrer quand il est levé.
	refused bool
	held    struct {
		state, reason string
		since         time.Time
	}
}

// hold : état de blocage ou d'attente du port, montré et gardé pour être
// remontré après un refus (sinon le texte du refus resterait, et la page
// perdrait le bouton Réessayer ou Reprendre).
func (ps *portState) hold(state, reason string, now time.Time) {
	ps.st.set(state, reason, now)
	ps.held.state, ps.held.reason, ps.held.since = ps.st.State, ps.st.Reason, ps.st.Since
}

func (m *Manager) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (m *Manager) logf(format string, args ...any) {
	if m.Log != nil {
		m.Log.Printf(format, args...)
	}
}

// open : le port path ; simFile non vide : pty d'un simulateur
// (serial.OpenPTY), dont le fichier de déclaration est revérifié une fois le
// pty ouvert, avant de le régler (sims.Alive).
func (m *Manager) open(path, simFile string) (serial.Port, error) {
	if m.Open != nil {
		return m.Open(path)
	}
	if simFile != "" {
		return serial.OpenPTY(path, func() error { return sims.Alive(simFile, path) })
	}
	return serial.Open(path)
}

// writeTimeout : délai d'écriture de n octets (serial.WriteTimeoutFor).
func (m *Manager) writeTimeout(n int) time.Duration {
	if m.writeDelay > 0 {
		return m.writeDelay
	}
	return serial.WriteTimeoutFor(n)
}

func (m *Manager) input() protocol.Input {
	snap, now := m.Core.Snapshot(), m.now()
	if m.Input == nil {
		return protocol.Input{Core: snap, Quotas: snap.Quotas, Server: m.Version, Now: now}
	}
	in := m.Input(snap, now)
	if in.Server == "" {
		in.Server = m.Version
	}
	if in.Now.IsZero() {
		in.Now = now
	}
	return in
}

// init : tables créées (verrou tenu).
func (m *Manager) init() {
	if m.seen == nil {
		m.seen, m.links, m.ids = map[string]*portState{}, map[string]*link{}, map[string]*link{}
		m.changed = make(chan struct{}, 1)
	}
}

// Run tient les liaisons jusqu'à ctx : ouvre les ports candidats, vérifie
// les délais chaque Tick, puis ferme tout (sans attendre plus que la
// fermeture bornée d'un port).
func (m *Manager) Run(ctx context.Context) {
	m.mu.Lock()
	m.init()
	m.ctx = ctx
	m.reconcile()
	m.mu.Unlock()
	t := time.NewTicker(Tick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			m.mu.Lock()
			for _, l := range m.links {
				m.stopLink(l, end{})
			}
			m.mu.Unlock()
			done := make(chan struct{})
			go func() { m.wg.Wait(); close(done) }()
			select {
			case <-done:
			case <-time.After(serial.CloseTimeout + time.Second):
				m.logf("afficheurs : fermeture des ports abandonnée")
			}
			return
		case <-t.C:
			m.tick()
		case <-m.changed:
			if m.OnChange != nil {
				m.OnChange()
			}
		}
	}
}

// tick : délais des liaisons, nouveaux essais.
func (m *Manager) tick() {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	for path := range m.links {
		ps := m.seen[path]
		if ps != nil && ps.st.State == StateOpening && now.Sub(ps.st.Since) >= OpenStuckAfter {
			ps.st.set(StateOpenStuck, ReasonOpenStuck, now)
			m.logf("afficheur %s : ouverture bloquée depuis %s, %s", path, OpenStuckAfter, ReasonOpenStuck)
		}
	}
	for _, l := range m.links {
		signal(l.wake)
	}
	m.reconcile()
}

// Ports : relevé du Watcher (à chaque changement et toutes les 10 s). Relit
// aussi afficheurs.json : une modification à la main valide est adoptée
// (exclusion, rubriques, nom), un fichier invalide ferme toutes les
// liaisons. Un port qui disparaît ferme sa liaison et oublie son état (un
// port sans hello redevient essayable une fois rebranché).
func (m *Manager) Ports(ports []usb.Port) {
	m.refresh(ports, true)
}

// Reload : relit seulement afficheurs.json, sans relevé (ioreg en erreur) :
// les ports, leurs liaisons et leurs blocages restent tels quels. Une liste
// vide passée à Ports, elle, fermerait tout et oublierait qu'un écran a été
// libéré pour être flashé.
func (m *Manager) Reload() {
	m.refresh(nil, false)
}

// refresh : afficheurs.json relu, puis le relevé ports adopté s'il y en a
// un (withPorts).
func (m *Manager) refresh(ports []usb.Port, withPorts bool) {
	changed := m.Store.Reload()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.init()
	if withPorts {
		m.adopt(ports)
	}
	m.reconcile()
	if changed {
		for _, l := range m.links {
			if l.req == nil {
				signal(l.reapply)
			}
		}
	}
}

// adopt (verrou tenu) : le relevé devient la liste des ports vus ; un port
// parti ferme sa liaison et oublie son état.
func (m *Manager) adopt(ports []usb.Port) {
	present := map[string]bool{}
	for _, p := range ports {
		present[p.Path] = true
		ps := m.seen[p.Path]
		if ps == nil {
			m.seen[p.Path] = &portState{usb: p, st: Status{Port: p.Path}}
			continue
		}
		ps.usb = p
		if ps.block == StateLost {
			ps.block = "" // de nouveau détecté : rouvert
		}
	}
	for path := range m.seen {
		if present[path] {
			continue
		}
		delete(m.seen, path)
		if l := m.links[path]; l != nil {
			m.logf("afficheur %s : débranché", path)
			m.stopLink(l, end{})
		}
	}
}

// SetEnabled : displays.enabled à chaud ; faux ferme toutes les liaisons et
// n'ouvre plus rien.
func (m *Manager) SetEnabled(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.init()
	if m.disabled == !on {
		return
	}
	m.disabled = !on
	if on {
		m.logf("afficheurs : activés")
	} else {
		m.logf("afficheurs : désactivés, liaisons fermées")
	}
	m.reconcile()
}

// Release ferme la liaison de l'écran id ; son port n'est plus rouvert
// avant Resume ou rebranchement (pour flasher sans arrêter le serveur).
func (m *Manager) Release(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.init()
	l := m.ids[id]
	if l == nil || l.req != nil {
		return fmt.Errorf("écran %s non relié", id)
	}
	delete(m.ids, id)
	if ps := m.seen[l.path]; ps != nil {
		ps.block = StateReleased
		ps.hold(StateReleased, "libéré depuis la page", m.now())
	}
	m.logf("afficheur %s : %s libéré", l.path, id)
	m.stopLink(l, end{})
	return nil
}

// Resume rouvre le port libéré de l'écran id.
func (m *Manager) Resume(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.init()
	for _, ps := range m.seen {
		if ps.block == StateReleased && ps.st.ID == id {
			ps.block = ""
			m.logf("afficheur %s : %s repris", ps.usb.Path, id)
			m.reconcile()
			return nil
		}
	}
	return fmt.Errorf("écran %s non libéré", id)
}

// Retry : nouvel essai du port (pas de hello, refusé, figé, perdu) sans
// attendre un rebranchement ou le délai.
func (m *Manager) Retry(port string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.init()
	ps := m.seen[port]
	if ps == nil {
		return fmt.Errorf("port %s non vu", port)
	}
	ps.block, ps.retryAt = "", time.Time{}
	m.reconcile()
	return nil
}

// Settings : la fiche id a changé (page) : nom et rubriques réappliqués à
// l'instantané suivant, envoyé aussitôt.
func (m *Manager) Settings(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l := m.ids[id]; l != nil {
		signal(l.reapply)
	}
}

// Status : les ports du dernier relevé, par chemin. Les fiches non reliées
// sont montrées par la page depuis le Store.
func (m *Manager) Status() []Status {
	m.mu.Lock()
	out := make([]Status, 0, len(m.seen))
	sim := map[string]bool{}
	for _, ps := range m.seen {
		out = append(out, ps.st)
		sim[ps.st.Port] = ps.usb.Sim != ""
	}
	m.mu.Unlock()
	for i := range out { // hors verrou : lit un fichier
		if !sim[out[i].Port] {
			out[i].Expected = m.mismatch(out[i].Model, out[i].Firmware)
		}
	}
	slices.SortFunc(out, func(a, b Status) int { return strings.Compare(a.Port, b.Port) })
	return out
}

// mismatch : le firmware attendu pour model quand firmware en diffère ; vide
// s'ils s'accordent, sans firmware annoncé ou sans attendu.
func (m *Manager) mismatch(model, firmware string) string {
	if m.Expected == nil || model == "" || firmware == "" {
		return ""
	}
	if exp := m.Expected(model); exp != "" && exp != firmware {
		return exp
	}
	return ""
}

// refusal : pourquoi ce port ne doit pas être ouvert (état et raison) ;
// vide : candidat.
func (m *Manager) refusal(ps *portState, f displays.File, broken error) (string, string) {
	p := ps.usb
	if p.Sim == "" && !strings.HasPrefix(p.Path, "/dev/cu.") {
		return StateUnknown, "seuls les ports /dev/cu.* sont ouverts"
	}
	known := p.Sim != "" || slices.ContainsFunc(usb.Known, func(k usb.Model) bool { return k.VID == p.VID && k.PID == p.PID }) ||
		slices.ContainsFunc(f.ExtraUSB, func(v string) bool { return strings.EqualFold(v, p.ID()) })
	switch {
	case !known:
		return StateUnknown, p.ID() + " ni connu ni dans usb_en_plus"
	case m.disabled:
		return StateDisabled, ""
	case broken != nil:
		return StateBroken, broken.Error()
	case slices.ContainsFunc(f.Excluded, func(x string) bool { return samePort(x, p.Path) }):
		return StateExcluded, "dans ports_exclus"
	}
	return "", ""
}

// Erreurs de ReleasePort / ResumePort.
var (
	ErrUnknownPort = errors.New("port inconnu")
	ErrNotReleased = errors.New("port non libéré")
)

// ReasonFlash : raison d'un port libéré par ReleasePort.
const ReasonFlash = "libéré pour flasher"

// portOf (verrou tenu) : l'état du port vu sous ce nom ou son jumeau
// (/dev/tty.X pour /dev/cu.X) ; nil s'il n'est pas dans le relevé.
func (m *Manager) portOf(path string) *portState {
	if ps := m.seen[path]; ps != nil {
		return ps
	}
	for p, ps := range m.seen {
		if samePort(p, path) {
			return ps
		}
	}
	return nil
}

// ReleasePort ferme ce qui tient le port (écran relié ou attente du hello)
// et le bloque jusqu'à ResumePort ou rebranchement : esptool peut alors
// l'ouvrir pour flasher (./dev.sh flash). Un port vu sans liaison est
// bloqué aussi, pour que le serveur ne s'en empare pas pendant le flash.
func (m *Manager) ReleasePort(path string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.init()
	ps := m.portOf(path)
	if ps == nil {
		return fmt.Errorf("%w : %s", ErrUnknownPort, path)
	}
	ps.block = StateReleased
	ps.hold(StateReleased, ReasonFlash, m.now())
	m.logf("afficheur %s : %s", ps.usb.Path, ReasonFlash)
	if l := m.links[ps.usb.Path]; l != nil {
		for id, x := range m.ids {
			if x == l {
				delete(m.ids, id)
			}
		}
		m.stopLink(l, end{block: StateReleased, reason: ReasonFlash})
	}
	m.publish()
	return nil
}

// ResumePort lève le blocage posé par ReleasePort (ou par Libérer depuis la
// page) : le port est rouvert. ErrNotReleased si le port n'est pas libéré
// (un rebranchement pendant le flash a déjà levé le blocage).
func (m *Manager) ResumePort(path string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.init()
	ps := m.portOf(path)
	if ps == nil {
		return fmt.Errorf("%w : %s", ErrUnknownPort, path)
	}
	if ps.block != StateReleased {
		return fmt.Errorf("%w : %s", ErrNotReleased, path)
	}
	ps.block = ""
	// Liaison libérée encore en fermeture (drain du port) : sa fin ne doit
	// pas reposer le blocage ; ended relancera la réconciliation.
	if l := m.links[ps.usb.Path]; l != nil && l.req != nil {
		l.req.block = ""
	}
	m.logf("afficheur %s : repris", ps.usb.Path)
	m.reconcile()
	return nil
}

// samePort : même port, aux jumeaux près (/dev/tty.X exclu à la main exclut
// /dev/cu.X : c'est le même appareil).
func samePort(a, b string) bool {
	return a == b || twin(a) == twin(b)
}

// twin : le nom du port sans /dev/tty. ni /dev/cu. ; tel quel sinon.
func twin(p string) string {
	for _, prefix := range []string{"/dev/tty.", "/dev/cu."} {
		if rest, ok := strings.CutPrefix(p, prefix); ok && rest != "" {
			return "/dev/" + rest
		}
	}
	return p
}

// reconcile (verrou tenu) : ferme les liaisons des ports qui ne sont plus
// candidats, ouvre les candidats libres. Jamais d'ouverture si
// afficheurs.json est invalide.
func (m *Manager) reconcile() {
	f, _ := m.Store.Snapshot()
	broken := m.Store.Broken()
	if broken != nil && m.broken != broken.Error() {
		m.logf("afficheurs : %v ; aucun port ouvert, liaisons fermées", broken)
	}
	if broken == nil && m.broken != "" {
		m.logf("afficheurs : afficheurs.json de nouveau valide")
	}
	m.broken = ""
	if broken != nil {
		m.broken = broken.Error()
	}
	now := m.now()
	for path, ps := range m.seen {
		l := m.links[path]
		if state, reason := m.refusal(ps, f, broken); state != "" {
			if l != nil {
				m.stopLink(l, end{})
			}
			ps.st.set(state, reason, now)
			ps.refused = true
			continue
		}
		if ps.refused {
			// Refus levé : l'attente ou le blocage d'avant reparaît.
			ps.refused = false
			if ps.block != "" || now.Before(ps.retryAt) {
				ps.st.State, ps.st.Reason, ps.st.Since = ps.held.state, ps.held.reason, ps.held.since
			}
		}
		if l != nil || ps.block != "" || now.Before(ps.retryAt) {
			continue
		}
		if m.ctx == nil || m.ctx.Err() != nil {
			ps.st.set(StateCandidate, "", now)
			continue
		}
		m.start(ps, now)
	}
	m.publish()
}

// publish (verrou tenu) : prévient Run (OnChange) si l'état, la raison ou
// l'écran d'un port a changé depuis la dernière annonce, ou si un port est
// apparu ou parti. Les tailles d'instantané, qui changent à chaque envoi,
// n'y comptent pas.
func (m *Manager) publish() {
	paths := slices.Sorted(maps.Keys(m.seen))
	var b strings.Builder
	for _, p := range paths {
		st := m.seen[p].st
		fmt.Fprintf(&b, "%q %q %q %q %q\n", p, st.State, st.Reason, st.ID, st.Name)
	}
	if key := b.String(); key != m.shown {
		m.shown = key
		signal(m.changed)
	}
}

// start (verrou tenu) : une liaison sur ce port, ouverte dans sa goroutine.
func (m *Manager) start(ps *portState, now time.Time) {
	l := &link{
		m: m, path: ps.usb.Path, simFile: ps.usb.SimFile,
		stop: make(chan struct{}), wake: make(chan struct{}, 1), reapply: make(chan struct{}, 1), done: make(chan struct{}),
	}
	m.links[l.path] = l
	ps.retryAt = time.Time{}
	ps.st = Status{Port: l.path}
	ps.st.set(StateOpening, "", now)
	ctx := m.ctx
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		l.run(ctx)
	}()
}

// opened : le port de la liaison l est ouvert ; il attend son hello.
func (m *Manager) opened(l *link) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ps := m.seen[l.path]
	if ps == nil || m.links[l.path] != l {
		return
	}
	if ps.st.State == StateOpening || ps.st.State == StateOpenStuck {
		ps.st.set(StateWaitHello, "", m.now())
		m.publish()
	}
}

// stopLink (verrou tenu) : demande la fermeture ; la première fin demandée
// prime sur celle que la liaison trouverait elle-même.
func (m *Manager) stopLink(l *link, e end) {
	if l.req == nil {
		l.req = &e
	}
	l.stopOnce.Do(func() { close(l.stop) })
}

// errClosing : la liaison est déjà en fermeture.
var errClosing = errors.New("liaison en fermeture")

// errOtherClosing : l'identifiant est encore tenu par une liaison en
// fermeture ; le hello est ignoré, le suivant (2 s plus tard) reliera.
var errOtherClosing = errors.New("identifiant tenu par une liaison en fermeture")

// claim : l'identifiant id est à cette liaison ; refusé s'il est déjà relié
// par une autre liaison vivante.
func (m *Manager) claim(id string, l *link) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if other := m.ids[id]; other != nil && other != l {
		if other.req != nil {
			return errOtherClosing
		}
		return fmt.Errorf("%s déjà relié par %s", id, other.path)
	}
	if l.req != nil {
		return errClosing
	}
	for k, x := range m.ids {
		if x == l {
			delete(m.ids, k)
		}
	}
	m.ids[id] = l
	return nil
}

// update : modifie l'état du port de la liaison, si elle est encore la
// sienne.
func (m *Manager) update(l *link, fn func(*Status)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ps := m.seen[l.path]; ps != nil && m.links[l.path] == l && l.req == nil {
		fn(&ps.st)
		m.publish()
	}
}

// closing : la liaison a fini de servir et ferme son port ; sa fin est
// notée (si le gestionnaire n'en a pas demandé une) pour que son
// identifiant ne bloque plus un autre port pendant la fermeture.
func (m *Manager) closing(l *link, e end) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l.req == nil {
		l.req = &e
	}
}

// ended : la goroutine de la liaison a fini (port fermé ou abandonné).
func (m *Manager) ended(l *link, e end) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l.req != nil {
		e = *l.req
	}
	if m.links[l.path] == l {
		delete(m.links, l.path)
	}
	for k, x := range m.ids {
		if x == l {
			delete(m.ids, k)
		}
	}
	if e.reason != "" {
		m.logf("afficheur %s : fermé (%s)", l.path, e.reason)
	} else {
		m.logf("afficheur %s : fermé", l.path)
	}
	if ps := m.seen[l.path]; ps != nil {
		now := m.now()
		switch {
		case e.block != "":
			ps.block = e.block
			ps.hold(e.block, e.reason, now)
		case e.retry != "":
			ps.retryAt = now.Add(RetryDelay)
			ps.hold(e.retry+" "+ps.retryAt.Format("15:04:05"), e.reason, now)
		}
	}
	m.reconcile()
}
