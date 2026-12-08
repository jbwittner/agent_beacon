// Package paths donne les dossiers du serveur sur le poste : configuration,
// cache et logs, tous nommés Name.
//
// Sous macOS :
//
//	~/Library/Application Support/agent-beacon   configuration (et programme du service)
//	~/Library/Caches/agent-beacon                verrou, état persistant
//	~/Library/Logs/agent-beacon                  logs
//
// Ailleurs : les dossiers XDG (~/.config, ~/.cache), logs dans le cache.
package paths

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// Name : nom des dossiers, du service et du programme.
const Name = "agent-beacon"

// ConfigDir : dossier de configuration (config.json).
func ConfigDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("dossier de configuration introuvable : %w", err)
	}
	return filepath.Join(dir, Name), nil
}

// CacheDir : dossier de cache (verrou, état persistant des sources).
func CacheDir() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("dossier de cache introuvable : %w", err)
	}
	return filepath.Join(dir, Name), nil
}

// LogDir : dossier des logs (~/Library/Logs/agent-beacon sous macOS, là où
// Console.app les cherche).
func LogDir() (string, error) {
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
