package protocol

import "strings"

// Longueurs maximales des textes de l'instantané, en caractères : au-delà,
// coupés avec « … ». Elles servent de garde-fou à la taille de l'instantané ;
// l'écran tronque ensuite à sa police.
const (
	MaxName        = 80  // nom de session « projet · titre », titre
	MaxShort       = 40  // projet, libellé d'origine, modèle, légendes
	MaxBranch      = 60  // branche
	MaxText        = 400 // commande exacte ou question
	MaxDescription = 200 // ce que l'agent en dit
	MaxMessage     = 200 // message plein écran du serveur
)

// Fit : le texte prêt pour l'afficheur, en UTF-8 complet : caractères de
// contrôle (sauts de ligne compris) remplacés par une espace, espaces en trop
// retirées ; coupé à max caractères, « … » compris (vide si max ≤ 0). Le
// firmware remplace lui-même ce que sa police n'a pas.
func Fit(s string, max int) string {
	if max <= 0 {
		return ""
	}
	var b strings.Builder
	space := false
	n := 0
	for _, r := range strings.TrimSpace(s) {
		if r < 0x20 || r == 0x7F || (r >= 0x80 && r < 0xA0) || r == ' ' {
			space = true
			continue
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
	runes := []rune(out)
	return strings.TrimRight(string(runes[:max-1]), " ") + "…"
}
