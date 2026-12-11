package link

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/displays"
	"github.com/jbwittner/agent_beacon/server/internal/protocol"
	"github.com/jbwittner/agent_beacon/server/internal/serial"
	"github.com/jbwittner/agent_beacon/server/internal/sources/fake"
	"github.com/jbwittner/agent_beacon/server/internal/usb"
)

var t0 = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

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

// display : le côté écran d'une paire net.Pipe.
type display struct {
	t    *testing.T
	path string
	conn net.Conn
	msgs chan []byte // lignes reçues ; fermé à la fin de la lecture
	once sync.Once
}

// read lance la lecture (un écran figé ne lit pas).
func (d *display) read() {
	d.once.Do(func() {
		go func() {
			defer close(d.msgs)
			sc := bufio.NewScanner(d.conn)
			sc.Buffer(make([]byte, 0, 1<<20), 1<<20)
			for sc.Scan() {
				d.msgs <- bytes.Clone(sc.Bytes())
			}
		}()
	})
}

// send écrit une ligne comme l'écran.
func (d *display) send(line string) {
	d.t.Helper()
	d.conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	if _, err := d.conn.Write([]byte(line + "\n")); err != nil {
		d.t.Fatalf("%s : écriture de l'écran : %v", d.path, err)
	}
}

// next : le message suivant du serveur (type et ligne).
func (d *display) next() (string, []byte) {
	d.t.Helper()
	select {
	case line, ok := <-d.msgs:
		if !ok {
			d.t.Fatalf("%s : liaison fermée, message attendu", d.path)
		}
		var head struct{ Type string }
		if err := json.Unmarshal(line, &head); err != nil {
			d.t.Fatalf("%s : ligne illisible %q", d.path, line)
		}
		return head.Type, line
	case <-time.After(3 * time.Second):
		d.t.Fatalf("%s : aucun message", d.path)
	}
	return "", nil
}

func decodeAs[T any](t *testing.T, line []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(line, &v); err != nil {
		t.Fatalf("%q : %v", line, err)
	}
	return v
}

// snapshot : le message suivant, qui doit être un instantané.
func (d *display) snapshot() protocol.Snapshot {
	d.t.Helper()
	typ, line := d.next()
	if typ != protocol.TypeSnapshot {
		d.t.Fatalf("%s : %s reçu au lieu d'un instantané : %s", d.path, typ, line)
	}
	return decodeAs[protocol.Snapshot](d.t, line)
}

// result : le message suivant, qui doit être un result.
func (d *display) result() protocol.Result {
	d.t.Helper()
	typ, line := d.next()
	if typ != protocol.TypeResult {
		d.t.Fatalf("%s : %s reçu au lieu d'un result : %s", d.path, typ, line)
	}
	return decodeAs[protocol.Result](d.t, line)
}

// silent : rien reçu pendant d.
func (d *display) silent(wait time.Duration) {
	d.t.Helper()
	select {
	case line, ok := <-d.msgs:
		if ok {
			d.t.Fatalf("%s : message inattendu %s", d.path, line)
		}
		d.t.Fatalf("%s : liaison fermée inattendue", d.path)
	case <-time.After(wait):
	}
}

// closed : la liaison se ferme sans autre message.
func (d *display) closed() {
	d.t.Helper()
	select {
	case line, ok := <-d.msgs:
		if ok {
			d.t.Fatalf("%s : message %s au lieu de la fermeture", d.path, line)
		}
	case <-time.After(4 * time.Second):
		d.t.Fatalf("%s : jamais fermée", d.path)
	}
}

// opener : ouvreur factice qui compte ses appels et donne le côté écran au
// test.
type opener struct {
	mu    sync.Mutex
	calls map[string]int
	fail  map[string]error
	hold  map[string]chan struct{} // ouverture bloquée jusqu'à la fermeture du canal (pilote coincé)
	slow  map[string]chan struct{} // fermeture du port retenue jusqu'à la fermeture du canal
	ready map[string]chan *display
	t     *testing.T
}

func (o *opener) ch(path string) chan *display {
	if o.ready[path] == nil {
		o.ready[path] = make(chan *display, 8)
	}
	return o.ready[path]
}

