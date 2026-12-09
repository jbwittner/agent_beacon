package protocol

import "strings"

// Longueurs maximales des textes de l'instantané, en caractères : au-delà,
// coupés avec « … » (« ... » en Latin-1). Elles bornent aussi la taille de
// l'instantané (voir MaxLine).
const (
	MaxName        = 80  // nom de session « projet · titre », titre
	MaxShort       = 40  // projet, libellé d'origine, modèle, légendes
	MaxBranch      = 60  // branche
	MaxText        = 400 // commande exacte ou question
	MaxDescription = 200 // ce que l'agent en dit
	MaxMessage     = 200 // message plein écran du serveur
)

// Fit : le texte prêt pour l'afficheur : caractères de contrôle (sauts de
// ligne compris) remplacés par une espace, espaces en trop retirées ; en
// Latin-1, tout caractère hors ASCII et Latin-1 devient « ? » ; coupé à max
// caractères, « … » compris.
func Fit(s string, max int, charset string) string {
	latin1 := charset == CharsetLatin1
	var b strings.Builder
	space := false
	n := 0
	for _, r := range strings.TrimSpace(s) {
		switch {
		case r < 0x20 || r == 0x7F || (r >= 0x80 && r < 0xA0) || r == ' ':
			space = true
			continue
		case latin1 && r > 0xFF:
			r = '?'
		}
		if space && n > 0 {
			b.WriteByte(' ')
			n++
		}
		space = false
		b.WriteRune(r)
		n++
	}
	out := b.String()
	if n <= max {
		return out
	}
	ellipsis, width := "…", 1
	if latin1 {
		ellipsis, width = "...", 3
	}
	runes := []rune(out)
	return strings.TrimRight(string(runes[:max-width]), " ") + ellipsis
}
