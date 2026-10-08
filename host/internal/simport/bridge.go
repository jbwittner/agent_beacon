// Package simport relie le simulateur à un port série virtuel, pour qu'un
// programme hôte (beacon-host) le voie comme une carte branchée en USB.
package simport

import (
	"bufio"
	"fmt"
	"io"
	"strings"
	"sync"
)

// Bridge fait circuler les lignes entre l'hôte et le simulateur passif :
//
//   - port → simulateur : ce que l'hôte écrit, ligne par ligne ;
//   - simulateur → console : tout ce qu'il affiche (y compris l'écho « > ») ;
//   - simulateur → port : ses logs seulement (lignes « # »), comme la carte ;
//   - commandes → simulateur : lignes tapées dans la console (@shot, @quit).
//
// Rend quand la sortie du simulateur se termine (fenêtre fermée, @quit).
func Bridge(port io.ReadWriter, simIn io.Writer, simOut io.Reader, commands io.Reader, console io.Writer) error {
	// Deux sources écrivent vers le simulateur : une ligne à la fois, pour
	// qu'une commande ne s'intercale jamais au milieu d'un message.
	var mu sync.Mutex
	toSim := func(line string) {
		mu.Lock()
		defer mu.Unlock()
		io.WriteString(simIn, line+"\n")
	}
	go forwardLines(port, toSim)
	if commands != nil {
		go forwardLines(commands, toSim)
	}

	scanner := bufio.NewScanner(simOut)
	for scanner.Scan() {
		line := scanner.Text()
		fmt.Fprintln(console, line)
		if strings.HasPrefix(line, "#") {
			if _, err := io.WriteString(port, line+"\n"); err != nil {
				return fmt.Errorf("écriture sur le port : %w", err)
			}
		}
	}
	return scanner.Err()
}

func forwardLines(r io.Reader, send func(string)) {
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		send(strings.TrimRight(scanner.Text(), "\r"))
	}
}
