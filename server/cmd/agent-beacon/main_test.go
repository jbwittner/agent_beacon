package main

import (
	"errors"
	"slices"
	"testing"

	"github.com/jbwittner/agent_beacon/server/internal/usb"
)

// fakeLinks : ce que linkPorts appelle.
type fakeLinks struct{ calls []string }

func (f *fakeLinks) Ports(ports []usb.Port) {
	f.calls = append(f.calls, "ports")
	for _, p := range ports {
		f.calls = append(f.calls, p.Path)
	}
}

func (f *fakeLinks) Reload() { f.calls = append(f.calls, "relire") }

// Relevé USB en erreur (ioreg illisible) ou pas encore fait : afficheurs.json
// seul est relu, jamais une liste vide qui fermerait les liaisons et
// oublierait un écran libéré pour être flashé.
func TestLinkPorts(t *testing.T) {
	port := usb.Port{Path: "/dev/cu.usbmodem101", VID: 0x303A, PID: 0x1001}
	var list []usb.Port
	var err error
	w := &usb.Watcher{List: func() ([]usb.Port, error) { return list, err }}
	links := &fakeLinks{}

	linkPorts(links, w) // aucun relevé encore
	list = []usb.Port{port}
	w.Refresh()
	linkPorts(links, w)
	list, err = nil, errors.New("ioreg : sortie illisible")
	w.Refresh()
	linkPorts(links, w)

	want := []string{"relire", "ports", port.Path, "relire"}
	if !slices.Equal(links.calls, want) {
		t.Errorf("appels %v, attendu %v", links.calls, want)
	}
}
