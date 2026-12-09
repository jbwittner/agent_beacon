package core_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

func notices(c *core.Core) []core.Notification { return c.Snapshot().Notifications }

// kinds : sortes de la file, dans l'ordre ; « ! » devant une acquittée.
func kinds(c *core.Core) []string {
	var out []string
	for _, n := range notices(c) {
		k := string(n.Kind)
		if n.Dismissed {
			k = "!" + k
		}
		out = append(out, k)
	}
	return out
}

// Fins de tour : chaque suite d'états d'une session, et la notification de
// fin qu'elle laisse.
func TestEndNotices(t *testing.T) {
	R, W, D, F := core.Running, core.Waiting, core.Done, core.Failed
	for _, c := range []struct {
		name       string
		states     []core.State
		autonomous bool
		want       string // sorte de la fin ; vide : aucune
	}{
		{"tour terminé", []core.State{R, D}, false, "done"},
		{"tour en échec", []core.State{R, F}, false, "failed"},
		{"vue au repos la première fois", []core.State{D}, false, ""},
		{"vue en échec la première fois", []core.State{F}, false, ""},
		{"après une attente (refus, interruption)", []core.State{R, W, D}, false, ""},
		{"attente répondue, puis fin", []core.State{R, W, R, D}, false, "done"},
		{"reprise : levée", []core.State{R, D, R}, false, ""},
		{"reprise par une attente : levée", []core.State{R, D, W}, false, ""},
		{"nouvelle fin : remplace", []core.State{R, D, R, F}, false, "failed"},
		{"repos republié : gardée", []core.State{R, D, D}, false, "done"},
		{"autonome terminé : rien", []core.State{R, D}, true, ""},
		{"autonome en échec : notifié", []core.State{R, F}, true, "failed"},
		{"de l'échec au repos : gardée", []core.State{R, F, D}, false, "failed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := start(t, canReply)
			for _, st := range c.states {
				if err := r.src.Sink().Session(core.Session{ID: "s1", State: st, Autonomous: c.autonomous}); err != nil {
					t.Fatal(err)
				}
			}
			got := ""
			ns := notices(r.core)
			if len(ns) > 1 {
				t.Fatalf("%d notifications : %+v", len(ns), ns)
			}
			if len(ns) == 1 {
				got = string(ns[0].Kind)
				if ns[0].SessionID != "essai/s1" || ns[0].RequestID != "" || ns[0].Source != "essai" {
					t.Errorf("notification : %+v", ns[0])
				}
			}
			if got != c.want {
				t.Errorf("fin %q, attendu %q", got, c.want)
			}
		})
	}
}

// Demandes : une notification chacune, du même identifiant, qui part avec
// elle ; acquittée, la demande reste ouverte et décidable.
func TestRequestNotices(t *testing.T) {
	r := start(t, canReply)
	r.open(t, core.Permission)
	ns := notices(r.core)
	if len(ns) != 1 || ns[0].ID != "essai/r1" || ns[0].RequestID != "essai/r1" || ns[0].Kind != core.NoticePermission || !ns[0].Since.Equal(t0) {
		t.Fatalf("file : %+v", ns)
	}
	if err := r.core.Dismiss("essai/r1"); err != nil {
		t.Fatal(err)
	}
	if err := r.core.Dismiss("essai/r1"); err != nil {
		t.Errorf("second acquittement : %v", err)
	}
	if got := kinds(r.core); !slices.Equal(got, []string{"!permission"}) {
		t.Errorf("file : %v", got)
	}
	if got := requestIDs(r.core); len(got) != 1 {
		t.Fatalf("demande retirée par l'acquittement : %v", got)
	}
	noAllow(t, r.src)
	if err := r.core.Decide(t.Context(), allow("essai/r1")); err != nil {
		t.Fatalf("décision après acquittement : %v", err)
	}
	if got := kinds(r.core); len(got) != 0 {
		t.Errorf("notification restée après la décision : %v", got)
	}
}

func TestRequestNoticeLeavesWithRequest(t *testing.T) {
	for name, close := range map[string]func(*rig){
		"retirée par la source": func(r *rig) { r.src.Sink().RequestClosed("r1") },
		"session fermée":        func(r *rig) { r.src.Sink().SessionClosed("s1") },
		"délai":                 func(r *rig) { r.clock.Add(5 * time.Minute); r.core.ExpireDue() },
	} {
		t.Run(name, func(t *testing.T) {
			r := start(t, canReply)
			r.open(t, core.Question)
			if got := kinds(r.core); !slices.Equal(got, []string{"question"}) {
				t.Fatalf("file : %v", got)
			}
			close(r)
			if got := kinds(r.core); len(got) != 0 {
				t.Errorf("file : %v", got)
			}
		})
	}
}

