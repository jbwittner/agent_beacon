package link

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/displays"
	"github.com/jbwittner/agent_beacon/server/internal/protocol"
	"github.com/jbwittner/agent_beacon/server/internal/usb"
)

// noOpen : aucun port n'est ouvert pendant quelques ticks.
func (r *rig) noOpen() {
	r.t.Helper()
	for range 3 {
		r.advance(time.Minute)
	}
	time.Sleep(50 * time.Millisecond)
	if n := r.op.total(); n != 0 {
		r.t.Fatalf("%d ouvertures", n)
	}
}

// edit réécrit afficheurs.json à la main.
func (r *rig) edit(fn func(*displays.File)) {
	r.t.Helper()
	f, _ := r.store.Snapshot()
	fn(&f)
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(r.file, data, 0o600); err != nil {
		r.t.Fatal(err)
	}
}

// Un port exclu n'est jamais ouvert, ni par un tick, ni par Retry.
func TestManagerExcludedNeverOpened(t *testing.T) {
	r := newRig(t, `{"ports_exclus":["`+pathA+`"]}`)
	r.m.Ports([]usb.Port{round(pathA)})
	r.waitState(pathA, StateExcluded)
	r.m.Retry(pathA)
	r.m.Ports([]usb.Port{round(pathA)})
	r.noOpen()
}

// Seuls les /dev/cu.* d'un VID:PID connu ou dans usb_en_plus sont ouverts.
func TestManagerOnlyKnownPorts(t *testing.T) {
	r := newRig(t, `{"usb_en_plus":["10c4:ea60"]}`)
	const extra = "/dev/cu.SLAB_USBtoUART"
	r.m.Ports([]usb.Port{
		{Path: "/dev/cu.inconnu", VID: 0x1234, PID: 0x5678},
		{Path: "/dev/tty.usbmodem101", VID: 0x303A, PID: 0x1001},
		{Path: extra, VID: 0x10C4, PID: 0xEA60},
	})
	r.op.next(extra)
	r.advance(time.Minute)
	time.Sleep(50 * time.Millisecond)
	if n := r.op.total(); n != 1 {
		t.Errorf("%d ouvertures", n)
	}
	for _, p := range []string{"/dev/cu.inconnu", "/dev/tty.usbmodem101"} {
		if s := r.status(p); s.State != StateUnknown {
			t.Errorf("%s : %+v", p, s)
		}
	}
}

// Débranché : liaison fermée, port oublié ; rebranché : rouvert, seq 1.
func TestManagerUnplugReplug(t *testing.T) {
	r := newRig(t, "")
	d, _ := r.linked(pathA, "rond-1")
	r.m.Ports(nil)
	d.closed()
	eventually(t, "port oublié", func() bool { return len(r.m.Status()) == 0 })
	d, snap := r.linked(pathA, "rond-1")
	if snap.Seq != 1 {
		t.Errorf("seq %d", snap.Seq)
	}
	_ = d
	if n := r.op.count(pathA); n != 2 {
		t.Errorf("%d ouvertures", n)
	}
}

// Libérer : fermé, pas rouvert ; Reprendre : rouvert.
func TestManagerReleaseResume(t *testing.T) {
	r := newRig(t, "")
	d, _ := r.linked(pathA, "rond-1")
	if err := r.m.Resume("rond-1"); err == nil {
		t.Error("Resume d'un écran non libéré accepté")
	}
	if err := r.m.Release("rond-1"); err != nil {
		t.Fatal(err)
	}
	d.closed()
	if s := r.waitState(pathA, StateReleased); s.ID != "rond-1" {
		t.Errorf("état : %+v", s)
	}
	if err := r.m.Release("rond-1"); err == nil {
		t.Error("Release d'un écran déjà libéré accepté")
	}
	r.m.Ports([]usb.Port{round(pathA)})
	r.advance(time.Minute)
	time.Sleep(50 * time.Millisecond)
	if n := r.op.count(pathA); n != 1 {
		t.Fatalf("rouvert : %d", n)
	}
	if s := r.status(pathA); s.State != StateReleased {
		t.Errorf("état : %+v", s)
	}
	if err := r.m.Resume("rond-1"); err != nil {
		t.Fatal(err)
	}
	d = r.op.next(pathA)
	d.send(hello("rond-1", true))
	if snap := d.snapshot(); snap.Seq != 1 {
		t.Errorf("seq %d", snap.Seq)
	}
}

