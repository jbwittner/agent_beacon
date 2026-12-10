package main

import (
	"errors"
	"io"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/serial"
)

type fakePort struct{ io.ReadWriter }

func (fakePort) SetWriteDeadline(time.Time) error { return nil }
func (fakePort) Close() error                     { return nil }

// Port libéré à l'instant : encore occupé deux fois, puis ouvert.
func TestOpenBusyRetries(t *testing.T) {
	calls := 0
	open := func(string) (serial.Port, error) {
		calls++
		if calls < 3 {
			return nil, serial.ErrBusy
		}
		return fakePort{}, nil
	}
	p, err := openBusy(open, "/dev/cu.x", time.Second, time.Millisecond)
	if err != nil || p == nil || calls != 3 {
		t.Fatalf("p=%v err=%v appels=%d", p, err, calls)
	}
}

// Toujours occupé : ErrBusy après le délai ; autre erreur : rendue aussitôt.
func TestOpenBusyGivesUp(t *testing.T) {
	busy := func(string) (serial.Port, error) { return nil, serial.ErrBusy }
	start := time.Now()
	if _, err := openBusy(busy, "/dev/cu.x", 30*time.Millisecond, 5*time.Millisecond); !errors.Is(err, serial.ErrBusy) {
		t.Fatalf("err=%v", err)
	}
	if time.Since(start) < 30*time.Millisecond {
		t.Fatal("abandon avant le délai")
	}
	calls := 0
	other := errors.New("pas de port")
	fail := func(string) (serial.Port, error) { calls++; return nil, other }
	if _, err := openBusy(fail, "/dev/cu.x", time.Second, time.Millisecond); !errors.Is(err, other) || calls != 1 {
		t.Fatalf("err=%v appels=%d", err, calls)
	}
}
