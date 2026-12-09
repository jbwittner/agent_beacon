package logfile

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRecentKeepsLastLines(t *testing.T) {
	r := NewRecent(3)
	io.WriteString(r, "un\ndeux\n")
	io.WriteString(r, "tr")
	if got := r.Lines(); !slices.Equal(got, []string{"un", "deux"}) {
		t.Fatalf("ligne commencée comptée : %q", got)
	}
	io.WriteString(r, "ois\r\nquatre\ncinq\n")
	if got, want := r.Lines(), []string{"trois", "quatre", "cinq"}; !slices.Equal(got, want) {
		t.Fatalf("Lines = %q, attendu %q", got, want)
	}
	if r.Count() != 5 {
		t.Fatalf("Count = %d, attendu 5", r.Count())
	}
	io.WriteString(r, "six\n")
	if got, want := r.Lines(), []string{"quatre", "cinq", "six"}; !slices.Equal(got, want) {
		t.Fatalf("après un tour : %q, attendu %q", got, want)
	}
}

func TestRecentClipsLongLines(t *testing.T) {
	r := NewRecent(2)
	io.WriteString(r, strings.Repeat("x", 3*MaxLine))
	io.WriteString(r, strings.Repeat("y", MaxLine)+"\n")
	if got := r.Lines(); len(got) != 1 || len(got[0]) != MaxLine || got[0][0] != 'x' {
		t.Fatalf("ligne longue mal coupée : %d lignes, %d octets", len(got), len(got[0]))
	}
}

func TestRecentSignalsCompleteLines(t *testing.T) {
	r := NewRecent(0)
	ch, cancel := r.Subscribe()
	defer cancel()
	io.WriteString(r, "sans fin")
	select {
	case <-ch:
		t.Fatal("signal pour une ligne pas terminée")
	default:
	}
	io.WriteString(r, "\n")
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("pas de signal pour une ligne terminée")
	}
}

func TestSetLimits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent-beacon.log")
	w, err := Open(path, 10, 3)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	for _, line := range []string{"aaaaa\n", "bbbbb\n", "ccccc\n", "ddddd\n"} {
		w.Write([]byte(line))
	}
	if read(t, path+".3") != "aaaaa\n" {
		t.Fatalf(".3 = %q", read(t, path+".3"))
	}
	if err := w.SetLimits(100, 1); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{path + ".2", path + ".3"} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s gardé après keep = 1", p)
		}
	}
	w.Write([]byte("eeeee\n")) // tient sous le nouveau plafond : pas de rotation
	if got := read(t, path); got != "ddddd\neeeee\n" {
		t.Fatalf("courant = %q", got)
	}
	if err := w.SetLimits(0, 1); err == nil {
		t.Fatal("plafond nul accepté")
	}
}
