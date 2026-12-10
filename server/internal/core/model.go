package core

import (
	"fmt"
	"time"
)

// State : état d'une session d'agent, tel que sa source le voit. Une session
// fermée n'a pas d'état : elle disparaît (Sink.SessionClosed).
type State string

// États d'une session.
const (
	Running State = "running" // l'agent travaille
	Waiting State = "waiting" // l'agent attend l'utilisateur (permission, question)
	Done    State = "done"    // tour terminé, l'agent attend un nouveau message
	Failed  State = "failed"  // tour terminé sur une erreur (API, quota…)
)

// Valid : l'état fait partie de la liste ; la valeur zéro ne l'est pas.
func (s State) Valid() bool {
	switch s {
	case Running, Waiting, Done, Failed:
		return true
	}
	return false
}

// Session : une session d'agent (Claude Code, opencode…). La source en donne
// l'état complet à chaque changement ; le cœur ne fusionne rien.
type Session struct {
	// ID : identifiant dans tout le serveur, « <source>/<identifiant de la
	// source> ». La source donne le sien, le cœur le préfixe.
	ID     string `json:"id"`
	Source string `json:"source"` // nom de la source, rempli par le cœur

	// Tool : outil d'agent, pour le logo (« claude-code », « opencode »).
	// Origin : d'où il tourne (« Terminal », « Desktop », « Autonome »).
	// Provider : fournisseur du modèle (« claude », « copilot », vide si
	// aucun), pour le compteur d'agents par fournisseur.
	Tool     string `json:"tool"`
	Origin   string `json:"origin"`
	Provider string `json:"provider"`

	// Autonomous : personne n'est devant la session (claude -p, SDK) : ses
	// permissions sont montrées, pas de notification « terminé ».
	Autonomous bool `json:"autonomous"`

	// Interrupted : le dernier tour s'est arrêté sans finir (interrompu par
	// l'utilisateur, arrêt de l'outil) : la session est au repos (Done), sans
	// notification de fin : l'utilisateur était là ou rien n'est à signaler.
	Interrupted bool `json:"interrupted"`

	Project string `json:"project"` // dernier dossier du chemin de travail
	Title   string `json:"title"`
	Model   string `json:"model"`
	Branch  string `json:"branch"`
	State   State  `json:"state"`

	// ContextTokens : tokens de contexte utilisés par la dernière réponse ;
	// 0 : inconnu. Le pourcentage, qui dépend de la fenêtre du modèle, est
	// une conclusion calculée plus loin.
	ContextTokens int `json:"context_tokens"`
	// ContextLimit : taille de la fenêtre de contexte du modèle quand l'outil
	// la donne (opencode) ; 0 : inconnue (la table context.windows de la
	// config sert alors).
	ContextLimit int `json:"context_limit"`

	// Started : début de la session, donné par la source ; zéro : le cœur
	// prend le moment où il la voit pour la première fois. Updated : dernier
	// changement reçu, rempli par le cœur.
	Started time.Time `json:"started"`
	Updated time.Time `json:"updated"`
	// Activity : dernière activité dans l'outil (dernier message, réponse ou
	// appel d'outil), donnée par la source ; zéro : inconnue. Contrairement
	// à Updated, elle ne bouge pas quand le serveur redémarre ou relit une
	// session.
	Activity time.Time `json:"activity"`
}

// Kind : sorte de demande.
type Kind string

// Sortes de demandes.
const (
	// Permission : permission d'outil (commande shell, écriture de fichier,
	// accès web, outil MCP). Seule sorte décidable depuis un afficheur, et
	// seulement si sa source sait répondre.
	Permission Kind = "permission"
	// Question : question posée par l'agent, plan à approuver, saisie
	// demandée. Montrée, jamais décidée par le serveur.
	Question Kind = "question"
)

// Valid : la sorte fait partie de la liste ; la valeur zéro ne l'est pas.
func (k Kind) Valid() bool { return k == Permission || k == Question }

// Answer : réponse à une permission. Il n'en existe que deux : « toujours
// autoriser » n'existe pas, et la valeur zéro n'est pas une réponse.
type Answer string

// Réponses possibles.
const (
	AllowOnce Answer = "allow_once"
	Deny      Answer = "deny"
)

// Valid : AllowOnce ou Deny.
func (a Answer) Valid() bool { return a == AllowOnce || a == Deny }

