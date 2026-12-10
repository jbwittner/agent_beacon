package display

import (
	"sort"
	"strings"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// QuotaLine : une ligne de quota pour le menu de l'icône (et tout client
// qui veut une liste à plat) : le texte est prêt, le niveau dit la couleur.
type QuotaLine struct {
	Provider string `json:"provider"` // « claude »
	Text     string `json:"text"`     // « ⚠ Copilot · Crédits du mois : 83 % (4 980 / 6 000) »
	Level    Level  `json:"level"`
}

// Textes des lignes de quota.
const (
	textLineWarn        = "⚠ "
	textLineAbsent      = "—"
	textLineStale       = " (périmé)"
	textLineTest        = " (test)"
	textLineDisable     = "désactivé"
	textLineUnavailable = "quotas indisponibles"
)

// providerRank : Claude, Copilot, puis les autres (ordre d'arrivée gardé).
func providerRank(p string) int {
	switch p {
	case "claude":
		return 0
	case "copilot":
		return 1
	}
	return 2
}

// QuotaLines : une ligne par fenêtre de chaque fournisseur mesuré, dans
// l'ordre Claude, Copilot, puis les autres ; une fenêtre absente donne « — »
// (jamais 0 %), un fournisseur illisible ou désactivé une seule ligne avec
// son message. Jeton de Claude expiré avec une dernière mesure : ses
// fenêtres, puis la ligne du motif. Mêmes niveaux et mêmes textes que la page.
func QuotaLines(quotas []core.Quota, now time.Time) []QuotaLine {
	sorted := append([]core.Quota(nil), quotas...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return providerRank(sorted[i].Provider) < providerRank(sorted[j].Provider)
	})
	lines := []QuotaLine{}
	for _, q := range sorted {
		name := ProviderName(q.Provider)
		status := QuotaLine{Provider: q.Provider, Level: Absent,
			Text: name + " : " + statusLine(q.Provider, q.Status) + testSuffix(q.Test)}
		if !KeepsValues(q) {
			lines = append(lines, status)
			continue
		}
		stale := IsStale(q, now)
		for _, w := range q.Windows {
			lv := WindowLevel(w, stale, now)
			text := name + " · " + Caption(w.Name) + " : "
			switch lv {
			case Absent:
				text += textLineAbsent
			case Expired:
				text += textResetPassed
			default:
				text += FormatPercent(w.Used)
				if w.Limit > 0 {
					text += " (" + FormatCount(w.Count, w.Limit) + ")"
				}
				if lv == Stale {
					text += textLineStale
				}
			}
			if lv == Warning || lv == Critical {
				text = textLineWarn + text
			}
			lines = append(lines, QuotaLine{Provider: q.Provider, Level: lv, Text: text + testSuffix(q.Test)})
		}
		if q.Status != core.QuotaOK { // dernière mesure gardée : le motif après
			lines = append(lines, status)
		}
	}
	return lines
}

func testSuffix(test bool) string {
	if test {
		return textLineTest
	}
	return ""
}

// statusLine : le message d'un fournisseur dont les quotas ne sont pas
// lisibles, en minuscules pour suivre « Nom : » : le motif selon le statut
// (le nom du fournisseur est déjà en tête), puis le conseil de StatusTexts.
// Un statut sans message propre au fournisseur donne « quotas
// indisponibles » (« Voir Agent Beacon sur le PC » n'a pas de sens dans le
// menu).
func statusLine(provider string, status core.QuotaStatus) string {
	var reason string
	switch status {
	case core.QuotaDisabled:
		return textLineDisable
	case core.QuotaTokenExpired:
		reason = "jeton expiré"
	case core.QuotaAuthRefused:
		reason = "accès refusé"
	case core.QuotaNoCredentials:
		reason = "identifiants introuvables"
	case core.QuotaKeychainDenied:
		reason = "accès au trousseau refusé"
	}
	_, detail, known := statusMessage(provider, status)
	if reason == "" || !known || detail == "" {
		return textLineUnavailable
	}
	return reason + ", " + lowerFirst(detail)
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}
