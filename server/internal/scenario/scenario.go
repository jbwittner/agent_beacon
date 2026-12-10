// Package scenario rejoue un scénario vers un afficheur (carte branchée ou
// simulateur), en jouant le rôle du serveur : pour voir chaque état d'un
// écran sans attendre que de vraies sessions le produisent, et préparer les
// captures de la documentation.
//
// Comme le serveur, le joueur n'écrit rien avant un hello valide de
// l'afficheur ; il numérote lui-même les instantanés (seq 1, 2, …, le seq du
// fichier est remplacé), renvoie le dernier toutes les 10 s pendant les
// attentes (battement : l'écran ne se croit pas déconnecté) et repart à 1 si
// l'écran se présente de nouveau. Ce que l'écran envoie (décisions,
// acquittements) est affiché ; rien n'est décidé.
//
// Format d'un scénario (displays/scenarios/*.txt), une commande par ligne :
//
//	{...}         message du serveur sur une ligne (snapshot, result, error…),
//	              envoyé tel quel (seq des snapshot remplacé) ; après un error,
//	              plus rien n'est envoyé (ni battement, ni instantané au hello
//	              suivant) jusqu'au snapshot suivant du scénario
//	// texte      commentaire ; ligne vide ignorée
//	@wait <ms>    attente
//	@shot <nom>   moment d'une capture ; ici une pause (Player.Pause) pour
//	              regarder l'écran (les simulateurs graphiques rejouent
//	              eux-mêmes le scénario pour écrire le PNG : -captures)
//	@touch <x> <y> appui bref à cette position (pixels de l'écran) ; ici
//	              une pause (Player.Pause) : le toucher se fait à la main
//	@drag <x> <y> <x2> <y2> glissement du doigt de (x, y) à (x2, y2) ; ici aussi
//	              une pause : le geste se fait à la main
//	              (les simulateurs graphiques le rejouent : -captures)
//	@silence      le serveur se tait : ni battement, ni instantané au hello
//	              suivant, jusqu'au prochain message du scénario (l'écran se
//	              dit Déconnecté après 30 s)
//	@quit         fin du scénario (sinon le joueur continue le battement
//	              jusqu'à Ctrl-C)
package scenario

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/protocol"
)

// Kind : sorte d'étape.
type Kind int

const (
	Send    Kind = iota // envoyer Message
	Wait                // attendre Duration
	Shot                // capture : Name
	Touch               // toucher l'écran en X, Y
	Drag                // glisser le doigt de X, Y à X2, Y2
	Quit                // fin
	Silence             // le serveur se tait jusqu'au prochain message
)

// Step : une commande du scénario.
type Step struct {
	Line     int // numéro de ligne dans le fichier
	Kind     Kind
	Message  []byte // Send : JSON compact, sans saut de ligne
	Type     string // Send : type du message
	Duration time.Duration
	Name     string
	X, Y     int // Touch, Drag : position (départ) en pixels de l'écran
	X2, Y2   int // Drag : arrivée
}

