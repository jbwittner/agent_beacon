// Package protocol est le protocole entre le serveur et les afficheurs
// matériels (écran rond, CrowPanel) : les messages, leurs limites, leur
// lecture tolérante, et la construction de l'instantané qu'un afficheur
// reçoit selon ses capacités. La spécification, avec ses exemples qui servent
// de tests des deux côtés, est protocol/README.md à la racine du dépôt.
//
// Un message = un objet JSON avec un champ "type". La liaison (USB série en
// v1 : une ligne par message) est une couche à part, qui n'est pas ici.
package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"unicode"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// Version : version du protocole. Un afficheur qui en annonce une autre
// reçoit un message Error et rien d'autre.
const Version = 1

// Limites de la liaison.
const (
	// MaxLine : taille maximale d'un message du serveur, en octets UTF-8,
	// saut de ligne compris. L'instantané est réduit pour y tenir.
	MaxLine = 16 << 10
	// MaxInLine : taille maximale d'un message d'un afficheur ; au-delà, le
	// serveur l'ignore.
	MaxInLine = 1 << 10
	// Heartbeat : sans changement, le serveur renvoie l'instantané à ce
	// rythme ; l'afficheur envoie Ping au même rythme.
	Heartbeat = 10 * time.Second
	// LinkTimeout : sans message valide pendant ce délai, chaque côté
	// considère la liaison perdue (l'afficheur montre « Déconnecté » et
	// oublie tout).
	LinkTimeout = 30 * time.Second
)

// Types des messages.
const (
	TypeHello    = "hello"    // afficheur → serveur, à la connexion
	TypeDecision = "decision" // afficheur → serveur
	TypeDismiss  = "dismiss"  // afficheur → serveur
	TypePing     = "ping"     // afficheur → serveur, battement
	TypeSnapshot = "snapshot" // serveur → afficheur
	TypeResult   = "result"   // serveur → afficheur, suite d'une decision ou d'un dismiss
	TypeError    = "error"    // serveur → afficheur, poignée de main refusée
)

// Jeux de caractères qu'un afficheur sait dessiner.
const (
	CharsetUTF8   = "utf-8"   // tout est envoyé tel quel
	CharsetLatin1 = "latin-1" // hors ASCII et Latin-1 → « ? »
)

// Capabilities : ce qu'un afficheur sait montrer, annoncé dans Hello.
// L'instantané est coupé à ces nombres ; le reste est compté dans les
// champs …_more.
type Capabilities struct {
	CanReply         bool   `json:"can_reply"`         // boutons Autoriser / Refuser
	MaxSessions      int    `json:"max_sessions"`      // cartes de session ; 0 : aucune
	MaxRequests      int    `json:"max_requests"`      // demandes en attente ; 0 : aucune
	MaxNotifications int    `json:"max_notifications"` // notifications ; 0 : aucune
	Sounds           bool   `json:"sounds"`            // l'instantané porte la sorte à faire sonner
	Charset          string `json:"charset"`           // CharsetUTF8 ou CharsetLatin1
}

// Limite haute de chaque nombre de Capabilities : un afficheur qui annonce
// plus est ramené à ces valeurs (l'instantané doit tenir dans MaxLine).
const (
	CapSessions      = 12
	CapRequests      = 8
	CapNotifications = 8
)

func (c Capabilities) validate() error {
	switch {
	case c.MaxSessions < 0, c.MaxRequests < 0, c.MaxNotifications < 0:
		return errors.New("capacité négative")
	case c.Charset != CharsetUTF8 && c.Charset != CharsetLatin1:
		return fmt.Errorf("jeu de caractères inconnu : %q", c.Charset)
	}
	return nil
}

// clamp : les nombres ramenés aux limites hautes.
func (c Capabilities) clamp() Capabilities {
	c.MaxSessions = min(c.MaxSessions, CapSessions)
	c.MaxRequests = min(c.MaxRequests, CapRequests)
	c.MaxNotifications = min(c.MaxNotifications, CapNotifications)
	return c
}

// Modèles d'afficheurs connus.
const (
	ModelRound     = "round-s3"     // Waveshare ESP32-S3-Touch-LCD-2.1, 480×480
	ModelCrowPanel = "crowpanel-p4" // Elecrow CrowPanel Advanced 10.1" ESP32-P4, 1024×600
)

// Profiles : capacités attendues de chaque modèle connu, celles de leurs
// exemples de Hello ; la page de suivi s'en sert pour montrer l'instantané
// que chacun recevrait. Un afficheur branché annonce les siennes, qui
// priment.
var Profiles = map[string]Capabilities{
	ModelRound:     {CanReply: false, MaxSessions: 0, MaxRequests: 0, MaxNotifications: 4, Sounds: true, Charset: CharsetLatin1},
	ModelCrowPanel: {CanReply: true, MaxSessions: 8, MaxRequests: 4, MaxNotifications: 4, Sounds: true, Charset: CharsetUTF8},
}

// Hello : premier message d'un afficheur. Rien n'est envoyé à un port
// avant un Hello reconnu.
type Hello struct {
	Type         string       `json:"type"`
	Protocol     int          `json:"protocol"`
	Model        string       `json:"model"`    // ModelRound, ModelCrowPanel, ou autre
	Firmware     string       `json:"firmware"` // version du firmware, « 1.2.0 »
	Capabilities Capabilities `json:"capabilities"`
}

