// Package quota décrit les quotas tels qu'ils sont connus sur le PC, et lit
// les instantanés d'essai reçus par l'API de test (format : docs/hote.md).
//
// Les heures sont absolues (acquisition, reset) : c'est ce qui permet de
// recalculer à chaque émission le temps restant avant le reset, et de savoir
// si une donnée est périmée. Une retransmission ne rajeunit donc jamais une
// ancienne acquisition.
package quota

import (
	"fmt"
	"time"
)

// Fournisseurs acceptés, comme côté Beacon. Chacun a ses fenêtres : 5 h et
// 7 jours pour Claude, le mois pour Copilot.
const (
	Claude  = "claude"
	Copilot = "copilot"
)

// Providers : tous les fournisseurs, dans l'ordre d'émission.
var Providers = []string{Claude, Copilot}

// Window est une fenêtre de quota mesurée.
type Window struct {
	Used     float64   // part utilisée : 0.62 = 62 %, peut dépasser 1
	ResetsAt time.Time // heure du reset ; zéro = inconnue
	Count    *Count    // consommation en unités (crédits Copilot) ; nil = non fournie
}

// Count : consommation en unités, « 2 371 / 6 000 ».
type Count struct {
	Used  int64 `json:"used"`  // unités consommées, peut dépasser Limit
	Limit int64 `json:"limit"` // unités incluses dans la période, > 0
}

// ResetKnown dit si l'heure du reset est connue.
func (w Window) ResetKnown() bool { return !w.ResetsAt.IsZero() }

// Snapshot est un instantané complet des quotas d'un fournisseur.
type Snapshot struct {
	Provider   string
	Test       bool      // donnée de fixture : jamais présentée comme réelle
	AcquiredAt time.Time // moment de la mesure, pas de sa réception
	FiveHour   *Window   // Claude ; nil = donnée absente
	SevenDay   *Window   // Claude ; nil = donnée absente
	Month      *Window   // Copilot ; nil = donnée absente
}

// Age rend l'âge de la mesure à `now` (jamais négatif, même si l'horloge du
// producteur est en avance).
//
// Calculé en heure murale (Round(0) retire la lecture monotone) : l'horloge
// monotone de Go s'arrête pendant la veille de l'ordinateur (macOS), et une
// mesure d'avant la veille passerait sinon pour récente au réveil.
func (s *Snapshot) Age(now time.Time) time.Duration {
	if age := now.Round(0).Sub(s.AcquiredAt.Round(0)); age > 0 {
		return age
	}
	return 0
}

// Status dit pourquoi les quotas ne peuvent pas être lus tant que
// l'utilisateur n'a pas agi. Vide : rien ne bloque la lecture.
type Status string

const (
	// TokenExpired : le jeton de Claude Code est expiré ; Claude Code le
	// renouvellera à sa prochaine utilisation. Beacon : « En veille ».
	TokenExpired Status = "token_expired"
	// AuthRefused : le fournisseur (Anthropic, GitHub) refuse un jeton
	// pourtant valide.
	AuthRefused Status = "auth_refused"
	// NoCredentials : identifiants absents, illisibles ou dont l'accès est
	// refusé (Claude Code, OpenCode pour Copilot).
	NoCredentials Status = "no_credentials"
	// Disabled : fournisseur désactivé dans la configuration ; aucune
	// requête chez lui. Le Beacon le retire de la rotation.
	Disabled Status = "disabled"
)

// UnavailableError : erreur de source qui bloque la lecture jusqu'à une
// action de l'utilisateur. Le Beacon affiche alors un état dédié au lieu des
// quotas ; les autres erreurs (réseau, serveur) gardent la dernière mesure.
type UnavailableError struct {
	Status Status
	Err    error
}

func (e *UnavailableError) Error() string { return e.Err.Error() }
func (e *UnavailableError) Unwrap() error { return e.Err }

// RateLimitError : le fournisseur demande de ralentir (429).
type RateLimitError struct {
	RetryAfter time.Duration // zéro : non précisé
}

func (e *RateLimitError) Error() string {
	if e.RetryAfter > 0 {
		return fmt.Sprintf("trop de requêtes (429), nouvel essai demandé dans %s", e.RetryAfter)
	}
	return "trop de requêtes (429)"
}
