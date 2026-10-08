// beacon-send : envoie des messages à la vraie carte par le port USB.
//
// Outil de test : il joue le rôle de l'ordinateur qui alimente le Beacon,
// avec les mêmes scénarios que le simulateur (scenarios/*.txt). Tout ce que
// la carte renvoie est affiché, préfixé par « < ».
//
//	beacon-send scenarios/parcours.txt   redémarre la carte, puis rejoue un scénario
//	beacon-send                          mode interactif : une ligne JSON tapée = un
//	                                     message ; battement automatique toutes les 10 s
//
// La carte est redémarrée avant (-reset, par défaut) : une démonstration ou un
// test part d'une carte vide, sans quotas, notifications ni fournisseur choisi
// laissés par beacon-host ou un scénario précédent.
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
	// bootSplash : écran de démarrage de la carte (nom et version, kSplashMs du
	// firmware) ; le scénario commence après, pour que rien ne soit caché.
	bootSplash = 4 * time.Second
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
	shotPause := flags.Duration("shot-pause", 2*time.Second, "pause sur chaque @shot")
	reset := flags.Bool("reset", true, "redémarrer la carte avant de commencer (état vide)")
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

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ready := make(chan struct{}, 1)
	go printBoardOutput(port, ready, &closing)
	if err := start(ctx, port, ready, *reset); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return nil // Ctrl-C pendant le démarrage
	}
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

// printBoardOutput affiche ce que la carte envoie, et signale chaque annonce
// « # pret » sur `ready` (une seule en attente suffit).
func printBoardOutput(port io.Reader, ready chan<- struct{}, closing *atomic.Bool) {
	scanner := bufio.NewScanner(port)
	for scanner.Scan() {
		text := strings.TrimRight(scanner.Text(), "\r")
		if text == "" {
			continue
		}
		fmt.Printf("< %s\n", text)
		if strings.HasPrefix(text, "# pret") {
			select {
			case ready <- struct{}{}:
			default:
			}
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

// start prépare la carte avant le premier message. Avec `reset`, elle est
// redémarrée (mémoire vide) et on attend son « # pret » puis la fin de son
// écran de démarrage. Sans, ou si le port ne le permet pas (simulateur), on
// attend un « # pret » au plus readyTimeout : une carte qui tournait déjà
// n'en envoie pas.
func start(ctx context.Context, port io.ReadWriteCloser, ready chan struct{}, reset bool) error {
	if reset {
		select {
		case <-ready: // annonce d'avant le redémarrage : ne compte pas
		default:
		}
		err := serialport.Reset(port)
		switch {
		case errors.Is(err, serialport.ErrNoReset):
			fmt.Println("# port sans lignes de contrôle (simulateur ?) : carte non redémarrée")
			reset = false
		case err != nil:
			return err
		default:
			fmt.Println("# carte redémarrée : plus rien de la session précédente")
		}
	}
	select {
	case <-ready:
		if reset {
			fmt.Printf("# écran de démarrage de la carte (%s)\n", bootSplash)
			sleeper(ctx)(bootSplash)
		}
	case <-time.After(readyTimeout):
		if reset {
			fmt.Printf("# pas de « # pret » en %s après le redémarrage : on continue\n", readyTimeout)
		} else {
			fmt.Printf("# pas de « # pret » en %s : on suppose la carte déjà prête\n", readyTimeout)
		}
	case <-ctx.Done():
	}
	return nil
}