func (o *opener) open(path string) (serial.Port, error) {
	o.mu.Lock()
	hold := o.hold[path]
	o.mu.Unlock()
	if hold != nil {
		<-hold
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.calls[path]++
	if err := o.fail[path]; err != nil {
		return nil, err
	}
	srv, cli := net.Pipe()
	d := &display{t: o.t, path: path, conn: cli, msgs: make(chan []byte, 64)}
	o.t.Cleanup(func() { cli.Close() })
	o.ch(path) <- d
	if slow := o.slow[path]; slow != nil {
		return slowClose{srv, slow}, nil
	}
	return srv, nil
}

func (o *opener) count(path string) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.calls[path]
}

func (o *opener) total() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := 0
	for _, c := range o.calls {
		n += c
	}
	return n
}

// next : l'écran du prochain Open de path, qui lit.
func (o *opener) next(path string) *display {
	o.t.Helper()
	d := o.nextIdle(path)
	d.read()
	return d
}

// nextIdle : comme next, sans lire (écran figé).
func (o *opener) nextIdle(path string) *display {
	o.t.Helper()
	o.mu.Lock()
	ch := o.ch(path)
	o.mu.Unlock()
	select {
	case d := <-ch:
		return d
	case <-time.After(3 * time.Second):
		o.t.Fatalf("%s jamais ouvert", path)
	}
	return nil
}

// syncBuf : journal lisible pendant que les goroutines écrivent.
type syncBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type rig struct {
	t     *testing.T
	m     *Manager
	core  *core.Core
	src   *fake.Source
	clk   *clock
	op    *opener
	store *displays.Store
	file  string
	log   *syncBuf
	// stop arrête le gestionnaire et le cœur et attend la fin de Run.
	stop func()
}

// newRig : cœur réel avec la source factice « essai » (qui sait répondre),
// fiches dans un dossier temporaire (contenu initial file, vide : absent),
// gestionnaire lancé.
func newRig(t *testing.T, file string, opts ...func(*Manager)) *rig {
	t.Helper()
	clk := &clock{t: t0}
	buf := &syncBuf{}
	c := core.New(core.Options{Now: clk.Now, RestartDelay: 10 * time.Millisecond, Log: log.New(buf, "", 0)})
	src := fake.New("essai", core.Capabilities{ReplyPermission: true})
	if err := c.Add(src); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	coreDone := make(chan struct{})
	go func() { c.Run(ctx); close(coreDone) }()
	if !src.WaitStarted(2 * time.Second) {
		t.Fatal("source jamais lancée")
	}
	path := filepath.Join(t.TempDir(), displays.FileName)
	if file != "" {
		if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	op := &opener{calls: map[string]int{}, fail: map[string]error{}, ready: map[string]chan *display{}, t: t}
	store := displays.Open(path)
	m := &Manager{Core: c, Store: store, Version: "test", Now: clk.Now, Open: op.open, Log: log.New(buf, "", 0)}
	for _, o := range opts {
		o(m)
	}
	runDone := make(chan struct{})
	go func() { m.Run(ctx); close(runDone) }()
	stop := func() {
		cancel()
		<-runDone
	}
	t.Cleanup(func() {
		stop()
		<-coreDone
		if t.Failed() {
			t.Logf("journal :\n%s", buf)
		}
	})
	r := &rig{t: t, m: m, core: c, src: src, clk: clk, op: op, store: store, file: path, log: buf, stop: stop}
	eventually(t, "gestionnaire lancé", func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.ctx != nil
	})
	return r
}

// advance avance l'horloge et fait un tick.
func (r *rig) advance(d time.Duration) {
	r.clk.Add(d)
	r.m.tick()
}

// state : l'état du port path (vide s'il n'est pas dans le relevé).
func (r *rig) status(path string) Status {
	for _, s := range r.m.Status() {
		if s.Port == path {
			return s
		}
	}
	return Status{}
}

func (r *rig) waitState(path, prefix string) Status {
	r.t.Helper()
	var s Status
	eventually(r.t, path+" : "+prefix, func() bool {
		s = r.status(path)
		return strings.HasPrefix(s.State, prefix)
	})
	return s
}

// session publie une session de la source factice.
func (r *rig) session(id string) {
	r.t.Helper()
	if err := r.src.Sink().Session(core.Session{ID: id, Tool: "outil", Project: "projet", State: core.Running, Started: r.clk.Now()}); err != nil {
		r.t.Fatal(err)
	}
}

// request publie une demande de la session s1.
func (r *rig) request(id string, kind core.Kind) {
	r.t.Helper()
	if err := r.src.Sink().Request(core.Request{ID: id, SessionID: "s1", Kind: kind, Text: "rm -rf build"}); err != nil {
		r.t.Fatal(err)
	}
}

