package core_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/sources/fake"
)

var t0 = time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

// clock : heure réglée par le test.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type rig struct {
	core  *core.Core
	src   *fake.Source
	clock *clock
	stop  context.CancelFunc
	done  chan struct{}
}

var canReply = core.Capabilities{ReplyPermission: true}

// start lance un cœur avec une source factice « essai ».
func start(t *testing.T, caps core.Capabilities) *rig {
	t.Helper()
	return startWith(t, caps, core.Options{})
}

// startWith : comme start, avec des options (délai, horloge et relance
// fixés par le test).
func startWith(t *testing.T, caps core.Capabilities, opts core.Options) *rig {
	t.Helper()
	clk := &clock{t: t0}
	opts.Timeout, opts.RestartDelay, opts.Now = 5*time.Minute, 10*time.Millisecond, clk.Now
	c := core.New(opts)
	src := fake.New("essai", caps)
	if err := c.Add(src); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		c.Run(ctx)
		close(done)
	}()
	r := &rig{core: c, src: src, clock: clk, stop: cancel, done: done}
	t.Cleanup(r.shutdown)
	if !src.WaitStarted(2 * time.Second) {
		t.Fatal("source jamais lancée")
	}
	return r
}

func (r *rig) shutdown() {
	r.stop()
	<-r.done
}

// open publie la session s1 et la demande r1 de la sorte donnée.
func (r *rig) open(t *testing.T, kind core.Kind) {
	t.Helper()
	sink := r.src.Sink()
	if err := sink.Session(core.Session{ID: "s1", Tool: "outil", Project: "projet", State: core.Running}); err != nil {
		t.Fatal(err)
	}
	if err := sink.Request(core.Request{ID: "r1", SessionID: "s1", Kind: kind, Text: "rm -rf build"}); err != nil {
		t.Fatal(err)
	}
}

func allow(id string) core.Decision {
	return core.Decision{RequestID: id, Answer: core.AllowOnce, From: "test"}
}

func requestIDs(c *core.Core) []string {
	var ids []string
	for _, r := range c.Snapshot().Requests {
		ids = append(ids, r.ID)
	}
	return ids
}

// eventually attend que cond soit vrai.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("jamais arrivé : %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// noAllow : aucune autorisation n'a atteint la source.
func noAllow(t *testing.T, src *fake.Source) {
	t.Helper()
	for _, call := range src.Decided() {
		if call.Answer == core.AllowOnce {
			t.Fatalf("autorisation exécutée : %+v", call)
		}
	}
}

func TestEndToEndAllow(t *testing.T) {
	r := start(t, canReply)
	r.open(t, core.Permission)

	snap := r.core.Snapshot()
	if len(snap.Sessions) != 1 || snap.Sessions[0].ID != "essai/s1" || snap.Sessions[0].Source != "essai" {
		t.Fatalf("sessions : %+v", snap.Sessions)
	}
	if !snap.Sessions[0].Started.Equal(t0) || !snap.Sessions[0].Updated.Equal(t0) {
		t.Errorf("horodatages : %+v", snap.Sessions[0])
	}
	if len(snap.Requests) != 1 {
		t.Fatalf("demandes : %+v", snap.Requests)
	}
	req := snap.Requests[0]
	if req.ID != "essai/r1" || req.SessionID != "essai/s1" || !req.Decidable() {
		t.Errorf("demande : %+v", req)
	}
	if !req.Created.Equal(t0) || !req.Deadline.Equal(t0.Add(5*time.Minute)) {
		t.Errorf("délai : %+v", req)
	}

	if err := r.core.Decide(context.Background(), allow("essai/r1")); err != nil {
		t.Fatal(err)
	}
	want := []fake.Call{{RequestID: "r1", Answer: core.AllowOnce}}
	if got := r.src.Decided(); len(got) != 1 || got[0] != want[0] {
		t.Errorf("décisions : %+v", got)
	}
	if ids := requestIDs(r.core); len(ids) != 0 {
		t.Errorf("demande restée : %v", ids)
	}
	if len(r.core.Snapshot().Sessions) != 1 {
		t.Error("la session a disparu avec la demande")
	}

	r.src.Sink().SessionClosed("s1")
	if n := len(r.core.Snapshot().Sessions); n != 0 {
		t.Errorf("session fermée restée : %d", n)
	}
}