// Request : demande qui attend l'utilisateur.
type Request struct {
	ID        string `json:"id"`         // « <source>/<identifiant de la source> »
	SessionID string `json:"session_id"` // session de la même source, préfixée comme ID
	Source    string `json:"source"`     // rempli par le cœur
	Kind      Kind   `json:"kind"`

	// Text : texte principal, la commande exacte ou la question.
	// Description : ce que l'agent en dit (peut être vide).
	Text        string `json:"text"`
	Description string `json:"description"`

	// Answers : réponses qu'un afficheur peut donner, remplies par le cœur :
	// AllowOnce et Deny pour une permission dont la source sait répondre,
	// rien sinon.
	Answers []Answer `json:"answers"`

	// Created : apparition dans le cœur. Deadline : au-delà, le cœur la
	// retire et la source rend la main sans décision.
	Created  time.Time `json:"created"`
	Deadline time.Time `json:"deadline"`

	// Deciding : une décision est en cours d'exécution par la source ; les
	// suivantes sont refusées.
	Deciding bool `json:"deciding"`
}

// Decidable : un afficheur peut y répondre.
func (r Request) Decidable() bool { return len(r.Answers) > 0 }

// MaxMessage : longueur maximale du message joint à un refus, en caractères.
const MaxMessage = 1000

// Decision : réponse d'un afficheur à une demande.
type Decision struct {
	RequestID string `json:"request_id"`
	Answer    Answer `json:"answer"`
	// Message : joint à un refus et transmis à l'agent ; refusé avec
	// AllowOnce.
	Message string `json:"message"`
	// From : qui décide (« interface », « crowpanel-p4 »…), pour le journal.
	From string `json:"from"`
}

func (d Decision) validate() error {
	switch {
	case !d.Answer.Valid():
		return fmt.Errorf("%w : %q", ErrBadAnswer, d.Answer)
	case d.Answer != Deny && d.Message != "":
		return fmt.Errorf("%w : message joint à %s", ErrBadAnswer, d.Answer)
	case len([]rune(d.Message)) > MaxMessage:
		return fmt.Errorf("%w : message de plus de %d caractères", ErrBadAnswer, MaxMessage)
	case d.From == "":
		return fmt.Errorf("%w : origine absente", ErrBadAnswer)
	}
	return nil
}

// Capabilities : ce qu'une source sait faire en plus de publier.
type Capabilities struct {
	// ReplyPermission : elle exécute une décision sur une permission.
	ReplyPermission bool `json:"reply_permission"`
	// Detail : elle donne le détail d'une session (Detailer).
	Detail bool `json:"detail"`
}

// HealthState : état de marche d'une source.
type HealthState string

// États de marche.
const (
	Starting HealthState = "starting" // lancée, n'a encore rien dit
	OK       HealthState = "ok"       // branchée sur son outil
	Error    HealthState = "error"    // en erreur, Reason dit pourquoi ; elle réessaie
	Stopped  HealthState = "stopped"  // arrêtée (fin du serveur, ou relance à venir)
)

// Health : état de marche d'une source, pour l'interface.
type Health struct {
	State  HealthState `json:"state"`
	Reason string      `json:"reason"` // en français, lisible tel quel
	Since  time.Time   `json:"since"`  // rempli par le cœur
}

// SourceInfo : une source vue du cœur.
type SourceInfo struct {
	Name         string       `json:"name"`
	Capabilities Capabilities `json:"capabilities"`
	Health       Health       `json:"health"`
}

// Snapshot : copie de l'état du cœur à un instant.
type Snapshot struct {
	Paused   bool         `json:"paused"`
	Sources  []SourceInfo `json:"sources"`  // ordre d'ajout
	Sessions []Session    `json:"sessions"` // par début, puis identifiant
	Requests []Request    `json:"requests"` // par apparition, puis identifiant
	// Notifications : la file, acquittées comprises, par priorité (voir
	// NoticeKind.Rank), puis la plus ancienne, puis le numéro.
	Notifications []Notification `json:"notifications"`
	// Quotas : par fournisseur, Claude puis Copilot puis les autres par nom.
	Quotas []Quota `json:"quotas"`
}

// NoticeKind : sorte de notification.
type NoticeKind string

// Sortes de notifications, par priorité décroissante.
const (
	NoticePermission NoticeKind = "permission" // permission demandée
	NoticeQuestion   NoticeKind = "question"   // question posée, plan à approuver
	NoticeFailed     NoticeKind = "failed"     // tour fini sur une erreur
	NoticeDone       NoticeKind = "done"       // tour terminé
)

// NoticeKinds : toutes les sortes, par priorité décroissante.
var NoticeKinds = []NoticeKind{NoticePermission, NoticeQuestion, NoticeFailed, NoticeDone}

// Rank : rang de priorité, 0 pour la plus urgente ; sorte inconnue : après
// toutes les autres.
func (k NoticeKind) Rank() int {
	for i, x := range NoticeKinds {
		if x == k {
			return i
		}
	}
	return len(NoticeKinds)
}