// noDecision : rien n'a atteint la source.
func (r *rig) noDecision() {
	r.t.Helper()
	if d := r.src.Decided(); len(d) > 0 {
		r.t.Fatalf("décision exécutée : %+v", d)
	}
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("jamais arrivé : %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

const (
	pathA = "/dev/cu.usbmodem101"
	pathB = "/dev/cu.usbmodem201"
)

func round(path string) usb.Port { return usb.Port{Path: path, VID: 0x303A, PID: 0x1001} }

// hello : un hello de l'écran id (toutes les rubriques, boutons, sons).
func hello(id string, canReply bool) string {
	return fmt.Sprintf(`{"type":"hello","protocol":1,"id":%q,"model":"round-s3","firmware":"1.0.0","can_reply":%v,"sounds":true,"sections":["quotas","agents","notifications","requests","sessions"]}`, id, canReply)
}

// linked : port path branché, écran id relié, premier instantané lu.
func (r *rig) linked(path, id string) (*display, protocol.Snapshot) {
	r.t.Helper()
	r.m.Ports([]usb.Port{round(path)})
	d := r.op.next(path)
	d.send(hello(id, true))
	snap := d.snapshot()
	r.waitState(path, StateLinked)
	return d, snap
}

// Rien n'est écrit sur le port avant un hello valide, même après 44 s, même
// si l'écran envoie autre chose.
func TestLinkSilentUntilHello(t *testing.T) {
	r := newRig(t, "")
	r.m.Ports([]usb.Port{round(pathA)})
	d := r.op.next(pathA)
	if s := r.waitState(pathA, StateWaitHello); s.ID != "" {
		t.Errorf("identifiant avant hello : %+v", s)
	}
	r.advance(44 * time.Second)
	d.send(`{"type":"ping"}`)
	d.send(`{"type":"decision","request_id":"essai/r1","answer":"allow_once"}`)
	d.send(`{"type":"hello","protocol":1,"id":"","model":"round-s3","firmware":"1"}`) // id invalide
	d.silent(200 * time.Millisecond)
	d.send(hello("rond-1", true))
	if snap := d.snapshot(); snap.Seq != 1 {
		t.Errorf("seq %d", snap.Seq)
	}
	r.noDecision()
}

// Le journal de démarrage de la carte (lignes non JSON) va au journal du
// serveur sans gêner la poignée de main ; une ligne trop longue et un type
// inconnu sont ignorés.
func TestLinkBootLog(t *testing.T) {
	r := newRig(t, "")
	r.m.Ports([]usb.Port{round(pathA)})
	d := r.op.next(pathA)
	d.send("ESP-ROM:esp32s3-20210327")
	d.send("rst:0x1 (POWERON),boot:0x8 (SPI_FAST_FLASH_BOOT)\r")
	d.send("{pas du json")
	d.send(strings.Repeat("x", 3000))
	// Un hello noyé dans une ligne trop longue est ignoré aussi.
	d.send(hello("rond-1", true) + strings.Repeat(" ", 2000))
	d.silent(100 * time.Millisecond)
	d.send(hello("rond-1", true))
	if snap := d.snapshot(); snap.Seq != 1 {
		t.Errorf("seq %d", snap.Seq)
	}
	d.send(`{"type":"nouveau"}`)
	d.send("# pret (agent-beacon round-s3, firmware 1.0.0, id rond-1, redemarrage : panique)")
	eventually(t, "journal de la carte", func() bool {
		return strings.Contains(r.log.String(), "carte : pret (agent-beacon round-s3, firmware 1.0.0, id rond-1, redemarrage : panique)")
	})
	log := r.log.String()
	for _, want := range []string{"carte : ESP-ROM:esp32s3-20210327\n", "carte : rst:0x1 (POWERON),boot:0x8 (SPI_FAST_FLASH_BOOT)\n", "carte : {pas du json\n"} {
		if !strings.Contains(log, want) {
			t.Errorf("absent du journal : %q", want)
		}
	}
	if strings.Contains(log, "xxxx") || strings.Contains(log, "nouveau") {
		t.Errorf("ligne trop longue ou type inconnu au journal :\n%s", log)
	}
}

// Le journal de la carte est borné : JournalMax lignes par JournalWindow, le
// surplus compté puis signalé d'une ligne à la fenêtre suivante.
func TestLinkJournalBounded(t *testing.T) {
	r := newRig(t, "")
	d, _ := r.linked(pathA, "rond-1")
	for i := range JournalMax + 5 {
		d.send(fmt.Sprintf("ligne %d", i))
	}
	// Lignes traitées dans l'ordre : le result du dismiss arrive après elles.
	d.send(`{"type":"dismiss","notification_id":"inconnue"}`)
	d.result()
	r.clk.Add(JournalWindow)
	d.send("après")
	eventually(t, "surplus signalé", func() bool {
		return strings.Contains(r.log.String(), "carte : après\n")
	})
	log := r.log.String()
	if !strings.Contains(log, "carte : 5 lignes de journal sautées\n") {
		t.Errorf("surplus non signalé :\n%s", log)
	}
	if strings.Contains(log, fmt.Sprintf("carte : ligne %d\n", JournalMax)) {
		t.Errorf("plus de %d lignes", JournalMax)
	}
}

func TestJournalText(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"# son : permission\r\n", "son : permission"},
		{"\x1b[0;32mI (123) boot: ok\x1b[0m", "I (123) boot: ok"},
		{"a\tb\x00c\x07", "a bc"},
		{"Guru Meditation Error: Core  0 panic'ed", "Guru Meditation Error: Core  0 panic'ed"},
		{"\xff\xfe", "\ufffd\ufffd"},
		{"#", ""},
		{"   ", ""},
		{strings.Repeat("é", JournalMaxRunes+3), strings.Repeat("é", JournalMaxRunes) + "…"},
	} {
		if got := journalText([]byte(c.in)); got != c.want {
			t.Errorf("journalText(%q) = %q, attendu %q", c.in, got, c.want)
		}
	}
}

