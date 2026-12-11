package link

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/displays"
	"github.com/jbwittner/agent_beacon/server/internal/protocol"
	"github.com/jbwittner/agent_beacon/server/internal/usb"
)

// details : un Manager.Detail factice. answer rend le détail d'un appel ;
// nil : prompt « p » ; block : chaque appel attend sa fermeture (ou ctx).
type details struct {
	mu     sync.Mutex
	calls  int
	answer func(id string, n int) (core.SessionDetail, error)
	block  chan struct{}
}

func (f *details) detail(ctx context.Context, id string) (core.SessionDetail, error) {
	f.mu.Lock()
	f.calls++
	n, answer, block := f.calls, f.answer, f.block
	f.mu.Unlock()
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return core.SessionDetail{}, ctx.Err()
		}
	}
	if answer != nil {
		return answer(id, n)
	}
	return core.SessionDetail{Prompt: "p"}, nil
}

func (f *details) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// helloFocus : un hello qui annonce session_focus.
func helloFocus(id string) string {
	return fmt.Sprintf(`{"type":"hello","protocol":1,"id":%q,"model":"crowpanel-p4","firmware":"1.0.0","can_reply":true,"sounds":true,"sections":["quotas","agents","notifications","requests","sessions","session_focus"]}`, id)
}

func focusLine(id string) string { return fmt.Sprintf(`{"type":"focus","session_id":%q}`, id) }

// focusRig : un écran relié qui annonce session_focus, session s1 publiée.
func focusRig(t *testing.T, f *details) (*rig, *display) {
	t.Helper()
	r := newRig(t, "", func(m *Manager) { m.Detail = f.detail })
	r.session("s1")
	r.m.Ports([]usb.Port{round(pathA)})
	d := r.op.next(pathA)
	d.send(helloFocus("ecran"))
	d.snapshot()
	r.waitState(pathA, StateLinked)
	return r, d
}

// focusOf : le prochain instantané, avec son focus.
func focusOf(t *testing.T, d *display) *protocol.Focus {
	t.Helper()
	return d.snapshot().Focus
}

func TestFocusIgnoredBeforeHello(t *testing.T) {
	f := &details{}
	r := newRig(t, "", func(m *Manager) { m.Detail = f.detail })
	r.session("s1")
	r.m.Ports([]usb.Port{round(pathA)})
	d := r.op.next(pathA)
	d.send(focusLine("essai/s1"))
	d.send(helloFocus("ecran"))
	if snap := d.snapshot(); snap.Focus != nil {
		t.Errorf("focus avant le hello gardé : %+v", snap.Focus)
	}
	if f.count() != 0 {
		t.Errorf("%d appels à Detail", f.count())
	}
}

func TestFocusIgnoredWithoutSection(t *testing.T) {
	f := &details{}
	r := newRig(t, "", func(m *Manager) { m.Detail = f.detail })
	r.session("s1")
	d, _ := r.linked(pathA, "ecran") // hello sans session_focus
	d.send(focusLine("essai/s1"))
	d.silent(300 * time.Millisecond)
	if f.count() != 0 {
		t.Errorf("%d appels à Detail", f.count())
	}
}

func TestFocusLoadingThenDetail(t *testing.T) {
	f := &details{}
	_, d := focusRig(t, f)
	d.send(focusLine("essai/s1"))
	if fo := focusOf(t, d); fo == nil || fo.Available || fo.Reason != "chargement…" {
		t.Fatalf("premier instantané : %+v", fo)
	}
	if fo := focusOf(t, d); fo == nil || !fo.Available || fo.Prompt != "p" || fo.SessionID != "essai/s1" {
		t.Fatalf("détail : %+v", fo)
	}
}

// Detail bloqué : la liaison continue d'envoyer à chaque changement.
func TestFocusSlowDetail(t *testing.T) {
	f := &details{block: make(chan struct{})}
	defer close(f.block)
	r, d := focusRig(t, f)
	d.send(focusLine("essai/s1"))
	focusOf(t, d) // chargement
	start := time.Now()
	r.session("s2")
	snap := d.snapshot()
	if time.Since(start) > time.Second || len(snap.Sessions) != 2 {
		t.Errorf("instantané après %v, %d sessions", time.Since(start), len(snap.Sessions))
	}
	if snap.Focus == nil || snap.Focus.Reason != "chargement…" {
		t.Errorf("focus pendant l'attente : %+v", snap.Focus)
	}
}

