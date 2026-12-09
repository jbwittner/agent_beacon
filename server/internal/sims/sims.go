// Package sims trouve les simulateurs d'afficheur qui tournent sur le poste
// (displays/console, et plus tard les simulateurs graphiques), pour que le
// serveur les ouvre comme des cartes branchées en USB.
//
// Un simulateur tient le côté maître d'un pseudo-terminal et déclare le côté
// esclave dans <cache>/simulateurs/<nom>.pty (une ligne : /dev/ttysNNN sous
// macOS, /dev/pts/N sous Linux), fichier qu'il garde verrouillé (flock
// exclusif) tant qu'il tourne et retire en s'arrêtant. List ne retient que
// les fichiers verrouillés : le pty d'un simulateur arrêté sans avoir pu
// retirer son fichier a pu passer à un vrai terminal, qu'il ne faut surtout
// pas ouvrir. Rien n'est ouvert ici, hormis le fichier de déclaration ; le
// pty l'est par internal/link (serial.OpenPTY), avec les mêmes règles qu'un
// port USB (rien écrit avant un hello valide, ports_exclus respecté).
package sims

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/jbwittner/agent_beacon/server/internal/serial"
	"github.com/jbwittner/agent_beacon/server/internal/usb"
)

// DirName : nom du dossier des simulateurs, dans le dossier de cache.
const DirName = "simulateurs"

// Ext : extension des fichiers de déclaration.
const Ext = ".pty"

// Dir : le dossier des simulateurs pour ce dossier de cache.
func Dir(cache string) string { return filepath.Join(cache, DirName) }

// List : les simulateurs vivants du dossier dir, en ports (Sim = nom du
// fichier sans .pty, Product = « simulateur <nom> »), triés par chemin. Dossier
// absent : aucun. Un fichier illisible, déverrouillé, ou qui ne désigne pas
// un pty est ignoré.
func List(dir string) ([]usb.Port, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("simulateurs : %w", err)
	}
	var ports []usb.Port
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), Ext)
		if !ok || name == "" || !e.Type().IsRegular() {
			continue
		}
		path, ok := live(filepath.Join(dir, e.Name()))
		if !ok {
			continue
		}
		ports = append(ports, usb.Port{Path: path, Product: "simulateur " + name, Sim: name, SimFile: filepath.Join(dir, e.Name())})
	}
	sort.Slice(ports, func(i, j int) bool { return ports[i].Path < ports[j].Path })
	return ports, nil
}

// ErrGone : le simulateur ne tient plus son fichier, ou y déclare un autre
// pty.
var ErrGone = errors.New("simulateur arrêté depuis son relevé")

// Alive vérifie que le simulateur du fichier file tient toujours son verrou
// et déclare toujours le pty path ; à appeler une fois le pty ouvert, avant
// de le régler (serial.OpenPTY) : entre le relevé et l'ouverture, le
// simulateur a pu s'arrêter et son pty passer à un vrai terminal.
func Alive(file, path string) error {
	if got, ok := live(file); !ok || got != path {
		return ErrGone
	}
	return nil
}

// live : le pty déclaré par le fichier file, si son simulateur tient
// encore le verrou et que le chemin désigne bien un pty.
func live(file string) (string, bool) {
	f, err := os.OpenFile(file, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", false
	}
	defer f.Close()
	rc, err := f.SyscallConn()
	if err != nil {
		return "", false
	}
	var held bool
	rc.Control(func(fd uintptr) {
		err := syscall.Flock(int(fd), syscall.LOCK_SH|syscall.LOCK_NB)
		held = err == syscall.EWOULDBLOCK
		if err == nil {
			syscall.Flock(int(fd), syscall.LOCK_UN) // personne : simulateur arrêté
		}
	})
	if !held {
		return "", false
	}
	b, err := io.ReadAll(io.LimitReader(f, 256))
	if err != nil {
		return "", false
	}
	path := strings.TrimSpace(string(b))
	if !serial.IsPTY(path) {
		return "", false
	}
	if st, err := os.Stat(path); err != nil || st.Mode()&os.ModeCharDevice == 0 {
		return "", false
	}
	return path, true
}
