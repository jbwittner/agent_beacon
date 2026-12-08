package claude

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// ConfigDir : le dossier de Claude Code, $CLAUDE_CONFIG_DIR s'il est
// donné, sinon ~/.claude. Claude y écrit sessions/<pid>.json, les
// transcripts (projects/…) et settings.json.
func ConfigDir() (string, error) {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return d, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".claude"), nil
}

// pidFile : les champs lus de sessions/<pid>.json, que Claude Code écrit
// pour chaque processus en marche (format non documenté) et retire à sa
// sortie.
type pidFile struct {
	PID        int    `json:"pid"`
	SessionID  string `json:"sessionId"`
	Cwd        string `json:"cwd"`
	StartedAt  int64  `json:"startedAt"` // ms depuis 1970
	Kind       string `json:"kind"`      // interactive, sinon claude -p, SDK…
	Entrypoint string `json:"entrypoint"`
	Name       string `json:"name"` // titre donné dans Desktop
	Status     string `json:"status"`
}

// pidFiles lit le dossier sessions de Claude : les fichiers lisibles par
// pid, et les pid dont le fichier est illisible (en cours d'écriture : ni
// créés ni fermés à ce relevé). Dossier absent : rien.
func pidFiles(dir string) (files map[int]pidFile, unreadable map[int]bool) {
	files, unreadable = map[int]pidFile{}, map[int]bool{}
	paths, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	for _, path := range paths {
		pid, err := strconv.Atoi(strings.TrimSuffix(filepath.Base(path), ".json"))
		if err != nil || pid <= 0 {
			continue
		}
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue // retiré entre-temps
		}
		var f pidFile
		if err != nil || json.Unmarshal(data, &f) != nil || f.PID != pid {
			unreadable[pid] = true
			continue
		}
		files[pid] = f
	}
	return files, unreadable
}

// started : début du processus, zéro si inconnu.
func (f pidFile) started() time.Time {
	if f.StartedAt <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(f.StartedAt)
}

// interactive : quelqu'un est devant la session (pas claude -p ni le SDK).
func (f pidFile) interactive() bool { return f.Kind == "" || f.Kind == "interactive" }

// processAlive : le signal 0 vérifie seulement que le processus existe ;
// EPERM : il existe mais appartient à un autre utilisateur.
func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// projectDir : le nom du dossier de projects/ où Claude range les
// transcripts d'un dossier de travail (tout caractère autre qu'une lettre
// ASCII ou un chiffre devient « - »).
func projectDir(cwd string) string {
	b := []byte(cwd)
	for i, c := range b {
		if !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9') {
			b[i] = '-'
		}
	}
	return string(b)
}

// findTranscript : le transcript de la session id, lancée dans cwd, sous
// claudeDir/projects ; vide s'il n'existe pas (encore). Les dossiers trop
// longs sont abrégés par Claude : recherche dans tous les projets ensuite.
func findTranscript(claudeDir, cwd, id string) string {
	if claudeDir == "" || !validID.MatchString(id) {
		return ""
	}
	projects := filepath.Join(claudeDir, "projects")
	if cwd != "" {
		p := filepath.Join(projects, projectDir(cwd), id+".jsonl")
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return p
		}
	}
	matches, _ := filepath.Glob(filepath.Join(projects, "*", id+".jsonl"))
	if len(matches) > 0 {
		return matches[0]
	}
	return ""
}

// validTranscript : un chemin de transcript donné par un hook est retenu
// s'il est absolu et finit en .jsonl ; il n'est que lu, pour quelques champs.
func validTranscript(p string) bool {
	return filepath.IsAbs(p) && strings.HasSuffix(p, ".jsonl") && filepath.Clean(p) == p
}
