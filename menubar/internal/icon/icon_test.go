package icon

import (
	"bytes"
	"image/color"
	"image/png"
	"testing"
)

func sameRGB(c color.Color, want color.NRGBA) bool {
	n := color.NRGBAModel.Convert(c).(color.NRGBA)
	return n.R == want.R && n.G == want.G && n.B == want.B
}

func TestTemplate(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(Template()))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != Size || b.Dy() != Size {
		t.Fatalf("taille %v", b)
	}
	var opaque, clear, partial int
	for y := range Size {
		for x := range Size {
			r, g, b, a := img.At(x, y).RGBA()
			if r != 0 || g != 0 || b != 0 {
				t.Fatalf("pixel coloré en %d,%d : un gabarit est noir", x, y)
			}
			switch {
			case a == 0xffff:
				opaque++
			case a == 0:
				clear++
			default:
				partial++
			}
		}
	}
	if opaque < 100 || clear < 1000 || partial == 0 {
		t.Errorf("dessin : %d opaques, %d transparents, %d adoucis", opaque, clear, partial)
	}
	// Dôme, socle et rayons pleins ; coins et creux entre les rayons vides.
	for name, p := range map[string][2]int{"dôme": {22, 25}, "socle": {22, 34}, "rayon du haut": {22, 7}, "rayon de gauche": {12, 12}, "rayon de droite": {31, 12}} {
		if _, _, _, a := img.At(p[0], p[1]).RGBA(); a != 0xffff {
			t.Errorf("%s absent en %v", name, p)
		}
	}
	if _, _, _, a := img.At(17, 8).RGBA(); a != 0 {
		t.Error("creux entre les rayons peint")
	}
	if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
		t.Error("coin peint")
	}
}

func TestColored(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(Colored(Critical)))
	if err != nil {
		t.Fatal(err)
	}
	tpl, _ := png.Decode(bytes.NewReader(Template()))
	for y := range Size {
		for x := range Size {
			_, _, _, a := img.At(x, y).RGBA()
			_, _, _, ta := tpl.At(x, y).RGBA()
			if a != ta {
				t.Fatalf("forme différente du gabarit en %d,%d", x, y)
			}
			if a == 0xffff {
				if c := img.At(x, y); c != (Critical) && !sameRGB(c, Critical) {
					t.Fatalf("pixel plein %v en %d,%d, attendu %v", c, x, y, Critical)
				}
			}
		}
	}
}
