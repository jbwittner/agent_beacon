// Package agents compte les agents qui travaillent sur le PC, par outil :
// sessions Claude Code et sessions OpenCode en train de répondre. Le Beacon
// l'affiche sur l'écran du fournisseur correspondant : Claude Code sur
// l'écran Claude, OpenCode sur l'écran du fournisseur de son modèle (GitHub
// Copilot → Copilot ; les autres ne sont pas comptés).
//
// Rien ne sort de la machine :
//
//   - Claude Code écrit ~/.claude/sessions/<pid>.json (format non documenté) :
//     `status` vaut "busy" pendant qu'il travaille. Un fichier dont le
//     processus n'existe plus (plantage) est ignoré ;
//   - OpenCode 2.x : son service local liste les sessions actives et leur
//     modèle (voir OpenCode).
package agents

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

// DefaultEvery : intervalle entre deux relevés. Quelques fichiers de moins
// d'un Ko et une requête locale : relever souvent ne coûte rien, et le Beacon
// suit un agent qui démarre ou s'arrête en deux secondes au plus.
const DefaultEvery = 2 * time.Second

// Counter relève les agents en cours et garde le dernier compte.
type Counter struct {
	ClaudeDir string             // sessions de Claude Code ; vide : non comptées
	OpenCode  *OpenCode          // nil : non comptées
	Every     time.Duration      // zéro : DefaultEvery
	Alive     func(pid int) bool // nil : processAlive
	Log       *log.Logger        // erreurs de relevé, une fois chacune ; nil : aucun log

	scanned bool
	last    time.Time
	counts  Counts
	lastErr string
}

// Counts : agents en cours, par écran du Beacon. Claude : sessions Claude
// Code ; Copilot : sessions OpenCode sur un modèle GitHub Copilot.
type Counts struct {
	Claude  int
	Copilot int
}

func (c Counts) String() string {
	return fmt.Sprintf("Claude %d, Copilot %d", c.Claude, c.Copilot)
}

// Default prépare le comptage aux emplacements habituels :
// $CLAUDE_CONFIG_DIR/sessions (sinon ~/.claude/sessions) et le service
// OpenCode de l'utilisateur.
func Default(logger *log.Logger) (*Counter, error) {
	claudeDir := os.Getenv("CLAUDE_CONFIG_DIR")
	if claudeDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("dossier personnel introuvable : %w", err)
		}
		claudeDir = filepath.Join(home, ".claude")
	}
	serviceFile, err := OpenCodeServiceFile()
	if err != nil {
		return nil, err
	}
	return &Counter{
		ClaudeDir: filepath.Join(claudeDir, "sessions"),
		OpenCode:  &OpenCode{ServiceFile: serviceFile},
		Log:       logger,
	}, nil
}

// Refresh relève les agents si l'intervalle est écoulé. Vrai quand le
// compte a changé : le Beacon doit le recevoir sans attendre le battement.
func (c *Counter) Refresh(now time.Time) bool {
	every := c.Every
	if every <= 0 {
		every = DefaultEvery
	}
	if c.scanned && now.Sub(c.last) < every && now.After(c.last) {
		return false
	}
	c.scanned, c.last = true, now
	counts := Counts{Claude: c.claudeCode()}
	if c.OpenCode != nil {
		// En erreur, zéro : l'écran n'affiche rien plutôt qu'un faux compte.
		by, err := c.OpenCode.Active()
		c.report(err)
		counts.Claude += by[quota.Claude]
		counts.Copilot += by[quota.Copilot]
	}
	changed := counts != c.counts
	c.counts = counts
	return changed
}

// Counts rend le dernier compte (zéro avant le premier Refresh).
func (c *Counter) Counts() Counts { return c.counts }

// Busy : agents en cours à afficher sur l'écran de `provider`.
func (c *Counter) Busy(provider string) int {
	if provider == quota.Copilot {
		return c.counts.Copilot
	}
	return c.counts.Claude
}

// report journalise une erreur de relevé la première fois, et son retour à
// la normale.
func (c *Counter) report(err error) {
	text := ""
	if err != nil {
		text = err.Error()
	}
	if text == c.lastErr || c.Log == nil {
		c.lastErr = text
		return
	}
	if err != nil {
		c.Log.Printf("agents OpenCode : %v (comptés 0)", err)
	} else {
		c.Log.Printf("agents OpenCode : relevé rétabli")
	}
	c.lastErr = text
}

// claudeCode compte les sessions Claude Code "busy" dont le processus vit
// encore. Dossier absent (Claude Code jamais lancé) ou fichier illisible :
// rien.
func (c *Counter) claudeCode() int {
	if c.ClaudeDir == "" {
		return 0
	}
	paths, _ := filepath.Glob(filepath.Join(c.ClaudeDir, "*.json"))
	alive := c.Alive
	if alive == nil {
		alive = processAlive
	}
	total := 0
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue // supprimé entre-temps
		}
		var session struct {
			PID    int    `json:"pid"`
			Status string `json:"status"`
		}
		if json.Unmarshal(data, &session) == nil && session.Status == "busy" && session.PID > 0 && alive(session.PID) {
			total++
		}
	}
	return total
}