// Valid : la sorte fait partie de la liste.
func (k NoticeKind) Valid() bool { return k.Rank() < len(NoticeKinds) }

// Notification : ce qui doit attirer l'attention sur les afficheurs. La file
// est tenue par le cœur : elle survit à un message perdu ou au redémarrage
// d'un afficheur.
//
//   - Permission et question : une par demande ouverte, du même identifiant
//     que la demande ; elle disparaît avec la demande (décision, délai,
//     réponse ailleurs). Acquittée, elle n'est plus montrée aux afficheurs
//     mais la demande reste ouverte : acquitter ne refuse jamais.
//   - Échec et terminé : une par session au plus, quand un tour qui
//     travaillait (running) se termine ; levée quand la session reprend
//     (running, waiting) ou se ferme, quand on l'acquitte, ou au bout de
//     EndKeep. Une session autonome (personne devant) n'a pas de « terminé ».
type Notification struct {
	ID string `json:"id"` // demande : son identifiant ; fin : « <session>#<numéro> »
	// Seq : numéro croissant, jamais réutilisé pendant la vie du serveur : un
	// afficheur sonne pour ceux qu'il n'a pas encore vus.
	Seq       uint64     `json:"seq"`
	Kind      NoticeKind `json:"kind"`
	Source    string     `json:"source"`
	SessionID string     `json:"session_id"`
	RequestID string     `json:"request_id"` // vide pour une fin
	// Since : apparition de la demande, ou fin du tour.
	Since time.Time `json:"since"`
	// Dismissed : acquittée (permission, question seulement : une fin
	// acquittée disparaît).
	Dismissed bool `json:"dismissed"`
}

// QuotaStatus : lisibilité des quotas d'un fournisseur.
type QuotaStatus string

// Statuts des quotas ; tout autre que QuotaOK remplace les valeurs par un
// message qui dit quoi faire, sauf le jeton de Claude expiré (voir
// display.KeepsValues).
const (
	QuotaOK             QuotaStatus = "ok"
	QuotaTokenExpired   QuotaStatus = "token_expired"   // jeton expiré : relancer l'outil le renouvelle ; Claude garde sa dernière mesure (display.KeepsValues)
	QuotaAuthRefused    QuotaStatus = "auth_refused"    // accès refusé : se reconnecter
	QuotaNoCredentials  QuotaStatus = "no_credentials"  // aucun identifiant : se connecter
	QuotaKeychainDenied QuotaStatus = "keychain_denied" // trousseau macOS refusé ou sans réponse : autoriser agent-beacon
	QuotaUnavailable    QuotaStatus = "unavailable"     // autre erreur
	QuotaDisabled       QuotaStatus = "disabled"        // fournisseur désactivé dans la config
)

// Fenêtres de quota connues.
const (
	WindowFiveHour = "five_hour" // Claude : session de 5 h
	WindowSevenDay = "seven_day" // Claude : 7 jours
	WindowMonth    = "month"     // Copilot : crédits du mois
)

// QuotaWindow : une fenêtre de consommation.
type QuotaWindow struct {
	Name  string  `json:"name"`  // WindowFiveHour…
	Known bool    `json:"known"` // faux : donnée absente (jamais 0 %)
	Used  float64 `json:"used"`  // fraction consommée, 0 à 1, au-delà en dépassement
	// ResetAt : réinitialisation ; zéro : inconnue.
	ResetAt time.Time `json:"reset_at"`
	// Count, Limit : unités consommées et incluses (crédits Copilot) ;
	// Limit 0 : pas de compteur.
	Count int `json:"count"`
	Limit int `json:"limit"`
}

// Quota : les quotas d'un fournisseur, tels que sa source les a mesurés.
// Mesures du serveur (internal/quotas) ; Test marque les données de test de
// -demo.
type Quota struct {
	Provider string        `json:"provider"` // « claude », « copilot »
	Status   QuotaStatus   `json:"status"`
	Windows  []QuotaWindow `json:"windows"`
	// MeasuredAt : moment de la mesure ; NextAt : prochaine mesure prévue ;
	// zéro : inconnu.
	MeasuredAt time.Time `json:"measured_at"`
	NextAt     time.Time `json:"next_at"`
	// StaleAfterS : au-delà de cet âge (secondes) la mesure est « périmée » ;
	// tiré de quotas.stale_min ; 0 : display.StaleAfter.
	StaleAfterS int  `json:"stale_after_s"`
	Test        bool `json:"test"` // données de test, pas une vraie mesure
}
