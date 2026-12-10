package serial

import "syscall"

// ioctl et drapeaux de Linux. CRTSCTS, CBAUD et TCSBRK manquent au paquet
// syscall (selon l'architecture) : valeurs d'asm-generic (termbits.h,
// ioctls.h : amd64, arm64, 386, arm, riscv64…).
const (
	ioctlGetAttr = syscall.TCGETS
	ioctlSetAttr = syscall.TCSETS
	crtscts      = 0x80000000
	cbaud        = 0x100f
	tcsbrk       = 0x5409 // TCSBRK, argument non nul : tcdrain
)

func setSpeed(t *syscall.Termios) {
	t.Cflag = t.Cflag&^cbaud | syscall.B115200
	t.Ispeed, t.Ospeed = syscall.B115200, syscall.B115200
}

// drainOutput attend que la file de sortie soit partie (tcdrain).
func drainOutput(fd uintptr) error {
	return ioctlVal(fd, tcsbrk, 1)
}

// dtrFlow : pas de contrôle de flux DTR/DSR sous Linux.
const dtrFlow = 0
