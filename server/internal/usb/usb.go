// Package usb liste les ports série USB du Mac avec le VID/PID de l'appareil
// derrière chacun, sans ouvrir aucun port : ouvrir un port peut redémarrer
// une carte, et un port tenu par un moniteur série ou un flashage en cours
// ne doit pas être dérangé.
//
// La liste vient du registre IOKit, lu par `ioreg` (fourni avec macOS) : pas
// de cgo. Le VID/PID ne prouve pas le modèle (303A:1001 est l'USB natif de
// toute carte ESP32-S3, 1A86:7522 un pont WCH courant) : seul le `hello` de
// l'afficheur le fera, une fois la liaison écrite.
package usb

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// Port : un port série et l'appareil USB qui le porte, ou le port simulé
// d'un simulateur d'afficheur (Sim, voir internal/sims).
type Port struct {
	Path    string // /dev/cu.… ; pty du simulateur : /dev/ttys…
	VID     uint16
	PID     uint16
	Product string // nom annoncé par l'appareil
	Serial  string // numéro de série USB, s'il en a un
	// Sim : nom du simulateur (fichier <nom>.pty du dossier des simulateurs) ;
	// vide pour un vrai port USB. Pas de VID/PID.
	Sim string
	// SimFile : fichier de déclaration du simulateur (sims.Alive le revérifie
	// à l'ouverture) ; vide pour un vrai port USB.
	SimFile string
}

// ID : « 303A:1001 » ; « pty » pour un simulateur.
func (p Port) ID() string {
	if p.Sim != "" {
		return "pty"
	}
	return fmt.Sprintf("%04X:%04X", p.VID, p.PID)
}

// Model : modèle d'afficheur probable pour un VID/PID.
type Model struct {
	VID, PID uint16
	Name     string
}

// Known : VID/PID relevés aux essais (docs/essais/rond-s3.md,
// docs/essais/crowpanel-p4.md).
var Known = []Model{
	{0x303A, 0x1001, "écran rond ESP32-S3 ?"},
	{0x1A86, 0x7522, "CrowPanel 10.1\" ESP32-P4 ?"},
}

// Guess : modèle probable du port, vide si son VID/PID n'est pas connu ;
// « simulateur » pour un simulateur.
func Guess(p Port) string {
	if p.Sim != "" {
		return "simulateur"
	}
	for _, m := range Known {
		if m.VID == p.VID && m.PID == p.PID {
			return m.Name
		}
	}
	return ""
}

// ErrUnsupported : système dont List ne sait pas lire les ports USB (tout
// sauf macOS pour l'instant).
var ErrUnsupported = errors.New("liste des ports USB : macOS seulement pour l'instant")

// List lit le registre IOKit (macOS seulement ; ailleurs ErrUnsupported).
func List() ([]Port, error) {
	if runtime.GOOS != "darwin" {
		return nil, fmt.Errorf("%w (système : %s)", ErrUnsupported, runtime.GOOS)
	}
	out, err := exec.Command("ioreg", "-r", "-c", "IOUSBHostDevice", "-l", "-w0").Output()
	if err != nil {
		return nil, fmt.Errorf("ioreg : %w", err)
	}
	return Parse(strings.NewReader(string(out)))
}

var (
	nodeLine = regexp.MustCompile(`^([ |]*)\+-o .*<class ([A-Za-z0-9_]+)`)
	propLine = regexp.MustCompile(`^[ |]*"([^"]+)" = (.*)$`)
)

type node struct {
	class string
	props map[string]string
}

// Parse lit la sortie de `ioreg -r -c IOUSBHostDevice -l -w0`. Chaque
// IOCalloutDevice est rattaché à l'appareil USB (IOUSBHostDevice) le plus
// proche au-dessus de lui ; ioreg écrit les propriétés d'un nœud avant ses
// enfants, celles de l'appareil sont donc lues quand le port arrive.
func Parse(r io.Reader) ([]Port, error) {
	var stack []*node
	seen := map[string]Port{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if m := nodeLine.FindStringSubmatch(line); m != nil {
			depth := len(m[1]) / 2
			if depth > len(stack) {
				depth = len(stack)
			}
			stack = append(stack[:depth], &node{class: m[2], props: map[string]string{}})
			continue
		}
		m := propLine.FindStringSubmatch(line)
		if m == nil || len(stack) == 0 {
			continue
		}
		cur := stack[len(stack)-1]
		cur.props[m[1]] = m[2]
		if m[1] != "IOCalloutDevice" {
			continue
		}
		path := unquote(m[2])
		if dev := device(stack); dev != nil {
			seen[path] = Port{
				Path:    path,
				VID:     number(dev.props["idVendor"]),
				PID:     number(dev.props["idProduct"]),
				Product: unquote(dev.props["USB Product Name"]),
				Serial:  unquote(dev.props["USB Serial Number"]),
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("lecture de ioreg : %w", err)
	}
	ports := make([]Port, 0, len(seen))
	for _, p := range seen {
		ports = append(ports, p)
	}
	sort.Slice(ports, func(i, j int) bool { return ports[i].Path < ports[j].Path })
	return ports, nil
}

// device : l'appareil USB le plus proche en remontant la pile.
func device(stack []*node) *node {
	for i := len(stack) - 1; i >= 0; i-- {
		if stack[i].class == "IOUSBHostDevice" {
			return stack[i]
		}
	}
	return nil
}

func unquote(v string) string {
	if s, err := strconv.Unquote(v); err == nil {
		return s
	}
	return v
}

func number(v string) uint16 {
	n, err := strconv.ParseUint(strings.TrimSpace(v), 0, 16)
	if err != nil {
		return 0
	}
	return uint16(n)
}
