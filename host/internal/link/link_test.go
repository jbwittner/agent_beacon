package link

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// --- Doubles de test -----------------------------------------------------------

// fakeFeed numérote ses lignes (L1, L2…) pour voir chaque émission.
type fakeFeed struct {
	count     atomic.Int32
	changed   atomic.Bool
	refreshes atomic.Int32
}

func (f *fakeFeed) Refresh(time.Time) bool {
	f.refreshes.Add(1)
	return f.changed.Swap(false)
}
func (f *fakeFeed) Lines(time.Time) []string { return []string{fmt.Sprintf("L%d", f.count.Add(1))} }

// board est la carte vue du test : l'autre bout d'un net.Pipe.
type board struct {
	conn  net.Conn
	lines chan string
}

func newBoard(conn net.Conn) *board {
	b := &board{conn: conn, lines: make(chan string, 100)}
	go func() {
		scanner := bufio.NewScanner(conn)
		for scanner.Scan() {
			b.lines <- scanner.Text()
		}
		close(b.lines)
	}()
	return b
}

func (b *board) say(t *testing.T, line string) {
	t.Helper()
	if _, err := io.WriteString(b.conn, line+"\n"); err != nil {
		t.Fatalf("la carte ne peut pas écrire : %v", err)
	}
}

// expect attend la prochaine ligne émise par l'hôte.
func (b *board) expect(t *testing.T, want string, within time.Duration) {
	t.Helper()
	select {
	case got, ok := <-b.lines:
		if !ok {
			t.Fatalf("liaison fermée, attendu %q", want)
		}
		if got != want {
			t.Fatalf("reçu %q, attendu %q", got, want)
		}
	case <-time.After(within):
		t.Fatalf("rien reçu en %s, attendu %q", within, want)
	}
}

// silent vérifie que l'hôte n'émet rien pendant `d`.
func (b *board) silent(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case got := <-b.lines:
		t.Fatalf("émission inattendue : %q", got)
	case <-time.After(d):
	}
}

// safeLog : journal lisible pendant que Run écrit.
type safeLog struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (l *safeLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *safeLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// harness lance Run avec un opener qui fournit une nouvelle carte à chaque
// ouverture.
type harness struct {
	boards chan *board
	opens  atomic.Int32
	logs   *safeLog
	cancel context.CancelFunc
	done   chan error
}

func start(t *testing.T, cfg Config, feed Feed, serial bool) *harness {
	t.Helper()
	h := &harness{boards: make(chan *board, 10), logs: &safeLog{}, done: make(chan error, 1)}
	cfg.Log = log.New(h.logs, "", 0)
	open := func() (Endpoint, error) {
		h.opens.Add(1)
		host, dev := net.Pipe()
		h.boards <- newBoard(dev)
		return Endpoint{Port: host, Name: "pipe", Serial: serial}, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	go func() { h.done <- Run(ctx, cfg, open, feed) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-h.done:
		case <-time.After(2 * time.Second):
			t.Error("Run ne s'arrête pas après annulation")
		}
	})
	return h
}

func (h *harness) board(t *testing.T) *board {
	t.Helper()
	select {
	case b := <-h.boards:
		return b
	case <-time.After(2 * time.Second):
		t.Fatal("aucune ouverture de port")
		return nil
	}
}

// Délais courts : le test reste rapide, les proportions sont celles du réel.
var fast = Config{
	Heartbeat:    100 * time.Millisecond,
	Poll:         10 * time.Millisecond,
	ReadyTimeout: time.Hour,
	RetryDelay:   20 * time.Millisecond,
}

// --- Tests -----------------------------------------------------------------------

func TestWaitsForReadyBeforeSending(t *testing.T) {
	h := start(t, fast, &fakeFeed{}, true)
	b := h.board(t)
	// Rien avant « # pret » : la carte redémarre et perdrait la ligne.
	b.silent(t, 150*time.Millisecond)
	b.say(t, "# pret (protocole 5, firmware 1234abcd)")
	b.expect(t, "L1", time.Second)
	if !strings.Contains(h.logs.String(), "< # pret (protocole 5, firmware 1234abcd)") {
		t.Errorf("« # pret » non journalisé : %q", h.logs.String())
	}
}

