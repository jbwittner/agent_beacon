package display

import (
	"strconv"
	"strings"
	"time"
)

// ContextPercent : part du contexte utilisée, en % arrondi (moitié vers le
// haut). La taille donnée par l'outil (limit > 0) passe avant la table
// windows (préfixe de nom de modèle → tokens, le plus long préfixe qui
// commence model l'emporte). -1 : aucun token, aucune taille connue, ou un
// calcul au-dessus de 100 % (fenêtre plus grande que celle déclarée :
// mieux vaut rien qu'un chiffre faux).
func ContextPercent(tokens, limit int, model string, windows map[string]int) int {
	if tokens <= 0 {
		return -1
	}
	if limit <= 0 && model != "" {
		best := ""
		for p, n := range windows {
			if strings.HasPrefix(model, p) && len(p) > len(best) {
				best, limit = p, n
			}
		}
	}
	if limit <= 0 {
		return -1
	}
	p := Percent(float64(tokens) / float64(limit))
	if p > 100 {
		return -1
	}
	return p
}

// ContextText : « 84 846 tokens · 42 % » ; sans pourcentage si percent
// vaut -1 ; vide sans tokens.
func ContextText(tokens, percent int) string {
	if tokens <= 0 {
		return ""
	}
	s := Thousands(tokens) + " tokens"
	if percent >= 0 {
		s += " · " + strconv.Itoa(percent) + " %"
	}
	return s
}

// Courbe des quotas : HistoryPoints cases de HistoryStep, soit 24 h.
const (
	HistoryPoints = 20
	HistoryStep   = 72 * time.Minute
)

// Sample : une mesure de quota gardée (part utilisée par fenêtre, peut
// dépasser 1).
type Sample struct {
	At   time.Time
	Used map[string]float64
}

// History : la courbe d'une fenêtre sur les 24 h qui finissent à now,
// HistoryPoints valeurs de la plus ancienne à la plus récente : dans chaque
// case de HistoryStep, la dernière mesure de la fenêtre en % arrondi (comme
// Percent) ; -1 sans mesure. La fin (now) compte dans la dernière case.
func History(samples []Sample, window string, now time.Time) []int {
	out := make([]int, HistoryPoints)
	at := make([]time.Time, HistoryPoints)
	for i := range out {
		out[i] = -1
	}
	from := now.Add(-HistoryPoints * HistoryStep)
	for _, s := range samples {
		used, ok := s.Used[window]
		if !ok || s.At.Before(from) || s.At.After(now) {
			continue
		}
		i := min(int(s.At.Sub(from)/HistoryStep), HistoryPoints-1)
		if out[i] == -1 || !s.At.Before(at[i]) {
			out[i], at[i] = Percent(used), s.At
		}
	}
	return out
}

// ClockSeconds : secondes depuis minuit à l'heure locale de now (l'heure
// de l'économiseur et des onglets du CrowPanel).
func ClockSeconds(now time.Time) int {
	h, m, s := now.Clock()
	return h*3600 + m*60 + s
}
