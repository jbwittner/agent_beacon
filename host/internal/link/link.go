// Package link tient la liaison avec le Beacon : ouverture du port, attente
// du démarrage de la carte, émission régulière et reprise après coupure.
//
// Le contenu des lignes ne le concerne pas : il le demande à un Feed.
package link

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"strings"
	"sync"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/protocol"
)

// Endpoint est une liaison ouverte.
type Endpoint struct {
	Port io.ReadWriteCloser
	Name string
	// Serial : vrai port série vers une carte. Faux pour la sortie standard
	// (simulateur branché par un pipe) : pas d'attente de « # pret » et pas
	// de reprise, la fin du pipe arrête le programme.
	Serial bool
}

// Opener ouvre la liaison ; appelé à nouveau après chaque coupure.
type Opener func() (Endpoint, error)

// Feed fournit les lignes à émettre.
type Feed interface {
	// Refresh relit la source ; vrai si l'instantané a changé et doit
	// partir sans attendre le prochain battement.
	Refresh(now time.Time) bool
	// Lines rend les lignes à émettre maintenant (une par fournisseur), sans
	// retour à la ligne.
	Lines(now time.Time) []string
}

// Config règle les délais. Les valeurs nulles prennent celles de Defaults.
type Config struct {
	Heartbeat    time.Duration // émission au moins aussi fréquente (Beacon : perte après 30 s)
	Poll         time.Duration // fréquence de relecture de la source
	ReadyTimeout time.Duration // attente de « # pret » après ouverture
	RetryDelay   time.Duration // pause avant de rouvrir après échec ou coupure
	WriteTimeout time.Duration // écriture d'une ligne au plus ; au-delà, la carte est tenue pour figée
	Verbose      bool          // journalise aussi chaque ligne envoyée et chaque « # ok »
	Log          *log.Logger
	Now          func() time.Time
	Monitor      *Monitor // facultatif : état consultable de la liaison
	// Firmware : empreinte du firmware compilé avec ce programme (8
	// caractères, comme dans « # pret ») ; vide : inconnue, pas de
	// comparaison.
	Firmware string
}

// Ready : ce que la carte annonce au démarrage,
// « # pret (protocole 5, firmware 1a2b3c4d) ».
type Ready struct {
	Protocol int    // 0 : non annoncé
	Firmware string // empreinte de l'ELF ; vide : non annoncée (simulateur)
}

// ParseReady lit une annonce « # pret » ; faux pour toute autre ligne.
func ParseReady(line string) (Ready, bool) {
	rest, ok := strings.CutPrefix(line, "# pret")
	if !ok {
		return Ready{}, false
	}
	var r Ready
	rest = strings.Trim(strings.TrimSpace(rest), "()")
	for part := range strings.SplitSeq(rest, ",") {
		key, value, _ := strings.Cut(strings.TrimSpace(part), " ")
		switch key {
		case "protocole":
			fmt.Sscan(value, &r.Protocol)
		case "firmware":
			r.Firmware = strings.TrimSpace(value)
		}
	}
	return r, true
}

// Status est l'état de la liaison à un instant donné.
type Status struct {
	Connected  bool      `json:"connected"`
	Port       string    `json:"port,omitempty"`
	Board      string    `json:"board,omitempty"`     // dernière annonce « # pret » de la carte
	LastLine   string    `json:"last_line,omitempty"` // dernière ligne envoyée
	LastSentAt time.Time `json:"last_sent_at,omitzero"`
	Acks       int       `json:"acks"`               // « # ok » reçus depuis l'ouverture du port
	LastLog    string    `json:"last_log,omitempty"` // dernier autre log de la carte
}

// Monitor tient l'état de la liaison, lisible depuis une autre goroutine
// (l'API de test).
type Monitor struct {
	mu     sync.Mutex
	status Status
}

// Status rend une copie de l'état courant.
func (m *Monitor) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}

func (m *Monitor) update(change func(*Status)) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	change(&m.status)
}

// Defaults : émission toutes les 10 s comme demandé par le protocole ;
// la carte met environ 1 s à démarrer après l'ouverture du port.
var Defaults = Config{
	Heartbeat:    10 * time.Second,
	Poll:         time.Second,
	ReadyTimeout: 4 * time.Second,
	RetryDelay:   2 * time.Second,
	WriteTimeout: 5 * time.Second,
}