// Focus A puis B pendant le calcul de A : le détail de A n'apparaît jamais.
func TestFocusStaleResult(t *testing.T) {
	releaseA := make(chan struct{})
	f := &details{answer: func(id string, n int) (core.SessionDetail, error) {
		if id == "essai/s1" {
			<-releaseA
			return core.SessionDetail{Prompt: "A"}, nil
		}
		return core.SessionDetail{Prompt: "B"}, nil
	}}
	r, d := focusRig(t, f)
	r.session("s2")
	d.snapshot()
	d.send(focusLine("essai/s1"))
	focusOf(t, d) // chargement de A
	d.send(focusLine("essai/s2"))
	if fo := focusOf(t, d); fo == nil || fo.SessionID != "essai/s2" || fo.Reason != "chargement…" {
		t.Fatalf("focus B : %+v", fo)
	}
	close(releaseA)
	for {
		fo := focusOf(t, d)
		if fo != nil && fo.Prompt == "A" {
			t.Fatal("détail de A envoyé après le focus sur B")
		}
		if fo != nil && fo.Prompt == "B" {
			return
		}
	}
}

// Détail qui change à chaque appel : au plus un instantané dû au détail par
// FocusEvery ; identique : aucun.
func TestFocusRateLimit(t *testing.T) {
	changing := true
	var mu sync.Mutex
	f := &details{answer: func(id string, n int) (core.SessionDetail, error) {
		mu.Lock()
		defer mu.Unlock()
		if !changing {
			return core.SessionDetail{Prompt: "fixe"}, nil
		}
		return core.SessionDetail{Prompt: fmt.Sprint("appel ", n)}, nil
	}}
	r, d := focusRig(t, f)
	d.send(focusLine("essai/s1"))
	focusOf(t, d) // chargement
	if fo := focusOf(t, d); fo == nil || !strings.HasPrefix(fo.Prompt, "appel") {
		t.Fatalf("premier détail : %+v", fo)
	}
	r.advance(time.Second)
	d.silent(200 * time.Millisecond)
	r.advance(time.Second)
	if fo := focusOf(t, d); fo == nil || !strings.HasPrefix(fo.Prompt, "appel") {
		t.Fatalf("détail suivant : %+v", fo)
	}
	mu.Lock()
	changing = false
	mu.Unlock()
	r.advance(FocusEvery)
	focusOf(t, d) // « fixe », différent du précédent
	r.advance(FocusEvery)
	d.silent(200 * time.Millisecond)
	r.advance(FocusEvery)
	d.silent(200 * time.Millisecond)
}

func TestFocusClosedSession(t *testing.T) {
	f := &details{answer: func(string, int) (core.SessionDetail, error) {
		return core.SessionDetail{}, fmt.Errorf("%w : essai/s1", core.ErrUnknownSession)
	}}
	_, d := focusRig(t, f)
	d.send(focusLine("essai/s1"))
	focusOf(t, d)
	if fo := focusOf(t, d); fo == nil || fo.Available || fo.Reason != "session fermée" {
		t.Errorf("session fermée : %+v", fo)
	}
}

func TestFocusClose(t *testing.T) {
	_, d := focusRig(t, &details{})
	d.send(focusLine("essai/s1"))
	focusOf(t, d)
	focusOf(t, d)
	d.send(focusLine(""))
	if fo := focusOf(t, d); fo != nil {
		t.Errorf("focus après fermeture : %+v", fo)
	}
}

func TestFocusClearedByHello(t *testing.T) {
	_, d := focusRig(t, &details{})
	d.send(focusLine("essai/s1"))
	focusOf(t, d)
	focusOf(t, d)
	d.send(helloFocus("ecran"))
	snap := d.snapshot()
	if snap.Focus != nil || snap.Seq != 1 {
		t.Errorf("après hello : seq %d, focus %+v", snap.Seq, snap.Focus)
	}
}

