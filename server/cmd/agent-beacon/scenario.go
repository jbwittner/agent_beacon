package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/paths"
	"github.com/jbwittner/agent_beacon/server/internal/scenario"
	"github.com/jbwittner/agent_beacon/server/internal/serial"
	"github.com/jbwittner/agent_beacon/server/internal/sims"
)

// scenarioCmd : rejoue un scénario vers un afficheur (carte par -port, ou
// simulateur par -sim, ou le seul simulateur qui tourne), à la place du
// serveur. Ne touche pas au serveur : s'il tient le port, l'ouverture échoue
// après busyRetry (libérer l'écran dans l'onglet Afficheurs, ou « agent-beacon
// afficheur liberer <port> » juste avant).
func scenarioCmd(args []string) error {
	fs := flag.NewFlagSet("scenario", flag.ContinueOnError)
	port := fs.String("port", "", "port série de la carte (/dev/cu.…)")
	sim := fs.String("sim", "", "nom du simulateur (défaut : le seul qui tourne)")
	pause := fs.Duration("pause", 3*time.Second, "pause sur chaque @shot")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage : agent-beacon scenario [-port /dev/cu.… | -sim nom] [-pause 3s] fichier")
	}
	f, err := os.Open(fs.Arg(0))
	if err != nil {
		return err
	}
	steps, err := scenario.Parse(f)
	f.Close()
	if err != nil {
		return fmt.Errorf("%s : %w", fs.Arg(0), err)
	}
	path, open, err := scenarioPort(*port, *sim)
	if err != nil {
		return err
	}
	p, err := openBusy(open, path, busyRetry, 250*time.Millisecond)
	if errors.Is(err, serial.ErrBusy) {
		return fmt.Errorf("%w : le serveur le tient peut-être (Libérer l'écran dans l'onglet Afficheurs, ou arrêter le serveur)", err)
	}
	if err != nil {
		return err
	}
	defer p.Close()
	fmt.Printf("# %s sur %s\n", fs.Arg(0), path)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return (&scenario.Player{Port: p, Out: os.Stdout, Pause: *pause}).Run(ctx, steps)
}

// busyRetry : combien de temps réessayer un port occupé. Juste après
// « agent-beacon afficheur liberer », le serveur ferme encore le port (il
// vide la sortie jusqu'à 2 s avant de le lâcher) : le scénario lancé aussitôt
// le trouverait occupé.
const busyRetry = 5 * time.Second

// openBusy : ouvre path ; tant que le port est occupé, réessaie toutes les
// every pendant within, puis rend ErrBusy.
func openBusy(open func(string) (serial.Port, error), path string, within, every time.Duration) (serial.Port, error) {
	deadline := time.Now().Add(within)
	for {
		p, err := open(path)
		if !errors.Is(err, serial.ErrBusy) || !time.Now().Before(deadline) {
			return p, err
		}
		time.Sleep(every)
	}
}

// scenarioPort : le port à ouvrir et comment l'ouvrir.
func scenarioPort(port, sim string) (string, func(string) (serial.Port, error), error) {
	if port != "" && sim != "" {
		return "", nil, errors.New("-port ou -sim, pas les deux")
	}
	if port != "" {
		return port, serial.Open, nil
	}
	cache, err := paths.CacheDir()
	if err != nil {
		return "", nil, err
	}
	list, err := sims.List(sims.Dir(cache))
	if err != nil {
		return "", nil, err
	}
	var names []string
	for _, s := range list {
		if s.Sim == sim {
			return s.Path, openSim(s.SimFile), nil
		}
		names = append(names, s.Sim)
	}
	switch {
	case sim != "":
		return "", nil, fmt.Errorf("simulateur %q introuvable (en marche : %s)", sim, orNone(names))
	case len(list) == 1:
		return list[0].Path, openSim(list[0].SimFile), nil
	case len(list) == 0:
		return "", nil, errors.New("aucun simulateur en marche (./dev.sh sim) ; pour une carte : -port /dev/cu.…")
	}
	return "", nil, fmt.Errorf("plusieurs simulateurs en marche (%s) : choisir avec -sim", orNone(names))
}

func orNone(names []string) string {
	if len(names) == 0 {
		return "aucun"
	}
	return strings.Join(names, ", ")
}

// openSim : ouvre le pty d'un simulateur en revérifiant, une fois ouvert et
// avant de le régler, que son simulateur le déclare toujours (sims.Alive).
func openSim(file string) func(string) (serial.Port, error) {
	return func(path string) (serial.Port, error) {
		return serial.OpenPTY(path, func() error { return sims.Alive(file, path) })
	}
}
