//go:build unix

package agents

import (
	"errors"
	"syscall"
)

// processAlive : le signal 0 ne fait que vérifier que le processus existe.
// EPERM : il existe mais appartient à un autre utilisateur.
func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