// Hello → instantané seq 1 sans son, fiche créée, état relié.
func TestLinkHandshake(t *testing.T) {
	r := newRig(t, "")
	_, snap := r.linked(pathA, "rond-3c84a1f0")
	if snap.Seq != 1 || snap.Sound != "" || snap.Server != "test" || snap.Type != protocol.TypeSnapshot {
		t.Errorf("premier instantané : %+v", snap)
	}
	s := r.status(pathA)
	if s.ID != "rond-3c84a1f0" || s.Name != "round-s3 a1f0" || s.Model != "round-s3" || s.Firmware != "1.0.0" ||
		s.MaxBytes != protocol.DefaultMaxBytes || s.LastBytes == 0 || !s.Since.Equal(t0) {
		t.Errorf("état : %+v", s)
	}
	if s.Hello.ID != "rond-3c84a1f0" || len(s.Hello.Sections) == 0 {
		t.Errorf("hello non gardé dans l'état (rubriques proposées de la page) : %+v", s.Hello)
	}
	f, _ := r.store.Snapshot()
	if c, ok := f.Cards["rond-3c84a1f0"]; !ok || c.Firmware != "1.0.0" || !c.Seen.Equal(t0) {
		t.Errorf("fiche : %+v", f.Cards)
	}
	if !strings.Contains(r.log.String(), "nouvel écran") {
		t.Errorf("journal : %s", r.log)
	}
}

// Protocole différent : error, fermeture, pas rouvert avant Retry.
func TestLinkProtocolMismatch(t *testing.T) {
	r := newRig(t, "")
	r.m.Ports([]usb.Port{round(pathA)})
	d := r.op.next(pathA)
	d.send(strings.Replace(hello("rond-1", true), `"protocol":1`, `"protocol":2`, 1))
	typ, line := d.next()
	if typ != protocol.TypeError || !strings.Contains(string(line), "Protocole 2") {
		t.Fatalf("%s : %s", typ, line)
	}
	d.closed()
	r.waitState(pathA, StateProtocol)
	r.m.Ports([]usb.Port{round(pathA)})
	r.advance(time.Minute)
	if n := r.op.count(pathA); n != 1 {
		t.Fatalf("rouvert : %d ouvertures", n)
	}
	if err := r.m.Retry(pathA); err != nil {
		t.Fatal(err)
	}
	r.op.next(pathA)
	if err := r.m.Retry("/dev/cu.absent"); err == nil {
		t.Error("Retry d'un port non vu accepté")
	}
}

