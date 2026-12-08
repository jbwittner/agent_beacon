// Package menubar lance et surveille l'icône de barre des menus : le
// programme beacon-menubar (cgo, AppKit), compilé à part pour que le
// serveur reste en Go pur. L'icône est un client de la page de suivi
// (/api/events) ; le serveur la lance au démarrage, la relance si elle
// s'arrête sur une erreur, et l'arrête en s'arrêtant. Une icône qui sort
// d'elle-même avec le code 0 n'est pas relancée. Sans l'icône (programme
// absent, pas de session graphique, plantages), le serveur continue.
// Voir docs/interface.md.
package menubar

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// BinaryName : nom du programme de l'icône, installé à côté du serveur.
const BinaryName = "beacon-menubar"

// Valeurs par défaut du Launcher.
const (
	DefaultRestartDelay    = time.Second
	DefaultMaxRestartDelay = time.Minute
	DefaultKillAfter       = 3 * time.Second
)

// Find : beacon-menubar dans le dossier du programme en cours (liens
// suivis) ; erreur s'il n'y est pas.
func Find() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	path := filepath.Join(filepath.Dir(exe), BinaryName)
	info, err := os.Stat(path)
	if err != nil {
		return path, err
	}
	if info.IsDir() || info.Mode()&0o111 == 0 {
		return path, fmt.Errorf("%s : pas un programme", path)
	}
	return path, nil
}

// Launcher : lance Path avec Args et le surveille.
type Launcher struct {
	Path            string
	Args            []string
	Log             *log.Logger   // lignes de l'icône et événements ; nil : rien
	RestartDelay    time.Duration // première attente avant une relance ; DefaultRestartDelay
	MaxRestartDelay time.Duration // attente maximale (doublée à chaque échec) ; DefaultMaxRestartDelay
	KillAfter       time.Duration // à l'arrêt, délai entre SIGTERM et SIGKILL ; DefaultKillAfter

	pid atomic.Int64 // pid de l'icône en marche, 0 sinon
}

func (l *Launcher) logf(format string, args ...any) {
	if l.Log != nil {
		l.Log.Printf(format, args...)
	}
}

// Run lance l'icône et la relance après un arrêt sur erreur, jusqu'à
// l'annulation de ctx (l'icône reçoit alors SIGTERM) ou une sortie avec le
// code 0.
func (l *Launcher) Run(ctx context.Context) {
	delay := or(l.RestartDelay, DefaultRestartDelay)
	maxDelay := or(l.MaxRestartDelay, DefaultMaxRestartDelay)
	for {
		start := time.Now()
		err := l.once(ctx)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			l.logf("icône : quittée")
			return
		}
		if time.Since(start) > maxDelay {
			delay = or(l.RestartDelay, DefaultRestartDelay) // a tourné longtemps : repart du début
		}
		l.logf("icône : arrêtée (%v), relance dans %v", err, delay)
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return
		}
		delay = min(2*delay, maxDelay)
	}
}

// once lance l'icône une fois et attend sa fin ; nil : sortie avec le code 0.
func (l *Launcher) once(ctx context.Context) error {
	cmd := exec.Command(l.Path, l.Args...)
	out := &lineLogger{log: l.logf}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		return err
	}
	l.logf("icône : lancée (pid %d)", cmd.Process.Pid)
	l.pid.Store(int64(cmd.Process.Pid))
	defer l.pid.Store(0)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		out.flush()
		return err
	case <-ctx.Done():
	}
	cmd.Process.Signal(syscall.SIGTERM)
	select {
	case err := <-done:
		out.flush()
		return err
	case <-time.After(or(l.KillAfter, DefaultKillAfter)):
		cmd.Process.Kill()
		err := <-done
		out.flush()
		return errors.Join(errors.New("tuée après SIGTERM sans effet"), err)
	}
}

// PID : pid de l'icône en marche, 0 si elle ne tourne pas.
func (l *Launcher) PID() int { return int(l.pid.Load()) }

func or(d, def time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return def
}

// lineLogger recopie la sortie de l'icône dans le journal, ligne par ligne.
type lineLogger struct {
	mu  sync.Mutex
	buf []byte
	log func(string, ...any)
}

func (w *lineLogger) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			break
		}
		w.log("icône : %s", bytes.TrimRight(w.buf[:i], "\r"))
		w.buf = w.buf[i+1:]
	}
	return len(p), nil
}

func (w *lineLogger) flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.buf) > 0 {
		w.log("icône : %s", w.buf)
		w.buf = nil
	}
}
