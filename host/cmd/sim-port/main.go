// sim-port : fait passer le simulateur pour une carte branchée en USB.
//
// Crée un port série virtuel (pseudo-terminal) et le relie au simulateur en
// mode passif : ce que l'hôte écrit sur le port arrive sur l'entrée du
// simulateur, et les logs du simulateur (lignes « # … ») reviennent sur le
// port, comme ceux de la vraie carte. Sert à essayer beacon-host de bout en
// bout sans la carte.
//
//	sim-port -sim .pio/build/sim/program
//	# affiche le chemin du port, par exemple /dev/ttys004 ; puis, ailleurs :
//	beacon-host -test-api -port /dev/ttys004
//
// Les lignes tapées dans ce terminal vont aussi au simulateur : utile pour
// « @shot fichier.bmp » (capture) ou « @quit ». Ctrl-C arrête tout.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"github.com/creack/pty"
	"golang.org/x/term"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/simport"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "sim-port :", err)
		os.Exit(1)
	}
}

func run() error {
	simPath := flag.String("sim", ".pio/build/sim/program", "simulateur compilé (./dev.sh sim-port le compile)")
	flag.Parse()

	// `tty` est le côté que l'hôte ouvre. Il reste ouvert ici pour que le
	// port survive aux déconnexions de l'hôte (sinon le côté maître reçoit
	// une erreur dès que l'hôte ferme le port).
	ptmx, tty, err := pty.Open()
	if err != nil {
		return fmt.Errorf("création du port virtuel : %w", err)
	}
	defer ptmx.Close()
	defer tty.Close()
	// Mode brut : pas d'écho ni de conversion de fins de ligne, comme un
	// vrai port USB.
	if _, err := term.MakeRaw(int(tty.Fd())); err != nil {
		return fmt.Errorf("mode brut du port virtuel : %w", err)
	}

	sim := exec.Command(*simPath, "--passif")
	simIn, err := sim.StdinPipe()
	if err != nil {
		return err
	}
	simOut, err := sim.StdoutPipe()
	if err != nil {
		return err
	}
	sim.Stderr = os.Stderr
	if err := sim.Start(); err != nil {
		return fmt.Errorf("lancement du simulateur : %w", err)
	}
	fmt.Printf("# port du simulateur : %s\n", tty.Name())
	fmt.Printf("#   ./dev.sh host -test-api -port %s\n", tty.Name())

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		sim.Process.Signal(syscall.SIGTERM) // Ctrl-C : la sortie du simulateur se ferme, Bridge rend
	}()

	bridgeErr := simport.Bridge(ptmx, simIn, simOut, os.Stdin, os.Stdout)
	sim.Wait()
	return bridgeErr
}