// Pas de hello en 45 s : fermé sans rien écrire, pas rouvert avant
// rebranchement ou Retry. 45 s laissent au firmware, qui ne recommence ses
// hello qu'après 12 s sans message du serveur, le temps de se manifester.
func TestLinkNoHello(t *testing.T) {
	r := newRig(t, "")
	r.m.Ports([]usb.Port{round(pathA)})
	d := r.op.next(pathA)
	r.advance(44 * time.Second)
	d.silent(50 * time.Millisecond)
	r.advance(time.Second)
	d.closed()
	r.waitState(pathA, StateNoHello)
	r.m.Ports([]usb.Port{round(pathA)})
	r.advance(time.Minute)
	if n := r.op.count(pathA); n != 1 {
		t.Fatalf("rouvert : %d ouvertures", n)
	}
	// Débranché puis rebranché : rouvert.
	r.m.Ports(nil)
	r.m.Ports([]usb.Port{round(pathA)})
	d = r.op.next(pathA)
	r.advance(45 * time.Second)
	d.closed()
	r.waitState(pathA, StateNoHello)
	// Réessayer : rouvert.
	r.m.Retry(pathA)
	r.op.next(pathA)
	if n := r.op.count(pathA); n != 3 {
		t.Errorf("%d ouvertures", n)
	}
}

// Un nouveau hello recommence la liaison : seq 1, rien ne sonne.
func TestLinkHelloAgain(t *testing.T) {
	r := newRig(t, "")
	d, _ := r.linked(pathA, "rond-1")
	r.session("s1")
	if snap := d.snapshot(); snap.Seq != 2 {
		t.Fatalf("seq %d", snap.Seq)
	}
	d.send(hello("rond-1", true))
	if snap := d.snapshot(); snap.Seq != 1 || snap.Sound != "" || len(snap.Sessions) != 1 {
		t.Errorf("après le second hello : %+v", snap)
	}
}

// Sans changement, un instantané toutes les 10 s.
func TestLinkHeartbeat(t *testing.T) {
	r := newRig(t, "")
	d, _ := r.linked(pathA, "rond-1")
	r.advance(9 * time.Second)
	d.silent(100 * time.Millisecond)
	r.advance(time.Second)
	if snap := d.snapshot(); snap.Seq != 2 {
		t.Errorf("seq %d", snap.Seq)
	}
}

// Un changement du cœur part aussitôt.
func TestLinkSnapshotOnChange(t *testing.T) {
	r := newRig(t, "")
	d, first := r.linked(pathA, "rond-1")
	if len(first.Sessions) != 0 {
		t.Fatalf("sessions : %+v", first.Sessions)
	}
	r.session("s1")
	if snap := d.snapshot(); len(snap.Sessions) != 1 || snap.Sessions[0].ID != "essai/s1" {
		t.Errorf("sessions : %+v", snap.Sessions)
	}
}

// Décision sur une demande du dernier instantané : le cœur décide, result
// ok, puis l'instantané sans la demande.
func TestLinkDecision(t *testing.T) {
	r := newRig(t, "")
	r.session("s1")
	r.request("r1", core.Permission)
	d, snap := r.linked(pathA, "rond-1")
	if len(snap.Requests) != 1 || len(snap.Requests[0].Answers) != 2 {
		t.Fatalf("demandes : %+v", snap.Requests)
	}
	d.send(`{"type":"decision","request_id":"essai/r1","answer":"allow_once"}`)
	if res := d.result(); !res.OK || res.For != protocol.TypeDecision || res.ID != "essai/r1" || res.Text != "" {
		t.Fatalf("result : %+v", res)
	}
	if snap := d.snapshot(); len(snap.Requests) != 0 {
		t.Errorf("demande encore là : %+v", snap.Requests)
	}
	calls := r.src.Decided()
	if len(calls) != 1 || calls[0].RequestID != "r1" || calls[0].Answer != core.AllowOnce {
		t.Errorf("source : %+v", calls)
	}
	if !strings.Contains(r.log.String(), "afficheur round-s3 nd-1") {
		t.Errorf("origine absente du journal : %s", r.log)
	}
}

