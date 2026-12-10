package displays

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExpectedFirmwares(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache", ExpectedFile)
	if got := ReadExpected(path); len(got) != 0 {
		t.Fatalf("absent : %v", got)
	}
	if err := RecordExpected(path, "round-s3", "v1.4.0-105-g2ea3a5e"); err != nil {
		t.Fatal(err)
	}
	if err := RecordExpected(path, "crowpanel-p4", "v1.4.0-100-gfefbb88"); err != nil {
		t.Fatal(err)
	}
	if err := RecordExpected(path, "round-s3", "v1.4.0-106-gd82adcb-dirty"); err != nil {
		t.Fatal(err)
	}
	got := ReadExpected(path)
	if got["round-s3"] != "v1.4.0-106-gd82adcb-dirty" || got["crowpanel-p4"] != "v1.4.0-100-gfefbb88" || len(got) != 2 {
		t.Errorf("après trois écritures : %v", got)
	}
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("droits : %v %v", fi.Mode(), err)
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".*"))
	if len(left) != 0 {
		t.Errorf("fichiers temporaires restés : %v", left)
	}
}

func TestExpectedFirmwaresRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), ExpectedFile)
	for _, c := range []struct{ model, version string }{
		{"", "1.0"}, {"rond s3", "1.0"}, {"round-s3", ""}, {"round-s3", "v1\n2"},
		{"round-s3", string(make([]byte, 65))},
	} {
		if err := RecordExpected(path, c.model, c.version); err == nil {
			t.Errorf("%q %q accepté", c.model, c.version)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("fichier écrit malgré les refus")
	}
	// Fichier invalide ou entrée invalide : ignorés à la lecture.
	os.WriteFile(path, []byte("pas du json"), 0o600)
	if got := ReadExpected(path); len(got) != 0 {
		t.Errorf("invalide : %v", got)
	}
	os.WriteFile(path, []byte(`{"round-s3":"2.0.0","mauvais modèle":"1"}`), 0o600)
	if got := ReadExpected(path); len(got) != 1 || got["round-s3"] != "2.0.0" {
		t.Errorf("entrée invalide gardée : %v", got)
	}
	// Une écriture sur un fichier invalide repart d'un fichier propre.
	os.WriteFile(path, []byte("pas du json"), 0o600)
	if err := RecordExpected(path, "round-s3", "2.1.0"); err != nil || ReadExpected(path)["round-s3"] != "2.1.0" {
		t.Errorf("réécriture : %v %v", err, ReadExpected(path))
	}
}
