// beacon-send : envoie des messages à la vraie carte par le port USB.
//
// Outil de test : il joue le rôle de l'ordinateur qui alimente le Beacon,
// avec les mêmes scénarios que le simulateur (scenarios/*.txt). Tout ce que
// la carte renvoie est affiché, préfixé par « < ».
//
//	beacon-send scenarios/parcours.txt   rejoue un scénario
//	beacon-send                          mode interactif : une ligne JSON tapée = un
//	                                     message ; battement automatique toutes les 10 s
//
// Format des scénarios : package scenario.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/scenario"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/serialport"
)

const (
	heartbeat    = 10 * time.Second // comme beacon-host : la carte coupe après 30 s
	readyTimeout = 4 * time.Second  // démarrage complet de la carte : ~1 s
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "beacon-send :", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	flags := flag.NewFlagSet("beacon-send", flag.ContinueOnError)
	flags.Usage = func() {
		fmt.Fprint(flags.Output(), "Usage : beacon-send [options] [scénario]\n\n"+
			"Sans scénario : mode interactif (une ligne JSON ou @commande par message, Ctrl-D pour quitter).\n\nOptions :\n")
		flags.PrintDefaults()
	}
	portPath := flags.String("port", "", "port série de la carte (détecté si absent)")
	shotPause := flags.Duration("shot-pause", 4*time.Second, "pause sur chaque @shot")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() > 1 {
		return fmt.Errorf("un seul scénario à la fois")
	}

	var input io.Reader = os.Stdin
	interactive := flags.NArg() == 0
	if !interactive {
		file, err := os.Open(flags.Arg(0))
		if err != nil {
			return err
		}
		defer file.Close()
		input = file
	}

	path := *portPath
	if path == "" {
		found, others, err := serialport.Detect()
		if err != nil {
			return fmt.Errorf("%w ; brancher la carte ou passer -port", err)
		}
		if len(others) > 0 {
			fmt.Printf("# plusieurs cartes, on prend %s ; ignorées : %s\n", found, strings.Join(others, ", "))
		}
		path = found
	}
	port, err := serialport.Open(path)
	if err != nil {
		return err
	}
	var closing atomic.Bool // fermeture voulue : ne pas croire à un débranchement
	defer func() {
		closing.Store(true)
		port.Close()
	}()
	fmt.Printf("# connecté à %s\n", path)

	ready := make(chan struct{})
	go printBoardOutput(port, ready, &closing)
	// Ouvrir le port redémarre la carte : ce qui serait envoyé pendant son
	// démarrage serait perdu. Si elle ne redémarre pas (elle tournait déjà),
	// le délai expire et on continue.
	select {
	case <-ready:
	case <-time.After(readyTimeout):
		fmt.Printf("# pas de « # pret » en %s : on suppose la carte déjà prête\n", readyTimeout)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	player := &scenario.Player{Port: port, Console: os.Stdout, ShotPause: *shotPause,
		Sleep: sleeper(ctx), Stop: ctx.Done()}

	done := make(chan error, 1)
	if interactive {
		fmt.Println("# mode interactif : une ligne JSON ou @commande par message, Ctrl-D pour quitter")
		go keepAlive(ctx, player)
	}
	go func() { done <- player.Play(input) }()

	select {
	case err = <-done:
	case <-ctx.Done():
	}
	if !interactive && err == nil {
		time.Sleep(500 * time.Millisecond) // laisse arriver les dernières réponses
	}
	return err
}

// printBoardOutput affiche ce que la carte envoie, et ferme `ready` à sa
// première annonce « # pret ».
func printBoardOutput(port io.Reader, ready chan<- struct{}, closing *atomic.Bool) {
	announced := false
	scanner := bufio.NewScanner(port)
	for scanner.Scan() {
		text := strings.TrimRight(scanner.Text(), "\r")
		if text == "" {
			continue
		}
		fmt.Printf("< %s\n", text)
		if !announced && strings.HasPrefix(text, "# pret") {
			announced = true
			close(ready)
		}
	}
	if !closing.Load() {
		fmt.Println("< (port fermé : carte débranchée ?)")
	}
}

func keepAlive(ctx context.Context, player *scenario.Player) {
	ticker := time.NewTicker(heartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if player.Send("{}") != nil {
				return
			}
		}
	}
}

// sleeper attend comme time.Sleep, mais s'interrompt sur Ctrl-C.
func sleeper(ctx context.Context) func(time.Duration) {
	return func(d time.Duration) {
		select {
		case <-ctx.Done():
		case <-time.After(d):
		}
	}
}
