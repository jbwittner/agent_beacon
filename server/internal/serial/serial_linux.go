package serial

import "syscall"

// ioctl et drapeaux de Linux. CRTSCTS, CBAUD et TCFLSH manquent au paquet
// syscall (selon l'architecture) : valeurs d'asm-generic (termbits.h,
// ioctls.h : amd64, arm64, 386, arm, riscv64…).
const (
	ioctlGetAttr = syscall.TCGETS
	ioctlSetAttr = syscall.TCSETS
	crtscts      = 0x80000000
	cbaud        = 0x100f
	tcflsh       = 0x540b
	tcoflush     = 1
)

func setSpeed(t *syscall.Termios) {
	t.Cflag = t.Cflag&^cbaud | syscall.B115200
	t.Ispeed, t.Ospeed = syscall.B115200, syscall.B115200
}

func flushOutput(fd uintptr) error {
	return ioctlVal(fd, tcflsh, tcoflush)
}

// dtrFlow : pas de contrôle de flux DTR/DSR sous Linux.
const dtrFlow = 0
