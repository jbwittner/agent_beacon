package owl

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// update : go test ./internal/owl -update réécrit docs/hibou.svg.
var update = flag.Bool("update", false, "réécrire docs/hibou.svg")

var (
	hibouFile = filepath.Join("..", "..", "..", "displays", "common", "hibou.txt")
	svgFile   = filepath.Join("..", "..", "..", "docs", "hibou.svg")
)

// sections : lit hibou.txt — « # » commentaire, lignes vides, « \r » et
// espaces de fin ignorés ; une section par « [nom] ».
func sections(text string) map[string][]string {
	out := map[string][]string{}
	current := ""
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, " \t\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			current = line[1 : len(line)-1]
			continue
		}
		out[current] = append(out[current], line)
	}
	return out
}

func readHibou(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(hibouFile)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func checkAgainst(t *testing.T, s map[string][]string) {
	t.Helper()
	if got, want := Grid[:], s["grille"]; strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("Grid = %q, hibou.txt [grille] = %q", got, want)
	}
	colors := s["couleurs"]
	if len(colors) != len(Colors) {
		t.Fatalf("%d couleurs dans hibou.txt, %d dans Colors", len(colors), len(Colors))
	}
	for _, line := range colors {
		key, hex := line[0], "#"+strings.ToUpper(line[2:])
		if Colors[key] != hex {
			t.Errorf("Colors[%c] = %q, hibou.txt %q", key, Colors[key], hex)
		}
	}
}

func TestEgalAuFichier(t *testing.T) { checkAgainst(t, sections(readHibou(t))) }

func TestLecteurCRLF(t *testing.T) {
	text := "\r\n" + strings.ReplaceAll(readHibou(t), "\n", "\r\n\r\n") + "  \r\n"
	checkAgainst(t, sections(text))
}

func TestSVG(t *testing.T) {
	svg := string(SVG())
	if !strings.HasPrefix(svg, "<svg ") || !strings.Contains(svg, `viewBox="0 0 13 14"`) ||
		!strings.Contains(svg, `shape-rendering="crispEdges"`) {
		t.Fatalf("en-tête SVG inattendu : %.120s", svg)
	}
	first := `<rect x="0" y="0" width="1" height="1" fill="#5E3A1A"/>`
	if !strings.Contains(svg, ">"+first) {
		t.Errorf("premier rect absent : %s", first)
	}
	// Ligne 1 « DD.........DD » : deux suites de deux pixels, rien pour les points.
	if !strings.Contains(svg, `<rect x="0" y="1" width="2" height="1" fill="#5E3A1A"/><rect x="11" y="1" width="2" height="1" fill="#5E3A1A"/>`) {
		t.Errorf("suites de la ligne 1 mal fusionnées")
	}
	if strings.Count(svg, "<rect") < 14 {
		t.Errorf("trop peu de rects : %d", strings.Count(svg, "<rect"))
	}
	if *update {
		if err := os.WriteFile(svgFile, SVG(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(svgFile)
	if err != nil {
		t.Fatalf("%v (go test ./internal/owl -update pour le créer)", err)
	}
	if !bytes.Equal(want, SVG()) {
		t.Errorf("%s diffère (go test ./internal/owl -update pour le réécrire)", svgFile)
	}
}