func TestSendsAnywayWithoutReady(t *testing.T) {
	cfg := fast
	cfg.ReadyTimeout = 50 * time.Millisecond
	h := start(t, cfg, &fakeFeed{}, true)
	h.board(t).expect(t, "L1", time.Second)
	if !strings.Contains(h.logs.String(), "pas de « # pret »") {
		t.Errorf("absence de « # pret » non signalée : %q", h.logs.String())
	}
}

func TestHeartbeatKeepsTheLinkAlive(t *testing.T) {
	h := start(t, fast, &fakeFeed{}, true)
	b := h.board(t)
	b.say(t, "# pret (protocole 5)")
	b.expect(t, "L1", time.Second)
	b.silent(t, 70*time.Millisecond) // pas avant l'intervalle
	b.expect(t, "L2", 100*time.Millisecond)
	b.expect(t, "L3", 150*time.Millisecond)
}

func TestNewSnapshotIsSentImmediately(t *testing.T) {
	cfg := fast
	cfg.Heartbeat = time.Hour
	feed := &fakeFeed{}
	h := start(t, cfg, feed, true)
	b := h.board(t)
	b.say(t, "# pret (protocole 5)")
	b.expect(t, "L1", time.Second)
	feed.changed.Store(true)
	b.expect(t, "L2", 200*time.Millisecond)
}

func TestBoardRebootGetsCurrentStateAgain(t *testing.T) {
	cfg := fast
	cfg.Heartbeat = time.Hour
	h := start(t, cfg, &fakeFeed{}, true)
	b := h.board(t)
	b.say(t, "# pret (protocole 5)")
	b.expect(t, "L1", time.Second)
	b.say(t, "# ok")
	b.say(t, "# pret (protocole 5)") // bouton reset : la carte a tout oublié
	b.expect(t, "L2", 200*time.Millisecond)
}

func TestReconnectsAfterUnplug(t *testing.T) {
	h := start(t, fast, &fakeFeed{}, true)
	b := h.board(t)
	b.say(t, "# pret (protocole 5)")
	b.expect(t, "L1", time.Second)

	b.conn.Close() // débranchement
	b2 := h.board(t)
	b2.say(t, "# pret (protocole 5)")
	b2.expect(t, "L2", time.Second)
	if h.opens.Load() != 2 {
		t.Errorf("%d ouvertures, attendu 2", h.opens.Load())
	}
	if !strings.Contains(h.logs.String(), "liaison coupée") {
		t.Errorf("coupure non journalisée : %q", h.logs.String())
	}
}

// frozenPort : carte figée encore branchée, qui ne lit plus rien, avec le
// comportement de macOS : une écriture bloque jusqu'à ce que la file de
// sortie soit vidée (ResetOutputBuffer), et la fermeture attend la fin des
// écritures en cours.
type frozenPort struct {
	inUse   sync.RWMutex // écritures en cours (lecture), fermeture (écriture)
	mu      sync.Mutex
	release chan struct{} // fermé par ResetOutputBuffer
	closed  chan struct{}
	once    sync.Once
}

func newFrozenPort() *frozenPort {
	return &frozenPort{release: make(chan struct{}), closed: make(chan struct{})}
}

func (p *frozenPort) Read([]byte) (int, error) {
	<-p.closed
	return 0, io.EOF
}

func (p *frozenPort) Write(b []byte) (int, error) {
	p.inUse.RLock()
	defer p.inUse.RUnlock()
	p.mu.Lock()
	release := p.release
	p.mu.Unlock()
	<-release
	return len(b), nil
}

func (p *frozenPort) ResetOutputBuffer() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	close(p.release)
	p.release = make(chan struct{})
	return nil
}

func (p *frozenPort) Close() error {
	p.inUse.Lock() // attend les écritures en cours
	defer p.inUse.Unlock()
	p.once.Do(func() { close(p.closed) })
	return nil
}

// unflushablePort : frozenPort sans ResetOutputBuffer, dont la fermeture
// bloque donc pour toujours.
type unflushablePort struct{ p *frozenPort }

func (u unflushablePort) Read(b []byte) (int, error)  { return u.p.Read(b) }
func (u unflushablePort) Write(b []byte) (int, error) { return u.p.Write(b) }
func (u unflushablePort) Close() error                { return u.p.Close() }

