package web

import (
	"testing"

	"github.com/jbwittner/agent_beacon/server/internal/link"
	"github.com/jbwittner/agent_beacon/server/internal/usb"
)

// Un simulateur d'afficheur (pty) a sa ligne dans les ports : modèle
// « simulateur », pas de VID:PID, « Ne jamais ouvrir » proposé, jamais
// « Essayer ce port ».
func TestDisplaySimulatorPort(t *testing.T) {
	s, _, links, _ := displaySetup(t)
	const sim = "/dev/ttys042"
	links.status = append(links.status, link.Status{Port: sim, ID: "sim-console", Name: "console", State: link.StateLinked})
	ports, _, _ := s.USB.Ports()
	ports = append(ports, usb.Port{Path: sim, Product: "simulateur sim-console", Sim: "sim-console"})
	s.USB = &usb.Watcher{List: func() ([]usb.Port, error) { return ports, nil }}
	s.USB.Refresh()
	body := displaysPage(t, s)
	row := portRow(t, body, sim)
	wantIn(t, "port simulé", row, "<code>pty</code>", "simulateur sim-console", "simulateur", "relié", `"op":"exclure","port":"/dev/ttys042"`)
	wantNotIn(t, "port simulé", row, "Essayer ce port", "inconnu")
}
