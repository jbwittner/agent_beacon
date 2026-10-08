package quota

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Format brut reçu : les fenêtres restent en JSON pour être validées une à
// une (une fenêtre invalide devient absente, le reste est gardé).
type rawSnapshot struct {
	Provider   *string         `json:"provider"`
	Test       json.RawMessage `json:"test"`
	AcquiredAt *string         `json:"acquired_at"`
	FiveHour   json.RawMessage `json:"five_hour"`
	SevenDay   json.RawMessage `json:"seven_day"`
}

type rawWindow struct {
	Used     json.RawMessage `json:"used"`
	ResetsAt json.RawMessage `json:"resets_at"`
	ResetInS json.RawMessage `json:"reset_in_s"`
}

// ParseTest lit un instantané d'essai reçu par l'API de test (format :
// docs/hote.md).
//
// Tout ce qui passe par là est une donnée d'essai : `test` est forcé à vrai,
// quoi que dise le JSON, pour qu'une fixture ne passe jamais pour le parcours
// réel. Sans `acquired_at`, la mesure est datée de `receivedAt`.
//
// Une erreur rend l'instantané entier inutilisable (JSON illisible,
// fournisseur manquant, date illisible). Les problèmes limités à une fenêtre
// ne font que la rendre absente ; ils sont rendus dans `warnings`. Comme côté
// Beacon, rien n'est inventé : une valeur invalide n'est jamais remplacée par
// une valeur par défaut.
func ParseTest(data []byte, receivedAt time.Time) (snap *Snapshot, warnings []string, err error) {
	var raw rawSnapshot
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, nil, fmt.Errorf("JSON invalide : %w", err)
	}

	if raw.Provider == nil {
		return nil, nil, errors.New("champ provider manquant")
	}
	if *raw.Provider != Provider {
		return nil, nil, fmt.Errorf("fournisseur %q non pris en charge (seul %q l'est)", *raw.Provider, Provider)
	}
	snap = &Snapshot{Provider: *raw.Provider, Test: true, AcquiredAt: receivedAt}

	if raw.AcquiredAt != nil {
		at, err := time.Parse(time.RFC3339, *raw.AcquiredAt)
		if err != nil {
			return nil, nil, fmt.Errorf("acquired_at invalide (attendu RFC 3339, ex. 2026-10-08T14:00:00+02:00) : %q", *raw.AcquiredAt)
		}
		snap.AcquiredAt = at
	}
	if string(raw.Test) == "false" {
		warnings = append(warnings, "test: false ignoré : l'API de test n'envoie que des données de test")
	}

	snap.FiveHour, warnings = parseWindow("five_hour", raw.FiveHour, snap.AcquiredAt, warnings)
	snap.SevenDay, warnings = parseWindow("seven_day", raw.SevenDay, snap.AcquiredAt, warnings)
	return snap, warnings, nil
}

func parseWindow(key string, data json.RawMessage, acquiredAt time.Time, warnings []string) (*Window, []string) {
	if isAbsent(data) {
		return nil, warnings // fenêtre inconnue : rien à signaler
	}
	var raw rawWindow
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, append(warnings, key+" n'est pas un objet : donnée absente")
	}
	if isAbsent(raw.Used) {
		return nil, append(warnings, key+" sans used : donnée absente")
	}

	var w Window
	if err := json.Unmarshal(raw.Used, &w.Used); err != nil || w.Used < 0 {
		return nil, append(warnings, key+".used invalide (nombre >= 0 attendu) : donnée absente")
	}

	switch {
	case !isAbsent(raw.ResetsAt):
		var text string
		at, err := time.Time{}, json.Unmarshal(raw.ResetsAt, &text)
		if err == nil {
			at, err = time.Parse(time.RFC3339, text)
		}
		if err != nil {
			return &w, append(warnings, key+".resets_at invalide (RFC 3339 attendu) : reset inconnu")
		}
		w.ResetsAt = at
		if !isAbsent(raw.ResetInS) {
			warnings = append(warnings, key+" : resets_at et reset_in_s fournis, reset_in_s ignoré")
		}
	case !isAbsent(raw.ResetInS):
		var seconds float64
		if err := json.Unmarshal(raw.ResetInS, &seconds); err != nil || seconds < 0 {
			return &w, append(warnings, key+".reset_in_s invalide (nombre >= 0 attendu) : reset inconnu")
		}
		w.ResetsAt = acquiredAt.Add(time.Duration(seconds * float64(time.Second)))
	}
	return &w, warnings
}

// isAbsent : clé absente ou valeur null.
func isAbsent(data json.RawMessage) bool {
	return len(data) == 0 || string(data) == "null"
}

// MarshalJSON rend l'instantané dans le format d'entrée (heures absolues),
// pour l'état exposé par l'API.
func (s *Snapshot) MarshalJSON() ([]byte, error) {
	type window struct {
		Used     float64 `json:"used"`
		ResetsAt *string `json:"resets_at,omitempty"`
	}
	conv := func(w *Window) *window {
		if w == nil {
			return nil
		}
		out := &window{Used: w.Used}
		if w.ResetKnown() {
			text := w.ResetsAt.Format(time.RFC3339)
			out.ResetsAt = &text
		}
		return out
	}
	return json.Marshal(struct {
		Provider   string  `json:"provider"`
		Test       bool    `json:"test"`
		AcquiredAt string  `json:"acquired_at"`
		FiveHour   *window `json:"five_hour"`
		SevenDay   *window `json:"seven_day"`
	}{s.Provider, s.Test, s.AcquiredAt.Format(time.RFC3339), conv(s.FiveHour), conv(s.SevenDay)})
}
