package single

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSecondInstanceIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sous-dossier", "agent-beacon.lock")
	first, err := Acquire(path)
	if err != nil {
		t.Fatal(err)
	}

	_, err = Acquire(path)
	var running *RunningError
	if !errors.Is(err, ErrRunning) || !errors.As(err, &running) {
		t.Fatalf("ErrRunning attendu : %v", err)
	}
	if running.PID != os.Getpid() {
		t.Errorf("pid %d, attendu celui de la première instance %d", running.PID, os.Getpid())
	}

	first.Release()
	again, err := Acquire(path)
	if err != nil {
		t.Fatalf("verrou libéré : nouvelle instance refusée : %v", err)
	}
	again.Release()
}
