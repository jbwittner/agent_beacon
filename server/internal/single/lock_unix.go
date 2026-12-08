//go:build unix

package single

import (
	"errors"
	"os"
	"syscall"
)

// flock : verrou attaché au fichier ouvert, libéré par le système à la fin
// du processus, même après un plantage.
func lockFile(f *os.File) error {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return errBusy
	}
	return err
}

func unlockFile(f *os.File) {
	syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}