func TestDenyWithMessage(t *testing.T) {
	r := start(t, canReply)
	r.open(t, core.Permission)
	d := core.Decision{RequestID: "essai/r1", Answer: core.Deny, Message: "pas dans ce dossier", From: "interface"}
	if err := r.core.Decide(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	got := r.src.Decided()
	if len(got) != 1 || got[0] != (fake.Call{RequestID: "r1", Answer: core.Deny, Message: "pas dans ce dossier"}) {
		t.Errorf("décisions : %+v", got)
	}
}

func TestBadDecisionsRefused(t *testing.T) {
	r := start(t, canReply)
	r.open(t, core.Permission)
	for _, d := range []core.Decision{
		{RequestID: "essai/r1", From: "test"},                                        // réponse absente
		{RequestID: "essai/r1", Answer: "allow_always", From: "test"},                // n'existe pas
		{RequestID: "essai/r1", Answer: "allow", From: "test"},                       // n'existe pas
		{RequestID: "essai/r1", Answer: core.AllowOnce, Message: "ok", From: "test"}, // message avec autorisation
		{RequestID: "essai/r1", Answer: core.Deny, Message: strings.Repeat("é", core.MaxMessage+1), From: "test"},
		{RequestID: "essai/r1", Answer: core.AllowOnce}, // origine absente
	} {
		if err := r.core.Decide(context.Background(), d); !errors.Is(err, core.ErrBadAnswer) {
			t.Errorf("%+v : %v", d, err)
		}
	}
	if len(r.src.Decided()) != 0 {
		t.Errorf("décision exécutée : %+v", r.src.Decided())
	}
	if ids := requestIDs(r.core); len(ids) != 1 || r.core.Snapshot().Requests[0].Deciding {
		t.Errorf("demande touchée : %+v", r.core.Snapshot().Requests)
	}
	// Message de longueur maximale : accepté.
	d := core.Decision{RequestID: "essai/r1", Answer: core.Deny, Message: strings.Repeat("é", core.MaxMessage), From: "test"}
	if err := r.core.Decide(context.Background(), d); err != nil {
		t.Error(err)
	}
}

func TestQuestionNeverDecided(t *testing.T) {
	r := start(t, canReply)
	r.open(t, core.Question)
	req := r.core.Snapshot().Requests[0]
	if req.Decidable() || len(req.Answers) != 0 {
		t.Errorf("question décidable : %+v", req)
	}
	for _, a := range []core.Answer{core.AllowOnce, core.Deny} {
		d := core.Decision{RequestID: "essai/r1", Answer: a, From: "test"}
		if err := r.core.Decide(context.Background(), d); !errors.Is(err, core.ErrNotDecidable) {
			t.Errorf("%s : %v", a, err)
		}
	}
	if len(r.src.Decided()) != 0 {
		t.Error("question décidée")
	}
}

func TestSourceWithoutReplyCapability(t *testing.T) {
	r := start(t, core.Capabilities{})
	r.open(t, core.Permission)
	if r.core.Snapshot().Requests[0].Decidable() {
		t.Error("permission décidable sans la capacité")
	}
	if err := r.core.Decide(context.Background(), allow("essai/r1")); !errors.Is(err, core.ErrNotDecidable) {
		t.Errorf("décision acceptée : %v", err)
	}
}

func TestUnknownRequest(t *testing.T) {
	r := start(t, canReply)
	r.open(t, core.Permission)
	for _, id := range []string{"essai/r2", "r1", "autre/r1", ""} {
		if err := r.core.Decide(context.Background(), allow(id)); !errors.Is(err, core.ErrUnknownRequest) {
			t.Errorf("%q : %v", id, err)
		}
	}
}

func TestFirstDecisionWins(t *testing.T) {
	r := start(t, canReply)
	r.open(t, core.Permission)
	release := r.src.Hold()
	first := make(chan error, 1)
	go func() { first <- r.core.Decide(context.Background(), allow("essai/r1")) }()
	<-r.src.Entered()

	if !r.core.Snapshot().Requests[0].Deciding {
		t.Error("demande non marquée en cours de décision")
	}
	d := core.Decision{RequestID: "essai/r1", Answer: core.Deny, From: "autre"}
	if err := r.core.Decide(context.Background(), d); !errors.Is(err, core.ErrDeciding) {
		t.Errorf("seconde décision : %v", err)
	}
	release()
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if got := r.src.Decided(); len(got) != 1 || got[0].Answer != core.AllowOnce {
		t.Errorf("décisions : %+v", got)
	}
	if err := r.core.Decide(context.Background(), d); !errors.Is(err, core.ErrUnknownRequest) {
		t.Errorf("décision après coup : %v", err)
	}
}

func TestSourceErrorKeepsRequestOpen(t *testing.T) {
	r := start(t, canReply)
	r.open(t, core.Permission)
	r.src.FailDecide(fake.ErrBoom)
	if err := r.core.Decide(context.Background(), allow("essai/r1")); !errors.Is(err, fake.ErrBoom) {
		t.Fatalf("erreur de la source perdue : %v", err)
	}
	snap := r.core.Snapshot()
	if len(snap.Requests) != 1 || snap.Requests[0].Deciding {
		t.Fatalf("demande après échec : %+v", snap.Requests)
	}
	if len(r.src.Decided()) != 0 || len(r.src.Released()) != 0 {
		t.Error("échec traité comme une décision ou un retour de main")
	}
	r.src.FailDecide(nil)
	if err := r.core.Decide(context.Background(), allow("essai/r1")); err != nil {
		t.Fatalf("nouvel essai : %v", err)
	}
}

func TestTimeoutReleasesWithoutDecision(t *testing.T) {
	r := start(t, canReply)
	r.open(t, core.Permission)
	r.clock.Add(5*time.Minute - time.Second)
	r.core.ExpireDue()
	if len(requestIDs(r.core)) != 1 {
		t.Fatal("demande retirée avant le délai")
	}
	r.clock.Add(time.Second)
	r.core.ExpireDue()
	if ids := requestIDs(r.core); len(ids) != 0 {
		t.Fatalf("demande restée après le délai : %v", ids)
	}
	if got := r.src.Released(); len(got) != 1 || got[0] != "r1" {
		t.Errorf("retours de main : %v", got)
	}
	if len(r.src.Decided()) != 0 {
		t.Errorf("décision au délai : %+v", r.src.Decided())
	}
	if err := r.core.Decide(context.Background(), allow("essai/r1")); !errors.Is(err, core.ErrUnknownRequest) {
		t.Errorf("décision après le délai : %v", err)
	}
	if len(r.core.Snapshot().Sessions) != 1 {
		t.Error("session retirée avec la demande")
	}
}

func TestTimeoutWaitsForRunningDecision(t *testing.T) {
	r := start(t, canReply)
	r.open(t, core.Permission)
	release := r.src.Hold()
	done := make(chan error, 1)
	go func() { done <- r.core.Decide(context.Background(), allow("essai/r1")) }()
	<-r.src.Entered()
	r.clock.Add(10 * time.Minute)
	r.core.ExpireDue()
	if len(r.src.Released()) != 0 {
		t.Error("main rendue pendant une décision")
	}
	release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(r.src.Decided()) != 1 || len(requestIDs(r.core)) != 0 {
		t.Errorf("décision perdue : %+v", r.src.Decided())
	}
}

func TestTimeoutAfterFailedDecision(t *testing.T) {
	r := start(t, canReply)
	r.open(t, core.Permission)
	r.src.FailDecide(fake.ErrBoom)
	r.core.Decide(context.Background(), allow("essai/r1"))
	r.clock.Add(5 * time.Minute)
	r.core.ExpireDue()
	if got := r.src.Released(); len(got) != 1 {
		t.Errorf("demande en échec jamais rendue : %v", got)
	}
	noAllow(t, r.src)
}

func TestPause(t *testing.T) {
	r := start(t, canReply)
	r.core.SetPaused(true)
	if !r.core.Paused() || !r.core.Snapshot().Paused {
		t.Fatal("pause non prise")
	}
	r.open(t, core.Permission) // la surveillance continue
	if len(requestIDs(r.core)) != 1 {
		t.Fatal("demande non suivie pendant la pause")
	}
	for _, a := range []core.Answer{core.AllowOnce, core.Deny} {
		d := core.Decision{RequestID: "essai/r1", Answer: a, From: "test"}
		if err := r.core.Decide(context.Background(), d); !errors.Is(err, core.ErrPaused) {
			t.Errorf("%s en pause : %v", a, err)
		}
	}
	if len(r.src.Decided()) != 0 || len(r.src.Released()) != 0 {
		t.Error("la pause a décidé ou rendu la main")
	}
	r.core.SetPaused(false)
	if err := r.core.Decide(context.Background(), allow("essai/r1")); err != nil {
		t.Errorf("après la pause : %v", err)
	}
}

func TestPauseKeepsTimeout(t *testing.T) {
	r := start(t, canReply)
	r.open(t, core.Permission)
	r.core.SetPaused(true)
	r.clock.Add(5 * time.Minute)
	r.core.ExpireDue()
	if len(requestIDs(r.core)) != 0 || len(r.src.Released()) != 1 {
		t.Error("délai suspendu par la pause")
	}
	noAllow(t, r.src)
}

func TestRequestAnsweredElsewhere(t *testing.T) {
	r := start(t, canReply)
	r.open(t, core.Permission)
	r.src.Sink().RequestClosed("r1")
	r.src.Sink().RequestClosed("r1") // deux fois : sans effet
	if len(requestIDs(r.core)) != 0 {
		t.Fatal("demande restée")
	}
	if err := r.core.Decide(context.Background(), allow("essai/r1")); !errors.Is(err, core.ErrUnknownRequest) {
		t.Errorf("décision : %v", err)
	}
	if len(r.src.Released()) != 0 {
		t.Error("main rendue pour une demande retirée par la source")
	}
}

func TestClosedWhileDeciding(t *testing.T) {
	r := start(t, canReply)
	r.open(t, core.Permission)
	release := r.src.Hold()
	done := make(chan error, 1)
	go func() { done <- r.core.Decide(context.Background(), allow("essai/r1")) }()
	<-r.src.Entered()
	r.src.Sink().RequestClosed("r1")
	release()
	if err := <-done; err != nil {
		t.Errorf("décision : %v", err)
	}
	if len(requestIDs(r.core)) != 0 {
		t.Error("demande revenue")
	}
}

func TestSessionClosedDropsItsRequests(t *testing.T) {
	r := start(t, canReply)
	r.open(t, core.Permission)
	sink := r.src.Sink()
	sink.Session(core.Session{ID: "s2", State: core.Waiting})
	sink.Request(core.Request{ID: "r2", SessionID: "s2", Kind: core.Question, Text: "Quel nom ?"})
	sink.SessionClosed("s1")
	if ids := requestIDs(r.core); len(ids) != 1 || ids[0] != "essai/r2" {
		t.Errorf("demandes : %v", ids)
	}
	if len(r.src.Released()) != 0 {
		t.Error("main rendue pour une session fermée par la source")
	}
}

func TestSessionUpdate(t *testing.T) {
	r := start(t, canReply)
	sink := r.src.Sink()
	started := t0.Add(-time.Hour)
	sink.Session(core.Session{ID: "a", State: core.Running, Started: started})
	sink.Session(core.Session{ID: "b", State: core.Running})
	r.clock.Add(time.Minute)
	sink.Session(core.Session{ID: "b", State: core.Done, Title: "Refonte"})

	snap := r.core.Snapshot()
	if len(snap.Sessions) != 2 || snap.Sessions[0].ID != "essai/a" {
		t.Fatalf("ordre : %+v", snap.Sessions)
	}
	b := snap.Sessions[1]
	if b.State != core.Done || b.Title != "Refonte" || !b.Started.Equal(t0) || !b.Updated.Equal(t0.Add(time.Minute)) {
		t.Errorf("mise à jour : %+v", b)
	}
	if !snap.Sessions[0].Started.Equal(started) {
		t.Errorf("début donné par la source perdu : %+v", snap.Sessions[0])
	}
}

func TestRequestsOrderedByArrival(t *testing.T) {
	r := start(t, canReply)
	sink := r.src.Sink()
	sink.Session(core.Session{ID: "s", State: core.Waiting})
	sink.Request(core.Request{ID: "z", SessionID: "s", Kind: core.Permission, Text: "a"})
	r.clock.Add(time.Second)
	sink.Request(core.Request{ID: "a", SessionID: "s", Kind: core.Permission, Text: "b"})
	if ids := requestIDs(r.core); len(ids) != 2 || ids[0] != "essai/z" {
		t.Errorf("ordre : %v", ids)
	}
}

func TestSinkRefusesInvalid(t *testing.T) {
	r := start(t, canReply)
	sink := r.src.Sink()
	for _, s := range []core.Session{
		{State: core.Running},
		{ID: "s"},
		{ID: "s", State: "closed"},
	} {
		if err := sink.Session(s); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("session %+v : %v", s, err)
		}
	}
	sink.Session(core.Session{ID: "s", State: core.Running})
	for _, q := range []core.Request{
		{SessionID: "s", Kind: core.Permission, Text: "x"},
		{ID: "r", SessionID: "s", Text: "x"},
		{ID: "r", SessionID: "s", Kind: "plan", Text: "x"},
		{ID: "r", SessionID: "s", Kind: core.Permission},
	} {
		if err := sink.Request(q); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("demande %+v : %v", q, err)
		}
	}
	if err := sink.Request(core.Request{ID: "r", SessionID: "inconnue", Kind: core.Permission, Text: "x"}); !errors.Is(err, core.ErrUnknownSession) {
		t.Errorf("session inconnue : %v", err)
	}
	ok := core.Request{ID: "r", SessionID: "s", Kind: core.Permission, Text: "x"}
	if err := sink.Request(ok); err != nil {
		t.Fatal(err)
	}
	if err := sink.Request(ok); !errors.Is(err, core.ErrInvalid) {
		t.Errorf("doublon : %v", err)
	}
	if n := len(r.core.Snapshot().Sessions); n != 1 {
		t.Errorf("sessions : %d", n)
	}
}

