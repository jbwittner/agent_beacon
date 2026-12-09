// Package icon dessine l'icône de barre des menus : un gyrophare (dôme sur
// un socle, trois rayons au-dessus), noir sur fond transparent, en gabarit
// que macOS teinte selon le thème clair ou sombre. 44×44 px, soit 22 pt en
// @2x. Le dessin suit une grille de 44 unités, la même que le croquis validé.
package icon

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
)

// Size : côté de l'icône en pixels.
const Size = 44

const supersample = 4 // échantillons par côté de pixel (anticrénelage)

// Dôme : demi-disque supérieur.
const domeX, domeY, domeR = 22.0, 30.0, 11.0

// Socle : rectangle aux coins arrondis.
const baseX0, baseY0, baseX1, baseY1, baseR = 8.0, 31.0, 36.0, 37.0, 1.5

// Rayons : bâtonnets arrondis (de y 4 à 12, 3 de large) tournés autour du
// centre de l'icône.
const (
	rayTop, rayBottom, rayHalfWidth = 4.0, 12.0, 1.5
	pivot                           = 22.0
)

var rayAngles = []float64{-45, 0, 45} // degrés

// inside : le point (x, y) est dans le dessin.
func inside(x, y float64) bool {
	return inDome(x, y) || inBase(x, y) || inRay(x, y)
}

func inDome(x, y float64) bool {
	return y <= domeY && math.Hypot(x-domeX, y-domeY) <= domeR
}

func inBase(x, y float64) bool {
	if x < baseX0 || x > baseX1 || y < baseY0 || y > baseY1 {
		return false
	}
	// Coins : distance au centre de l'arrondi le plus proche.
	cx := math.Max(baseX0+baseR, math.Min(x, baseX1-baseR))
	cy := math.Max(baseY0+baseR, math.Min(y, baseY1-baseR))
	return math.Hypot(x-cx, y-cy) <= baseR
}

func inRay(x, y float64) bool {
	for _, deg := range rayAngles {
		// Ramène le point dans le repère du rayon vertical.
		a := -deg * math.Pi / 180
		dx, dy := x-pivot, y-pivot
		rx := pivot + dx*math.Cos(a) - dy*math.Sin(a)
		ry := pivot + dx*math.Sin(a) + dy*math.Cos(a)
		// Bâtonnet = segment vertical épaissi (bouts arrondis).
		sy := math.Max(rayTop+rayHalfWidth, math.Min(ry, rayBottom-rayHalfWidth))
		if math.Hypot(rx-pivot, ry-sy) <= rayHalfWidth {
			return true
		}
	}
	return false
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

// draw : le dessin dans la couleur c (noir en gabarit), alpha anticrénelé.
func draw(c color.NRGBA) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, Size, Size))
	const n = supersample * supersample
	for py := range Size {
		for px := range Size {
			hits := 0
			for sy := range supersample {
				for sx := range supersample {
					x := float64(px) + (float64(sx)+0.5)/supersample
					y := float64(py) + (float64(sy)+0.5)/supersample
					if inside(x, y) {
						hits++
					}
				}
			}
			img.SetNRGBA(px, py, color.NRGBA{R: c.R, G: c.G, B: c.B, A: uint8(255 * hits / n)})
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}
