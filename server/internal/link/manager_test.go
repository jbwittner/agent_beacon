package link

import (
	"encoding/json"
	"os"
	"strings"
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
