// Package pty lance un programme dans un terminal virtuel (pseudo-terminal),
// en Go pur : il se croit dans un vrai terminal (Claude Code interactif, par
// exemple), et l'appelant lit son écran et tape au clavier par le côté
// maître. Sert aux tests de bout en bout (./dev.sh e2e) et, par Pair, de faux
// port série aux tests. macOS et Linux.
package pty

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

// ErrUnsupported : système sans pseudo-terminal connu de ce paquet.
var ErrUnsupported = errors.New("pseudo-terminal non pris en charge sur ce système")

// Start lance cmd dans un nouveau terminal de rows lignes et cols colonnes,
// dont il devient le terminal de contrôle (nouvelle session). Il renvoie le
// côté maître : y lire donne ce que le programme affiche, y écrire est ce
// qu'il reçoit du clavier. Stdin, Stdout et Stderr de cmd sont remplacés.
func Start(cmd *exec.Cmd, rows, cols int) (*os.File, error) {
	master, slaveName, err := open()
	if err != nil {
		return nil, err
	}
	slave, err := os.OpenFile(slaveName, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		master.Close()
		return nil, err
	}
	defer slave.Close() // le programme garde le sien
	// Taille posée côté esclave : macOS la refuse sur le maître tant que
	// l'esclave n'est pas ouvert.
	if err := Resize(slave, rows, cols); err != nil {
		master.Close()
		return nil, err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setsid = true
	cmd.SysProcAttr.Setctty = true
	cmd.SysProcAttr.Ctty = 0 // l'entrée standard du programme
	if err := cmd.Start(); err != nil {
		master.Close()
		return nil, err
	}
	return master, nil
}

// Pair ouvre un terminal virtuel sans y lancer de programme : il renvoie le
// côté maître, ouvert, et le chemin du côté esclave, que l'appelant ouvre
// lui-même (faux port série des tests de internal/serial, faux écran).
func Pair() (master *os.File, slaveName string, err error) {
	return open()
}

// Resize change la taille du terminal (f : côté maître, programme lancé, ou
// côté esclave) ; le programme reçoit SIGWINCH.
func Resize(f *os.File, rows, cols int) error {
	ws := struct{ Row, Col, X, Y uint16 }{uint16(rows), uint16(cols), 0, 0}
	return ioctl(f.Fd(), tiocswinsz, uintptr(unsafe.Pointer(&ws)))
}

func ioctl(fd, req, arg uintptr) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg); e != 0 {
		return e
	}
	return nil
}
