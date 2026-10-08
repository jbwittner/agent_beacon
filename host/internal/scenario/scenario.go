// Package scenario rejoue un scénario (scenarios/*.txt) vers la vraie carte,
// en temps réel. Le format est celui du simulateur (en-tête de
// firmware/src/sim/main_sim.cpp) :
//
//	{...}           message envoyé tel quel
//	// texte        commentaire
//	@wait <ms>      attend, en temps réel
//	@shot <nom>     pause pour regarder l'écran (pas de capture sur la carte)
//	@touch <x> <y>  ignoré : il faut toucher l'écran soi-même
//	@swipe <sens>   ignoré : il faut glisser sur l'écran soi-même
//	@quit           arrête le scénario
package scenario

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Player envoie les lignes d'un scénario sur un port. Send peut être appelé
// en même temps depuis une autre goroutine (battement du mode interactif).
type Player struct {
	Port      io.Writer
	Console   io.Writer           // ce qui est envoyé, et les commandes jouées
	ShotPause time.Duration       // pause sur chaque @shot
	Sleep     func(time.Duration) // time.Sleep, remplaçable dans les tests
	// Stop, s'il est fermé, arrête Play avant la ligne suivante (Ctrl-C :
	// les pauses s'interrompent, le reste du scénario ne doit pas partir).
	Stop <-chan struct{}
	mu   sync.Mutex
}

// Send envoie un message JSON tel quel, suivi d'un retour à la ligne.
func (p *Player) Send(message string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	fmt.Fprintf(p.Console, "> %s\n", message)
	_, err := io.WriteString(p.Port, message+"\n")
	return err
}

// RunLine exécute une ligne. Rend false sur @quit.
func (p *Player) RunLine(line string) (bool, error) {
	text := strings.TrimSpace(line)
	if text == "" || strings.HasPrefix(text, "//") {
		return true, nil
	}
	if !strings.HasPrefix(text, "@") {
		return true, p.Send(text)
	}

	command, argument, _ := strings.Cut(text, " ")
	switch command {
	case "@wait":
		ms, err := strconv.Atoi(strings.TrimSpace(argument))
		if err != nil || ms < 0 {
			fmt.Fprintf(p.Console, "# @wait invalide, ignoré : %s\n", text)
			return true, nil
		}
		p.Sleep(time.Duration(ms) * time.Millisecond)
	case "@shot":
		fmt.Fprintf(p.Console, "# --- regarder l'écran : %s (%s)\n", argument, p.ShotPause)
		p.Sleep(p.ShotPause)
	case "@touch":
		fmt.Fprintf(p.Console, "# @touch ignoré sur la carte : toucher l'écran soi-même (%s)\n", argument)
	case "@swipe":
		fmt.Fprintf(p.Console, "# @swipe ignoré sur la carte : glisser sur l'écran soi-même (%s)\n", argument)
	case "@quit":
		return false, nil
	default:
		fmt.Fprintf(p.Console, "# commande inconnue : %s\n", text)
	}
	return true, nil
}

// Play exécute les lignes de r jusqu'à la fin, @quit ou une erreur d'envoi.
func (p *Player) Play(r io.Reader) error {
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		select {
		case <-p.Stop:
			return nil
		default:
		}
		more, err := p.RunLine(scanner.Text())
		if err != nil || !more {
			return err
		}
	}
	return scanner.Err()
}