// Décisions refusées sans rien décider : écran sans boutons, rubrique
// requests décochée, demande absente du dernier instantané, réponse hors
// answers, pause.
func TestLinkDecisionRefused(t *testing.T) {
	decision := func(id string) string {
		return fmt.Sprintf(`{"type":"decision","request_id":%q,"answer":"allow_once"}`, id)
	}
	refused := func(t *testing.T, d *display, r *rig, id, text string) {
		t.Helper()
		d.send(decision(id))
		res := d.result()
		if res.OK || res.ID != id || res.Text != text {
			t.Errorf("result : %+v", res)
		}
		d.silent(50 * time.Millisecond)
		r.noDecision()
	}
	t.Run("sans can_reply", func(t *testing.T) {
		r := newRig(t, "")
		r.session("s1")
		r.request("r1", core.Permission)
		r.m.Ports([]usb.Port{round(pathA)})
		d := r.op.next(pathA)
		d.send(hello("rond-1", false))
		if snap := d.snapshot(); len(snap.Requests) != 1 || len(snap.Requests[0].Answers) != 0 {
			t.Fatalf("demandes : %+v", snap.Requests)
		}
		refused(t, d, r, "essai/r1", TextCannotReply)
	})
	t.Run("rubrique requests décochée", func(t *testing.T) {
		r := newRig(t, `{"ecrans":{"rond-1":{"nom":"Rond","modele":"round-s3","firmware":"1.0.0","rubriques":{"sessions":true,"requests":false}}}}`)
		r.session("s1")
		r.request("r1", core.Permission)
		d, snap := r.linked(pathA, "rond-1")
		if len(snap.Requests) != 0 || len(snap.Sessions) != 1 {
			t.Fatalf("instantané : %+v", snap)
		}
		refused(t, d, r, "essai/r1", TextCannotReply)
	})
	t.Run("absente du dernier instantané", func(t *testing.T) {
		r := newRig(t, "")
		r.session("s1")
		r.request("r1", core.Permission)
		d, _ := r.linked(pathA, "rond-1")
		refused(t, d, r, "essai/r9", TextCannotReply)
	})
	t.Run("réponse hors answers", func(t *testing.T) {
		r := newRig(t, "")
		r.session("s1")
		r.request("q1", core.Question)
		d, snap := r.linked(pathA, "rond-1")
		if len(snap.Requests) != 1 || len(snap.Requests[0].Answers) != 0 {
			t.Fatalf("demandes : %+v", snap.Requests)
		}
		refused(t, d, r, "essai/q1", TextCannotReply)
	})
	t.Run("pause", func(t *testing.T) {
		r := newRig(t, "")
		r.session("s1")
		r.request("r1", core.Permission)
		d, _ := r.linked(pathA, "rond-1")
		r.core.SetPaused(true)
		if snap := d.snapshot(); !snap.Paused {
			t.Fatal("pause non envoyée")
		}
		refused(t, d, r, "essai/r1", protocol.ResultText(core.ErrPaused))
	})
}

// Acquittement d'une notification du dernier instantané : le cœur la cache
// (la demande reste en attente) ; une notification absente est refusée.
func TestLinkDismiss(t *testing.T) {
	r := newRig(t, "")
	r.session("s1")
	r.request("r1", core.Permission)
	d, snap := r.linked(pathA, "rond-1")
	if len(snap.Notifications) != 1 {
		t.Fatalf("notifications : %+v", snap.Notifications)
	}
	id := snap.Notifications[0].ID
	d.send(`{"type":"dismiss","notification_id":"inconnue"}`)
	if res := d.result(); res.OK || res.For != protocol.TypeDismiss || res.Text != TextNoNotice {
		t.Errorf("result inconnue : %+v", res)
	}
	d.send(fmt.Sprintf(`{"type":"dismiss","notification_id":%q}`, id))
	if res := d.result(); !res.OK || res.ID != id {
		t.Fatalf("result : %+v", res)
	}
	if snap := d.snapshot(); len(snap.Notifications) != 0 || len(snap.Requests) != 1 {
		t.Errorf("après acquittement : %d notifications, %d demandes", len(snap.Notifications), len(snap.Requests))
	}
	r.noDecision()
}

// Rien de valide pendant 30 s : liaison fermée, port rouvert à la prochaine
// détection.
func TestLinkSilence30s(t *testing.T) {
	r := newRig(t, "")
	d, _ := r.linked(pathA, "rond-1")
	r.advance(20 * time.Second)
	d.snapshot()           // battement
	d.send("bruit de log") // pas un message valide
	r.advance(9 * time.Second)
	d.silent(50 * time.Millisecond)
	if s := r.status(pathA); s.State != StateLinked {
		t.Fatalf("état : %+v", s)
	}
	r.advance(time.Second)
	d.closed()
	r.waitState(pathA, StateLost)
	r.advance(time.Minute)
	if n := r.op.count(pathA); n != 1 {
		t.Fatalf("rouvert avant la détection : %d", n)
	}
	r.m.Ports([]usb.Port{round(pathA)})
	r.op.next(pathA)
}

