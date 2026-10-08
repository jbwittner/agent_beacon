// Package protocol fabrique les lignes envoyées au Beacon (protocole série
// version 4, docs/protocole.md).
//
// Chaque émission est recalculée à partir de l'instantané et de l'heure
// courante : le temps restant avant reset décroît, et une mesure trop
// ancienne n'est plus présentée comme actuelle.
package protocol

import (
	"encoding/json"
	"fmt"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

// Version du protocole parlé, annoncée par le Beacon dans « # pret ».
const Version = 4

// MaxLineBytes : au-delà, le Beacon ignore la ligne entière.
const MaxLineBytes = 511

// MaxResetIn : le Beacon rejette un reset_in_s plus lointain.
const MaxResetIn = 30 * 24 * time.Hour

// Heartbeat prouve que la liaison est vivante, sans rien changer. Sans
// instantané mais avec une mesure prévue, le battement porte `next_in_s`.
const Heartbeat = "{}"

// State dit ce qu'une ligne transmet.
type State int

const (
	NoData      State = iota // aucun instantané : simple battement
	Fresh                    // instantané récent : valeurs transmises
	Stale                    // instantané trop ancien : fenêtres envoyées absentes
	Unavailable              // source bloquée (jeton expiré…) : état dédié à la place des quotas
)

func (s State) String() string {
	switch s {
	case Fresh:
		return "à jour"
	case Stale:
		return "périmé"
	case Unavailable:
		return "indisponible"
	default:
		return "aucune donnée"
	}
}

type wireWindow struct {
	Used     float64 `json:"used"`
	ResetInS *int64  `json:"reset_in_s,omitempty"`
}

// Les fenêtres sont des pointeurs sans omitempty : une fenêtre inconnue est
// envoyée explicitement à null (un message quota est un instantané complet).
type wireQuota struct {
	Provider string      `json:"provider"`
	Test     bool        `json:"test"`
	Status   string      `json:"status,omitempty"`
	AgeS     *int64      `json:"age_s,omitempty"`
	NextInS  *int64      `json:"next_in_s,omitempty"`
	FiveHour *wireWindow `json:"five_hour"`
	SevenDay *wireWindow `json:"seven_day"`
}

type wireMessage struct {
	Quota wireQuota `json:"quota"`
}

// wireHeartbeat : battement d'un hôte qui n'a encore rien mesuré, avec
// l'échéance de sa première mesure.
type wireHeartbeat struct {
	NextInS *int64 `json:"next_in_s"`
}

// Message rend la ligne à émettre à `now` (sans retour à la ligne).
//
//   - sans instantané : battement `{}`. Le Beacon reste « En attente de
//     données » au lieu d'afficher des valeurs inventées ; si `next` est
//     connu, le battement porte `next_in_s` (« Mesure dans 14 min ») ;
//   - instantané plus vieux que `maxAge` : message quota aux fenêtres null.
//     Le Beacon les grise (« donnée absente ») au lieu de garder affichée
//     une mesure ancienne comme si elle était actuelle ;
//   - sinon : les valeurs mesurées, avec reset_in_s recalculé.
//
// Avec les valeurs partent `age_s`, l'âge de la mesure (le Beacon grise une
// valeur ancienne), et, si `next` est connu, `next_in_s`, le temps avant la
// prochaine mesure prévue (minuteur à l'écran).
//
// `notes` signale les adaptations faites (reset trop lointain).
func Message(snap *quota.Snapshot, now time.Time, maxAge time.Duration, next time.Time) (line string, state State, notes []string) {
	if snap == nil {
		if next.IsZero() {
			return Heartbeat, NoData, nil
		}
		data, err := json.Marshal(wireHeartbeat{seconds(next.Round(0).Sub(now.Round(0)))})
		if err != nil {
			panic(err) // structure fixe : impossible
		}
		return string(data), NoData, nil
	}
	msg := wireMessage{wireQuota{Provider: snap.Provider, Test: snap.Test}}
	if !next.IsZero() {
		msg.Quota.NextInS = seconds(next.Round(0).Sub(now.Round(0)))
	}
	state = Stale
	if snap.Age(now) <= maxAge {
		state = Fresh
		msg.Quota.AgeS = seconds(snap.Age(now))
		msg.Quota.FiveHour, notes = window("five_hour", snap.FiveHour, now, notes)
		msg.Quota.SevenDay, notes = window("seven_day", snap.SevenDay, now, notes)
	}
	data, err := json.Marshal(msg)
	if err != nil {
		panic(err) // structure fixe : impossible
	}
	if len(data) > MaxLineBytes {
		// Une dizaine de champs bornés ne peut pas atteindre 511 octets ;
		// si cela arrivait, mieux vaut s'arrêter que d'envoyer une ligne ignorée.
		panic(fmt.Sprintf("ligne de %d octets, limite %d", len(data), MaxLineBytes))
	}
	return string(data), state, notes
}

// seconds : arrondi vers le bas, jamais négatif.
func seconds(d time.Duration) *int64 {
	s := max(int64(d/time.Second), 0)
	return &s
}

func window(key string, w *quota.Window, now time.Time, notes []string) (*wireWindow, []string) {
	if w == nil {
		return nil, notes
	}
	out := &wireWindow{Used: w.Used}
	if !w.ResetKnown() {
		return out, notes
	}
	remaining := w.ResetsAt.Sub(now)
	switch {
	case remaining < 0:
		// Reset passé : 0, le Beacon grise la fenêtre (« reset atteint »).
		remaining = 0
	case remaining > MaxResetIn:
		// Le Beacon le rejetterait : on l'envoie comme inconnu.
		return out, append(notes, key+" : reset à plus de 30 jours, envoyé comme inconnu")
	}
	seconds := int64(remaining / time.Second) // arrondi vers le bas : jamais plus tard que prévu
	out.ResetInS = &seconds
	return out, notes
}

// UnavailableLine rend le message qui remplace les quotas quand la source ne
// peut pas les lire tant que l'utilisateur n'a pas agi (#14) : le Beacon
// affiche un état dédié (« En veille » pour un jeton expiré). Les fenêtres
// sont à null : un firmware qui ignore `status` les grise, sans rien inventer.
func UnavailableLine(status quota.Status) string {
	data, err := json.Marshal(wireMessage{wireQuota{Provider: quota.Provider, Status: string(status)}})
	if err != nil {
		panic(err) // structure fixe : impossible
	}
	return string(data)
}
