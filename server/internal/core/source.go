package core

import "context"

// Source : branchement d'un outil (Claude Code, opencode…) sur le cœur. Le
// cœur ne connaît aucun outil : tout ce qu'il sait d'une session ou d'une
// demande passe par cette interface.
//
// Contrat :
//
//   - Run tourne jusqu'à l'annulation de ctx et publie dans sink. À chaque
//     lancement, la source republie tout ce qu'elle suit (sessions déjà
//     ouvertes, demandes en attente) : quand Run se termine, le cœur oublie
//     ses sessions et ses demandes. Un outil absent ou arrêté n'est pas une
//     raison de rendre la main : la source le signale (Sink.Health) et
//     réessaie. Run qui se termine avant l'annulation est relancé par le
//     cœur, après un délai croissant.
//   - Decide exécute une décision sur une de ses demandes (identifiant de
//     la source, sans préfixe). Le cœur ne l'appelle que pour une permission,
//     si Capabilities().ReplyPermission, une seule fois à la fois par
//     demande, avec AllowOnce ou Deny. Une erreur laisse la demande ouverte.
//   - Release rend la main à l'outil sans décision (délai dépassé) : le
//     dialogue normal de l'outil reste seul juge. Jamais une autorisation.
//     Doit revenir vite, sans attendre l'outil.
//   - Name : unique, en minuscules, chiffres et tirets (« claude-code »).
//
// Une demande retirée par le cœur (décidée, délai dépassé) peut encore être
// signalée fermée par la source : c'est sans effet.
type Source interface {
	Name() string
	Capabilities() Capabilities
	Run(ctx context.Context, sink Sink) error
	Decide(ctx context.Context, requestID string, answer Answer, message string) error
	Release(requestID string)
}

// Sink : ce qu'une source publie vers le cœur pendant Run. Les identifiants
// sont ceux de la source, sans préfixe. Utilisable depuis plusieurs
// goroutines ; sans effet une fois Run terminé.
type Sink interface {
	// Session crée ou remplace une session (état complet). Refusée si
	// l'identifiant est vide ou l'état invalide.
	Session(s Session) error
	// SessionClosed retire une session et ses demandes.
	SessionClosed(id string)
	// Request ajoute une demande à une session déjà publiée. Refusée
	// (identifiant vide ou déjà pris, sorte invalide, texte vide, session
	// inconnue) : la source doit rendre la main sans décision.
	Request(r Request) error
	// RequestClosed retire une demande répondue ailleurs ou abandonnée.
	RequestClosed(id string)
	// Health signale l'état de marche (OK, ou Error avec sa raison).
	Health(h Health)
}
