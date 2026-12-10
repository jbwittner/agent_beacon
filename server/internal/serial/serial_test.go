//go:build darwin || linux

package serial

import (
	"bytes"
	"errors"
	"os"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/jbwittner/agent_beacon/server/internal/pty"
)

// ptyPort ouvre le côté esclave d'un terminal virtuel comme un port série
// (sans la règle /dev/cu.*, que le chemin d'un pty ne suit pas) : un port
// sans lignes de contrôle. Rend aussi le côté maître, la « carte ».
func ptyPort(t *testing.T) (*os.File, Port) {
	t.Helper()
	master, slaveName, err := pty.Pair()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { master.Close() })
	p, err := open(slaveName, nil)
	if err != nil {
		t.Fatalf("ouverture d'un pty (sans lignes de contrôle) : %v", err)
	}
	t.Cleanup(func() { p.Close() })
	return master, p
}

// readN lit n octets de f, ou échoue après 5 s.
func readN(t *testing.T, f interface{ Read([]byte) (int, error) }, n int) []byte {
	t.Helper()
	got := make(chan []byte, 1)
	go func() {
		buf := make([]byte, 0, n)
		tmp := make([]byte, n)
		for len(buf) < n {
			k, err := f.Read(tmp[:n-len(buf)])
			buf = append(buf, tmp[:k]...)
			if err != nil {
				break
			}
		}
		got <- buf
	}()
	select {
	case b := <-got:
		return b
	case <-time.After(5 * time.Second):
		t.Fatalf("rien lu en 5 s (%d octets attendus)", n)
		return nil
	}
}

func TestRawMode(t *testing.T) {
	master, p := ptyPort(t)
	// Vers la carte : `\n` passe tel quel (pas de \r ajouté).
	if _, err := p.Write([]byte("a\n")); err != nil {
		t.Fatal(err)
	}
	if got := readN(t, master, 2); !bytes.Equal(got, []byte("a\n")) {
		t.Fatalf("côté carte : %q, attendu %q", got, "a\n")
	}
	// Depuis la carte : rien de traduit (\r reste \r), livré sans attendre
	// de fin de ligne, et rien ne lui est renvoyé en écho.
	if _, err := master.Write([]byte("b\r\nc")); err != nil {
		t.Fatal(err)
	}
	if got := readN(t, p, 4); !bytes.Equal(got, []byte("b\r\nc")) {
		t.Fatalf("côté serveur : %q, attendu %q", got, "b\r\nc")
	}
	if _, err := p.Write([]byte("d\n")); err != nil {
		t.Fatal(err)
	}
	if got := readN(t, master, 2); !bytes.Equal(got, []byte("d\n")) {
		t.Fatalf("écho renvoyé à la carte ? lu %q, attendu %q", got, "d\n")
	}
}

func TestOpenSettings(t *testing.T) {
	// Mode brut, lignes locales, HUPCL retiré (fermer ne relève pas DTR et
	// RTS), lecture octet par octet.
	_, p := ptyPort(t)
	rc, err := p.(*port).f.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var tio syscall.Termios
	var ioErr error
	rc.Control(func(fd uintptr) { ioErr = ioctlPtr(fd, ioctlGetAttr, unsafe.Pointer(&tio)) })
	if ioErr != nil {
		t.Fatal(ioErr)
	}
	if tio.Cflag&syscall.HUPCL != 0 {
		t.Error("HUPCL encore posé")
	}
	if tio.Cflag&syscall.CLOCAL == 0 || tio.Cflag&syscall.CREAD == 0 {
		t.Error("CLOCAL ou CREAD absent")
	}
	if tio.Cflag&syscall.CSIZE != syscall.CS8 || tio.Cflag&(syscall.PARENB|crtscts) != 0 {
		t.Errorf("pas en 8N1 sans contrôle de flux : cflag %#x", tio.Cflag)
	}
	if tio.Lflag&(syscall.ECHO|syscall.ICANON|syscall.ISIG|syscall.IEXTEN) != 0 {
		t.Errorf("lflag pas brut : %#x", tio.Lflag)
	}
	if tio.Oflag&syscall.OPOST != 0 || tio.Iflag&(syscall.ICRNL|syscall.IXON) != 0 {
		t.Errorf("oflag %#x / iflag %#x pas bruts", tio.Oflag, tio.Iflag)
	}
	if tio.Cc[syscall.VMIN] != 1 || tio.Cc[syscall.VTIME] != 0 {
		t.Errorf("VMIN %d VTIME %d, attendu 1 et 0", tio.Cc[syscall.VMIN], tio.Cc[syscall.VTIME])
	}
}