// Les champs remplis par le cœur ne peuvent pas venir de la source.
func TestSinkOverridesCoreFields(t *testing.T) {
	r := start(t, core.Capabilities{})
	sink := r.src.Sink()
	sink.Session(core.Session{ID: "s", State: core.Running, Source: "autre", Updated: t0.Add(time.Hour)})
	sink.Request(core.Request{
		ID: "r", SessionID: "s", Kind: core.Permission, Text: "x", Source: "autre",
		Answers: []core.Answer{core.AllowOnce}, Deciding: true, Deadline: t0.Add(24 * time.Hour),
	})
	snap := r.core.Snapshot()
	if s := snap.Sessions[0]; s.Source != "essai" || !s.Updated.Equal(t0) {
		t.Errorf("session : %+v", s)
	}
	q := snap.Requests[0]
	if q.Source != "essai" || q.Decidable() || q.Deciding || !q.Deadline.Equal(t0.Add(5*time.Minute)) {
		t.Errorf("demande : %+v", q)
	}
}

func TestHealth(t *testing.T) {
	r := start(t, canReply)
	if h := r.core.Snapshot().Sources[0].Health; h.State != core.Starting {
		t.Errorf("au lancement : %+v", h)
	}
	sink := r.src.Sink()
	r.clock.Add(time.Second)
	sink.Health(core.Health{State: core.Error, Reason: "outil absent"})
	src := r.core.Snapshot().Sources[0]
	if src.Name != "essai" || !src.Capabilities.ReplyPermission {
		t.Errorf("source : %+v", src)
	}
	if h := src.Health; h.State != core.Error || h.Reason != "outil absent" || !h.Since.Equal(t0.Add(time.Second)) {
		t.Errorf("erreur : %+v", h)
	}
	sink.Health(core.Health{State: core.Stopped}) // réservé au cœur : ignoré
	sink.Health(core.Health{State: core.OK})
	if h := r.core.Snapshot().Sources[0].Health; h.State != core.OK {
		t.Errorf("branchée : %+v", h)
	}
	r.shutdown()
	if h := r.core.Snapshot().Sources[0].Health; h.State != core.Stopped {
		t.Errorf("après l'arrêt : %+v", h)
	}
}

