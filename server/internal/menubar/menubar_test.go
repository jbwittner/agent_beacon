package menubar

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// Le programme de test joue l'icône quand BEACON_HELPER est défini :
// l'argument après « -- » dit comment se comporter.
func TestMain(m *testing.M) {
	if os.Getenv("BEACON_HELPER") != "" {
		helper(os.Args[len(os.Args)-1])
		return
	}
	os.Exit(m.Run())
}

func helper(mode string) {
	if f := os.Getenv("BEACON_RUNS"); f != "" {
		file, _ := os.OpenFile(f, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		file.WriteString("x")
		file.Close()
	}
	fmt.Println("bonjour")
	fmt.Fprint(os.Stderr, "sans fin de ligne")
	switch mode {
	case "exit0":
		os.Exit(0)
	case "exit1":
		os.Exit(1)
	case "wait":
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGTERM)
		<-sig
		os.Exit(0)
	case "ignore":
		signal.Ignore(syscall.SIGTERM)
		time.Sleep(time.Minute)
	}
}

// syncBuf : journal lisible pendant que le lanceur écrit.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func launcher(t *testing.T, mode string) (*Launcher, *syncBuf, string) {
	t.Helper()
	runs := filepath.Join(t.TempDir(), "runs")
	t.Setenv("BEACON_HELPER", "1")
	t.Setenv("BEACON_RUNS", runs)
	out := &syncBuf{}
	return &Launcher{
		Path:         os.Args[0],
		Args:         []string{"-test.run=^$", "--", mode},
		Log:          log.New(out, "", 0),
		RestartDelay: 10 * time.Millisecond,
		KillAfter:    200 * time.Millisecond,
	}, out, runs
}

func countRuns(path string) int {
	data, _ := os.ReadFile(path)
	return len(data)
}

func runFor(t *testing.T, l *Launcher, ctx context.Context) chan struct{} {
	t.Helper()
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()
	return done
}

func waitDone(t *testing.T, done chan struct{}, what string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("Run ne revient pas : %s", what)
	}
}

func TestExitZeroNotRestarted(t *testing.T) {
	l, out, runs := launcher(t, "exit0")
	waitDone(t, runFor(t, l, context.Background()), "sortie 0")
	if n := countRuns(runs); n != 1 {
		t.Errorf("lancements : %d", n)
	}
	for _, want := range []string{"icône : lancée", "icône : bonjour", "icône : sans fin de ligne", "icône : quittée"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("journal sans %q :\n%s", want, out)
		}
	}
}

func TestCrashRestarted(t *testing.T) {
	l, out, runs := launcher(t, "exit1")
	ctx, cancel := context.WithCancel(context.Background())
	done := runFor(t, l, ctx)
	deadline := time.Now().Add(5 * time.Second)
	for countRuns(runs) < 3 {
		if time.Now().After(deadline) {
			t.Fatalf("pas relancée :\n%s", out)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	waitDone(t, done, "annulation")
	if !strings.Contains(out.String(), "relance dans") {
		t.Errorf("relance non journalisée :\n%s", out)
	}
}

func TestStoppedWithContext(t *testing.T) {
	l, out, runs := launcher(t, "wait")
	ctx, cancel := context.WithCancel(context.Background())
	done := runFor(t, l, ctx)
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(out.String(), "bonjour") {
		if time.Now().After(deadline) {
			t.Fatal("icône jamais lancée")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if l.PID() <= 0 || l.PID() == os.Getpid() {
		t.Errorf("PID en marche = %d", l.PID())
	}
	cancel()
	waitDone(t, done, "SIGTERM")
	if l.PID() != 0 {
		t.Errorf("PID après arrêt = %d", l.PID())
	}
	if n := countRuns(runs); n != 1 {
		t.Errorf("lancements : %d", n)
	}
}

func TestKilledIfSigtermIgnored(t *testing.T) {
	l, out, _ := launcher(t, "ignore")
	ctx, cancel := context.WithCancel(context.Background())
	done := runFor(t, l, ctx)
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(out.String(), "bonjour") {
		if time.Now().After(deadline) {
			t.Fatal("icône jamais lancée")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	waitDone(t, done, "SIGKILL")
}

func TestMissingBinaryRetries(t *testing.T) {
	out := &syncBuf{}
	l := &Launcher{Path: filepath.Join(t.TempDir(), "absent"), Log: log.New(out, "", 0), RestartDelay: 10 * time.Millisecond}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	waitDone(t, runFor(t, l, ctx), "programme absent")
	if !strings.Contains(out.String(), "relance dans") {
		t.Errorf("journal :\n%s", out)
	}
}

func TestFind(t *testing.T) {
	// Le programme de test n'a pas d'icône à côté de lui.
	if _, err := Find(); err == nil {
		t.Error("beacon-menubar trouvé à côté du programme de test")
	}
}
