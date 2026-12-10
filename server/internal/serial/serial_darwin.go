package serial

import "syscall"

// ioctl et drapeaux de macOS (sys/ttycom.h, sys/termios.h).
const (
	ioctlGetAttr = syscall.TIOCGETA
	ioctlSetAttr = syscall.TIOCSETA
	crtscts      = 0x00030000 // CCTS_OFLOW | CRTS_IFLOW
)

func setSpeed(t *syscall.Termios) {
	t.Ispeed, t.Ospeed = Baud, Baud // sous macOS, B115200 vaut 115200
}

// drainOutput attend que la file de sortie soit partie (tcdrain).
func drainOutput(fd uintptr) error {
	return ioctlVal(fd, syscall.TIOCDRAIN, 0)
}

// dtrFlow : CDTR_IFLOW | CDSR_OFLOW (sys/termios.h), contrôle de flux par
// DTR/DSR propre à macOS.
const dtrFlow = 0x00040000 | 0x00080000