// Parse lit un scénario. Erreur (avec le numéro de ligne) : JSON invalide,
// message sans type, commande inconnue, durée illisible.
func Parse(r io.Reader) ([]Step, error) {
	var steps []Step
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	n := 0
	for sc.Scan() {
		n++
		text := strings.TrimSpace(sc.Text())
		switch {
		case text == "" || strings.HasPrefix(text, "//"):
			continue
		case strings.HasPrefix(text, "{"):
			var head struct {
				Type string `json:"type"`
			}
			if err := json.Unmarshal([]byte(text), &head); err != nil {
				return nil, fmt.Errorf("ligne %d : JSON invalide : %v", n, err)
			}
			if head.Type == "" {
				return nil, fmt.Errorf("ligne %d : message sans type", n)
			}
			var buf bytes.Buffer
			if err := json.Compact(&buf, []byte(text)); err != nil {
				return nil, fmt.Errorf("ligne %d : %v", n, err)
			}
			steps = append(steps, Step{Line: n, Kind: Send, Message: buf.Bytes(), Type: head.Type})
		case strings.HasPrefix(text, "@"):
			cmd, arg, _ := strings.Cut(text, " ")
			arg = strings.TrimSpace(arg)
			switch cmd {
			case "@wait":
				ms, err := strconv.Atoi(arg)
				if err != nil || ms < 0 {
					return nil, fmt.Errorf("ligne %d : @wait attend des millisecondes : %q", n, arg)
				}
				steps = append(steps, Step{Line: n, Kind: Wait, Duration: time.Duration(ms) * time.Millisecond})
			case "@shot":
				if arg == "" {
					return nil, fmt.Errorf("ligne %d : @shot attend un nom", n)
				}
				steps = append(steps, Step{Line: n, Kind: Shot, Name: arg})
			case "@touch":
				x, y, ok := touchArgs(arg)
				if !ok {
					return nil, fmt.Errorf("ligne %d : @touch attend deux coordonnées : %q", n, arg)
				}
				steps = append(steps, Step{Line: n, Kind: Touch, X: x, Y: y})
			case "@drag":
				c, ok := coordArgs(arg, 4)
				if !ok {
					return nil, fmt.Errorf("ligne %d : @drag attend quatre coordonnées : %q", n, arg)
				}
				steps = append(steps, Step{Line: n, Kind: Drag, X: c[0], Y: c[1], X2: c[2], Y2: c[3]})
			case "@quit":
				steps = append(steps, Step{Line: n, Kind: Quit})
			case "@silence":
				steps = append(steps, Step{Line: n, Kind: Silence})
			default:
				return nil, fmt.Errorf("ligne %d : commande inconnue %s (@wait, @shot, @touch, @drag, @silence, @quit)", n, cmd)
			}
		default:
			return nil, fmt.Errorf("ligne %d : ni message JSON, ni commande @, ni commentaire //", n)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return steps, nil
}

// HelloTimeout : sans hello valide dans ce délai, le joueur abandonne (comme
// le serveur ferme un port sans hello).
const HelloTimeout = 45 * time.Second

// Player joue un scénario sur un port.
type Player struct {
	Port io.ReadWriter
	Out  io.Writer // ce qui est envoyé, reçu et joué
	// Pause : durée d'un @shot ; zéro : aucune.
	Pause time.Duration
	// Heartbeat : battement ; zéro : protocol.Heartbeat. HelloWait : zéro :
	// HelloTimeout. Réglables pour les tests.
	Heartbeat time.Duration
	HelloWait time.Duration

	lines   chan []byte
	errc    chan error
	seq     uint64
	last    map[string]json.RawMessage // dernier instantané envoyé ; nil : aucun
	hello   protocol.Hello
	pings   int
	helloed bool
}

// Run attend le hello de l'afficheur puis joue steps ; après la dernière
// étape (sans @quit), continue le battement jusqu'à ctx. Rend nil à la fin
// du scénario (@quit) ou à l'annulation de ctx.
func (p *Player) Run(ctx context.Context, steps []Step) error {
	p.lines, p.errc = make(chan []byte, 16), make(chan error, 1)
	go p.read()
	wait := p.HelloWait
	if wait <= 0 {
		wait = HelloTimeout
	}
	p.printf("# attente du hello de l'afficheur (%s au plus ; rien n'est écrit avant)\n", wait)
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	for !p.helloed {
		select {
		case <-ctx.Done():
			return nil
		case <-deadline.C:
			return fmt.Errorf("aucun hello en %s", wait)
		case err := <-p.errc:
			return fmt.Errorf("lecture du port : %w", err)
		case line := <-p.lines:
			if err := p.receive(line); err != nil {
				return err
			}
		}
	}
	for _, s := range steps {
		switch s.Kind {
		case Send:
			if err := p.send(s); err != nil {
				return err
			}
		case Wait:
			if done, err := p.idle(ctx, s.Duration); done || err != nil {
				return err
			}
		case Shot:
			p.printf("# capture « %s » (ligne %d)\n", s.Name, s.Line)
			if done, err := p.idle(ctx, p.Pause); done || err != nil {
				return err
			}
		case Touch:
			p.printf("# toucher (%d, %d) : à faire à la main (ligne %d)\n", s.X, s.Y, s.Line)
			if done, err := p.idle(ctx, p.Pause); done || err != nil {
				return err
			}
		case Drag:
			p.printf("# glisser de (%d, %d) à (%d, %d) : à faire à la main (ligne %d)\n", s.X, s.Y, s.X2, s.Y2, s.Line)
			if done, err := p.idle(ctx, p.Pause); done || err != nil {
				return err
			}
		case Silence:
			// Comme après un error : plus de battement ni d'instantané au
			// prochain hello, jusqu'au prochain message du scénario.
			p.last = nil
			p.printf("# silence du serveur (ligne %d) : l'écran se dira Déconnecté après 30 s\n", s.Line)
		case Quit:
			p.printf("# fin du scénario (@quit, ligne %d)\n", s.Line)
			return nil
		}
	}
	p.printf("# fin du scénario : battement jusqu'à Ctrl-C\n")
	_, err := p.idle(ctx, -1)
	return err
}

func (p *Player) printf(format string, args ...any) {
	if p.Out != nil {
		fmt.Fprintf(p.Out, format, args...)
	}
}

// read : lignes du port, jusqu'à une erreur de lecture.
func (p *Player) read() {
	r := bufio.NewReader(p.Port)
	for {
		line, err := r.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			p.lines <- bytes.TrimRight(line, "\r\n")
		}
		if err != nil {
			p.errc <- err
			return
		}
	}
}

// receive : une ligne de l'afficheur. Un hello (re)lance la liaison : seq
// repart à 1 et le dernier instantané est renvoyé.
func (p *Player) receive(line []byte) error {
	msg, err := protocol.Decode(line)
	if err != nil {
		p.printf("# %s\n", line) // journal de démarrage de la carte, ligne illisible
		return nil
	}
	switch m := msg.(type) {
	case protocol.Hello:
		p.printf("< hello %s (%s, firmware %s, %d octets au plus)\n", m.ID, m.Model, m.Firmware, m.Limit())
		p.hello, p.helloed, p.seq = m, true, 0
		if p.last != nil {
			return p.write(p.last)
		}
	case protocol.Decision:
		p.printf("< décision %s sur %s (rien n'est décidé : scénario)\n", m.Answer, m.RequestID)
	case protocol.Dismiss:
		p.printf("< acquittement de %s\n", m.NotificationID)
	case protocol.Ping:
		p.pings++
	default:
		p.printf("< %s\n", line)
	}
	return nil
}

// send : une étape Send ; un instantané prend le seq suivant et devient le
// dernier (battement). Son sound ne part qu'une fois : renvoyé (battement,
// nouvel hello), il est vide, comme le serveur qui ne fait sonner une
// notification qu'à son apparition — sinon l'écran sonnerait toutes les
// 10 s.
func (p *Player) send(s Step) error {
	if s.Type != "snapshot" {
		p.printf("> %s (ligne %d)\n", s.Type, s.Line)
		if s.Type == "error" {
			// Poignée de main refusée : comme le serveur, plus rien ensuite
			// (ni battement, ni instantané au prochain hello).
			p.last = nil
		}
		return p.writeLine(s.Message)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(s.Message, &m); err != nil {
		return fmt.Errorf("ligne %d : %w", s.Line, err)
	}
	p.last = m
	p.printf("> instantané (ligne %d)\n", s.Line)
	err := p.write(m)
	if _, ok := m["sound"]; ok {
		m["sound"] = json.RawMessage(`""`)
	}
	return err
}

// write : l'instantané m avec le seq suivant.
func (p *Player) write(m map[string]json.RawMessage) error {
	p.seq++
	m["seq"] = json.RawMessage(strconv.FormatUint(p.seq, 10))
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if limit := p.hello.Limit(); len(b)+1 > limit {
		p.printf("# instantané de %d octets : plus que les %d de l'écran, il l'ignorera\n", len(b)+1, limit)
	}
	return p.writeLine(b)
}

func (p *Player) writeLine(b []byte) error {
	if _, err := p.Port.Write(append(b, '\n')); err != nil {
		return fmt.Errorf("écriture sur le port : %w", err)
	}
	return nil
}

// idle attend d sans cesser de lire l'afficheur ni de battre ; d < 0 :
// jusqu'à ctx. done : ctx annulé.
func (p *Player) idle(ctx context.Context, d time.Duration) (done bool, err error) {
	beat := p.Heartbeat
	if beat <= 0 {
		beat = protocol.Heartbeat
	}
	ticker := time.NewTicker(beat)
	defer ticker.Stop()
	var end <-chan time.Time
	if d >= 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		end = t.C
	}
	for {
		select {
		case <-ctx.Done():
			return true, nil
		case <-end:
			return false, nil
		case <-ticker.C:
			if p.last != nil {
				if err := p.write(p.last); err != nil {
					return false, err
				}
			}
		case line := <-p.lines:
			if err := p.receive(line); err != nil {
				return false, err
			}
		case err := <-p.errc:
			if errors.Is(err, io.EOF) {
				return false, errors.New("port fermé par l'afficheur")
			}
			return false, fmt.Errorf("lecture du port : %w", err)
		}
	}
}

// touchArgs : « x y », deux entiers positifs ou nuls.
func touchArgs(arg string) (x, y int, ok bool) {
	c, ok := coordArgs(arg, 2)
	if !ok {
		return 0, 0, false
	}
	return c[0], c[1], true
}

// coordArgs : exactement n entiers positifs ou nuls.
func coordArgs(arg string, n int) ([]int, bool) {
	parts := strings.Fields(arg)
	if len(parts) != n {
		return nil, false
	}
	out := make([]int, n)
	for i, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil || v < 0 {
			return nil, false
		}
		out[i] = v
	}
	return out, true
}
