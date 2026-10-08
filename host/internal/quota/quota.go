// Package quota décrit les quotas tels qu'ils sont connus sur le PC, et lit
// les instantanés d'essai reçus par l'API de test (format : docs/hote.md).
//
// Les heures sont absolues (acquisition, reset) : c'est ce qui permet de
// recalculer à chaque émission le temps restant avant le reset, et de savoir
// si une donnée est périmée. Une retransmission ne rajeunit donc jamais une
// ancienne acquisition.
package quota

import "time"

// Provider est le seul fournisseur accepté, comme côté Beacon.
const Provider = "claude"

// Window est une fenêtre de quota mesurée.
type Window struct {
	Used     float64   // part utilisée : 0.62 = 62 %, peut dépasser 1
	ResetsAt time.Time // heure du reset ; zéro = inconnue
}

// ResetKnown dit si l'heure du reset est connue.
func (w Window) ResetKnown() bool { return !w.ResetsAt.IsZero() }

// Snapshot est un instantané complet des quotas d'un fournisseur.
type Snapshot struct {
	Provider   string
	Test       bool      // donnée de fixture : jamais présentée comme réelle
	AcquiredAt time.Time // moment de la mesure, pas de sa réception
	FiveHour   *Window   // nil = donnée absente
	SevenDay   *Window   // nil = donnée absente
}

// Age rend l'âge de la mesure à `now` (jamais négatif, même si l'horloge du
// producteur est en avance).
func (s *Snapshot) Age(now time.Time) time.Duration {
	if age := now.Sub(s.AcquiredAt); age > 0 {
		return age
	}
	return 0
}
