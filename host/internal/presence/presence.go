// Package presence vérifie au démarrage que Claude Code et OpenCode sont
// installés et connectés sur cet ordinateur, pour le dire dans les logs.
//
// Rien n'y est bloquant : le reste du programme gère déjà chaque absence
// (statut transmis au Beacon, agents comptés 0) et relit tout seul quand
// l'outil arrive. Une absence silencieuse, elle, se voyait mal : un service
// OpenCode arrêté ne laissait qu'un compte d'agents à 0.
//
// Aucune requête réseau, aucun secret lu : le trousseau n'est interrogé que
// sur l'existence de l'élément, auth.json que sur la clé github-copilot.
package presence

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

// Credentials : un stockage d'identifiants dont seule la présence compte.
type Credentials interface {
	Present(ctx context.Context) (bool, error)
	Describe() string
}

// ClaudeCode : ce que le programme attend de Claude Code.
type ClaudeCode struct {
	Dir      string      // $CLAUDE_CONFIG_DIR, sinon ~/.claude
	Creds    Credentials // nil : quotas Claude non mesurés
	Sessions bool        // agents Claude Code suivis
}

// Check : une ligne de log sur Claude Code.
func (c ClaudeCode) Check(ctx context.Context) string {
	var lost []string
	if c.Creds != nil {
		lost = append(lost, "quotas Claude indisponibles")
	}
	if c.Sessions {
		lost = append(lost, "agents Claude Code non comptés")
	}
	if missing, err := absent(c.Dir); missing || err != nil {
		return notInstalled("Claude Code", c.Dir, err, lost, "installer Claude Code et s'y connecter")
	}
	parts := []string{fmt.Sprintf("installé (%s)", c.Dir)}
	if c.Creds != nil {
		parts = append(parts, connected(ctx, c.Creds, "", "quotas Claude indisponibles : se connecter dans Claude Code (/login)"))
	}
	return "Claude Code : " + strings.Join(parts, ", ")
}

// OpenCode : ce que le programme attend d'OpenCode.
type OpenCode struct {
	Dir     string               // $XDG_DATA_HOME/opencode, sinon ~/.local/share/opencode
	Creds   Credentials          // nil : crédits Copilot non mesurés
	Service func() (bool, error) // nil : agents OpenCode non suivis
}

// Check : une ligne de log sur OpenCode.
func (o OpenCode) Check(ctx context.Context) string {
	var lost []string
	if o.Creds != nil {
		lost = append(lost, "crédits Copilot indisponibles")
	}
	if o.Service != nil {
		lost = append(lost, "agents OpenCode non comptés")
	}
	if missing, err := absent(o.Dir); missing || err != nil {
		return notInstalled("OpenCode", o.Dir, err, lost, "installer OpenCode et s'y connecter à Copilot")
	}
	parts := []string{fmt.Sprintf("installé (%s)", o.Dir)}
	if o.Creds != nil {
		parts = append(parts, connected(ctx, o.Creds, "Copilot ", "crédits Copilot indisponibles : se connecter à Copilot dans OpenCode"))
	}
	if o.Service != nil {
		running, err := o.Service()
		switch {
		case err != nil:
			parts = append(parts, fmt.Sprintf("service local inutilisable (%v) : agents OpenCode non comptés", err))
		case running:
			parts = append(parts, "service local en marche")
		default:
			parts = append(parts, "service local arrêté : agents OpenCode comptés dès qu'il tourne")
		}
	}
	return "OpenCode : " + strings.Join(parts, ", ")
}

// absent : le dossier n'existe pas (l'outil n'a jamais été lancé).
func absent(dir string) (bool, error) {
	_, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	return false, err
}

func notInstalled(tool, dir string, err error, lost []string, fix string) string {
	why := dir + " absent"
	if err != nil {
		why = fmt.Sprintf("%s illisible", dir)
	}
	return fmt.Sprintf("%s : introuvable (%s) : %s ; %s", tool, why, strings.Join(lost, ", "), fix)
}

func connected(ctx context.Context, creds Credentials, what, missing string) string {
	ok, err := creds.Present(ctx)
	switch {
	case err != nil:
		return fmt.Sprintf("%sidentifiants non vérifiés (%v)", what, err)
	case !ok:
		return fmt.Sprintf("%snon connecté (rien dans %s) : %s", what, creds.Describe(), missing)
	}
	return fmt.Sprintf("%sconnecté (%s)", what, creds.Describe())
}