// Un ping tient la liaison.
func TestLinkPingKeepsAlive(t *testing.T) {
	r := newRig(t, "")
	d, _ := r.linked(pathA, "rond-1")
	for range 5 {
		r.advance(10 * time.Second)
		d.snapshot()
		d.send(`{"type":"ping"}`)
		time.Sleep(20 * time.Millisecond)
	}
	if s := r.status(pathA); s.State != StateLinked {
		t.Errorf("état : %+v", s)
	}
}

// Écriture bloquée (carte figée qui ne lit plus) : liaison fermée en 2 s,
// les autres servies pendant ce temps, nouvel essai après 30 s.
func TestLinkFrozenWrite(t *testing.T) {
	r := newRig(t, "")
	dB, _ := r.linked(pathB, "rond-b")
	r.m.Ports([]usb.Port{round(pathA), round(pathB)})
	dA := r.op.nextIdle(pathA)
	start := time.Now()
	dA.send(hello("rond-a", true)) // la liaison lit ; son instantané ne passe pas
	r.session("s1")
	if snap := dB.snapshot(); len(snap.Sessions) != 1 {
		t.Fatalf("autre liaison non servie : %+v", snap)
	}
	if time.Since(start) > WriteTimeout*3/4 {
		t.Errorf("autre liaison servie après %s", time.Since(start))
	}
	s := r.waitState(pathA, StateFrozen)
	if el := time.Since(start); el < WriteTimeout-100*time.Millisecond || el > WriteTimeout+time.Second {
		t.Errorf("fermée après %s", el)
	}
	if !strings.Contains(s.State, "10:00:30") {
		t.Errorf("état : %q", s.State)
	}
	r.advance(29 * time.Second)
	if n := r.op.count(pathA); n != 1 {
		t.Fatalf("rouvert avant 30 s : %d", n)
	}
	r.advance(time.Second)
	r.op.next(pathA)
}

// Ouverture impossible (port tenu par un moniteur série) : nouvel essai
// après 30 s.
func TestLinkOpenFailed(t *testing.T) {
	r := newRig(t, "")
	r.op.mu.Lock()
	r.op.fail[pathA] = errors.New("ressource occupée")
	r.op.mu.Unlock()
	r.m.Ports([]usb.Port{round(pathA)})
	if s := r.waitState(pathA, StateOpenFailed); s.Reason != "ressource occupée" {
		t.Errorf("état : %+v", s)
	}
	r.op.mu.Lock()
	delete(r.op.fail, pathA)
	r.op.mu.Unlock()
	r.advance(29 * time.Second)
	if n := r.op.count(pathA); n != 1 {
		t.Fatalf("%d ouvertures", n)
	}
	r.advance(time.Second)
	r.op.next(pathA)
}

// deadlinePort note le délai de chaque SetWriteDeadline (durée restante).
type deadlinePort struct {
	serial.Port
	mu    sync.Mutex
	waits []time.Duration
}

func (p *deadlinePort) SetWriteDeadline(t time.Time) error {
	p.mu.Lock()
	p.waits = append(p.waits, time.Until(t))
	p.mu.Unlock()
	return p.Port.SetWriteDeadline(t)
}

func (p *deadlinePort) last() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.waits) == 0 {
		return 0
	}
	return p.waits[len(p.waits)-1]
}

// Le délai d'écriture d'un instantané est proportionnel à sa taille (pont
// CH340 à 115 200 bauds) : un gros instantané n'est pas pris pour une carte
// figée.
func TestLinkWriteDeadlineBySize(t *testing.T) {
	r := newRig(t, "")
	for i := range 40 {
		r.session(fmt.Sprintf("s%d", i))
	}
	dps := make(chan *deadlinePort, 1)
	r.m.Open = func(path string) (serial.Port, error) {
		p, err := r.op.open(path)
		if err != nil {
			return nil, err
		}
		dp := &deadlinePort{Port: p}
		dps <- dp
		return dp, nil
	}
	r.m.Ports([]usb.Port{round(pathA)})
	d := r.op.next(pathA)
	d.send(hello("rond-1", true))
	_, line := d.next()
	want := serial.WriteTimeoutFor(len(line) + 1)
	if want-serial.WriteTimeout < 300*time.Millisecond {
		t.Fatalf("instantané trop petit pour le test : %d octets", len(line))
	}
	dp := <-dps
	if got := dp.last(); got < want-100*time.Millisecond || got > want {
		t.Errorf("délai d'écriture %s pour %d octets, attendu ≈ %s", got, len(line)+1, want)
	}
}

