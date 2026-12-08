package logfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		return "<absent>"
	}
	return string(data)
}

func TestRotationKeepsCappedFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "agent-beacon.log")
	w, err := Open(path, 10, 2)
	if err != nil {
		t.Fatal(err)
	}
	// Lignes de 6 octets : une seule tient dans 10 octets.
	for _, line := range []string{"aaaaa\n", "bbbbb\n", "ccccc\n", "ddddd\n"} {
		if _, err := w.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	w.Close()

	want := map[string]string{
		path:        "ddddd\n",
		path + ".1": "ccccc\n",
		path + ".2": "bbbbb\n",
		path + ".3": "<absent>", // au-delà de keep : supprimé
	}
	for p, content := range want {
		if got := read(t, p); got != content {
			t.Errorf("%s = %q, attendu %q", filepath.Base(p), got, content)
		}
	}
}

func TestReopenAppendsAndCountsExistingSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent-beacon.log")
	os.WriteFile(path, []byte("ancien\n"), 0o600) // 7 octets déjà là

	w, err := Open(path, 10, 1)
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte("xy\n")) // 10 octets : tient encore
	w.Write([]byte("z\n"))  // dépasserait : rotation
	w.Close()

	if got := read(t, path+".1"); got != "ancien\nxy\n" {
		t.Errorf(".1 = %q", got)
	}
	if got := read(t, path); got != "z\n" {
		t.Errorf("courant = %q", got)
	}
}

func TestOversizedWriteIsNotSplit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent-beacon.log")
	w, _ := Open(path, 4, 1)
	long := strings.Repeat("x", 9) + "\n"
	w.Write([]byte(long))
	w.Close()
	if got := read(t, path); got != long {
		t.Errorf("courant = %q", got)
	}
}

func TestWriteAfterClose(t *testing.T) {
	w, _ := Open(filepath.Join(t.TempDir(), "a.log"), 10, 1)
	w.Close()
	if _, err := w.Write([]byte("x")); err == nil {
		t.Error("écriture après fermeture acceptée")
	}
}

func TestInvalidLimits(t *testing.T) {
	dir := t.TempDir()
	if _, err := Open(filepath.Join(dir, "a.log"), 0, 1); err == nil {
		t.Error("taille 0 acceptée")
	}
	if _, err := Open(filepath.Join(dir, "a.log"), 10, 0); err == nil {
		t.Error("keep 0 accepté")
	}
}
