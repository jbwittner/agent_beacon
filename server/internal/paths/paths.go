// Package paths donne les dossiers du serveur sur le poste : configuration,
// cache et logs, tous nommés Name.
//
// Sous macOS :
//
//	~/Library/Application Support/agent-beacon   configuration (et programme du service)
//	~/Library/Caches/agent-beacon                verrou, fichier d'accès, état persistant
//	~/Library/Logs/agent-beacon                  logs
//
// Ailleurs : les dossiers XDG (~/.config, ~/.cache), logs dans le cache.
//
// La variable d'environnement AGENT_BEACON_HOME (chemin absolu) remplace
// les trois par <home>/config, <home>/cache et <home>/logs : un serveur de
// test (./dev.sh e2e) tourne ainsi à côté du service sans rien partager, et
// beacon-hook, qui hérite de la variable par Claude Code, joint ce serveur-là.
package paths

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// Name : nom des dossiers, du service et du programme.
const Name = "agent-beacon"

// HomeEnv : variable qui regroupe tous les dossiers ailleurs (tests).
const HomeEnv = "AGENT_BEACON_HOME"

// home : AGENT_BEACON_HOME s'il est donné ; relatif : refusé.
func home() (string, bool, error) {
	h := os.Getenv(HomeEnv)
	if h == "" {
		return "", false, nil
	}
	if !filepath.IsAbs(h) {
		return "", false, fmt.Errorf("%s=%q : chemin absolu attendu", HomeEnv, h)
	}
	return filepath.Clean(h), true, nil
}

// ConfigDir : dossier de configuration (config.json).
func ConfigDir() (string, error) {
	if h, ok, err := home(); ok || err != nil {
		return filepath.Join(h, "config"), err
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("dossier de configuration introuvable : %w", err)
	}
	return filepath.Join(dir, Name), nil
}

// CacheDir : dossier de cache (verrou, fichier d'accès, état persistant des
// sources).
func CacheDir() (string, error) {
	if h, ok, err := home(); ok || err != nil {
		return filepath.Join(h, "cache"), err
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("dossier de cache introuvable : %w", err)
	}
	return filepath.Join(dir, Name), nil
}

// LogDir : dossier des logs (~/Library/Logs/agent-beacon sous macOS, là où
// Console.app les cherche).
func LogDir() (string, error) {
	if h, ok, err := home(); ok || err != nil {
		return filepath.Join(h, "logs"), err
	}
	if runtime.GOOS == "darwin" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("dossier personnel introuvable : %w", err)
		}
		return filepath.Join(home, "Library", "Logs", Name), nil
	}
	dir, err := CacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "logs"), nil
}
