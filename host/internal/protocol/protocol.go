// Package protocol fabrique les lignes envoyées au Beacon (protocole série
// version 5, docs/protocole.md).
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
const Version = 5

// MaxLineBytes : au-delà, le Beacon ignore la ligne entière.
const MaxLineBytes = 1535

// MaxResetIn : le Beacon rejette un reset_in_s plus lointain (un mois de
// Copilot dure jusqu'à 31 jours).
const MaxResetIn = 32 * 24 * time.Hour

// State dit ce qu'une ligne transmet.
type State int

const (
	NoData      State = iota // aucun instantané : battement du fournisseur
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
	Count    *int64  `json:"count,omitempty"`
	Limit    *int64  `json:"limit,omitempty"`
}

type wireHeader struct {
	Provider string `json:"provider"`
	Test     bool   `json:"test"`
	Status   string `json:"status,omitempty"`
	AgeS     *int64 `json:"age_s,omitempty"`
	NextInS  *int64 `json:"next_in_s,omitempty"`
}

// Les fenêtres sont des pointeurs sans omitempty : une fenêtre inconnue est
// envoyée explicitement à null (un message quota est un instantané complet).
// Chaque fournisseur n'envoie que les siennes.
type wireClaude struct {
	wireHeader
	FiveHour *wireWindow `json:"five_hour"`
	SevenDay *wireWindow `json:"seven_day"`
}

type wireCopilot struct {
	wireHeader
	Month *wireWindow `json:"month"`
}

type wireMessage struct {
	Quota      any           `json:"quota"`
	Agents     *int          `json:"agents,omitempty"`
	Notif      []*wireNotice `json:"notif,omitempty"`
	NotifClear []uint32      `json:"notif_clear,omitempty"`
}

// wireHeartbeat : battement d'un fournisseur encore sans mesure, avec
// l'échéance de sa première mesure si elle est prévue.
type wireHeartbeat struct {
	Provider   string        `json:"provider"`
	NextInS    *int64        `json:"next_in_s,omitempty"`
	Agents     *int          `json:"agents,omitempty"`
	Notif      []*wireNotice `json:"notif,omitempty"`
	NotifClear []uint32      `json:"notif_clear,omitempty"`
}

// Message rend la ligne à émettre à `now` pour `provider` (sans retour à la
// ligne).
//
//   - sans instantané : battement `{"provider":"claude"}`. Le Beacon reste
//     « En attente de données » au lieu d'afficher des valeurs inventées ;
//     si `next` est connu, le battement porte `next_in_s` (« Mesure dans
//     14 min ») ;
//   - instantané plus vieux que `maxAge` : message quota aux fenêtres null.
//     Le Beacon les grise (« donnée absente ») au lieu de garder affichée
//     une mesure ancienne comme si elle était actuelle ;
//   - sinon : les valeurs mesurées, avec reset_in_s recalculé.
//
// Avec les valeurs partent `age_s`, l'âge de la mesure (le Beacon grise une
// valeur ancienne), et, si `next` est connu, `next_in_s`, le temps avant la
// prochaine mesure prévue (minuteur à l'écran).
//
// `extra` part à la racine de la ligne, quelle qu'elle soit : `agents`, s'il
// est connu, agents en cours sur le PC pour ce fournisseur (sessions Claude
// Code pour Claude, sessions OpenCode sur un modèle Copilot pour Copilot), et
// `notif` et `notif_clear`, les notifications d'agents de ce fournisseur
// apparues et levées depuis sa ligne précédente.
//
// `notes` signale les adaptations faites (reset trop lointain).
func Message(provider string, snap *quota.Snapshot, now time.Time, maxAge time.Duration, next time.Time, extra Extra) (line string, state State, notes []string) {
	notif := wireNotices(extra.Notices, now)
	if snap == nil {
		heartbeat := wireHeartbeat{Provider: provider, Agents: extra.Agents, Notif: notif, NotifClear: extra.Cleared}
		if !next.IsZero() {
			heartbeat.NextInS = seconds(next.Round(0).Sub(now.Round(0)))
		}
		return fit(func() any { return heartbeat }, notif), NoData, nil
	}
	header := wireHeader{Provider: provider, Test: snap.Test}
	if !next.IsZero() {
		header.NextInS = seconds(next.Round(0).Sub(now.Round(0)))
	}
	state = Stale
	fresh := snap.Age(now) <= maxAge
	if fresh {
		state = Fresh
		header.AgeS = seconds(snap.Age(now))
	}
	// Périmé : les fenêtres partent à null.
	win := func(key string, w *quota.Window) *wireWindow {
		if !fresh {
			return nil
		}
		var out *wireWindow
		out, notes = window(key, w, now, notes)
		return out
	}
	var body any
	switch provider {
	case quota.Copilot:
		body = wireCopilot{header, win("month", snap.Month)}
	default:
		claude := wireClaude{wireHeader: header}
		claude.FiveHour = win("five_hour", snap.FiveHour)
		claude.SevenDay = win("seven_day", snap.SevenDay)
		body = claude
	}
	return fit(func() any { return wireMessage{body, extra.Agents, notif, extra.Cleared} }, notif), state, notes
}

// fit : les textes des notifications sont les seuls champs de longueur
// variable. Une ligne trop longue (guillemets échappés) les perd, de la
// dernière notification à la première, la session avant le projet, plutôt
// que d'être ignorée par le Beacon. Sans eux, MaxNotices et MaxNoticeClears
// tiennent toujours (voir les tests).
func fit(build func() any, notif []*wireNotice) string {
	data := encode(build())
	for i := len(notif) - 1; i >= 0 && len(data) > MaxLineBytes; i-- {
		notif[i].Session = ""
		if data = encode(build()); len(data) > MaxLineBytes {
			notif[i].Project = ""
			data = encode(build())
		}
	}
	return checked(data)
}

func encode(v any) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err) // structure fixe : impossible
	}
	return data
}

// checked : sans notification, une dizaine de champs bornés reste loin de la
// limite ; si cela arrivait, mieux vaut s'arrêter que d'envoyer une ligne
// ignorée.
func checked(data []byte) string {
	if len(data) > MaxLineBytes {
		panic(fmt.Sprintf("ligne de %d octets, limite %d", len(data), MaxLineBytes))
	}
	return string(data)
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
	if w.Count != nil {
		out.Count, out.Limit = &w.Count.Used, &w.Count.Limit
	}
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
		return out, append(notes, key+" : reset à plus de 32 jours, envoyé comme inconnu")
	}
	seconds := int64(remaining / time.Second) // arrondi vers le bas : jamais plus tard que prévu
	out.ResetInS = &seconds
	return out, notes
}

// UnavailableLine rend le message qui remplace les quotas de `provider` quand
// la source ne peut pas les lire tant que l'utilisateur n'a pas agi (#14) :
// le Beacon affiche un état dédié (« En veille » pour un jeton Claude
// expiré). Les fenêtres sont à null : un firmware qui ignore `status` les
// grise, sans rien inventer. `extra` : comme pour Message.
func UnavailableLine(provider string, status quota.Status, extra Extra, now time.Time) string {
	header := wireHeader{Provider: provider, Status: string(status)}
	var body any = wireClaude{wireHeader: header}
	if provider == quota.Copilot {
		body = wireCopilot{wireHeader: header}
	}
	notif := wireNotices(extra.Notices, now)
	return fit(func() any { return wireMessage{body, extra.Agents, notif, extra.Cleared} }, notif)
}