// Deux écrans à la fois, indépendants.
func TestManagerTwoDisplays(t *testing.T) {
	r := newRig(t, "")
	r.m.Ports([]usb.Port{round(pathA), round(pathB)})
	dA, dB := r.op.next(pathA), r.op.next(pathB)
	dA.send(hello("rond-a", true))
	dB.send(hello("rond-b", false))
	dA.snapshot()
	dB.snapshot()
	r.session("s1")
	if a, b := dA.snapshot(), dB.snapshot(); len(a.Sessions) != 1 || len(b.Sessions) != 1 {
		t.Errorf("sessions : %d, %d", len(a.Sessions), len(b.Sessions))
	}
	st := r.m.Status()
	if len(st) != 2 || st[0].ID != "rond-a" || st[1].ID != "rond-b" || st[0].State != StateLinked || st[1].State != StateLinked {
		t.Errorf("états : %+v", st)
	}
}

// Deux ports qui annoncent le même id : le second est refusé et fermé.
func TestManagerDuplicateID(t *testing.T) {
	r := newRig(t, "")
	dA, _ := r.linked(pathA, "rond-1")
	r.m.Ports([]usb.Port{round(pathA), round(pathB)})
	dB := r.op.next(pathB)
	dB.send(hello("rond-1", true))
	typ, line := dB.next()
	if typ != protocol.TypeError || !strings.Contains(string(line), "rond-1") {
		t.Fatalf("%s : %s", typ, line)
	}
	dB.closed()
	r.waitState(pathB, StateDuplicate)
	r.session("s1")
	if snap := dA.snapshot(); len(snap.Sessions) != 1 {
		t.Errorf("premier écran : %+v", snap)
	}
	r.advance(time.Minute)
	if n := r.op.count(pathB); n != 1 {
		t.Errorf("second rouvert : %d", n)
	}
}

// displays.enabled faux : liaisons fermées, rien ouvert ; vrai : rouvert.
func TestManagerDisabled(t *testing.T) {
	r := newRig(t, "")
	d, _ := r.linked(pathA, "rond-1")
	r.m.SetEnabled(false)
	d.closed()
	r.waitState(pathA, StateDisabled)
	r.m.Ports([]usb.Port{round(pathA), round(pathB)})
	r.advance(time.Minute)
	time.Sleep(50 * time.Millisecond)
	if n := r.op.total(); n != 1 {
		t.Fatalf("%d ouvertures", n)
	}
	r.m.SetEnabled(true)
	r.op.next(pathA)
	r.op.next(pathB)
}

// Désactivé avant tout relevé : aucun Open.
func TestManagerDisabledFromStart(t *testing.T) {
	r := newRig(t, "")
	r.m.SetEnabled(false)
	r.m.Ports([]usb.Port{round(pathA)})
	r.noOpen()
}