func (c Config) withDefaults() Config {
	if c.Heartbeat <= 0 {
		c.Heartbeat = Defaults.Heartbeat
	}
	if c.Poll <= 0 {
		c.Poll = Defaults.Poll
	}
	if c.ReadyTimeout <= 0 {
		c.ReadyTimeout = Defaults.ReadyTimeout
	}
	if c.RetryDelay <= 0 {
		c.RetryDelay = Defaults.RetryDelay
	}
	if c.WriteTimeout <= 0 {
		c.WriteTimeout = Defaults.WriteTimeout
	}
	if c.Log == nil {
		c.Log = log.Default()
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	return c
}

// Run maintient la liaison jusqu'à l'annulation de ctx : ouvre, émet,
// rouvre après une coupure. Ne rend une erreur que si la liaison n'est pas
// un port série (sortie standard fermée).
func Run(ctx context.Context, cfg Config, open Opener, feed Feed) error {
	cfg = cfg.withDefaults()
	lastOpenErr := ""
	for ctx.Err() == nil {
		ep, err := open()
		if err != nil {
			// Une carte débranchée échoue toutes les 2 s : on ne le dit qu'une fois.
			if err.Error() != lastOpenErr {
				cfg.Log.Printf("en attente du Beacon : %v", err)
				lastOpenErr = err.Error()
			}
			idle(ctx, cfg, feed)
			continue
		}
		lastOpenErr = ""
		cfg.Log.Printf("liaison ouverte : %s", ep.Name)
		cfg.Monitor.update(func(s *Status) { *s = Status{Connected: true, Port: ep.Name} })

		err = (&session{cfg: cfg, ep: ep, feed: feed}).run(ctx)
		if closeErr := closePort(ep.Port, cfg.WriteTimeout); closeErr != nil {
			cfg.Log.Printf("%s : %v", ep.Name, closeErr)
		}
		cfg.Monitor.update(func(s *Status) { s.Connected = false })
		if ctx.Err() != nil {
			break
		}
		if !ep.Serial {
			return err
		}
		cfg.Log.Printf("liaison coupée (%v) : nouvelle tentative dans %s", err, cfg.RetryDelay)
		idle(ctx, cfg, feed)
	}
	return nil
}

// outputFlusher : port dont la file de sortie peut être vidée (port série).
type outputFlusher interface {
	ResetOutputBuffer() error
}

// closePort ferme le port sans retenir la liaison plus de `timeout`. Sous
// macOS, fermer un port attend la fin de l'écriture en cours, qui ne vient
// jamais quand la carte ne lit plus (carte figée, write abandonné) : la file
// de sortie est d'abord vidée, ce qui laisse l'écriture finir et la
// fermeture passer aussitôt. Si elle bloquait quand même, elle est
// abandonnée : la liaison et l'arrêt du programme continuent.
func closePort(port io.Closer, timeout time.Duration) error {
	if f, ok := port.(outputFlusher); ok {
		f.ResetOutputBuffer() // port débranché : erreur sans conséquence
	}
	done := make(chan struct{})
	go func() {
		port.Close()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-time.After(timeout):
		return fmt.Errorf("fermeture du port bloquée depuis %s, abandonnée", timeout)
	}
}

type session struct {
	cfg      Config
	ep       Endpoint
	feed     Feed
	lastSent time.Time
}

func (s *session) run(ctx context.Context) error {
	lines := make(chan string)
	readErr := make(chan error, 1)
	done := make(chan struct{})
	defer close(done) // libère le lecteur, débloqué par la fermeture du port
	go readLines(s.ep.Port, lines, readErr, done)

	if s.ep.Serial {
		// Une carte qui vient de démarrer (branchée, bouton) perdrait ce
		// qui arrive avant son « # pret ». Ouvrir le port ne la redémarre
		// pas : déjà en marche, elle ne l'annonce pas, et on émet après le
		// délai.
		if err := s.waitReady(ctx, lines, readErr); err != nil {
			return err
		}
	}

	s.feed.Refresh(s.cfg.Now())
	if err := s.send(ctx); err != nil {
		return err
	}

	poll := time.NewTicker(s.cfg.Poll)
	defer poll.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-readErr:
			return err
		case line := <-lines:
			if s.handle(line) {
				// La carte a redémarré (bouton reset, rebranchement) : elle a
				// tout oublié, on lui renvoie l'état courant sans attendre.
				if err := s.send(ctx); err != nil {
					return err
				}
			}
		case <-poll.C:
			now := s.cfg.Now()
			changed := s.feed.Refresh(now)
			if changed || now.Sub(s.lastSent) >= s.cfg.Heartbeat {
				if err := s.send(ctx); err != nil {
					return err
				}
			}
		}
	}
}