// Decision : réponse à une permission, depuis un afficheur qui sait
// répondre. Pas de message joint : un afficheur n'a pas de clavier.
type Decision struct {
	Type      string      `json:"type"`
	RequestID string      `json:"request_id"`
	Answer    core.Answer `json:"answer"` // allow_once ou deny, jamais autre chose
}

// Dismiss : acquittement d'une notification (une permission acquittée
// reste en attente).
type Dismiss struct {
	Type           string `json:"type"`
	NotificationID string `json:"notification_id"`
}

// Ping : battement de l'afficheur, sans contenu.
type Ping struct {
	Type string `json:"type"`
}

// Result : suite d'une Decision ou d'un Dismiss. L'état qui en découle
// arrive par l'instantané suivant ; Result ne sert qu'à dire pourquoi un
// geste n'a rien fait.
type Result struct {
	Type string `json:"type"`
	For  string `json:"for"` // TypeDecision ou TypeDismiss
	ID   string `json:"id"`  // request_id ou notification_id du message
	OK   bool   `json:"ok"`
	// Text : vide si OK ; sinon pourquoi, en français, prêt à afficher
	// (« En pause : aucune décision acceptée »).
	Text string `json:"text"`
}

// Error : poignée de main refusée (version du protocole, Hello illisible).
// Le serveur n'envoie plus rien sur ce port ensuite ; l'afficheur montre
// Text en plein écran.
type Error struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// Erreurs de Decode.
var (
	ErrTooLong     = errors.New("message trop long")
	ErrUnreadable  = errors.New("message illisible")
	ErrUnknownType = errors.New("type de message inconnu")
	ErrInvalid     = errors.New("message invalide")
)

// Decode lit un message d'afficheur (Hello, Decision, Dismiss, Ping).
// Lecture tolérante : les champs inconnus sont ignorés (un firmware plus
// récent peut en ajouter) ; un type inconnu donne ErrUnknownType, que la
// liaison ignore sans couper. Un champ obligatoire absent ou faux donne
// ErrInvalid.
func Decode(line []byte) (any, error) {
	line = bytes.TrimRight(line, "\r\n")
	if len(line)+1 > MaxInLine {
		return nil, ErrTooLong
	}
	var head struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(line, &head); err != nil {
		return nil, ErrUnreadable
	}
	switch head.Type {
	case TypeHello:
		var m Hello
		if err := json.Unmarshal(line, &m); err != nil {
			return nil, fmt.Errorf("%w : %v", ErrUnreadable, err)
		}
		switch {
		case m.Protocol <= 0:
			return nil, fmt.Errorf("%w : version du protocole absente", ErrInvalid)
		case m.Model == "":
			return nil, fmt.Errorf("%w : modèle absent", ErrInvalid)
		case m.Firmware == "":
			return nil, fmt.Errorf("%w : version du firmware absente", ErrInvalid)
		}
		if err := m.Capabilities.validate(); err != nil {
			return nil, fmt.Errorf("%w : %v", ErrInvalid, err)
		}
		return m, nil
	case TypeDecision:
		var m Decision
		if err := json.Unmarshal(line, &m); err != nil {
			return nil, fmt.Errorf("%w : %v", ErrUnreadable, err)
		}
		switch {
		case m.RequestID == "":
			return nil, fmt.Errorf("%w : request_id absent", ErrInvalid)
		case !m.Answer.Valid():
			return nil, fmt.Errorf("%w : réponse %q", ErrInvalid, m.Answer)
		}
		return m, nil
	case TypeDismiss:
		var m Dismiss
		if err := json.Unmarshal(line, &m); err != nil {
			return nil, fmt.Errorf("%w : %v", ErrUnreadable, err)
		}
		if m.NotificationID == "" {
			return nil, fmt.Errorf("%w : notification_id absent", ErrInvalid)
		}
		return m, nil
	case TypePing:
		return Ping{Type: TypePing}, nil
	case "":
		return nil, fmt.Errorf("%w : type absent", ErrInvalid)
	}
	return nil, fmt.Errorf("%w : %q", ErrUnknownType, head.Type)
}

// Encode : un message du serveur en une ligne JSON terminée par un saut de
// ligne, sans échappement HTML (les afficheurs lisent « < » tel quel).
// Plus long que MaxLine : ErrTooLong (Build garantit que l'instantané
// tient).
func Encode(m any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	if buf.Len() > MaxLine {
		return nil, ErrTooLong
	}
	return buf.Bytes(), nil
}

// HelloError : le message Error à renvoyer pour un Hello refusé ; vide si
// le Hello convient.
func HelloError(h Hello) string {
	if h.Protocol != Version {
		return fmt.Sprintf("Protocole %d non pris en charge (serveur : %d). Mettre à jour le firmware ou le serveur.", h.Protocol, Version)
	}
	return ""
}

// ResultText : le texte d'un Result en échec, prêt à afficher : le message
// de l'erreur, première lettre en capitale (« En pause : aucune décision
// acceptée »), coupé à MaxMessage.
func ResultText(err error) string {
	if err == nil {
		return ""
	}
	r := []rune(Fit(err.Error(), MaxMessage, CharsetUTF8))
	if len(r) > 0 {
		r[0] = unicode.ToUpper(r[0])
	}
	return string(r)
}
