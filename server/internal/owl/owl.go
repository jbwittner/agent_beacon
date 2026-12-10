// Package owl dessine le hibou, mascotte d'Agent Beacon, en SVG : favicon
// et logo de la page de suivi, image du README (docs/hibou.svg).
//
// Le dessin est une copie de displays/common/hibou.txt, la référence
// commune aux afficheurs, au serveur et à la barre des menus ; un test
// vérifie qu'elle n'en a pas divergé.
package owl

import (
	"fmt"
	"strings"
	"sync"
)

// Grid : le hibou, 13 × 14 pixels, une lettre par couleur, « . » transparent.
var Grid = [14]string{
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

// Colors : la couleur de chaque lettre.
var Colors = map[byte]string{
	'D': "#5E3A1A", // aigrettes, bord des ailes
	'B': "#8B5A2B", // corps
	'F': "#C9A06A", // disque facial
	'L': "#E3C79A", // ventre
	'Y': "#F2C14E", // œil
	'K': "#1A1A1A", // pupille
	'O': "#E8762C", // bec, pattes
}

// SVG : le hibou en SVG, un rect par suite horizontale de pixels de même
// couleur, net à toute taille (crispEdges). Calculé une fois.
var SVG = sync.OnceValue(func() []byte {
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 13 14" width="13" height="14" shape-rendering="crispEdges">`)
	for y, line := range Grid {
		for x := 0; x < len(line); {
			end := x + 1
			for end < len(line) && line[end] == line[x] {
				end++
			}
			if c, ok := Colors[line[x]]; ok {
				fmt.Fprintf(&b, `<rect x="%d" y="%d" width="%d" height="1" fill="%s"/>`, x, y, end-x, c)
			}
			x = end
		}
	}
	b.WriteString("</svg>\n")
	return []byte(b.String())
})
