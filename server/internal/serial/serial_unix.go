//go:build darwin || linux

package serial

import (
	"fmt"
	"os"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

func open(path string) (Port, error) {
	// Non bloquant : l'ouverture n'attend pas la porteuse, et os.File passe
	// par le poller (délais d'écriture, lecture débloquée par Close).
	fd, err := syscall.Open(path, syscall.O_RDWR|syscall.O_NOCTTY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("ouverture de %s : %w", path, err)
	}
	if err := setup(uintptr(fd)); err != nil {
		syscall.Close(fd)
		return nil, fmt.Errorf("réglage de %s : %w", path, err)
	}
	f := os.NewFile(uintptr(fd), path)
	if err := f.SetWriteDeadline(time.Time{}); err != nil {
		f.Close()
		return nil, fmt.Errorf("%s : écriture avec délai impossible : %w", path, err)
	}
	return &port{f: f, closeFile: f.Close}, nil
}

// setup baisse DTR et RTS, puis passe en mode brut sans HUPCL.
func setup(fd uintptr) error {
	if err := lowerLines(fd); err != nil && !noControlLines(err) {
		return fmt.Errorf("DTR et RTS : %w", err)
	}
	var t syscall.Termios
	if err := ioctlPtr(fd, ioctlGetAttr, unsafe.Pointer(&t)); err != nil {
		return fmt.Errorf("lecture du mode : %w", err)
	}
	makeRaw(&t)
	if err := ioctlPtr(fd, ioctlSetAttr, unsafe.Pointer(&t)); err != nil {
		return fmt.Errorf("mode brut : %w", err)
	}
	return nil
}

func lowerLines(fd uintptr) error {
	lines := int32(syscall.TIOCM_DTR | syscall.TIOCM_RTS)
	return ioctlPtr(fd, syscall.TIOCMBIC, unsafe.Pointer(&lines))
}

// noControlLines : erreur d'un port qui n'a pas de lignes de contrôle
// (pseudo-terminal), pas d'un port en panne.
func noControlLines(err error) bool {
	return err == syscall.ENOTTY || err == syscall.EINVAL || err == syscall.ENODEV
}

// makeRaw : comme cfmakeraw, plus 8N1 sans contrôle de flux, lignes locales,
// HUPCL retiré, lecture dès un octet reçu.
func makeRaw(t *syscall.Termios) {
	t.Iflag &^= syscall.IGNBRK | syscall.BRKINT | syscall.PARMRK | syscall.ISTRIP |
		syscall.INLCR | syscall.IGNCR | syscall.ICRNL | syscall.IXON | syscall.IXOFF | syscall.IXANY
	t.Oflag &^= syscall.OPOST
	t.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
	t.Cflag &^= syscall.CSIZE | syscall.PARENB | syscall.HUPCL | crtscts
	t.Cflag |= syscall.CS8 | syscall.CLOCAL | syscall.CREAD
	t.Cc[syscall.VMIN] = 1
	t.Cc[syscall.VTIME] = 0
	setSpeed(t)
}

type port struct {
	f         *os.File
	closeFile func() error // f.Close ; remplacé par les tests

	mu       sync.Mutex
	deadline time.Time // posé par l'appelant ; zéro = WriteTimeoutFor(len(b)) par écriture

	closeOnce sync.Once
	closeErr  error
}

func (p *port) Read(b []byte) (int, error) { return p.f.Read(b) }

func (p *port) Write(b []byte) (int, error) {
	p.mu.Lock()
	d := p.deadline
	p.mu.Unlock()
	if d.IsZero() {
		if err := p.f.SetWriteDeadline(time.Now().Add(WriteTimeoutFor(len(b)))); err != nil {
			return 0, err
		}
	}
	return p.f.Write(b)
}

func (p *port) SetWriteDeadline(t time.Time) error {
	p.mu.Lock()
	p.deadline = t
	p.mu.Unlock()
	return p.f.SetWriteDeadline(t)
}

func (p *port) Close() error {
	p.closeOnce.Do(func() { p.closeErr = p.close() })
	return p.closeErr
}

func (p *port) close() error {
	// Vider la file de sortie : sinon la fermeture attend qu'elle parte.
	// Pas f.Fd(), qui repasserait le descripteur en mode bloquant.
	if rc, err := p.f.SyscallConn(); err == nil {
		rc.Control(func(fd uintptr) { flushOutput(fd) }) // débranché : erreur sans conséquence
	}
	done := make(chan error, 1)
	go func() { done <- p.closeFile() }()
	select {
	case err := <-done:
		return err
	case <-time.After(CloseTimeout):
		return fmt.Errorf("fermeture de %s bloquée depuis %s, abandonnée", p.f.Name(), CloseTimeout)
	}
}

// ioctlPtr : ioctl dont l'argument est un pointeur (conversion en uintptr
// dans l'appel même, comme le demande unsafe.Pointer).
func ioctlPtr(fd, req uintptr, arg unsafe.Pointer) error {
	for {
		_, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(arg))
		if e != syscall.EINTR {
			return errnoErr(e)
		}
	}
}

// ioctlVal : ioctl dont l'argument est une valeur.
func ioctlVal(fd, req, arg uintptr) error {
	for {
		_, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg)
		if e != syscall.EINTR {
			return errnoErr(e)
		}
	}
}

func errnoErr(e syscall.Errno) error {
	if e != 0 {
		return e
	}
	return nil
}
