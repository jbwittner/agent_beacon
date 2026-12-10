// Package protocol est le protocole entre le serveur et les afficheurs
// matériels (écran rond, CrowPanel, tout autre) : les messages, leurs
// limites, leur lecture tolérante, et la construction de l'instantané qu'un
// afficheur reçoit selon les rubriques de sa fiche et la taille qu'il
// accepte. La spécification, avec ses exemples qui servent de tests des deux
// côtés, est protocol/README.md à la racine du dépôt.
//
// Un message = un objet JSON avec un champ "type". La liaison (USB série en
// v1 : une ligne par message) est une couche à part, qui n'est pas ici.
package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// Version : version du protocole. Un afficheur qui en annonce une autre
// reçoit un message Error et rien d'autre.
const Version = 1

// Limites de la liaison.
const (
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
	// HelloResume : sans message du serveur pendant ce délai, l'afficheur
	// recommence ses hello toutes les HelloEvery (sans attendre LinkTimeout
	// ni montrer « Déconnecté » pour autant) : un serveur redémarré, ou un
	// port rouvert, ne lit qu'un hello. Le serveur attend un hello
	// link.HelloTimeout (45 s) après l'ouverture.
	HelloResume = 12 * time.Second
	// HelloEvery : rythme des hello tant que le serveur ne répond pas.
	HelloEvery = 2 * time.Second
)

// Taille maximale d'un message du serveur, en octets UTF-8, saut de ligne
// compris, annoncée par l'afficheur dans Hello (max_bytes) : ramenée entre
// MinMaxBytes et MaxMaxBytes ; absente, DefaultMaxBytes. L'instantané est
// réduit pour y tenir.
const (
	DefaultMaxBytes = 16 << 10
	MinMaxBytes     = 4 << 10
	MaxMaxBytes     = 256 << 10
)

// Types des messages.
const (
	TypeHello    = "hello"    // afficheur → serveur, à la connexion
	TypeDecision = "decision" // afficheur → serveur
	TypeDismiss  = "dismiss"  // afficheur → serveur
	TypePing     = "ping"     // afficheur → serveur, battement
	TypeFocus    = "focus"    // afficheur → serveur, détail d'une session ouvert ou fermé
	TypeSnapshot = "snapshot" // serveur → afficheur
	TypeResult   = "result"   // serveur → afficheur, suite d'une decision ou d'un dismiss
	TypeError    = "error"    // serveur → afficheur, poignée de main refusée
)

// Section : une rubrique de l'instantané. Un écran annonce dans Hello celles
// que son firmware sait afficher ; sa fiche dit celles qu'on lui envoie.
// Ajouter une rubrique est du code serveur ; ajouter un écran n'en demande
// pas.
type Section string

// Rubriques du catalogue.
const (
	SectionQuotas Section = "quotas" // quotas
	// SectionQuotaHistory : la courbe des 24 h de chaque fenêtre de quota
	// (quotas[].windows[].history), avec la rubrique quotas.
	SectionQuotaHistory  Section = "quota_history"
	SectionAgents        Section = "agents"        // agents (pastilles)
	SectionTools         Section = "tools"         // outils suivis (onglets du CrowPanel)
	SectionNotifications Section = "notifications" // notifications, notifications_more, more, sound
	SectionRequests      Section = "requests"      // requests, requests_more
	SectionSessions      Section = "sessions"      // sessions, sessions_more, sans détails
	// SectionSessionDetails ajoute aux sessions projet, titre, nom, modèle,
	// branche et contexte, et aux demandes et notifications la session et le
	// projet. Interrupteur du serveur seulement : jamais lu dans un Hello,
	// proposé dès que l'écran annonce sessions, requests ou notifications.
	// SectionSessionFocus : le détail de la session que l'écran a ouverte
	// (message focus), champ focus de l'instantané.
	SectionSessionFocus   Section = "session_focus"
	SectionSessionDetails Section = "session_details"
)

// Catalog : toutes les rubriques, dans l'ordre de la page.
var Catalog = []Section{SectionQuotas, SectionQuotaHistory, SectionAgents, SectionTools, SectionNotifications, SectionRequests, SectionSessions, SectionSessionFocus, SectionSessionDetails}

// Modèles d'afficheurs connus (des exemples ; tout autre nom est accepté).
const (
	ModelRound     = "round-s3"     // Waveshare ESP32-S3-Touch-LCD-2.1, 480×480
	ModelCrowPanel = "crowpanel-p4" // Elecrow CrowPanel Advanced 10.1" ESP32-P4, 1024×600
)