// afficheurs.json invalide : liaisons fermées, aucun Open ; corrigé :
// rouvert.
func TestManagerBrokenStore(t *testing.T) {
	r := newRig(t, "")
	d, _ := r.linked(pathA, "rond-1")
	if err := os.WriteFile(r.file, []byte(`{"ports_exclu":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r.m.Ports([]usb.Port{round(pathA), round(pathB)})
	d.closed()
	r.waitState(pathA, StateBroken)
	r.advance(time.Minute)
	r.m.Ports([]usb.Port{round(pathA), round(pathB)})
	time.Sleep(50 * time.Millisecond)
	if n := r.op.total(); n != 1 {
		t.Fatalf("%d ouvertures", n)
	}
	if !strings.Contains(r.log.String(), "aucun port ouvert") {
		t.Errorf("journal : %s", r.log)
	}
	if err := os.WriteFile(r.file, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r.m.Ports([]usb.Port{round(pathA), round(pathB)})
	r.op.next(pathA)
	r.op.next(pathB)
}

// afficheurs.json invalide dès le départ : rien n'est ouvert.
func TestManagerBrokenFromStart(t *testing.T) {
	r := newRig(t, `{"ecrans":`)
	r.m.Ports([]usb.Port{round(pathA)})
	r.waitState(pathA, StateBroken)
	r.noOpen()
}

// Une modification à la main est adoptée au relevé suivant : rubriques et
// nom réappliqués, exclusion qui ferme la liaison.
func TestManagerAdoptsHandEdit(t *testing.T) {
	r := newRig(t, "")
	r.session("s1")
	d, snap := r.linked(pathA, "rond-1")
	if len(snap.Sessions) != 1 {
		t.Fatalf("sessions : %+v", snap.Sessions)
	}
	r.edit(func(f *displays.File) {
		c := f.Cards["rond-1"]
		c.Name = "Rond du bureau"
		c.Sections[protocol.SectionSessions] = false
		f.Cards["rond-1"] = c
	})
	r.m.Ports([]usb.Port{round(pathA)})
	if snap := d.snapshot(); len(snap.Sessions) != 0 || snap.Seq != 2 {
		t.Errorf("après la modification : seq %d, %d sessions", snap.Seq, len(snap.Sessions))
	}
	eventually(t, "nom adopté", func() bool { return r.status(pathA).Name == "Rond du bureau" })
	r.edit(func(f *displays.File) { f.Excluded = append(f.Excluded, pathA) })
	r.m.Ports([]usb.Port{round(pathA)})
	d.closed()
	r.waitState(pathA, StateExcluded)
}

// Rubrique décochée depuis la page : l'instantané suivant ne l'a plus, la
// liaison continue (seq non remis à 1).
func TestManagerSettingsChange(t *testing.T) {
	r := newRig(t, "")
	r.session("s1")
	d, _ := r.linked(pathA, "rond-1")
	_, version := r.store.Snapshot()
	err := r.store.Update(version, "rond-1", func(c *displays.Card) { c.Sections[protocol.SectionSessions] = false })
	if err != nil {
		t.Fatal(err)
	}
	r.m.Settings("rond-1")
	if snap := d.snapshot(); len(snap.Sessions) != 0 || snap.Seq != 2 {
		t.Errorf("seq %d, %d sessions", snap.Seq, len(snap.Sessions))
	}
	r.m.Settings("inconnu") // sans effet
}

// Un hello dont l'id est encore tenu par une liaison en fermeture (même
// écran rebranché sur un autre port, carte figée rouverte) est ignoré : ni
// error ni blocage ; le hello suivant, l'ancienne liaison finie, relie.
func TestManagerClaimWhileClosing(t *testing.T) {
	r := newRig(t, "")
	old := &link{path: "/dev/cu.ancien", req: &end{}}
	r.m.mu.Lock()
	r.m.ids["rond-1"] = old
	r.m.mu.Unlock()
	r.m.Ports([]usb.Port{round(pathA)})
	d := r.op.next(pathA)
	d.send(hello("rond-1", true))
	d.silent(100 * time.Millisecond)
	if s := r.status(pathA); s.State != StateWaitHello {
		t.Fatalf("état : %+v", s)
	}
	r.m.mu.Lock()
	delete(r.m.ids, "rond-1") // l'ancienne liaison a fini
	r.m.mu.Unlock()
	d.send(hello("rond-1", true))
	if snap := d.snapshot(); snap.Seq != 1 {
		t.Errorf("seq %d", snap.Seq)
	}
	r.waitState(pathA, StateLinked)
}

// Un refus levé (displays.enabled faux puis vrai, afficheurs.json cassé puis
// corrigé) remontre l'état d'avant d'un port bloqué ou en attente — et donc
// son bouton dans la page (Réessayer, Reprendre) —, sans le rouvrir.
func TestManagerRefusalLiftedRestoresState(t *testing.T) {
	disable := func(r *rig) { r.m.SetEnabled(false) }
	enable := func(r *rig) { r.m.SetEnabled(true) }
	breakFile := func(r *rig) {
		if err := os.WriteFile(r.file, []byte(`{"ports_exclu":[]}`), 0o600); err != nil {
			r.t.Fatal(err)
		}
		r.m.Ports([]usb.Port{round(pathA)})
	}
	fixFile := func(r *rig) {
		if err := os.WriteFile(r.file, []byte(`{}`), 0o600); err != nil {
			r.t.Fatal(err)
		}
		r.m.Ports([]usb.Port{round(pathA)})
	}
	noHello := func(r *rig) string {
		r.m.Ports([]usb.Port{round(pathA)})
		d := r.op.next(pathA)
		r.advance(HelloTimeout)
		d.closed()
		r.waitState(pathA, StateNoHello)
		return StateNoHello
	}
	released := func(r *rig) string {
		d, _ := r.linked(pathA, "rond-1")
		if err := r.m.Release("rond-1"); err != nil {
			r.t.Fatal(err)
		}
		d.closed()
		r.waitState(pathA, StateReleased)
		return StateReleased
	}
	frozen := func(r *rig) string {
		r.m.Ports([]usb.Port{round(pathA)})
		d := r.op.nextIdle(pathA)
		d.send(hello("rond-1", true))
		return r.waitState(pathA, StateFrozen).State
	}
	for _, c := range []struct {
		name       string
		block      func(*rig) string
		off, on    func(*rig)
		refusal    string
		resumeOpen func(*rig)
	}{
		{"pas de hello, bascule", noHello, disable, enable, StateDisabled, func(r *rig) { r.m.Retry(pathA) }},
		{"pas de hello, fichier corrigé", noHello, breakFile, fixFile, StateBroken, func(r *rig) { r.m.Retry(pathA) }},
		{"libéré, bascule", released, disable, enable, StateDisabled, func(r *rig) { r.m.Resume("rond-1") }},
		{"libéré, fichier corrigé", released, breakFile, fixFile, StateBroken, func(r *rig) { r.m.Resume("rond-1") }},
		{"figé, bascule", frozen, disable, enable, StateDisabled, func(r *rig) { r.advance(RetryDelay) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, "")
			want := c.block(r)
			opened := r.op.count(pathA)
			c.off(r)
			r.waitState(pathA, c.refusal)
			c.on(r)
			if s := r.status(pathA); s.State != want {
				t.Fatalf("après la levée du refus : %q, attendu %q", s.State, want)
			}
			time.Sleep(50 * time.Millisecond)
			if n := r.op.count(pathA); n != opened {
				t.Fatalf("rouvert : %d ouvertures au lieu de %d", n, opened)
			}
			c.resumeOpen(r)
			r.op.nextIdle(pathA)
		})
	}
}

// Exclure à la main le jumeau /dev/tty.X d'un port exclut aussi /dev/cu.X.
func TestManagerExcludedTwin(t *testing.T) {
	r := newRig(t, `{"ports_exclus":["/dev/tty.usbmodem101"]}`)
	r.m.Ports([]usb.Port{round(pathA)})
	r.waitState(pathA, StateExcluded)
	r.noOpen()
}

// La page et l'icône sont prévenues quand l'état d'un port change (OnChange),
// sans attendre leur prochain rendu.
func TestManagerOnChange(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	count := func() int {
		mu.Lock()
		defer mu.Unlock()
		return calls
	}
	r := newRig(t, "", func(m *Manager) {
		m.OnChange = func() {
			mu.Lock()
			calls++
			mu.Unlock()
		}
	})
	r.m.Ports([]usb.Port{round(pathA)})
	d := r.op.next(pathA)
	eventually(t, "prévenu de l'attente du hello", func() bool { return count() >= 1 })
	before := count()
	d.send(hello("rond-1", true))
	d.snapshot()
	eventually(t, "prévenu de la liaison", func() bool { return count() > before })
	before = count()
	r.m.Release("rond-1")
	d.closed()
	eventually(t, "prévenu de la libération", func() bool { return count() > before })
	before = count()
	r.advance(time.Second) // rien ne change
	time.Sleep(50 * time.Millisecond)
	if n := count(); n != before {
		t.Errorf("prévenu sans changement : %d appels de plus", n-before)
	}
}

// Reload (relevé USB en erreur) relit afficheurs.json sans toucher aux ports :
// liaisons et blocages restent, une édition à la main est adoptée.
func TestManagerReload(t *testing.T) {
	r := newRig(t, "")
	dA, _ := r.linked(pathA, "rond-a")
	r.m.Ports([]usb.Port{round(pathA), round(pathB)})
	dB := r.op.next(pathB)
	dB.send(hello("rond-b", true))
	dB.snapshot()
	if err := r.m.Release("rond-b"); err != nil {
		t.Fatal(err)
	}
	dB.closed()
	r.waitState(pathB, StateReleased)
	r.m.Reload()
	r.advance(protocol.Heartbeat)
	dA.snapshot() // battement : la liaison continue
	if s := r.status(pathB); s.State != StateReleased {
		t.Errorf("blocage oublié : %+v", s)
	}
	if n := r.op.count(pathB); n != 1 {
		t.Errorf("libéré rouvert : %d ouvertures", n)
	}
	r.edit(func(f *displays.File) { f.Excluded = append(f.Excluded, pathA) })
	r.m.Reload()
	dA.closed()
	r.waitState(pathA, StateExcluded)
}

// Le pty d'un simulateur (internal/sims) est un candidat sans VID:PID ni
// /dev/cu.* ; exclu, il n'est jamais ouvert, comme un port USB.
func TestManagerSimulatorPort(t *testing.T) {
	const sim = "/dev/ttys042"
	r := newRig(t, "")
	r.m.Ports([]usb.Port{{Path: sim, Product: "simulateur sim-console", Sim: "sim-console"}})
	d := r.op.next(sim)
	d.send(hello("sim-console", true))
	if s := d.snapshot(); s.Seq != 1 {
		t.Fatalf("instantané : %+v", s)
	}
	r.waitState(sim, StateLinked)

	r2 := newRig(t, `{"ports_exclus":["`+sim+`"]}`)
	r2.m.Ports([]usb.Port{{Path: sim, Sim: "sim-console"}})
	r2.waitState(sim, StateExcluded)
	r2.noOpen()
}

// ReleasePort sur un écran relié : fermé, bloqué « libéré pour flasher »,
// pas rouvert ; ResumePort : rouvert.
func TestManagerReleasePortLinked(t *testing.T) {
	r := newRig(t, "")
	d, _ := r.linked(pathA, "rond-1")
	if err := r.m.ReleasePort(pathA); err != nil {
		t.Fatal(err)
	}
	d.closed()
	if s := r.waitState(pathA, StateReleased); s.Reason != ReasonFlash {
		t.Errorf("état : %+v", s)
	}
	r.m.Ports([]usb.Port{round(pathA)})
	r.advance(time.Minute)
	time.Sleep(50 * time.Millisecond)
	if n := r.op.count(pathA); n != 1 {
		t.Fatalf("rouvert pendant le flash : %d", n)
	}
	if err := r.m.ResumePort(pathA); err != nil {
		t.Fatal(err)
	}
	d = r.op.next(pathA)
	d.send(hello("rond-1", true))
	if snap := d.snapshot(); snap.Seq != 1 {
		t.Errorf("seq %d", snap.Seq)
	}
	r.waitState(pathA, StateLinked)
}

// ReleasePort sur un port ouvert qui attend encore son hello (firmware
// d'essai, carte qui démarre) : fermé et bloqué aussi.
func TestManagerReleasePortWaitingHello(t *testing.T) {
	r := newRig(t, "")
	r.m.Ports([]usb.Port{round(pathA)})
	d := r.op.next(pathA)
	r.waitState(pathA, StateWaitHello)
	if err := r.m.ReleasePort(pathA); err != nil {
		t.Fatal(err)
	}
	d.closed()
	r.waitState(pathA, StateReleased)
	r.advance(time.Minute)
	time.Sleep(50 * time.Millisecond)
	if n := r.op.count(pathA); n != 1 {
		t.Errorf("rouvert : %d", n)
	}
}

// /dev/tty.X désigne le même port que /dev/cu.X.
func TestManagerReleasePortTwin(t *testing.T) {
	r := newRig(t, "")
	d, _ := r.linked(pathA, "rond-1")
	if err := r.m.ReleasePort(strings.Replace(pathA, "/dev/cu.", "/dev/tty.", 1)); err != nil {
		t.Fatal(err)
	}
	d.closed()
	r.waitState(pathA, StateReleased)
}

func TestManagerReleasePortUnknown(t *testing.T) {
	r := newRig(t, "")
	err := r.m.ReleasePort("/dev/cu.inconnu")
	if !errors.Is(err, ErrUnknownPort) || !strings.Contains(err.Error(), "/dev/cu.inconnu") {
		t.Errorf("erreur : %v", err)
	}
	if err := r.m.ResumePort("/dev/cu.inconnu"); !errors.Is(err, ErrUnknownPort) {
		t.Errorf("reprise : %v", err)
	}
}

// ResumePort d'un port non libéré : refusé ; libéré puis rebranché pendant
// le flash : le rebranchement a levé le blocage, la reprise le dit.
func TestManagerResumePortNotReleased(t *testing.T) {
	r := newRig(t, "")
	d, _ := r.linked(pathA, "rond-1")
	if err := r.m.ResumePort(pathA); !errors.Is(err, ErrNotReleased) {
		t.Errorf("port relié : %v", err)
	}
	if err := r.m.ReleasePort(pathA); err != nil {
		t.Fatal(err)
	}
	d.closed()
	r.waitState(pathA, StateReleased)
	r.m.Ports(nil)
	r.m.Ports([]usb.Port{round(pathA)})
	d = r.op.next(pathA)
	if err := r.m.ResumePort(pathA); !errors.Is(err, ErrNotReleased) {
		t.Errorf("après rebranchement : %v", err)
	}
	d.send(hello("rond-1", true))
	r.waitState(pathA, StateLinked)
}

// Ouverture qui ne rend pas la main (pilote USB-série coincé, vu avec le
// CH340K du CrowPanel) : « ouverture du port », puis « ouverture bloquée »
// avec la consigne de rebrancher ; jamais « attente du hello » tant que le
// port n'est pas ouvert.
func TestManagerOpenStuck(t *testing.T) {
	r := newRig(t, "")
	hold := make(chan struct{})
	r.op.mu.Lock()
	r.op.hold = map[string]chan struct{}{pathA: hold}
	r.op.mu.Unlock()
	r.m.Ports([]usb.Port{round(pathA)})
	r.waitState(pathA, StateOpening)
	r.advance(OpenStuckAfter - time.Second)
	if s := r.status(pathA); s.State != StateOpening {
		t.Errorf("trop tôt : %+v", s)
	}
	r.advance(2 * time.Second)
	if s := r.waitState(pathA, StateOpenStuck); !strings.Contains(s.Reason, "rebrancher") {
		t.Errorf("raison : %+v", s)
	}
	close(hold)
	d := r.op.next(pathA)
	r.waitState(pathA, StateWaitHello)
	d.send(hello("rond-1", true))
	r.waitState(pathA, StateLinked)
}

// Reprise demandée pendant que la liaison libérée se ferme encore (drain du
// port, jusqu'à 2 s ; ./dev.sh flash reprend dès qu'esptool échoue) : la
// fin de la liaison ne doit pas rebloquer le port.
func TestManagerResumePortWhileClosing(t *testing.T) {
	r := newRig(t, "")
	slow := make(chan struct{})
	r.op.mu.Lock()
	r.op.slow = map[string]chan struct{}{pathA: slow}
	r.op.mu.Unlock()
	r.linked(pathA, "rond-1")
	if err := r.m.ReleasePort(pathA); err != nil {
		t.Fatal(err)
	}
	if err := r.m.ResumePort(pathA); err != nil {
		t.Fatal(err)
	}
	r.op.mu.Lock()
	delete(r.op.slow, pathA)
	r.op.mu.Unlock()
	close(slow)
	d := r.op.next(pathA)
	d.send(hello("rond-1", true))
	r.waitState(pathA, StateLinked)
}

// Firmware attendu (F45) : un écran qui annonce un autre firmware que celui
// compilé sur ce poste pour son modèle est signalé (état, journal), relu à
// chaque Status ; jamais pour un simulateur, jamais sans attendu.
func TestManagerExpectedFirmware(t *testing.T) {
	var mu sync.Mutex
	expected := map[string]string{"round-s3": "2.0.0"}
	r := newRig(t, "", func(m *Manager) {
		m.Expected = func(model string) string {
			mu.Lock()
			defer mu.Unlock()
			return expected[model]
		}
	})
	r.linked(pathA, "rond-1") // hello : firmware 1.0.0
	if s := r.status(pathA); s.Expected != "2.0.0" {
		t.Errorf("écart non signalé : %+v", s)
	}
	if !strings.Contains(r.log.String(), "tourne le firmware 1.0.0, celui compilé sur ce poste est 2.0.0 (./dev.sh flash round-s3)") {
		t.Errorf("journal : %s", r.log)
	}
	mu.Lock()
	expected["round-s3"] = "1.0.0" // carte reflashée ailleurs : d'accord
	mu.Unlock()
	if s := r.status(pathA); s.Expected != "" {
		t.Errorf("accord signalé comme écart : %+v", s)
	}
	mu.Lock()
	expected["round-s3"] = "2.0.0"
	mu.Unlock()

	const sim = "/dev/ttys042"
	r.m.Ports([]usb.Port{round(pathA), {Path: sim, Sim: "sim-round-s3", SimFile: "/tmp/sim-round-s3.pty"}})
	d := r.op.next(sim)
	d.send(hello("sim-round-s3", true))
	d.snapshot()
	r.waitState(sim, StateLinked)
	if s := r.status(sim); s.Expected != "" {
		t.Errorf("simulateur comparé : %+v", s)
	}
	if strings.Count(r.log.String(), "attention :") != 1 {
		t.Errorf("attention en trop (simulateur ?) : %s", r.log)
	}

	r2 := newRig(t, "") // sans Expected : aucune comparaison
	r2.linked(pathA, "rond-2")
	if s := r2.status(pathA); s.Expected != "" || strings.Contains(r2.log.String(), "attention") {
		t.Errorf("comparaison sans attendu : %+v", s)
	}
}
