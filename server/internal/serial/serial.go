// Package serial ouvre un port série USB (écran relié au serveur) en Go pur,
// sans dépendance ni cgo : appels système termios / ioctl du paquet syscall,
// comme internal/pty. macOS et Linux ; ailleurs, Open renvoie une erreur.
//
// À l'ouverture, DTR et RTS sont baissés aussitôt (les lever redémarre les
// cartes ESP32 ou les met en téléchargement) et HUPCL est retiré pour que la
// fermeture ne les relève pas ; mode brut, 115 200 bauds (sans effet sur
// l'USB natif de l'ESP32-S3, utile au pont CH340 du CrowPanel). Sous macOS,
// open() lève brièvement DTR et RTS avant qu'on puisse les baisser : limite
// connue, comme en v1.4.0. Le port est ouvert en exclusivité (flock et
// TIOCEXCL) : esptool, idf.py monitor ou un second serveur échouent
// franchement au lieu de lire à moitié, et l'inverse donne ErrBusy.
package serial

import (
	"errors"
	"io"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Baud : débit du port.
const Baud = 115200

// WriteTimeout : part fixe du délai d'une écriture (WriteTimeoutFor) ; une
// écriture qui ne passe pas dans son délai (carte figée qui ne lit plus,
// tampon plein) échoue avec os.ErrDeadlineExceeded.
const WriteTimeout = 2 * time.Second

// WriteTimeoutFor : délai d'une écriture de n octets, WriteTimeout plus le
// temps de les passer à Baud (10 bits par octet : 8N1). Au travers du pont
// CH340 du CrowPanel, 64 Kio prennent près de 6 s : un délai fixe de 2 s
// déclarerait la carte figée à chaque gros instantané.
func WriteTimeoutFor(n int) time.Duration {
	return WriteTimeout + time.Duration(n)*10*time.Second/Baud
}

// CloseTimeout : au-delà, Close abandonne la fermeture (macOS peut bloquer
// en fermant un port dont la carte ne lit plus) et renvoie une erreur.
const CloseTimeout = 2 * time.Second

// ErrNotCallout : sous macOS, seuls les ports /dev/cu.* sont ouverts ; leur
// jumeau /dev/tty.* attend la porteuse et peut bloquer à l'ouverture.
var ErrNotCallout = errors.New("seuls les ports /dev/cu.* sont ouverts")

// ErrBusy : le port est déjà tenu (esptool ou idf.py monitor pendant un
// flashage, un second serveur) ; Open n'insiste pas.
var ErrBusy = errors.New("port occupé (flashage ?)")

// ErrUnsupported : système sans port série connu de ce paquet.
var ErrUnsupported = errors.New("port série non pris en charge sur ce système")

// Port : un port série ouvert. Read peut bloquer (une goroutine de lecture,
// débloquée par Close). Chaque Write a WriteTimeoutFor(len(b)) pour passer, sauf si
// l'appelant a posé son propre délai par SetWriteDeadline (le temps zéro
// rend le délai par défaut). Close vide la file de sortie et abandonne
// après CloseTimeout ; l'appeler de nouveau rend la même erreur.
type Port interface {
	io.ReadWriter
	SetWriteDeadline(time.Time) error
	Close() error
}

// Open ouvre le port série path (sous macOS, un /dev/cu.* seulement), en
// exclusivité (ErrBusy s'il est déjà tenu). Un port sans lignes de contrôle
// (pseudo-terminal) est ouvert sans régler DTR et RTS ; un pilote qui refuse
// de les régler (EINVAL, ENODEV) aussi, mais le port le dit
// (LinesUnset() bool, hors de l'interface Port).
func Open(path string) (Port, error) {
	if runtime.GOOS == "darwin" && !isCallout(path) {
		return nil, ErrNotCallout
	}
	return open(path)
}

// isCallout : chemin propre de la forme /dev/cu.<nom>.
func isCallout(path string) bool {
	base := filepath.Base(path)
	return filepath.Clean(path) == path && filepath.Dir(path) == "/dev" &&
		strings.HasPrefix(base, "cu.") && len(base) > len("cu.")
}
