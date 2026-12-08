// Package display calcule les conclusions que montrent les afficheurs et
// la page de suivi : niveaux des quotas, textes français déjà formatés,
// durées relatives, compteur d'agents, libellés des notifications, des
// sessions et des demandes. Un seul endroit, testé en tableaux : les écrans
// ne recopient aucune règle, ils placent ces textes et choisissent leurs
// couleurs selon les niveaux.
//
// Règles reprises du view_model de l'ancien firmware (tag v1.4.0,
// firmware/src/core/view_model.cpp). Paquet pur : il ne lit que ce qu'on lui
// passe, heure comprise.
package display

import (
	"fmt"
	"math"
	"time"
)

// FormatDuration : « 3 j 4 h », « 2 j », « 1 h 05 », « 12 min », « < 1 min ».
// Arrondi à l'inférieur : on n'annonce jamais un reset plus tard qu'en
// réalité. Négatif : comme zéro.
func FormatDuration(d time.Duration) string {
	s := max(int64(d/time.Second), 0)
	minutes, hours := s/60, s/3600
	days := hours / 24
	switch {
	case days > 0 && hours%24 == 0:
		return fmt.Sprintf("%d j", days)
	case days > 0:
		return fmt.Sprintf("%d j %d h", days, hours%24)
	case hours > 0:
		return fmt.Sprintf("%d h %02d", hours, minutes%60)
	case minutes > 0:
		return fmt.Sprintf("%d min", minutes)
	}
	return "< 1 min"
}

// Percent : le pourcentage affiché, arrondi au plus proche (demi vers le
// haut), sans plafond à 100.
func Percent(used float64) int { return int(math.Floor(used*100 + 0.5)) }

// FormatPercent : « 62 % ».
func FormatPercent(used float64) string { return fmt.Sprintf("%d %%", Percent(used)) }

// FormatCount : « 2 371 / 6 000 », milliers séparés par une espace.
func FormatCount(count, limit int) string {
	return Thousands(count) + " / " + Thousands(limit)
}

// Thousands : « 6 000 », « 12 345 678 », « -1 200 ».
func Thousands(n int) string {
	if n < 0 {
		return "-" + Thousands(-n)
	}
	s := fmt.Sprint(n)
	out := make([]byte, 0, len(s)+len(s)/3)
	for i := range len(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ' ')
		}
		out = append(out, s[i])
	}
	return string(out)
}

// seconds : d en secondes entières, jamais négatif.
func seconds(d time.Duration) int { return max(int(d/time.Second), 0) }
