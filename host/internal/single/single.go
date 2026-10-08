// Package single garantit qu'un seul beacon-host tourne par utilisateur :
// deux instances (service et essai lancé à la main, par exemple) se
// disputeraient le port série et doubleraient les requêtes chez Anthropic.
package single

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ErrRunning : une autre instance tient déjà le verrou.
var ErrRunning = errors.New("un autre beacon-host tourne déjà")

// RunningError précise l'instance qui tient le verrou.
type RunningError struct {
	PID int // 0 : inconnu
}

func (e *RunningError) Error() string {
	if e.PID > 0 {
		return fmt.Sprintf("%v (pid %d)", ErrRunning, e.PID)
	}
	return ErrRunning.Error()
}

func (e *RunningError) Is(target error) bool { return target == ErrRunning }

// errBusy : verrou tenu par une autre instance (rendu par lockFile).
var errBusy = errors.New("verrou occupé")

// Lock est le verrou tenu par cette instance, jusqu'à Release ou la fin du
// processus (le système le libère même après un plantage).
type Lock struct {
	f *os.File
}

// DefaultPath : ~/Library/Caches/agent-beacon/beacon-host.lock sous macOS,
// ~/.cache/agent-beacon/… sous Linux. Le même pour le service et les essais
// lancés à la main par le même utilisateur.
func DefaultPath() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("dossier de cache introuvable : %w", err)
	}
	return filepath.Join(dir, "agent-beacon", "beacon-host.lock"), nil
}

// Acquire prend le verrou `path`, créé au besoin. Le fichier garde le pid de
// l'instance qui le tient, pour le message d'erreur des suivantes.
func Acquire(path string) (*Lock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("verrou %s : %w", path, err)
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("verrou %s : %w", path, err)
	}
	if err := lockFile(f); err != nil {
		pid := readPID(f)
		f.Close()
		if errors.Is(err, errBusy) {
			return nil, &RunningError{PID: pid}
		}
		return nil, fmt.Errorf("verrou %s : %w", path, err)
	}
	// Le fichier n'est jamais supprimé : le supprimer laisserait une instance
	// verrouiller un fichier orphelin pendant qu'une autre en crée un nouveau.
	f.Truncate(0)
	f.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0)
	return &Lock{f: f}, nil
}

// Release libère le verrou.
func (l *Lock) Release() {
	unlockFile(l.f)
	l.f.Close()
}

func readPID(f *os.File) int {
	buf := make([]byte, 32)
	n, _ := f.ReadAt(buf, 0)
	pid, err := strconv.Atoi(strings.TrimSpace(string(buf[:n])))
	if err != nil {
		return 0
	}
	return pid
}