func TestFrozenBoardIsReopened(t *testing.T) {
	boards := make(chan *board, 1)
	var opens atomic.Int32
	open := func() (Endpoint, error) {
		if opens.Add(1) == 1 {
			return Endpoint{Port: newFrozenPort(), Name: "figée", Serial: true}, nil
		}
		host, dev := net.Pipe()
		boards <- newBoard(dev)
		return Endpoint{Port: host, Name: "pipe", Serial: true}, nil
	}
	logs := &safeLog{}
	cfg := fast
	cfg.ReadyTimeout = 20 * time.Millisecond
	cfg.WriteTimeout = 50 * time.Millisecond
	cfg.Log = log.New(logs, "", 0)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, cfg, open, &fakeFeed{}) }()
	defer func() {
		cancel()
		<-done
	}()

	select {
	case b := <-boards:
		b.say(t, "# pret (protocole 5)")
		b.expect(t, "L2", time.Second) // L1 est restée dans la carte figée
	case <-time.After(2 * time.Second):
		t.Fatal("port de la carte figée jamais rouvert")
	}
	if !strings.Contains(logs.String(), "écriture bloquée") {
		t.Errorf("blocage non journalisé : %q", logs.String())
	}
	if strings.Contains(logs.String(), "fermeture du port bloquée") {
		t.Errorf("port vidé mais fermeture bloquée : %q", logs.String())
	}
}

func TestStopsWhileWriteIsBlocked(t *testing.T) {
	open := func() (Endpoint, error) {
		return Endpoint{Port: newFrozenPort(), Name: "figée", Serial: true}, nil
	}
	cfg := fast
	cfg.ReadyTimeout = 10 * time.Millisecond
	cfg.WriteTimeout = time.Hour
	cfg.Log = log.New(io.Discard, "", 0)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, cfg, open, &fakeFeed{}) }()
	time.Sleep(50 * time.Millisecond) // écriture en cours, bloquée
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run retenu par une écriture bloquée")
	}
}

func TestOpenErrorsAreRetriedAndLoggedOnce(t *testing.T) {
	var attempts atomic.Int32
	open := func() (Endpoint, error) {
		attempts.Add(1)
		return Endpoint{}, errors.New("aucune carte")
	}
	logs := &safeLog{}
	cfg := fast
	cfg.Log = log.New(logs, "", 0)
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if err := Run(ctx, cfg, open, &fakeFeed{}); err != nil {
		t.Fatalf("Run : %v", err)
	}
	if attempts.Load() < 3 {
		t.Errorf("%d tentatives seulement", attempts.Load())
	}
	if n := strings.Count(logs.String(), "aucune carte"); n != 1 {
		t.Errorf("erreur journalisée %d fois, attendu 1", n)
	}
}

func TestStdoutSendsAtOnceAndStopsWhenClosed(t *testing.T) {
	h := start(t, fast, &fakeFeed{}, false)
	b := h.board(t)
	b.expect(t, "L1", 50*time.Millisecond) // pas d'attente de « # pret »
	b.conn.Close()
	select {
	case err := <-h.done:
		if err == nil {
			t.Error("la fin du pipe doit être rendue comme erreur")
		}
		h.done <- err // pour le nettoyage
	case <-time.After(time.Second):
		t.Fatal("Run continue après la fermeture de la sortie")
	}
	if h.opens.Load() != 1 {
		t.Errorf("sortie standard rouverte : %d ouvertures", h.opens.Load())
	}
}

func TestBoardLogsAreShownNotInterpreted(t *testing.T) {
	h := start(t, fast, &fakeFeed{}, true)
	b := h.board(t)
	b.say(t, "ESP-ROM:esp32s3-20210327") // bruit de démarrage
	b.say(t, "# pret (protocole 5)")
	b.expect(t, "L1", time.Second)
	b.say(t, "# ok")
	b.say(t, "# partiellement ignore : seven_day.used invalide")
	time.Sleep(50 * time.Millisecond)
	logs := h.logs.String()
	if !strings.Contains(logs, "< # partiellement ignore") {
		t.Errorf("log de la carte non affiché : %q", logs)
	}
	if strings.Contains(logs, "# ok") || strings.Contains(logs, "ESP-ROM") {
		t.Errorf("« # ok » et le bruit ne s'affichent qu'en mode verbeux : %q", logs)
	}
}

func TestWarnsOnOtherProtocolVersion(t *testing.T) {
	h := start(t, fast, &fakeFeed{}, true)
	b := h.board(t)
	b.say(t, "# pret (protocole 2, firmware 00000000)")
	b.expect(t, "L1", time.Second)
	if !strings.Contains(h.logs.String(), "attention") {
		t.Errorf("version différente non signalée : %q", h.logs.String())
	}
}