// fill écrit sans fin dans un port que personne ne lit ; rend la durée et
// l'erreur de l'écriture qui a échoué.
func fill(t *testing.T, p Port) (time.Duration, error) {
	t.Helper()
	chunk := bytes.Repeat([]byte("x"), 4096)
	for i := 0; i < 10000; i++ {
		start := time.Now()
		if _, err := p.Write(chunk); err != nil {
			return time.Since(start), err
		}
	}
	t.Fatal("40 Mo écrits sans blocage : le tampon ne se remplit jamais")
	return 0, nil
}

func TestWriteTimeout(t *testing.T) {
	t.Parallel()
	_, p := ptyPort(t) // la carte ne lit jamais
	took, err := fill(t, p)
	if !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("erreur %v, attendu un délai dépassé", err)
	}
	// Délai par défaut proportionnel à la taille de l'écriture (4 096 octets).
	want := WriteTimeoutFor(4096)
	if took < want-200*time.Millisecond || took > want+time.Second {
		t.Fatalf("écriture abandonnée après %s, attendu ≈ %s", took, want)
	}
	// Une fois le tampon plein, Close revient quand même vite.
	start := time.Now()
	p.Close()
	if took := time.Since(start); took > CloseTimeout+500*time.Millisecond {
		t.Fatalf("Close a pris %s", took)
	}
}

func TestSetWriteDeadline(t *testing.T) {
	t.Parallel()
	// Un délai posé par l'appelant remplace celui par défaut.
	_, p := ptyPort(t)
	if err := p.SetWriteDeadline(time.Now().Add(300 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err := fill(t, p)
	if !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("erreur %v, attendu un délai dépassé", err)
	}
	if took := time.Since(start); took > WriteTimeout {
		t.Fatalf("délai de l'appelant ignoré : %s", took)
	}
}

func TestCloseGivesUp(t *testing.T) {
	t.Parallel()
	// Fermeture bloquée (macOS, carte qui ne lit plus) : Close abandonne
	// après CloseTimeout et le dit.
	_, p := ptyPort(t)
	pp := p.(*port)
	release := make(chan struct{})
	realClose := pp.closeFile
	pp.closeFile = func() error { <-release; return realClose() }
	defer close(release)
	start := time.Now()
	err := p.Close()
	took := time.Since(start)
	if err == nil {
		t.Fatal("fermeture bloquée sans erreur")
	}
	if took < CloseTimeout-200*time.Millisecond || took > CloseTimeout+500*time.Millisecond {
		t.Fatalf("Close revenu après %s, attendu ≈ %s", took, CloseTimeout)
	}
	if err2 := p.Close(); err2 == nil || time.Since(start) > took+100*time.Millisecond {
		t.Fatalf("second Close : %v, doit rendre la même erreur sans attendre", err2)
	}
}

func TestCloseUnblocksReader(t *testing.T) {
	// Une lecture en attente (goroutine de lecture) se termine à la fermeture.
	_, p := ptyPort(t)
	done := make(chan error, 1)
	go func() {
		_, err := p.Read(make([]byte, 1))
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("lecture sans erreur après fermeture")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("lecture toujours bloquée après Close")
	}
}

func TestOpenOnlyCallout(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("règle /dev/cu.* propre à macOS")
	}
	for _, path := range []string{"/dev/tty.usbmodem1101", "/dev/ttys000", "relatif", "/dev/cu.", "/dev/cu.x/../ttys000", "/dev/cu.x/y"} {
		if _, err := Open(path); !errors.Is(err, ErrNotCallout) {
			t.Errorf("Open(%q) : %v, attendu ErrNotCallout", path, err)
		}
	}
}