func (s *session) waitReady(ctx context.Context, lines <-chan string, readErr <-chan error) error {
	timeout := time.NewTimer(s.cfg.ReadyTimeout)
	defer timeout.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-readErr:
			return err
		case line := <-lines:
			if s.handle(line) {
				return nil
			}
		case <-timeout.C:
			s.cfg.Log.Printf("pas de « # pret » après %s : émission quand même", s.cfg.ReadyTimeout)
			return nil
		}
	}
}

func (s *session) send(ctx context.Context) error {
	now := s.cfg.Now()
	for _, line := range s.feed.Lines(now) {
		if err := s.write(ctx, line+"\n"); err != nil {
			return err
		}
		s.cfg.Monitor.update(func(st *Status) { st.LastLine, st.LastSentAt = line, now })
		if s.cfg.Verbose {
			s.cfg.Log.Printf("> %s", line)
		}
	}
	s.lastSent = now
	return nil
}

// write écrit `data` sur le port en WriteTimeout au plus. L'écriture sur un
// port série bloque sans délai : une carte figée encore branchée (tampon USB
// plein) retiendrait la liaison pour toujours, arrêt du programme compris.
// Au-delà du délai, la session s'arrête et le port est rouvert ; l'écriture
// en cours est abandonnée à la fermeture du port.
func (s *session) write(ctx context.Context, data string) error {
	done := make(chan error, 1)
	go func() {
		n, err := io.WriteString(s.ep.Port, data)
		if err == nil && n < len(data) {
			err = io.ErrShortWrite
		}
		done <- err
	}()
	timeout := time.NewTimer(s.cfg.WriteTimeout)
	defer timeout.Stop()
	select {
	case err := <-done:
		return err
	case <-timeout.C:
		return fmt.Errorf("écriture bloquée depuis %s (carte figée ?)", s.cfg.WriteTimeout)
	case <-ctx.Done():
		return ctx.Err()
	}
}

// handle journalise une ligne reçue ; rend vrai pour l'annonce « # pret ».
// Le Beacon n'envoie que des logs (lignes en « # ») : ils sont affichés,
// jamais interprétés au-delà du démarrage. Le reste (messages de la ROM au
// démarrage, écho du simulateur) n'est montré qu'en mode verbeux.
func (s *session) handle(line string) bool {
	switch {
	case line == "# ok":
		s.cfg.Monitor.update(func(st *Status) { st.Acks++ })
		if s.cfg.Verbose {
			s.cfg.Log.Printf("< %s", line)
		}
	case strings.HasPrefix(line, "# pret"):
		s.cfg.Log.Printf("< %s", line)
		s.cfg.Monitor.update(func(st *Status) { st.Board = line })
		ready, _ := ParseReady(line)
		switch {
		case ready.Protocol != protocol.Version:
			s.cfg.Log.Printf("attention : ce programme parle le protocole %d, le Beacon annonce autre chose (firmware à mettre à jour ?)", protocol.Version)
		case s.cfg.Firmware != "" && ready.Firmware != "" && ready.Firmware != s.cfg.Firmware:
			s.cfg.Log.Printf("attention : le Beacon tourne le firmware %s, celui compilé avec ce programme est %s (./dev.sh upload)", ready.Firmware, s.cfg.Firmware)
		}
		return true
	case strings.HasPrefix(line, "#"):
		s.cfg.Log.Printf("< %s", line)
		s.cfg.Monitor.update(func(st *Status) { st.LastLog = line })
	case line != "" && s.cfg.Verbose:
		s.cfg.Log.Printf("< (hors protocole) %s", line)
	}
	return false
}

// readLines découpe ce que la carte envoie en lignes, jusqu'à une erreur
// (port fermé ou débranché).
func readLines(r io.Reader, lines chan<- string, readErr chan<- error, done <-chan struct{}) {
	reader := bufio.NewReader(r)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			if errors.Is(err, io.EOF) {
				err = errors.New("fin de flux")
			}
			readErr <- err // canal à une place : ne bloque jamais
			return
		}
		select {
		case lines <- strings.TrimRight(line, "\r\n"):
		case <-done:
			return
		}
	}
}

// idle attend avant de rouvrir le port. La source continue d'être relue au même
// rythme qu'en liaison : ses erreurs et ses changements sont journalisés même
// sans carte branchée. À la prochaine ouverture, l'état courant part de toute
// façon.
func idle(ctx context.Context, cfg Config, feed Feed) {
	feed.Refresh(cfg.Now())
	done := time.NewTimer(cfg.RetryDelay)
	defer done.Stop()
	poll := time.NewTicker(cfg.Poll)
	defer poll.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-done.C:
			return
		case <-poll.C:
			feed.Refresh(cfg.Now())
		}
	}
}
