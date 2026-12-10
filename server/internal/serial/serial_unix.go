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

// open ouvre path ; check, s'il est donné, est appelé une fois le port tenu
// en exclusivité et avant tout réglage (OpenPTY : le simulateur est-il
// toujours là ?) : son erreur referme le port sans y avoir rien changé.
func open(path string, check func() error) (Port, error) {
	// Non bloquant : l'ouverture n'attend pas la porteuse, et os.File passe
	// par le poller (délais d'écriture, lecture débloquée par Close).
	fd, err := syscall.Open(path, syscall.O_RDWR|syscall.O_NOCTTY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err == syscall.EBUSY {
		err = ErrBusy // tenu en exclusivité (TIOCEXCL) par un autre programme
	}
	if err != nil {
		return nil, fmt.Errorf("ouverture de %s : %w", path, err)
	}
	if err := exclusive(uintptr(fd)); err != nil {
		syscall.Close(fd)
		return nil, fmt.Errorf("ouverture de %s : %w", path, err)
	}
	if check != nil {
		if err := check(); err != nil {
			ioctlVal(uintptr(fd), syscall.TIOCNXCL, 0)
			syscall.Close(fd)
			return nil, fmt.Errorf("ouverture de %s : %w", path, err)
		}
	}
	unset, err := setup(uintptr(fd))
	if err != nil {
		syscall.Close(fd)
		return nil, fmt.Errorf("réglage de %s : %w", path, err)
	}
	f := os.NewFile(uintptr(fd), path)
	if err := f.SetWriteDeadline(time.Time{}); err != nil {
		f.Close()
		return nil, fmt.Errorf("%s : écriture avec délai impossible : %w", path, err)
	}
	p := &port{f: f, closeFile: f.Close, linesUnset: unset}
	p.drainOut = p.drain
	return p, nil
}

// exclusive : le port est à nous seuls. flock (LOCK_EX | LOCK_NB) écarte un
// second serveur ou un outil qui verrouille aussi ; TIOCEXCL fait échouer
// toute autre ouverture (esptool, idf.py monitor, écran série), sauf root.
// Un verrou déjà pris = ErrBusy ; un pilote qui ne sait pas verrouiller
// (flock refusé autrement) n'empêche pas l'ouverture : TIOCEXCL suffit.
func exclusive(fd uintptr) error {
	if err := syscall.Flock(int(fd), syscall.LOCK_EX|syscall.LOCK_NB); err == syscall.EWOULDBLOCK {
		return ErrBusy
	}
	if err := ioctlVal(fd, syscall.TIOCEXCL, 0); err != nil {
		return fmt.Errorf("ouverture exclusive : %w", err)
	}
	return nil
}

// setup baisse DTR et RTS, puis passe en mode brut sans HUPCL. unset : le
// pilote a refusé de régler DTR et RTS (voir linesResult).
func setup(fd uintptr) (unset bool, err error) {
	unset, err = linesResult(lowerLines(fd))
	if err != nil {
		return false, fmt.Errorf("DTR et RTS : %w", err)
	}
	var t syscall.Termios
	if err := ioctlPtr(fd, ioctlGetAttr, unsafe.Pointer(&t)); err != nil {
		return false, fmt.Errorf("lecture du mode : %w", err)
	}
	makeRaw(&t)
	if err := ioctlPtr(fd, ioctlSetAttr, unsafe.Pointer(&t)); err != nil {
		return false, fmt.Errorf("mode brut : %w", err)
	}
	return unset, nil
}

func lowerLines(fd uintptr) error {
	lines := int32(syscall.TIOCM_DTR | syscall.TIOCM_RTS)
	return ioctlPtr(fd, syscall.TIOCMBIC, unsafe.Pointer(&lines))
}

// linesResult : ce que vaut l'erreur du réglage de DTR et RTS. ENOTTY : port
// sans lignes de contrôle (pseudo-terminal), rien à régler ni à signaler.
// EINVAL, ENODEV : pilote qui refuse le réglage ; le port est ouvert quand
// même, mais signalé (unset, Port.LinesUnset) pour que la liaison le
// journalise. Toute autre erreur : port en panne, refusé (fail).
func linesResult(err error) (unset bool, fail error) {
	switch err {
	case nil, syscall.ENOTTY:
		return false, nil
	case syscall.EINVAL, syscall.ENODEV:
		return true, nil
	}
	return false, err
}

// makeRaw : comme cfmakeraw, plus 8N1 sans contrôle de flux (ni RTS/CTS, ni
// DTR/DSR sous macOS), lignes locales, HUPCL retiré, lecture dès un octet
// reçu.
func makeRaw(t *syscall.Termios) {
	t.Iflag &^= syscall.IGNBRK | syscall.BRKINT | syscall.PARMRK | syscall.ISTRIP |
		syscall.INLCR | syscall.IGNCR | syscall.ICRNL | syscall.IXON | syscall.IXOFF | syscall.IXANY
	t.Oflag &^= syscall.OPOST
	t.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
	t.Cflag &^= syscall.CSIZE | syscall.PARENB | syscall.HUPCL | crtscts | dtrFlow
	t.Cflag |= syscall.CS8 | syscall.CLOCAL | syscall.CREAD
	t.Cc[syscall.VMIN] = 1
	t.Cc[syscall.VTIME] = 0
	setSpeed(t)
}

type port struct {
	f          *os.File
	closeFile  func() error // f.Close ; remplacé par les tests
	drainOut   func()       // p.drain ; remplacé par les tests
	linesUnset bool         // DTR et RTS refusés par le pilote (linesResult)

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

// LinesUnset : le pilote a refusé de baisser DTR et RTS (EINVAL, ENODEV) ;
// le port est ouvert quand même, la liaison le journalise.
func (p *port) LinesUnset() bool { return p.linesUnset }

// drain attend que la file de sortie soit partie avant la fermeture. Ne
// jamais la vider ni fermer avec des octets en attente : le pilote du pont
// CH340K (CrowPanel, macOS) reste alors coincé jusqu'au rebranchement
// (essai sur la carte, S23). Sans contrôle de flux, la file part au débit
// de la ligne même si la carte ne lit plus ; la fermeture reste bornée par
// CloseTimeout. Pas f.Fd(), qui repasserait le descripteur en mode bloquant.
func (p *port) drain() {
	if rc, err := p.f.SyscallConn(); err == nil {
		rc.Control(func(fd uintptr) { drainOutput(fd) }) // débranché : erreur sans conséquence
	}
}

// release lève l'exclusivité (TIOCNXCL) avant la fermeture : un vrai port
// la perd à sa dernière fermeture, mais le port simulé d'un simulateur reste
// ouvert de son côté, et sous Linux resterait fermé à toute réouverture
// (EBUSY ; macOS n'applique pas TIOCEXCL à un pty, flock y suffit).
func (p *port) release() {
	if rc, err := p.f.SyscallConn(); err == nil {
		rc.Control(func(fd uintptr) { ioctlVal(fd, syscall.TIOCNXCL, 0) }) // débranché : erreur sans conséquence
	}
}

func (p *port) close() error {
	// Fin d'envoi et fermeture dans une goroutine bornée : l'une comme
	// l'autre peut bloquer (pilote coincé, port débranché).
	done := make(chan error, 1)
	go func() {
		p.release()
		p.drainOut()
		done <- p.closeFile()
	}()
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
