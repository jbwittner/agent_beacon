package logtail

import (
	"fmt"
	"slices"
	"testing"
)

func TestKeepsLastLines(t *testing.T) {
	tail := &Tail{Size: 3}
	for i := range 5 {
		fmt.Fprintf(tail, "ligne %d\n", i)
	}
	if got, want := tail.Lines(), []string{"ligne 2", "ligne 3", "ligne 4"}; !slices.Equal(got, want) {
		t.Errorf("lignes %q, attendu %q", got, want)
	}
}

func TestSplitsAndJoinsWrites(t *testing.T) {
	tail := &Tail{}
	fmt.Fprint(tail, "a\nb")
	if got := tail.Lines(); !slices.Equal(got, []string{"a"}) {
		t.Fatalf("ligne non terminée gardée à part : %q", got)
	}
	fmt.Fprint(tail, "c\n")
	if got := tail.Lines(); !slices.Equal(got, []string{"a", "bc"}) {
		t.Errorf("lignes %q", got)
	}
}
