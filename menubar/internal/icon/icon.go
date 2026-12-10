// Package icon dessine l'icône de barre des menus : le hibou, mascotte
// d'Agent Beacon, noir sur fond transparent, en gabarit que macOS teinte
// selon le thème clair ou sombre. 44×44 px, soit 22 pt en @2x ; le dessin
// de 13 × 14 pixels à 3 px par pixel, net (pas d'anticrénelage).
//
// Un gabarit n'a qu'une teinte : la silhouette est pleine, les yeux (Y)
// sont troués et la pupille (K) reste pleine, un œil en anneau qui garde le
// hibou lisible. Le dessin est une copie de displays/common/hibou.txt ; un
// test vérifie qu'elle n'en a pas divergé.
package icon

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
)

// Size : côté de l'icône en pixels.
const Size = 44

const scale = 3               // pixels d'écran par pixel du dessin
const offsetX, offsetY = 2, 1 // le dessin (39 × 42) centré dans 44 × 44

// grid : le hibou (copie de la section [grille] de hibou.txt).
var grid = [14]string{
	"D...........D",
	"DD.........DD",
	"BDBBBBBBBBBDB",
	"BBFFFFBFFFFBB",
	"BFYYYFBFYYYFB",
	"BFYKYFOFYKYFB",
	"BFYYYFOFYYYFB",
	"BBFFFBBBFFFBB",
	"DBLLLLLLLLLBD",
	"DBLBLBLBLBLBD",
	"DBLLLLLLLLLBD",
	".DBLBLBLBLBD.",
	"..DBBBBBBBD..",
	"...OO...OO...",
}

// Template : l'icône en PNG, en gabarit (teintée par macOS).
func Template() []byte { return draw(color.NRGBA{}) }

// Couleurs de l'alerte de quota : l'icône n'est plus un gabarit, elle
// garde sa couleur dans les deux thèmes.
var (
	Warning  = color.NRGBA{R: 0xE8, G: 0x89, B: 0x0C} // orange
	Critical = color.NRGBA{R: 0xE5, G: 0x48, B: 0x4D} // rouge
)

// Colored : l'icône pleine dans la couleur c (alerte), en PNG.
func Colored(c color.NRGBA) []byte { return draw(c) }

// draw : la silhouette dans la couleur c (noir en gabarit), alpha 0 ou 255.
func draw(c color.NRGBA) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, Size, Size))
	full := color.NRGBA{R: c.R, G: c.G, B: c.B, A: 255}
	for row, line := range grid {
		for col := range len(line) {
			if line[col] == '.' || line[col] == 'Y' {
				continue
			}
			for dy := range scale {
				for dx := range scale {
					img.SetNRGBA(offsetX+col*scale+dx, offsetY+row*scale+dy, full)
				}
			}
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}
