//go:build darwin || linux

package sims

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/jbwittner/agent_beacon/server/internal/pty"
)

// declare écrit <dir>/<name>.pty avec content ; locked : verrou exclusif
// gardé jusqu'à la fin du test, comme un simulateur qui tourne.
func declare(t *testing.T, dir, name, content string, locked bool) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(dir, name+Ext), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	if _, err := f.WriteString(content); err != nil {
		t.Fatal(err)
	}
	if locked {
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			t.Fatal(err)
		}
	}
}

func newPTY(t *testing.T) string {
	t.Helper()
	master, slave, err := pty.Pair()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { master.Close() })
	return slave
}

func TestListLiveSimulators(t *testing.T) {
	dir := t.TempDir()
	a, b := newPTY(t), newPTY(t)
	declare(t, dir, "sim-console", a+"\n", true)
	declare(t, dir, "rond", b, true)
	ports, err := List(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(ports) != 2 {
		t.Fatalf("ports : %+v", ports)
	}
	seen := map[string]string{}
	for _, p := range ports {
		seen[p.Sim] = p.Path
		if p.ID() != "pty" || p.VID != 0 || p.Product != "simulateur "+p.Sim {
			t.Errorf("port : %+v", p)
		}
	}
	if seen["sim-console"] != a || seen["rond"] != b {
		t.Errorf("chemins : %v", seen)
	}
}

func TestListIgnoresStaleAndBogus(t *testing.T) {
	dir := t.TempDir()
	p := newPTY(t)
	declare(t, dir, "arrete", p, false)                  // simulateur arrêté : déverrouillé
	declare(t, dir, "null", "/dev/null", true)           // pas un pty
	declare(t, dir, "texte", "/etc/hosts", true)         // pas un pty
	declare(t, dir, "absent", "/dev/ttys999999\n", true) // forme de pty, mais n'existe pas
	declare(t, dir, "vide", "", true)
	declare(t, dir, "", p, true) // « .pty » sans nom
	if err := os.WriteFile(filepath.Join(dir, "autre.txt"), []byte(p), 0o600); err != nil {
		t.Fatal(err)
	}
	// Lien symbolique vers un fichier verrouillé : jamais suivi.
	declare(t, dir, "cible", p, true)
	os.Rename(filepath.Join(dir, "cible"+Ext), filepath.Join(dir, "cible.verrou"))
	if err := os.Symlink(filepath.Join(dir, "cible.verrou"), filepath.Join(dir, "lien"+Ext)); err != nil {
		t.Fatal(err)
	}
	ports, err := List(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(ports) != 0 {
		t.Fatalf("aucun simulateur attendu : %+v", ports)
	}
	// Le fichier d'un simulateur arrêté reste déverrouillé après List.
	f, _ := os.Open(filepath.Join(dir, "arrete"+Ext))
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Errorf("verrou laissé par List : %v", err)
	}
}

func TestListMissingDir(t *testing.T) {
	ports, err := List(filepath.Join(t.TempDir(), "absent"))
	if err != nil || ports != nil {
		t.Fatalf("%v, %v", ports, err)
	}
}

func TestDir(t *testing.T) {
	if got := Dir("/c"); got != "/c/simulateurs" {
		t.Fatal(got)
	}
}

func TestAlive(t *testing.T) {
	dir := t.TempDir()
	a, b := newPTY(t), newPTY(t)
	declare(t, dir, "vivant", a, true)
	declare(t, dir, "arrete", a, false)
	ports, _ := List(dir)
	if len(ports) != 1 || ports[0].SimFile != filepath.Join(dir, "vivant"+Ext) {
		t.Fatalf("ports : %+v", ports)
	}
	if err := Alive(ports[0].SimFile, a); err != nil {
		t.Errorf("vivant : %v", err)
	}
	if err := Alive(ports[0].SimFile, b); err != ErrGone {
		t.Errorf("autre pty : %v", err)
	}
	if err := Alive(filepath.Join(dir, "arrete"+Ext), a); err != ErrGone {
		t.Errorf("déverrouillé : %v", err)
	}
	if err := Alive(filepath.Join(dir, "absent"+Ext), a); err != ErrGone {
		t.Errorf("absent : %v", err)
	}
}
