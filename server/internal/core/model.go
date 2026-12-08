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

	Project string `json:"project"` // dernier dossier du chemin de travail
	Title   string `json:"title"`
	Model   string `json:"model"`
	Branch  string `json:"branch"`
	State   State  `json:"state"`

	// ContextTokens : tokens de contexte utilisés par la dernière réponse ;
	// 0 : inconnu. Le pourcentage, qui dépend de la fenêtre du modèle, est
	// une conclusion calculée plus loin.
	ContextTokens int `json:"context_tokens"`

	// Started : début de la session, donné par la source ; zéro : le cœur
	// prend le moment où il la voit pour la première fois. Updated : dernier
	// changement reçu, rempli par le cœur.
	Started time.Time `json:"started"`
	Updated time.Time `json:"updated"`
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
}