// À l'arrêt, une écriture bloquée (carte figée) est coupée aussitôt : Run
// revient sans attendre le délai d'écriture ni abandonner la fermeture.
func TestManagerStopCutsWrite(t *testing.T) {
	r := newRig(t, "")
	r.m.writeDelay = 10 * time.Second
	r.m.Ports([]usb.Port{round(pathA)})
	d := r.op.nextIdle(pathA) // ne lit jamais : l'instantané reste bloqué
	d.send(hello("rond-1", true))
	r.waitState(pathA, StateLinked)
	time.Sleep(100 * time.Millisecond) // la liaison est dans son écriture
	start := time.Now()
	r.stop()
	if took := time.Since(start); took > time.Second {
		t.Errorf("arrêt en %s", took)
	}
	if strings.Contains(r.log.String(), "abandonnée") {
		t.Errorf("fermeture abandonnée : %s", r.log)
	}
}

// Une liaison dont la fermeture est déjà demandée (ou le serveur arrêté)
// n'ouvre pas son port.
func TestLinkNoOpenOnceStopped(t *testing.T) {
	opened := 0
	m := &Manager{Open: func(string) (serial.Port, error) { opened++; return nil, errors.New("ouvert") }}
	l := &link{m: m, path: pathA, stop: make(chan struct{})}
	close(l.stop)
	if e := l.serve(context.Background()); e != (end{}) {
		t.Errorf("fin %+v", e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	l = &link{m: m, path: pathA, stop: make(chan struct{})}
	if e := l.serve(ctx); e != (end{}) {
		t.Errorf("fin %+v", e)
	}
	if opened != 0 {
		t.Errorf("%d ouvertures", opened)
	}
}

// unsetPort : port dont le pilote a refusé DTR et RTS.
type unsetPort struct{ serial.Port }

func (unsetPort) LinesUnset() bool { return true }

// Lignes de contrôle refusées par le pilote : le port sert quand même, une
// ligne de journal le dit (une seule par ouverture).
func TestLinkLinesUnsetLogged(t *testing.T) {
	r := newRig(t, "")
	r.m.Open = func(path string) (serial.Port, error) {
		p, err := r.op.open(path)
		if err != nil {
			return nil, err
		}
		return unsetPort{p}, nil
	}
	d, _ := r.linked(pathA, "rond-1")
	r.advance(protocol.Heartbeat)
	d.snapshot()
	if n := strings.Count(r.log.String(), "lignes de contrôle non réglées"); n != 1 {
		t.Errorf("%d lignes de journal : %s", n, r.log)
	}
}

// Une demande bien présente dans le cœur, mais retirée de l'instantané par la
// réduction à max_bytes, n'est pas sur l'écran : une décision sur elle est
// refusée.
func TestLinkDecisionDroppedBySize(t *testing.T) {
	r := newRig(t, "")
	r.session("s1")
	for i := range 30 {
		if err := r.src.Sink().Request(core.Request{ID: fmt.Sprintf("r%02d", i), SessionID: "s1", Kind: core.Permission, Text: strings.Repeat("x", 400)}); err != nil {
			t.Fatal(err)
		}
	}
	r.m.Ports([]usb.Port{round(pathA)})
	d := r.op.next(pathA)
	d.send(strings.Replace(hello("rond-1", true), `}`, `,"max_bytes":4096}`, 1))
	snap := d.snapshot()
	if snap.RequestsMore == 0 {
		t.Fatalf("aucune demande retirée : %d envoyées", len(snap.Requests))
	}
	sent := map[string]bool{}
	for _, q := range snap.Requests {
		sent[q.ID] = true
	}
	dropped := ""
	for i := range 30 {
		if id := fmt.Sprintf("essai/r%02d", i); !sent[id] {
			dropped = id
			break
		}
	}
	d.send(fmt.Sprintf(`{"type":"decision","request_id":%q,"answer":"allow_once"}`, dropped))
	if res := d.result(); res.OK || res.ID != dropped || res.Text != TextCannotReply {
		t.Errorf("result : %+v", res)
	}
	r.noDecision()
}

// slowClose : un port dont la fermeture attend (drain du pilote, carte qui
// ne lit plus) : la liaison n'a pas encore fini quand le test continue.
type slowClose struct {
	net.Conn
	hold chan struct{}
}

func (s slowClose) Close() error {
	<-s.hold
	return s.Conn.Close()
}
