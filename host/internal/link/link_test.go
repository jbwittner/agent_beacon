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