func TestCrashForgetsAndRestarts(t *testing.T) {
	r := start(t, canReply)
	r.open(t, core.Permission)
	old := r.src.Sink()
	r.src.Crash(fake.ErrBoom)
	if !r.src.WaitStarted(2 * time.Second) {
		t.Fatal("source jamais relancée")
	}
	if n := r.src.Runs(); n != 2 {
		t.Errorf("lancements : %d", n)
	}
	snap := r.core.Snapshot()
	if len(snap.Sessions) != 0 || len(snap.Requests) != 0 {
		t.Errorf("état du lancement précédent gardé : %+v", snap)
	}
	// Le Sink du lancement précédent n'a plus d'effet.
	old.Session(core.Session{ID: "fantôme", State: core.Running})
	if err := old.Request(core.Request{ID: "r9", SessionID: "s1", Kind: core.Permission, Text: "x"}); err == nil {
		t.Error("demande acceptée d'un lancement terminé")
	}
	if n := len(r.core.Snapshot().Sessions); n != 0 {
		t.Errorf("session acceptée d'un lancement terminé : %d", n)
	}
	if err := r.core.Decide(context.Background(), allow("essai/r1")); !errors.Is(err, core.ErrUnknownRequest) {
		t.Errorf("décision sur une demande d'un lancement terminé : %v", err)
	}
	// Le nouveau lancement republie.
	r.open(t, core.Permission)
	if len(requestIDs(r.core)) != 1 {
		t.Error("nouveau lancement sans effet")
	}
	noAllow(t, r.src)
}

