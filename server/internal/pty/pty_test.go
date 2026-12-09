package pty

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// screen : tout ce que le programme a affiché, lu en continu.
type screen struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *screen) waitFor(t *testing.T, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		ok := strings.Contains(s.buf.String(), want)
		s.mu.Unlock()
		if ok {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t.Fatalf("jamais affiché : %q\nécran : %q", want, s.buf.String())
}

func TestProgramSeesATerminal(t *testing.T) {
	// Le programme voit un terminal (test -t), de la taille donnée, et lit
	// ce qu'on tape.
	cmd := exec.Command("/bin/sh", "-c", `test -t 0 && test -t 1 && echo "tty oui"; stty size; read l; echo "lu:$l"`)
	master, err := Start(cmd, 33, 101)
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	s := &screen{}
	go io.Copy(s, master)
	s.waitFor(t, "tty oui")
	s.waitFor(t, "33 101")
	if _, err := master.Write([]byte("bonjour\r")); err != nil {
		t.Fatal(err)
	}
	s.waitFor(t, "lu:bonjour")
	if err := cmd.Wait(); err != nil {
		t.Errorf("fin : %v", err)
	}
}

func TestResizeAndSignalKeys(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", `trap 'echo "taille:$(stty size)"' WINCH; echo pret; while :; do sleep 0.05; done`)
	master, err := Start(cmd, 24, 80)
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	s := &screen{}
	go io.Copy(s, master)
	s.waitFor(t, "pret")
	if err := Resize(master, 40, 120); err != nil {
		t.Fatal(err)
	}
	s.waitFor(t, "taille:40 120")
	master.Write([]byte{3}) // Ctrl-C : le terminal envoie SIGINT au programme
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		cmd.Process.Kill()
		t.Fatal("Ctrl-C sans effet : pas de terminal de contrôle")
	}
}

func TestPair(t *testing.T) {
	// Paire sans programme : ce qui est écrit côté esclave se lit côté maître.
	master, slaveName, err := Pair()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	slave, err := os.OpenFile(slaveName, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer slave.Close()
	if _, err := slave.Write([]byte("salut")); err != nil {
		t.Fatal(err)
	}
	s := &screen{}
	go io.Copy(s, master)
	s.waitFor(t, "salut")
}
