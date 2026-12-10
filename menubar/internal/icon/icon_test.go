package icon

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var hibouFile = filepath.Join("..", "..", "..", "displays", "common", "hibou.txt")

// grille : la section [grille] de hibou.txt — « # » commentaire, lignes
// vides, « \r » et espaces de fin ignorés.
func grille(text string) []string {
	var out []string
	in := false
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, " \t\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			in = line == "[grille]"
			continue
		}
		if in {
			out = append(out, line)
		}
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

func decode(t *testing.T, b []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != Size || b.Dy() != Size {
		t.Fatalf("taille %v", b)
	}
	return img
}

func alpha(img image.Image, x, y int) uint32 {
	_, _, _, a := img.At(x, y).RGBA()
	return a
}

func sameRGB(c color.Color, want color.NRGBA) bool {
	n := color.NRGBAModel.Convert(c).(color.NRGBA)
	return n.R == want.R && n.G == want.G && n.B == want.B
}

func TestEgalAuFichier(t *testing.T) {
	for name, text := range map[string]string{
		"fichier": readHibou(t),
		"CRLF":    "\r\n" + strings.ReplaceAll(readHibou(t), "\n", "\r\n\r\n") + "  \r\n",
	} {
		if got, want := strings.Join(grid[:], "\n"), strings.Join(grille(text), "\n"); got != want {
			t.Errorf("%s : grid diffère de hibou.txt [grille]\n%s\n---\n%s", name, got, want)
		}
	}
}

// Un gabarit : macOS ne garde que l'alpha ; un alpha intermédiaire rendrait
// le hibou flou.
func TestTemplateBinaire(t *testing.T) {
	img := decode(t, Template())
	for y := range Size {
		for x := range Size {
			r, g, b, a := img.At(x, y).RGBA()
			if r != 0 || g != 0 || b != 0 {
				t.Fatalf("pixel coloré en %d,%d : un gabarit est noir", x, y)
			}
			if a != 0 && a != 0xffff {
				t.Fatalf("alpha intermédiaire %d en %d,%d", a, x, y)
			}
		}
	}
}

// Échelle 3, décalage (2, 1) : le pixel (c, l) du dessin couvre
// (2+3c … 4+3c, 1+3l … 3+3l).
func TestTemplateMasque(t *testing.T) {
	img := decode(t, Template())
	for name, p := range map[string][2]int{
		"aigrette (0,0)": {2, 1}, "aigrette, coin bas droit": {4, 3},
		"pupille (3,5)": {2 + 3*3, 1 + 3*5}, "corps (6,2)": {2 + 3*6, 1 + 3*2}, "patte (3,13)": {2 + 3*3, 1 + 3*13},
	} {
		if alpha(img, p[0], p[1]) != 0xffff {
			t.Errorf("%s vide en %v", name, p)
		}
	}
	for name, p := range map[string][2]int{
		"œil (2,4)": {2 + 3*2, 1 + 3*4}, "œil (10,6)": {2 + 3*10, 1 + 3*6}, "entre les aigrettes (6,0)": {2 + 3*6, 1},
		"coin": {0, 0}, "coin bas droit": {43, 43}, "marge gauche": {1, 20},
	} {
		if alpha(img, p[0], p[1]) != 0 {
			t.Errorf("%s peint en %v", name, p)
		}
	}
}

func TestColored(t *testing.T) {
	img := decode(t, Colored(Critical))
	tpl := decode(t, Template())
	for y := range Size {
		for x := range Size {
			a, ta := alpha(img, x, y), alpha(tpl, x, y)
			if a != ta {
				t.Fatalf("forme différente du gabarit en %d,%d", x, y)
			}
			if a == 0xffff && !sameRGB(img.At(x, y), Critical) {
				t.Fatalf("pixel plein %v en %d,%d, attendu %v", img.At(x, y), x, y, Critical)
			}
		}
	}
}