func TestCrashHealthCarriesReason(t *testing.T) {
	clk := &clock{t: t0}
	c := core.New(core.Options{RestartDelay: time.Hour, Now: clk.Now})
	src := fake.New("essai", canReply)
	c.Add(src)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	src.WaitStarted(2 * time.Second)
	src.Crash(fake.ErrBoom)
	eventually(t, "source en erreur", func() bool {
		h := c.Snapshot().Sources[0].Health
		return h.State == core.Error && strings.Contains(h.Reason, fake.ErrBoom.Error())
	})
}

// panicking : source dont Run panique au premier lancement.
type panicking struct {
	mu   sync.Mutex
	runs int
}

func (p *panicking) Name() string                    { return "panique" }
func (p *panicking) Capabilities() core.Capabilities { return canReply }
func (p *panicking) Decide(context.Context, string, core.Answer, string) error {
	return nil
}
func (p *panicking) Release(string) {}
func (p *panicking) Run(ctx context.Context, sink core.Sink) error {
	p.mu.Lock()
	p.runs++
	first := p.runs == 1
	p.mu.Unlock()
	if first {
		panic("oups")
	}
	<-ctx.Done()
	return nil
}

func TestPanicIsContained(t *testing.T) {
	c := core.New(core.Options{RestartDelay: time.Millisecond})
	p := &panicking{}
	c.Add(p)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	eventually(t, "relance après la panique", func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.runs >= 2
	})
	cancel()
	<-done
}

