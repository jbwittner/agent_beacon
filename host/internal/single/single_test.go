package single

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSecondInstanceIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sous-dossier", "beacon-host.lock")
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

func TestDefaultPathIsPerUser(t *testing.T) {
	path, err := DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	cache, _ := os.UserCacheDir()
	if filepath.Dir(filepath.Dir(path)) != cache || filepath.Base(path) != "beacon-host.lock" {
		t.Errorf("chemin %q", path)
	}
}
