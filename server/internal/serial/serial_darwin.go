package serial

import (
	"syscall"
	"unsafe"
)

// ioctl et drapeaux de macOS (sys/ttycom.h, sys/termios.h).
const (
	ioctlGetAttr = syscall.TIOCGETA
	ioctlSetAttr = syscall.TIOCSETA
	crtscts      = 0x00030000 // CCTS_OFLOW | CRTS_IFLOW
	fwrite       = 0x2        // FWRITE (sys/fcntl.h) : file de sortie
)

func setSpeed(t *syscall.Termios) {
	t.Ispeed, t.Ospeed = Baud, Baud // sous macOS, B115200 vaut 115200
}

func flushOutput(fd uintptr) error {
	which := int32(fwrite)
	return ioctlPtr(fd, syscall.TIOCFLUSH, unsafe.Pointer(&which))
}

// dtrFlow : CDTR_IFLOW | CDSR_OFLOW (sys/termios.h), contrôle de flux par
// DTR/DSR propre à macOS.
const dtrFlow = 0x00040000 | 0x00080000
