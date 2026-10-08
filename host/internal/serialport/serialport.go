// Package serialport trouve et ouvre le port USB du Beacon.
package serialport

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"go.bug.st/serial"
	"go.bug.st/serial/enumerator"
)

// EspressifVID : identifiant USB du fabricant, porté par le port USB
// intégré de l'ESP32-S3 (USB Serial/JTAG, PID 1001).
const EspressifVID = "303A"

// Baud : débit du protocole. Sans effet réel sur un port USB CDC, mais
// demandé par la configuration du port.
const Baud = 115200

// ErrNotFound : aucune carte branchée.
var ErrNotFound = errors.New("aucune carte Espressif branchée en USB (VID 303A)")

// Detect rend le chemin du port du Beacon : le premier port USB Espressif,
// ou, si l'énumération USB est indisponible, le premier /dev/cu.usbmodem*.
// Plusieurs cartes : la première par ordre alphabétique, les autres sont
// rendues dans `others` pour le signaler.
func Detect() (path string, others []string, err error) {
	ports, enumErr := enumerator.GetDetailedPortsList()
	var found []string
	if enumErr == nil {
		for _, p := range ports {
			if p.IsUSB && strings.EqualFold(p.VID, EspressifVID) && !isDialIn(p.Name) {
				found = append(found, p.Name)
			}
		}
	} else {
		found, _ = filepath.Glob("/dev/cu.usbmodem*")
	}
	if len(found) == 0 {
		return "", nil, ErrNotFound
	}
	sort.Strings(found)
	return found[0], found[1:], nil
}

// Sur macOS, chaque port existe en /dev/cu.* (appel sortant, ce qu'il faut)
// et /dev/tty.* (attend la porteuse, peut bloquer à l'ouverture).
func isDialIn(name string) bool {
	return strings.HasPrefix(name, "/dev/tty.")
}

// Open ouvre le port. DTR et RTS sont demandés bas pour ne pas mettre la
// carte en mode téléchargement ; macOS les lève brièvement à l'ouverture,
// ce qui redémarre la carte (d'où l'attente de « # pret » dans link).
//
// Un port sans lignes de contrôle (pseudo-terminal du simulateur,
// cmd/sim-port) refuse ce réglage : il est alors ouvert sans.
func Open(path string) (io.ReadWriteCloser, error) {
	mode := &serial.Mode{
		BaudRate:          Baud,
		InitialStatusBits: &serial.ModemOutputBits{DTR: false, RTS: false},
	}
	port, err := serial.Open(path, mode)
	var portErr *serial.PortError
	if errors.As(err, &portErr) && portErr.Code() == serial.InvalidSerialPort {
		mode.InitialStatusBits = nil
		port, err = serial.Open(path, mode)
	}
	if err != nil {
		return nil, fmt.Errorf("ouverture de %s : %w", path, err)
	}
	return port, nil
}
