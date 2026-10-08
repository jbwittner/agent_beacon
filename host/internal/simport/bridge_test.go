package simport

import (
	"bufio"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// safeBuffer : console lisible pendant que Bridge écrit.
type safeBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestBridge(t *testing.T) {
	host, port := net.Pipe()      // hôte ↔ port virtuel
	simInR, simInW := io.Pipe()   // ce que reçoit le simulateur
	simOutR, simOutW := io.Pipe() // ce qu'il affiche
	cmdR, cmdW := io.Pipe()       // console de l'utilisateur
	console := &safeBuffer{}

	done := make(chan error, 1)
	go func() { done <- Bridge(port, simInW, simOutR, cmdR, console) }()

	simIn := bufio.NewScanner(simInR)
	next := func() string {
		t.Helper()
		got := make(chan string, 1)
		go func() {
			simIn.Scan()
			got <- simIn.Text()
		}()
		select {
		case line := <-got:
			return line
		case <-time.After(time.Second):
			t.Fatal("rien reçu par le simulateur")
			return ""
		}
	}

	// Hôte → simulateur.
	io.WriteString(host, "{\"quota\":{}}\r\n")
	if line := next(); line != `{"quota":{}}` {
		t.Errorf("simulateur a reçu %q", line)
	}
	// Commande de la console → simulateur.
	io.WriteString(cmdW, "@shot x.bmp\n")
	if line := next(); line != "@shot x.bmp" {
		t.Errorf("simulateur a reçu %q", line)
	}

	// Simulateur → hôte : seulement les logs.
	hostIn := bufio.NewScanner(host)
	go io.WriteString(simOutW, "> {\"quota\":{}}\n# ok\n")
	if !hostIn.Scan() || hostIn.Text() != "# ok" {
		t.Errorf("l'hôte a reçu %q, attendu « # ok » seul", hostIn.Text())
	}

	simOutW.Close() // simulateur fermé
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Bridge : %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Bridge continue après la fin du simulateur")
	}
	if out := console.String(); !strings.Contains(out, "> {\"quota\":{}}") || !strings.Contains(out, "# ok") {
		t.Errorf("console : %q", out)
	}
}