// MaxID : longueur maximale de l'identifiant d'un afficheur.
const MaxID = 64

// Hello : premier message d'un afficheur. Rien n'est envoyé à un port
// avant un Hello reconnu.
type Hello struct {
	Type     string `json:"type"`
	Protocol int    `json:"protocol"`
	// ID : identifiant unique de l'unité (« rond-3c84a1f0 »), 1 à MaxID
	// caractères parmi [A-Za-z0-9._-] ; clé de sa fiche.
	ID       string `json:"id"`
	Model    string `json:"model"`     // ModelRound, ModelCrowPanel, ou autre
	Firmware string `json:"firmware"`  // version du firmware, « 1.2.0 »
	CanReply bool   `json:"can_reply"` // boutons Autoriser / Refuser
	Sounds   bool   `json:"sounds"`    // l'instantané porte la sorte à faire sonner
	// Sections : rubriques que le firmware sait afficher. Decode retire les
	// inconnues, les doubles et session_details.
	Sections []Section `json:"sections"`
	// MaxBytes : taille maximale d'un message du serveur que l'écran
	// accepte ; Decode la ramène (voir Limit).
	MaxBytes int `json:"max_bytes"`
}

// Limit : MaxBytes ramenée entre MinMaxBytes et MaxMaxBytes ;
// DefaultMaxBytes si absente.
func (h Hello) Limit() int { return limit(h.MaxBytes) }

func limit(n int) int {
	if n == 0 {
		return DefaultMaxBytes
	}
	return min(max(n, MinMaxBytes), MaxMaxBytes)
}

// ValidID : identifiant d'afficheur valide, 1 à MaxID caractères parmi
// [A-Za-z0-9._-] (clé de sa fiche, contrôlée aussi dans afficheurs.json).
func ValidID(id string) bool {
	if id == "" || len(id) > MaxID {
		return false
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
		default:
			return false
		}
	}
	return true
}

// announced : les rubriques d'un Hello que le firmware peut annoncer
// (connues, hors session_details), sans doubles, dans l'ordre annoncé.
func announced(secs []Section) []Section {
	out := []Section{}
	for _, s := range secs {
		if s != SectionSessionDetails && slices.Contains(Catalog, s) && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// Offered : les rubriques qu'une fiche peut cocher pour cet écran, dans
// l'ordre du catalogue : celles qu'il annonce et que le serveur connaît,
// plus session_details s'il annonce sessions, requests ou notifications.
func Offered(h Hello) []Section {
	ann := announced(h.Sections)
	out := []Section{}
	for _, s := range Catalog {
		if slices.Contains(ann, s) {
			out = append(out, s)
		}
	}
	if slices.Contains(ann, SectionSessions) || slices.Contains(ann, SectionRequests) || slices.Contains(ann, SectionNotifications) {
		out = append(out, SectionSessionDetails)
	}
	return out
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

// FocusRequest : l'écran ouvre le détail d'une session (session_id de
// l'instantané) ou le ferme (session_id vide). Une seule session à la fois
// par liaison ; le serveur l'oublie à la perte de liaison et à chaque hello.
type FocusRequest struct {
	Type      string `json:"type"`
	SessionID string `json:"session_id"`
}

// MaxFocusID : longueur maximale d'un session_id de focus, en octets.
const MaxFocusID = 256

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
		case !ValidID(m.ID):
			return nil, fmt.Errorf("%w : identifiant %q (1 à %d caractères parmi A-Z a-z 0-9 . _ -)", ErrInvalid, m.ID, MaxID)
		}
		m.Sections = announced(m.Sections)
		m.MaxBytes = m.Limit()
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
	case TypeFocus:
		var m FocusRequest
		if err := json.Unmarshal(line, &m); err != nil {
			return nil, fmt.Errorf("%w : %v", ErrUnreadable, err)
		}
		if len(m.SessionID) > MaxFocusID || strings.ContainsFunc(m.SessionID, unicode.IsControl) {
			return nil, fmt.Errorf("%w : session_id du focus", ErrInvalid)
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
// Plus long que MaxMaxBytes : ErrTooLong (Stream garantit que l'instantané
// tient dans la taille annoncée par l'afficheur).
func Encode(m any) ([]byte, error) {
	data, err := encode(m)
	if err != nil {
		return nil, err
	}
	if len(data) > MaxMaxBytes {
		return nil, ErrTooLong
	}
	return data, nil
}

func encode(m any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(m); err != nil {
		return nil, err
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
	r := []rune(Fit(err.Error(), MaxMessage))
	if len(r) > 0 {
		r[0] = unicode.ToUpper(r[0])
	}
	return string(r)
}
