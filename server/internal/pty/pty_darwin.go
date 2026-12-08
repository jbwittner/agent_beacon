package pty

import (
	"bytes"
	"os"
	"syscall"
	"unsafe"
)

// ioctl de macOS (sys/ttycom.h).
const (
	tiocptygrant = 0x20007454 // _IO('t', 84)
	tiocptyunlk  = 0x20007452 // _IO('t', 82)
	tiocptygname = 0x40807453 // _IOC(OUT, 't', 83, 128)
	tiocswinsz   = 0x80087467 // _IOW('t', 103, struct winsize)
)

func open() (*os.File, string, error) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, "", err
	}
	fd := master.Fd()
	var name [128]byte
	if err := ioctl(fd, tiocptygrant, 0); err != nil {
		master.Close()
		return nil, "", err
	}
	if err := ioctl(fd, tiocptyunlk, 0); err != nil {
		master.Close()
		return nil, "", err
	}
	if err := ioctl(fd, tiocptygname, uintptr(unsafe.Pointer(&name[0]))); err != nil {
		master.Close()
		return nil, "", err
	}
	if i := bytes.IndexByte(name[:], 0); i >= 0 {
		return master, string(name[:i]), nil
	}
	return master, string(name[:]), nil
}