func TestNoControlLines(t *testing.T) {
	// Un pty refuse le réglage de DTR et RTS : l'erreur est reconnue comme
	// « pas de lignes de contrôle », et l'ouverture passe (ptyPort).
	master, slaveName, err := pty.Pair()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	f, err := os.OpenFile(slaveName, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rc, _ := f.SyscallConn()
	var lineErr error
	rc.Control(func(fd uintptr) { lineErr = lowerLines(fd) })
	if lineErr == nil {
		t.Skip("ce système accepte DTR/RTS sur un pty")
	}
	if lineErr != syscall.ENOTTY {
		t.Skipf("pty : %v plutôt que ENOTTY", lineErr)
	}
	if unset, fail := linesResult(lineErr); unset || fail != nil {
		t.Fatalf("erreur %v non reconnue comme absence de lignes (signalé %v, %v)", lineErr, unset, fail)
	}
	if _, p := ptyPort(t); p.(*port).LinesUnset() {
		t.Error("pty signalé « lignes non réglées »")
	}
}

func TestWriteTimeoutFor(t *testing.T) {
	// Délai proportionnel : 2 s, plus le temps de passer les octets à
	// 115 200 bauds (10 bits par octet) au travers d'un pont CH340.
	for _, c := range []struct {
		n    int
		want time.Duration
	}{
		{0, 2 * time.Second},
		{11520, 3 * time.Second},
		{65536, 2*time.Second + 5688888888*time.Nanosecond},
	} {
		if got := WriteTimeoutFor(c.n); got != c.want {
			t.Errorf("WriteTimeoutFor(%d) = %s, attendu %s", c.n, got, c.want)
		}
	}
}

func TestMakeRawNoFlowControl(t *testing.T) {
	// Aucun contrôle de flux matériel, pas même DTR/DSR (macOS :
	// CDTR_IFLOW, CDSR_OFLOW) : une ligne levée par la carte ne doit pas
	// bloquer l'écriture.
	tio := syscall.Termios{Cflag: ^syscall.Termios{}.Cflag}
	makeRaw(&tio)
	if tio.Cflag&(crtscts|dtrFlow) != 0 {
		t.Errorf("contrôle de flux encore posé : cflag %#x", tio.Cflag)
	}
}

func TestLinesResult(t *testing.T) {
	// ENOTTY : pas de lignes (pty), rien à signaler ; EINVAL, ENODEV : pilote
	// qui refuse, port ouvert mais signalé ; autre erreur : refusé.
	for _, c := range []struct {
		err   error
		unset bool
		fail  bool
	}{
		{nil, false, false},
		{syscall.ENOTTY, false, false},
		{syscall.EINVAL, true, false},
		{syscall.ENODEV, true, false},
		{syscall.EIO, false, true},
	} {
		unset, fail := linesResult(c.err)
		if unset != c.unset || (fail != nil) != c.fail {
			t.Errorf("%v : signalé %v, erreur %v", c.err, unset, fail)
		}
	}
}

func TestCloseDrainBounded(t *testing.T) {
	t.Parallel()
	// L'attente de la fin d'envoi peut bloquer elle aussi : elle est faite
	// dans la goroutine bornée de la fermeture.
	_, p := ptyPort(t)
	pp := p.(*port)
	release := make(chan struct{})
	defer close(release)
	pp.drainOut = func() { <-release }
	start := time.Now()
	if err := p.Close(); err == nil {
		t.Fatal("fermeture bloquée sans erreur")
	}
	if took := time.Since(start); took > CloseTimeout+500*time.Millisecond {
		t.Fatalf("Close revenu après %s", took)
	}
}

func TestOpenExclusive(t *testing.T) {
	// Port tenu : une seconde ouverture (esptool, idf.py monitor, un second
	// serveur) échoue franchement ; libéré, il se rouvre.
	master, slaveName, err := pty.Pair()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	p, err := open(slaveName, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p2, err := open(slaveName, nil); !errors.Is(err, ErrBusy) {
		if p2 != nil {
			p2.Close()
		}
		t.Fatalf("seconde ouverture : %v, attendu ErrBusy", err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	p, err = open(slaveName, nil)
	if err != nil {
		t.Fatalf("réouverture après fermeture : %v", err)
	}
	p.Close()
}

func TestIsPTY(t *testing.T) {
	var ok, bad []string
	switch runtime.GOOS {
	case "darwin":
		ok = []string{"/dev/ttys0", "/dev/ttys012"}
		bad = []string{"/dev/ttys", "/dev/ttysx", "/dev/tty.usbmodem1101", "/dev/cu.usbmodem1101", "/dev/pts/3", "/dev/ttys01/../ttys02", "ttys012", "/tmp/ttys012"}
	case "linux":
		ok = []string{"/dev/pts/0", "/dev/pts/17"}
		bad = []string{"/dev/pts/", "/dev/pts/x", "/dev/ttyUSB0", "/dev/ttys012", "/dev/pts/1/../2", "pts/3"}
	default:
		t.Skip("ni macOS ni Linux")
	}
	for _, p := range ok {
		if !IsPTY(p) {
			t.Errorf("IsPTY(%q) faux", p)
		}
	}
	for _, p := range bad {
		if IsPTY(p) {
			t.Errorf("IsPTY(%q) vrai", p)
		}
		if _, err := OpenPTY(p, nil); !errors.Is(err, ErrNotPTY) {
			t.Errorf("OpenPTY(%q) : %v, attendu ErrNotPTY", p, err)
		}
	}
}

func TestOpenPTYReopenWhileSimulatorHoldsSlave(t *testing.T) {
	// Le simulateur garde l'esclave ouvert (pour ne pas recevoir d'erreur
	// à chaque fermeture) : le serveur doit pouvoir fermer puis rouvrir le
	// port, malgré l'exclusivité posée à l'ouverture.
	master, slaveName, err := pty.Pair()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	held, err := os.OpenFile(slaveName, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	for i := 0; i < 3; i++ {
		p, err := OpenPTY(slaveName, nil)
		if err != nil {
			t.Fatalf("ouverture %d : %v", i+1, err)
		}
		if _, err := p.Write([]byte("x\n")); err != nil {
			t.Fatal(err)
		}
		if got := readN(t, master, 2); string(got) != "x\n" {
			t.Fatalf("lu %q", got)
		}
		if p2, err := OpenPTY(slaveName, nil); !errors.Is(err, ErrBusy) {
			if p2 != nil {
				p2.Close()
			}
			t.Fatalf("seconde ouverture pendant la liaison : %v, attendu ErrBusy", err)
		}
		if err := p.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOpenPTYSimulatorGoneLeavesTerminalUntouched(t *testing.T) {
	// Le simulateur est parti entre son relevé et l'ouverture : le pty
	// (peut-être déjà un vrai terminal) est refermé sans être réglé.
	master, slaveName, err := pty.Pair()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	gone := errors.New("simulateur arrêté")
	if p, err := OpenPTY(slaveName, func() error { return gone }); !errors.Is(err, gone) {
		if p != nil {
			p.Close()
		}
		t.Fatalf("ouverture : %v, attendu %v", err, gone)
	}
	f, err := os.OpenFile(slaveName, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatalf("pty resté tenu : %v", err)
	}
	defer f.Close()
	rc, _ := f.SyscallConn()
	var tio syscall.Termios
	rc.Control(func(fd uintptr) { err = ioctlPtr(fd, ioctlGetAttr, unsafe.Pointer(&tio)) })
	if err != nil {
		t.Fatal(err)
	}
	if tio.Lflag&syscall.ECHO == 0 || tio.Lflag&syscall.ICANON == 0 {
		t.Errorf("pty passé en mode brut malgré le refus (lflag %#x)", tio.Lflag)
	}
	// Vivant : ouvert et réglé.
	p, err := OpenPTY(slaveName, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	p.Close()
}

func TestCloseDrainsOutput(t *testing.T) {
	t.Parallel()
	// Fermer pendant que des octets attendent encore dans la file de sortie :
	// ils partent avant la fermeture, rien n'est jeté. Le pilote CH340K du
	// CrowPanel (macOS) reste coincé jusqu'au rebranchement si l'on ferme
	// avec des données en attente, vidées ou non (essai sur la carte, S23).
	master, p := ptyPort(t)
	data := bytes.Repeat([]byte("z"), 900)
	if _, err := p.Write(data); err != nil {
		t.Fatal(err)
	}
	closed := make(chan error, 1)
	go func() { closed <- p.Close() }()
	time.Sleep(200 * time.Millisecond) // la « carte » ne lit qu'après la demande de fermeture
	if got := readN(t, master, len(data)); !bytes.Equal(got, data) {
		t.Fatalf("%d octets reçus sur %d", len(got), len(data))
	}
	if err := <-closed; err != nil {
		t.Fatalf("fermeture : %v", err)
	}
}