func TestAdd(t *testing.T) {
	c := core.New(core.Options{})
	for _, name := range []string{"", "Claude", "a b", "-x", "a/b"} {
		if err := c.Add(fake.New(name, canReply)); err == nil {
			t.Errorf("nom %q accepté", name)
		}
	}
	if err := c.Add(fake.New("claude-code", canReply)); err != nil {
		t.Fatal(err)
	}
	if err := c.Add(fake.New("claude-code", canReply)); err == nil {
		t.Error("doublon accepté")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	eventually(t, "cœur lancé", func() bool { return c.Snapshot().Sources[0].Health.State == core.Starting })
	if err := c.Add(fake.New("opencode", canReply)); err == nil {
		t.Error("source ajoutée après le démarrage")
	}
	if err := c.Run(ctx); err == nil {
		t.Error("cœur lancé deux fois")
	}
}

func TestSubscribe(t *testing.T) {
	r := start(t, canReply)
	changes, cancel := r.core.Subscribe()
	defer cancel()
	r.open(t, core.Permission)
	select {
	case <-changes:
	case <-time.After(time.Second):
		t.Fatal("aucun signal")
	}
	cancel()
	r.src.Sink().RequestClosed("r1")
	select {
	case <-changes:
		// un signal resté du lot précédent est possible, pas un nouveau
		select {
		case <-changes:
			t.Error("signal après désabonnement")
		default:
		}
	default:
	}
}

// Aucun chemin sans Decision AllowOnce explicite n'autorise : délai, pause,
// échec de la source, retrait, fermeture, relance, question, refus.
func TestNoImplicitAllow(t *testing.T) {
	r := start(t, canReply)
	ctx := context.Background()
	sink := r.src.Sink()
	sink.Session(core.Session{ID: "s", State: core.Waiting})
	open := func(id string, kind core.Kind) {
		t.Helper()
		if err := r.src.Sink().Request(core.Request{ID: id, SessionID: "s", Kind: kind, Text: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	open("délai", core.Permission)
	open("question", core.Question)
	open("retirée", core.Permission)
	open("échec", core.Permission)
	open("refus", core.Permission)

	r.core.SetPaused(true)
	r.core.Decide(ctx, allow("essai/délai"))
	r.core.SetPaused(false)
	r.core.Decide(ctx, allow("essai/question"))
	sink.RequestClosed("retirée")
	r.core.Decide(ctx, allow("essai/retirée"))
	r.src.FailDecide(fake.ErrBoom)
	r.core.Decide(ctx, allow("essai/échec"))
	r.src.FailDecide(nil)
	r.core.Decide(ctx, core.Decision{RequestID: "essai/refus", Answer: core.Deny, From: "test"})
	r.clock.Add(time.Hour)
	r.core.ExpireDue()

	open("relance", core.Permission)
	r.src.Crash(fake.ErrBoom)
	r.src.WaitStarted(2 * time.Second)

	noAllow(t, r.src)
	if got := r.src.Decided(); len(got) != 1 || got[0].Answer != core.Deny {
		t.Errorf("décisions : %+v", got)
	}
}

// Une décision dont la source ne revient pas est abandonnée avec le contexte :
// la demande reste ouverte, et son délai la retirera.
func TestDecideAbandonedWithContext(t *testing.T) {
	r := start(t, canReply)
	r.open(t, core.Permission)
	release := r.src.Hold()
	defer release()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- r.core.Decide(ctx, allow("essai/r1")) }()
	<-r.src.Entered()
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("décision abandonnée : %v", err)
	}
	snap := r.core.Snapshot()
	if len(snap.Requests) != 1 || snap.Requests[0].Deciding {
		t.Fatalf("demande après abandon : %+v", snap.Requests)
	}
	r.clock.Add(5 * time.Minute)
	r.core.ExpireDue()
	if len(r.src.Released()) != 1 {
		t.Error("demande abandonnée jamais rendue")
	}
	noAllow(t, r.src)
}

func TestSetEnabledStopsAndRestarts(t *testing.T) {
	r := start(t, canReply)
	r.open(t, core.Permission)
	if err := r.core.SetEnabled("essai", false, "désactivée (essai.enabled = false)"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "source arrêtée avec sa raison", func() bool {
		s := r.core.Snapshot()
		h := s.Sources[0].Health
		return h.State == core.Stopped && h.Reason == "désactivée (essai.enabled = false)" && len(s.Requests) == 0 && len(s.Sessions) == 0
	})
	noAllow(t, r.src)
	runs := r.src.Runs()
	time.Sleep(50 * time.Millisecond) // délai de relance : 10 ms
	if r.src.Runs() != runs {
		t.Fatal("source désactivée relancée")
	}
	if err := r.core.SetEnabled("essai", true, ""); err != nil {
		t.Fatal(err)
	}
	if !r.src.WaitStarted(2 * time.Second) {
		t.Fatal("source réactivée jamais relancée")
	}
	if err := r.core.SetEnabled("inconnue", false, "x"); err == nil {
		t.Fatal("source inconnue acceptée")
	}
}

func TestDisabledBeforeRun(t *testing.T) {
	c := core.New(core.Options{RestartDelay: 10 * time.Millisecond})
	src := fake.New("essai", canReply)
	if err := c.Add(src); err != nil {
		t.Fatal(err)
	}
	c.SetEnabled("essai", false, "désactivée")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	if src.WaitStarted(50 * time.Millisecond) {
		t.Fatal("source désactivée lancée")
	}
	if h := c.Snapshot().Sources[0].Health; h.State != core.Stopped || h.Reason != "désactivée" {
		t.Fatalf("santé : %+v", h)
	}
	c.SetEnabled("essai", true, "")
	if !src.WaitStarted(2 * time.Second) {
		t.Fatal("source jamais lancée après activation")
	}
}

func TestSetTimeoutAppliesToNewRequests(t *testing.T) {
	r := start(t, canReply)
	r.open(t, core.Permission)
	r.core.SetTimeout(time.Minute)
	if err := r.src.Sink().Request(core.Request{ID: "r2", SessionID: "s1", Kind: core.Permission, Text: "ls"}); err != nil {
		t.Fatal(err)
	}
	reqs := r.core.Snapshot().Requests
	if !reqs[0].Deadline.Equal(t0.Add(5*time.Minute)) || !reqs[1].Deadline.Equal(t0.Add(time.Minute)) {
		t.Fatalf("délais : %v, %v", reqs[0].Deadline, reqs[1].Deadline)
	}
}

func TestQuotasSorted(t *testing.T) {
	c := core.New(core.Options{})
	for _, p := range []string{"zed", "copilot", "claude", "autre"} {
		if err := c.SetQuota(core.Quota{Provider: p, Status: core.QuotaOK}); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.SetQuota(core.Quota{}); err == nil {
		t.Fatal("quota sans fournisseur accepté")
	}
	var got []string
	for _, q := range c.Snapshot().Quotas {
		got = append(got, q.Provider)
	}
	if strings.Join(got, ",") != "claude,copilot,autre,zed" {
		t.Fatalf("ordre : %v", got)
	}
	c.ClearQuota("zed")
	if n := len(c.Snapshot().Quotas); n != 3 {
		t.Fatalf("%d quotas après ClearQuota", n)
	}
}