// Rubrique décochée pendant qu'un détail est ouvert : le focus est oublié,
// plus aucun détail n'est demandé.
func TestFocusSectionUnticked(t *testing.T) {
	f := &details{}
	r, d := focusRig(t, f)
	d.send(focusLine("essai/s1"))
	focusOf(t, d)
	focusOf(t, d)
	_, version := r.store.Snapshot()
	if err := r.store.Update(version, "ecran", func(c *displays.Card) { c.Sections[protocol.SectionSessionFocus] = false }); err != nil {
		t.Fatal(err)
	}
	r.m.Settings("ecran")
	if fo := focusOf(t, d); fo != nil {
		t.Errorf("focus après décochage : %+v", fo)
	}
	before := f.count()
	r.advance(FocusEvery)
	r.advance(FocusEvery)
	r.session("s2") // changement du cœur
	d.snapshot()
	if n := f.count(); n != before {
		t.Errorf("%d appels à Detail après décochage", n-before)
	}
}

// Un focus vide est toujours accepté, même rubrique décochée.
func TestFocusCloseWithoutSection(t *testing.T) {
	f := &details{}
	r := newRig(t, "", func(m *Manager) { m.Detail = f.detail })
	r.session("s1")
	d, _ := r.linked(pathA, "ecran")
	d.send(focusLine(""))
	d.silent(300 * time.Millisecond)
	if f.count() != 0 {
		t.Errorf("%d appels à Detail", f.count())
	}
}

// Nouveau focus peu après le détail du précédent : son détail part tout de
// suite, sans attendre FocusEvery.
func TestFocusSwitchImmediate(t *testing.T) {
	f := &details{answer: func(id string, n int) (core.SessionDetail, error) { return core.SessionDetail{Prompt: id}, nil }}
	r, d := focusRig(t, f)
	r.session("s2")
	d.snapshot()
	d.send(focusLine("essai/s1"))
	focusOf(t, d)
	if fo := focusOf(t, d); fo == nil || fo.Prompt != "essai/s1" {
		t.Fatalf("détail de s1 : %+v", fo)
	}
	d.send(focusLine("essai/s2"))
	focusOf(t, d) // chargement
	if fo := focusOf(t, d); fo == nil || fo.Prompt != "essai/s2" {
		t.Errorf("détail de s2 : %+v", fo)
	}
}

// Un instantané parti pour une autre raison porte déjà le dernier détail :
// pas d'instantané redondant ensuite.
func TestFocusNoRedundantSnapshot(t *testing.T) {
	f := &details{answer: func(id string, n int) (core.SessionDetail, error) {
		if n == 1 {
			return core.SessionDetail{Prompt: "v1"}, nil
		}
		return core.SessionDetail{Prompt: "v2"}, nil
	}}
	r, d := focusRig(t, f)
	d.send(focusLine("essai/s1"))
	focusOf(t, d) // chargement
	if fo := focusOf(t, d); fo == nil || fo.Prompt != "v1" {
		t.Fatalf("v1 : %+v", fo)
	}
	r.session("s2") // instantané + nouveau calcul (v2, retenu sans partir : moins de 2 s)
	d.snapshot()
	eventually(t, "v2 calculé", func() bool { return f.count() >= 2 })
	time.Sleep(50 * time.Millisecond)
	r.session("s3") // cet instantané porte v2
	if fo := focusOf(t, d); fo == nil || fo.Prompt != "v2" {
		t.Fatalf("instantané du changement : %+v", fo)
	}
	eventually(t, "calcul suivant", func() bool { return f.count() >= 3 })
	time.Sleep(50 * time.Millisecond)
	r.advance(FocusEvery)
	d.silent(300 * time.Millisecond)
}

// Décision en cours : un détail qui change n'envoie rien avant le result.
func TestFocusWaitsForResult(t *testing.T) {
	f := &details{answer: func(id string, n int) (core.SessionDetail, error) {
		return core.SessionDetail{Prompt: fmt.Sprint("appel ", n)}, nil
	}}
	r, d := focusRig(t, f)
	r.request("r1", core.Permission)
	d.snapshot()
	d.send(focusLine("essai/s1"))
	focusOf(t, d)
	focusOf(t, d)
	release := r.src.Hold()
	d.send(`{"type":"decision","request_id":"essai/r1","answer":"allow_once"}`)
	<-r.src.Entered()
	before := f.count()
	r.advance(FocusEvery) // nouveau calcul, détail changé
	eventually(t, "détail recalculé", func() bool { return f.count() > before })
	d.silent(300 * time.Millisecond)
	release()
	if typ, line := d.next(); typ != protocol.TypeResult {
		t.Errorf("%s avant le result : %s", typ, line)
	}
}