func TestParseReady(t *testing.T) {
	for line, want := range map[string]Ready{
		"# pret (protocole 5, firmware 1a2b3c4d)": {Protocol: 5, Firmware: "1a2b3c4d"},
		"# pret (protocole 5)":                    {Protocol: 5},
		"# pret":                                  {},
	} {
		if got, ok := ParseReady(line); !ok || got != want {
			t.Errorf("%q : %+v, attendu %+v", line, got, want)
		}
	}
	if _, ok := ParseReady("# ok"); ok {
		t.Error("« # ok » lu comme une annonce")
	}
}

func TestWarnsOnOtherFirmware(t *testing.T) {
	cfg := fast
	cfg.Firmware = "1234abcd"
	h := start(t, cfg, &fakeFeed{}, true)
	b := h.board(t)
	b.say(t, "# pret (protocole 5, firmware 1234abcd)")
	b.expect(t, "L1", time.Second)
	if strings.Contains(h.logs.String(), "attention") {
		t.Errorf("même firmware signalé : %q", h.logs.String())
	}
	b.say(t, "# pret (protocole 5, firmware 99999999)")
	b.expect(t, "L2", time.Second)
	if !strings.Contains(h.logs.String(), "firmware 99999999, celui compilé avec ce programme est 1234abcd") {
		t.Errorf("autre firmware non signalé : %q", h.logs.String())
	}
}

func TestMonitorFollowsTheLink(t *testing.T) {
	cfg := fast
	cfg.Heartbeat = time.Hour
	cfg.Monitor = &Monitor{}
	h := start(t, cfg, &fakeFeed{}, true)
	b := h.board(t)
	b.say(t, "# pret (protocole 5, firmware 1234abcd)")
	b.expect(t, "L1", time.Second)
	b.say(t, "# ok")
	b.say(t, "# partiellement ignore : x")
	time.Sleep(50 * time.Millisecond)

	st := cfg.Monitor.Status()
	if !st.Connected || st.Port != "pipe" || st.Board != "# pret (protocole 5, firmware 1234abcd)" ||
		st.LastLine != "L1" || st.LastSentAt.IsZero() || st.Acks != 1 || st.LastLog != "# partiellement ignore : x" {
		t.Errorf("état : %+v", st)
	}

	b.conn.Close()
	b2 := h.board(t) // rouvert : état remis à zéro
	time.Sleep(20 * time.Millisecond)
	if st := cfg.Monitor.Status(); !st.Connected || st.Acks != 0 || st.Board != "" {
		t.Errorf("après reprise : %+v", st)
	}
	_ = b2
}

func TestSourceIsReadWithoutBoard(t *testing.T) {
	// Sans carte, la source est relue quand même : ses erreurs (jeton
	// introuvable…) apparaissent dans les logs sans attendre le branchement.
	feed := &fakeFeed{}
	cfg := fast
	cfg.Log = log.New(io.Discard, "", 0)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	noBoard := func() (Endpoint, error) { return Endpoint{}, errors.New("aucune carte") }
	go func() { done <- Run(ctx, cfg, noBoard, feed) }()

	deadline := time.Now().Add(time.Second)
	for feed.refreshes.Load() < 5 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	if n := feed.refreshes.Load(); n < 5 {
		t.Errorf("source relue %d fois sans carte", n)
	}
}

// Port qui ne se vide pas : sa fermeture bloquée est abandonnée, la liaison
// rouvre et l'arrêt reste possible.
func TestStuckCloseIsAbandoned(t *testing.T) {
	var opens atomic.Int32
	open := func() (Endpoint, error) {
		opens.Add(1)
		return Endpoint{Port: unflushablePort{newFrozenPort()}, Name: "figée", Serial: true}, nil
	}
	logs := &safeLog{}
	cfg := fast
	cfg.ReadyTimeout = 10 * time.Millisecond
	cfg.WriteTimeout = 30 * time.Millisecond
	cfg.Log = log.New(logs, "", 0)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, cfg, open, &fakeFeed{}) }()
	deadline := time.Now().Add(2 * time.Second)
	for opens.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if opens.Load() < 2 {
		t.Fatalf("port jamais rouvert : %q", logs.String())
	}
	if !strings.Contains(logs.String(), "fermeture du port bloquée") {
		t.Errorf("fermeture abandonnée non journalisée : %q", logs.String())
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run retenu par une fermeture bloquée")
	}
}
