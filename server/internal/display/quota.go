package display

import (
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// Level : comment présenter une valeur de quota. Les seuils s'appliquent à
// chaque fenêtre, sur le pourcentage affiché (arrondi) : un « 80 % » à
// l'écran est toujours « warning », le chiffre et la couleur ne se
// contredisent jamais.
type Level string

// Niveaux.
const (
	Normal   Level = "normal"   // sous WarningPercent
	Warning  Level = "warning"  // de WarningPercent à CriticalPercent exclu
	Critical Level = "critical" // à partir de CriticalPercent
	Stale    Level = "stale"    // mesure plus vieille que StaleAfter : valeur gardée, grisée
	Absent   Level = "absent"   // donnée manquante : jamais 0 %
	Expired  Level = "expired"  // réinitialisation passée : la valeur décrit une période finie
)

// Seuils.
const (
	WarningPercent  = 80
	CriticalPercent = 95
	// StaleAfter : seuil « périmé » par défaut (quota sans StaleAfterS) : au-delà,
	// une mesure est montrée grisée avec son âge plutôt que retirée (deux
	// mesures prévues de 10 min ont manqué).
	StaleAfter = 20 * time.Minute
)

// Textes des quotas.
const (
	textUnknownValue  = "--"
	textWindowMissing = "donnée absente"
	textResetUnknown  = "reset inconnu"
	textResetPassed   = "reset atteint"
	textResetIn       = "reset dans "
	textRefreshIn     = "Maj : "
	textRefreshing    = "Maj : en cours"
	textMeasuredAgo   = "mesuré il y a "
	textAgo           = "il y a "
	textWaiting       = "En attente de données"
	textSeeServer     = "Voir Agent Beacon sur le PC"
	// textLaunchClaude : seul le claude en ligne de commande renouvelle le
	// jeton du trousseau ; Claude Desktop ne le touche pas.
	textLaunchClaude = "Lance claude dans un terminal"
	// textExpiredKept : avertissement court à côté de la dernière mesure.
	textExpiredKept = "Jeton expiré · lance claude"
)

// WindowView : une fenêtre de quota prête à afficher.
type WindowView struct {
	Name    string `json:"name"`
	Caption string `json:"caption"` // « Session 5 h », « 7 jours », « Crédits du mois »
	Level   Level  `json:"level"`
	Percent int    `json:"percent"` // arrondi ; 0 si absent ou expiré
	Arc     int    `json:"arc"`     // longueur d'un anneau, 0 à 100
	Value   string `json:"value"`   // « 62 % », « -- »
	Reset   string `json:"reset"`   // « reset dans 1 h 30 », « reset inconnu »…
	// ResetInS : secondes avant la réinitialisation, que l'afficheur décompte
	// seul ; -1 : inconnue ou sans objet.
	ResetInS int    `json:"reset_in_s"`
	Count    string `json:"count"` // « 2 371 / 6 000 » ; vide : pas de compteur
}

// QuotaView : les quotas d'un fournisseur prêts à afficher.
type QuotaView struct {
	Provider string `json:"provider"`
	Name     string `json:"name"` // « Claude », « Copilot »
	// Title : message qui remplace les valeurs quand elles ne sont pas lisibles
	// (« Jeton expiré »), Detail son conseil (« Lance claude dans un
	// terminal ») ; Detail sans Title : avertissement montré à côté des
	// valeurs, gardées de la dernière mesure (« Jeton expiré · lance claude ») ;
	// vides sinon.
	Title   string       `json:"title"`
	Detail  string       `json:"detail"`
	Windows []WindowView `json:"windows"`
	// Refresh : bas d'écran, prochaine mesure et âge d'une mesure ancienne
	// (« Maj : 7 min », « il y a 25 min · Maj : 3 min ») ; vide : rien à dire.
	Refresh string `json:"refresh"`
	// AgeS, NextInS : âge de la mesure et secondes avant la suivante ; -1 :
	// inconnus.
	AgeS    int  `json:"age_s"`
	NextInS int  `json:"next_in_s"`
	Stale   bool `json:"stale"`
	Test    bool `json:"test"`
}

// providerNames : nom affiché des abonnements connus.
var providerNames = map[string]string{
	"claude":     "Claude",
	"copilot":    "Copilot",
	"openai":     "OpenAI",
	"google":     "Gemini",
	"xai":        "xAI",
	"mistral":    "Mistral",
	"openrouter": "OpenRouter",
	"ollama":     "Ollama",
}

// ProviderName : « Claude », « Copilot », « OpenAI »…, sinon le nom tel quel.
func ProviderName(p string) string {
	if n, ok := providerNames[p]; ok {
		return n
	}
	return p
}

// Caption : légende d'une fenêtre.
func Caption(name string) string {
	switch name {
	case core.WindowFiveHour:
		return "Session 5 h"
	case core.WindowSevenDay:
		return "7 jours"
	case core.WindowMonth:
		return "Crédits du mois"
	}
	return name
}

// WindowLevel : le niveau d'une fenêtre, dans cet ordre : absente,
// réinitialisation passée, mesure ancienne, puis les seuils.
func WindowLevel(w core.QuotaWindow, stale bool, now time.Time) Level {
	switch {
	case !w.Known:
		return Absent
	case !w.ResetAt.IsZero() && !w.ResetAt.After(now):
		return Expired
	case stale:
		return Stale
	}
	switch p := Percent(w.Used); {
	case p >= CriticalPercent:
		return Critical
	case p >= WarningPercent:
		return Warning
	}
	return Normal
}

// Window : la vue d'une fenêtre. stale : la mesure du fournisseur est
// ancienne (voir IsStale).
func Window(w core.QuotaWindow, stale bool, now time.Time) WindowView {
	v := WindowView{Name: w.Name, Caption: Caption(w.Name), Level: WindowLevel(w, stale, now), Value: textUnknownValue, ResetInS: -1}
	switch v.Level {
	case Absent:
		v.Reset = textWindowMissing
		return v
	case Expired:
		v.Reset = textResetPassed
		return v
	}
	v.Percent = Percent(w.Used)
	v.Arc = min(max(v.Percent, 0), 100)
	v.Value = FormatPercent(w.Used)
	if w.ResetAt.IsZero() {
		v.Reset = textResetUnknown
	} else {
		v.ResetInS = seconds(w.ResetAt.Sub(now))
		v.Reset = textResetIn + FormatDuration(w.ResetAt.Sub(now))
	}
	if w.Limit > 0 {
		v.Count = FormatCount(w.Count, w.Limit)
	}
	return v
}

// IsStale : la mesure date de plus que le seuil du quota (StaleAfterS), ou
// de StaleAfter si le quota n'en porte pas.
func IsStale(q core.Quota, now time.Time) bool {
	limit := StaleAfter
	if q.StaleAfterS > 0 {
		limit = time.Duration(q.StaleAfterS) * time.Second
	}
	return !q.MeasuredAt.IsZero() && now.Sub(q.MeasuredAt) > limit
}

// StatusTexts : le message qui remplace les valeurs d'un fournisseur dont
// les quotas ne sont pas lisibles, propre au fournisseur (Claude Code pour
// Claude, opencode pour Copilot) ; vides pour QuotaOK.
func StatusTexts(provider string, status core.QuotaStatus) (title, detail string) {
	title, detail, _ = statusMessage(provider, status)
	return title, detail
}

// statusMessage : StatusTexts, et `known` faux quand le statut n'a pas de
// message propre à ce fournisseur (« Quotas indisponibles »).
func statusMessage(provider string, status core.QuotaStatus) (title, detail string, known bool) {
	claude := provider == "claude"
	switch status {
	case core.QuotaOK:
		return "", "", true
	case core.QuotaTokenExpired:
		if claude { // le jeton GitHub n'expire pas : motif inattendu sinon
			return "Jeton expiré", textLaunchClaude, true
		}
	case core.QuotaAuthRefused:
		if claude {
			return "Accès Claude refusé", "Reconnecte Claude Code", true
		}
		return "Accès Copilot refusé", "Reconnecte opencode", true
	case core.QuotaNoCredentials:
		if claude {
			return "Claude Code introuvable", "Connecte-toi à Claude Code", true
		}
		return "Copilot introuvable", "Connecte-toi dans opencode", true
	case core.QuotaKeychainDenied:
		if claude { // seul Claude est lu dans le trousseau macOS
			return "Trousseau refusé", "Autorise agent-beacon sur le Mac", true
		}
	case core.QuotaDisabled:
		return "Désactivé", textSeeServer, true
	}
	return "Quotas indisponibles", textSeeServer, false
}

// Quota : la vue des quotas d'un fournisseur. q nil : aucune mesure encore
// (« En attente de données »).
func Quota(provider string, q *core.Quota, now time.Time) QuotaView {
	v := QuotaView{Provider: provider, Name: ProviderName(provider), Windows: []WindowView{}, AgeS: -1, NextInS: -1}
	if q == nil {
		v.Title = textWaiting
		return v
	}
	v.Test = q.Test
	if !q.NextAt.IsZero() {
		v.NextInS = seconds(q.NextAt.Sub(now))
	}
	if !q.MeasuredAt.IsZero() {
		v.AgeS = seconds(now.Sub(q.MeasuredAt))
	}
	kept := KeepsValues(*q)
	if !kept {
		if v.Title, v.Detail = StatusTexts(provider, q.Status); v.Title != "" {
			return v
		}
	}
	v.Stale = IsStale(*q, now)
	for _, w := range q.Windows {
		v.Windows = append(v.Windows, Window(w, v.Stale, now))
	}
	v.Refresh = refresh(*q, v.Stale, now)
	if kept && q.Status != core.QuotaOK {
		// Plus de mesure tant que le jeton n'est pas renouvelé : l'âge
		// seulement, jamais « Maj : 2 min ».
		v.Detail, v.Refresh = textExpiredKept, ""
		if !q.MeasuredAt.IsZero() {
			v.Refresh = textAgo + FormatDuration(now.Sub(q.MeasuredAt))
		}
	}
	return v
}

// KeepsValues : les valeurs du quota se montrent : lisibles, ou jeton de
// Claude expiré avec une dernière mesure, gardée (niveaux et « périmé »
// comme d'habitude) avec un avertissement. Ce jeton expire chaque jour et
// seul le claude en ligne de commande le renouvelle (Claude Desktop non) :
// ce n'est pas une panne. Les autres statuts remplacent les valeurs : il
// faut agir.
func KeepsValues(q core.Quota) bool {
	switch q.Status {
	case core.QuotaOK:
		return true
	case core.QuotaTokenExpired:
		return q.Provider == "claude" && len(q.Windows) > 0
	}
	return false
}

// refresh : le bas d'écran. Rien si on ne connaît ni la prochaine mesure ni
// l'âge ; l'âge n'apparaît que pour une mesure ancienne.
func refresh(q core.Quota, stale bool, now time.Time) string {
	nextKnown := !q.NextAt.IsZero()
	refreshing := nextKnown && !q.NextAt.After(now)
	next := ""
	if nextKnown {
		next = FormatDuration(q.NextAt.Sub(now))
	}
	if !stale {
		switch {
		case refreshing:
			return textRefreshing
		case nextKnown:
			return textRefreshIn + next
		}
		return ""
	}
	age := FormatDuration(now.Sub(q.MeasuredAt))
	switch {
	case refreshing:
		return textAgo + age + " · " + textRefreshing
	case nextKnown:
		return textAgo + age + " · " + textRefreshIn + next
	}
	return textMeasuredAgo + age
}