// Priorité : permission > question > échec > terminé, puis la plus
// ancienne.
func TestNoticeOrder(t *testing.T) {
	r := start(t, canReply)
	sink := r.src.Sink()
	session := func(id string, st core.State) {
		t.Helper()
		if err := sink.Session(core.Session{ID: id, State: st}); err != nil {
			t.Fatal(err)
		}
	}
	session("a", core.Running)
	session("a", core.Done) // terminé, t0
	r.clock.Add(time.Minute)
	session("b", core.Running)
	session("b", core.Failed) // échec, t0+1
	session("c", core.Running)
	sink.Request(core.Request{ID: "q", SessionID: "c", Kind: core.Question, Text: "?"}) // question, t0+1
	r.clock.Add(time.Minute)
	session("d", core.Running)
	sink.Request(core.Request{ID: "p2", SessionID: "d", Kind: core.Permission, Text: "ls"}) // permission, t0+2
	session("e", core.Running)
	r.clock.Add(-2 * time.Minute)
	sink.Request(core.Request{ID: "p1", SessionID: "e", Kind: core.Permission, Text: "ls"}) // permission, t0
	var ids []string
	for _, n := range notices(r.core) {
		ids = append(ids, n.ID)
	}
	if len(ids) != 5 || ids[0] != "essai/p1" || ids[1] != "essai/p2" || ids[2] != "essai/q" ||
		notices(r.core)[3].Kind != core.NoticeFailed || notices(r.core)[4].Kind != core.NoticeDone {
		t.Errorf("ordre : %v", ids)
	}
	// Numéros tous différents et croissants dans l'ordre d'apparition.
	seqs := map[uint64]bool{}
	for _, n := range notices(r.core) {
		if seqs[n.Seq] || n.Seq < uint64(t0.Unix()) {
			t.Errorf("numéro %d", n.Seq)
		}
		seqs[n.Seq] = true
	}
}

func TestEndNoticeLifted(t *testing.T) {
	for name, c := range map[string]struct {
		lift func(*rig) error
	}{
		"acquittée":      {func(r *rig) error { return r.core.Dismiss(notices(r.core)[0].ID) }},
		"session fermée": {func(r *rig) error { r.src.Sink().SessionClosed("s1"); return nil }},
		"12 h":           {func(r *rig) error { r.clock.Add(core.EndKeep); r.core.ExpireDue(); return nil }},
		"source arrêtée": {func(r *rig) error { r.src.Crash(errors.New("panne")); return nil }},
	} {
		t.Run(name, func(t *testing.T) {
			r := start(t, canReply)
			r.src.Sink().Session(core.Session{ID: "s1", State: core.Running})
			r.src.Sink().Session(core.Session{ID: "s1", State: core.Done})
			if got := kinds(r.core); !slices.Equal(got, []string{"done"}) {
				t.Fatalf("file : %v", got)
			}
			if err := c.lift(r); err != nil {
				t.Fatal(err)
			}
			eventually(t, "fin levée", func() bool { return len(notices(r.core)) == 0 })
		})
	}
}

func TestEndNoticeKeptBefore12h(t *testing.T) {
	r := start(t, canReply)
	r.src.Sink().Session(core.Session{ID: "s1", State: core.Running})
	r.src.Sink().Session(core.Session{ID: "s1", State: core.Done})
	r.clock.Add(core.EndKeep - time.Second)
	r.core.ExpireDue()
	if len(notices(r.core)) != 1 {
		t.Error("fin oubliée avant 12 h")
	}
}

func TestDismissUnknown(t *testing.T) {
	r := start(t, canReply)
	if err := r.core.Dismiss("essai/rien"); !errors.Is(err, core.ErrUnknownNotice) {
		t.Errorf("erreur %v", err)
	}
}

// Sortes désactivées : rien dans la file, mais les demandes restent
// ouvertes et décidables.
func TestDisabledKinds(t *testing.T) {
	r := startWith(t, canReply, core.Options{Disabled: map[core.NoticeKind]bool{core.NoticePermission: true, core.NoticeDone: true}})
	r.open(t, core.Permission)
	r.src.Sink().Session(core.Session{ID: "s2", State: core.Running})
	r.src.Sink().Session(core.Session{ID: "s2", State: core.Done})
	r.src.Sink().Session(core.Session{ID: "s3", State: core.Running})
	r.src.Sink().Session(core.Session{ID: "s3", State: core.Failed})
	if got := kinds(r.core); !slices.Equal(got, []string{"failed"}) {
		t.Errorf("file : %v", got)
	}
	if len(requestIDs(r.core)) != 1 {
		t.Fatal("demande absente")
	}
	if err := r.core.Decide(t.Context(), allow("essai/r1")); err != nil {
		t.Errorf("décision : %v", err)
	}
}

func TestNoticeKindRank(t *testing.T) {
	for i, k := range core.NoticeKinds {
		if k.Rank() != i || !k.Valid() {
			t.Errorf("%s : rang %d", k, k.Rank())
		}
	}
	if core.NoticeKind("autre").Valid() {
		t.Error("sorte inconnue valide")
	}
}

// Tour interrompu (par l'utilisateur, arrêt de l'outil) : au repos, sans
// notification de fin ; le tour suivant, fini normalement, est notifié.
func TestInterruptedNoEnd(t *testing.T) {
	r := start(t, canReply)
	sink := r.src.Sink()
	sink.Session(core.Session{ID: "s1", State: core.Running})
	sink.Session(core.Session{ID: "s1", State: core.Done, Interrupted: true})
	if ns := notices(r.core); len(ns) != 0 {
		t.Fatalf("interrompu : %+v", ns)
	}
	sink.Session(core.Session{ID: "s1", State: core.Running})
	sink.Session(core.Session{ID: "s1", State: core.Done})
	if ns := notices(r.core); len(ns) != 1 || ns[0].Kind != core.NoticeDone {
		t.Fatalf("tour suivant : %+v", ns)
	}
}
