// Package presence vérifie au démarrage que les outils suivis par le serveur
// sont installés sur le poste, pour le dire dans le journal (une ligne par
// outil).
//
// Rien n'y est bloquant : une source dont l'outil manque reste inactive et
// le serveur tourne quand même. Aucune requête réseau, aucun secret lu :
// seule l'existence des dossiers et fichiers compte. Chaque source ajoutée
// (Claude Code, opencode, quotas) complète ici ce qu'elle attend.
package presence

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Tool : un outil, reconnu à un chemin qui existe une fois l'outil installé.
type Tool struct {
	Name     string   // nom affiché
	Path     string   // dossier ou fichier attendu
	Alt      []string // autres emplacements essayés ensuite (le premier trouvé l'emporte)
	Fix      string   // que faire s'il manque
	Optional bool     // son absence n'empêche rien (le dire sans alarmer)
}

// Result : verdict pour un outil.
type Result struct {
	Tool
	Found bool
	Err   error // chemin illisible (autre chose qu'absent)
}

// Line : la ligne de journal du résultat.
func (r Result) Line() string {
	switch {
	case r.Err != nil:
		return fmt.Sprintf("%s : %s illisible (%v) : %s", r.Name, r.Path, r.Err, r.Fix)
	case !r.Found && r.Optional:
		return fmt.Sprintf("%s : absent, facultatif (%s) : %s", r.Name, r.Path, r.Fix)
	case !r.Found:
		return fmt.Sprintf("%s : introuvable (%s absent) : %s", r.Name, r.Path, r.Fix)
	}
	return fmt.Sprintf("%s : installé (%s)", r.Name, r.Path)
}

// Check vérifie chaque outil : Path, puis chaque Alt. Trouvé, Path devient
// l'emplacement trouvé ; sinon, il reste le premier.
func Check(tools []Tool) []Result {
	out := make([]Result, 0, len(tools))
	for _, t := range tools {
		r := Result{Tool: t}
		for _, p := range append([]string{t.Path}, t.Alt...) {
			_, err := os.Stat(p)
			if err == nil {
				r.Found, r.Path, r.Err = true, p, nil
				break
			}
			if !errors.Is(err, fs.ErrNotExist) && r.Err == nil {
				r.Err = err
			}
		}
		out = append(out, r)
	}
	return out
}

// Env : lecture d'une variable d'environnement (os.Getenv, remplacée dans
// les tests).
type Env func(string) string

// Agents : les outils d'agents suivis, selon le dossier personnel `home`.
//
//   - Claude Code : $CLAUDE_CONFIG_DIR, sinon ~/.claude ;
//   - opencode : le fichier du service local, $XDG_STATE_HOME/opencode/service.json,
//     sinon ~/.local/state/opencode/service.json (écrit par opencode 2.x au
//     démarrage de son service d'arrière-plan, CLI comme Desktop).
func Agents(home string, env Env) []Tool {
	claude := env("CLAUDE_CONFIG_DIR")
	if claude == "" {
		claude = filepath.Join(home, ".claude")
	}
	state := env("XDG_STATE_HOME")
	if state == "" {
		state = filepath.Join(home, ".local", "state")
	}
	return []Tool{
		{Name: "Claude Code", Path: claude, Fix: "installer Claude Code pour suivre ses sessions"},
		{Name: "opencode", Path: filepath.Join(state, "opencode", "service.json"), Fix: "installer opencode 2.x et le lancer une fois pour suivre ses sessions"},
	}
}

// DesktopApps : les applications Desktop (macOS), cherchées dans
// /Applications puis ~/Applications. Facultatives : le CLI suffit, et
// chaque Desktop partage les données de son CLI (Claude Code : le même
// dossier ; opencode : le même service).
func DesktopApps(home string) []Tool {
	app := func(name string) (string, []string) {
		return filepath.Join("/Applications", name), []string{filepath.Join(home, "Applications", name)}
	}
	claude, claudeAlt := app("Claude.app")
	oc, ocAlt := app("OpenCode.app")
	return []Tool{
		{Name: "Claude Desktop", Path: claude, Alt: claudeAlt, Optional: true,
			Fix: "installer l'app Claude pour suivre aussi ses sessions de l'onglet Code"},
		{Name: "opencode Desktop", Path: oc, Alt: ocAlt, Optional: true,
			Fix: "installer l'app OpenCode pour suivre aussi ses sessions"},
	}
}
