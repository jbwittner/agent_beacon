// beacon-host : programme du PC qui alimente le Beacon par USB (#13, #14).
//
// Il mesure les quotas Claude (#14) et les envoie au Beacon selon le protocole
// série v3 :
// un message au moins toutes les 10 s, recalculé à chaque fois, renvoyé dès
// que la carte redémarre, et repris automatiquement après un débranchement.
// Documentation : docs/hote.md.
//
// Les quotas réels sont lus chez Anthropic avec le jeton de Claude Code (lu
// en lecture seule). L'API de test, ouverte à la demande, les remplace par des
// quotas d'essai :
//
//	beacon-host                          quotas réels, une mesure toutes les 10 min
//	beacon-host -test-api                quotas d'essai par l'API de test sur 127.0.0.1:7341
//	beacon-host -port -                  lignes sur la sortie standard, sans carte
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/api"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/claude"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/feed"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/link"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/serialport"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/single"
)

// DefaultMaxAge : âge au-delà duquel une mesure n'est plus envoyée du tout.
// En deçà, elle part avec son âge (`age_s`) et le Beacon la grise quand elle
// vieillit : une valeur de 20 min reste plus utile qu'un écran vide, ces
// pourcentages bougeant lentement.
const DefaultMaxAge = 24 * time.Hour

// minInterval : l'endpoint des quotas renvoie des 429 persistants quand on
// l'interroge trop souvent ; en dessous d'une minute, c'est assuré.
const minInterval = time.Minute

func main() {
	// Date et heure : le service tourne des jours (./dev.sh install).
	log.SetFlags(log.Ldate | log.Ltime)
	log.SetPrefix("beacon-host ")
	if err := run(os.Args[1:]); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run(args []string) error {
	flags := flag.NewFlagSet("beacon-host", flag.ContinueOnError)
	flags.Usage = func() { usage(flags.Output(), flags) }
	testAPI := flags.Bool("test-api", false, "ouvre l'API de test (quotas d'essai, état de la liaison) à la place des quotas réels ; fermée par défaut")
	testAPIAddr := flags.String("test-api-addr", api.DefaultAddr, "adresse d'écoute de l'API de test (boucle locale uniquement)")
	portPath := flags.String("port", "", "port série du Beacon (détecté si absent), ou - pour la sortie standard")
	interval := flags.Duration("interval", claude.DefaultInterval, "intervalle entre deux mesures des quotas Claude")
	maxAge := flags.Duration("max-age", DefaultMaxAge, "âge au-delà duquel une mesure n'est plus envoyée (fenêtres absentes)")
	heartbeat := flags.Duration("heartbeat", link.Defaults.Heartbeat, "intervalle maximal entre deux émissions (le Beacon coupe après 30 s)")
	verbose := flags.Bool("v", false, "journalise chaque ligne envoyée et reçue")
	check := flags.Bool("check", false, "vérifie les options et s'arrête (utilisé par ./dev.sh install)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("argument inattendu : %s", flags.Arg(0))
	}
	if *heartbeat <= 0 || *heartbeat >= 30*time.Second {
		return fmt.Errorf("-heartbeat %s : doit être entre 0 et 30 s (délai de perte du Beacon)", *heartbeat)
	}
	if *maxAge <= 0 {
		return fmt.Errorf("-max-age %s : doit être positif", *maxAge)
	}
	if *interval < minInterval {
		return fmt.Errorf("-interval %s : au moins %s", *interval, minInterval)
	}
	if !*testAPI && *maxAge <= *interval {
		return fmt.Errorf("-max-age %s : doit dépasser -interval %s, sinon chaque mesure serait envoyée comme périmée", *maxAge, *interval)
	}

	if *check {
		return nil
	}

	// Une seule instance par utilisateur : le service et un essai lancé à la
	// main se disputeraient le port série.
	lockPath, err := single.DefaultPath()
	if err != nil {
		return err
	}
	lock, err := single.Acquire(lockPath)
	if errors.Is(err, single.ErrRunning) {
		return fmt.Errorf("%w : l'arrêter d'abord (Ctrl-C dans son terminal ; service : ./dev.sh status, ./dev.sh uninstall)", err)
	}
	if err != nil {
		return err
	}
	defer lock.Release()

	// Les logs vont sur la sortie d'erreur : avec -port -, la sortie
	// standard ne porte que les lignes du protocole.
	logger := log.Default()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Une seule source à la fois : quotas réels, ou quotas d'essai de l'API
	// de test. Ne jamais mélanger les deux garde l'essai distinct du réel.
	monitor := &link.Monitor{}
	var quotas feed.Source
	var name, source string
	if *testAPI {
		store := &api.Store{}
		server := &api.Server{Store: store, Monitor: monitor, MaxAge: *maxAge, Log: logger, Now: time.Now}
		if err := serve(ctx, *testAPIAddr, server.Handler(), logger); err != nil {
			return err
		}
		quotas, name, source = store, "API de test", "API de test http://"+*testAPIAddr
	} else {
		credentials, err := claude.DefaultStore()
		if err != nil {
			return err
		}
		statePath, err := claude.DefaultStatePath()
		if err != nil {
			return err
		}
		measured := &claude.Source{Store: credentials, Client: claude.NewClient(nil), Interval: *interval, Now: time.Now, StatePath: statePath}
		go measured.Run(ctx)
		quotas, name = measured, "Claude"
		source = fmt.Sprintf("quotas Claude (%s, jeton : %s) toutes les %s", claude.UsageURL, credentials.Describe(), *interval)
	}
	logger.Printf("source : %s ; mesure périmée après %s ; émission toutes les %s", source, *maxAge, *heartbeat)

	err = link.Run(ctx, link.Config{Heartbeat: *heartbeat, Verbose: *verbose, Log: logger, Monitor: monitor},
		opener(*portPath, logger), feed.New(quotas, name, *maxAge, logger))
	logger.Print("arrêt")
	return err
}

// serve ouvre l'API de test sur la boucle locale, jusqu'à l'annulation de ctx.
func serve(ctx context.Context, addr string, handler http.Handler, logger *log.Logger) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("-test-api-addr %q : %w", addr, err)
	}
	if !api.IsLoopback(host) {
		return fmt.Errorf("-test-api-addr %q : l'API de test n'écoute que sur la boucle locale (127.0.0.1, ::1, localhost)", addr)
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("API de test : %w", err)
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		server.Shutdown(shutdown)
	}()
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Printf("API de test arrêtée : %v", err)
		}
	}()
	logger.Printf("API de test ouverte : http://%s (PUT /v1/quota, GET /v1/status)", listener.Addr())
	return nil
}

// opener choisit la liaison : sortie standard, port imposé, ou détection
// à chaque tentative (la carte peut changer de nom en étant rebranchée).
func opener(path string, logger *log.Logger) link.Opener {
	switch path {
	case "-":
		return func() (link.Endpoint, error) {
			return link.Endpoint{Port: newStdout(), Name: "sortie standard"}, nil
		}
	case "":
		return func() (link.Endpoint, error) {
			found, others, err := serialport.Detect()
			if err != nil {
				return link.Endpoint{}, err
			}
			if len(others) > 0 {
				logger.Printf("plusieurs cartes : %s retenue, ignorées : %s", found, strings.Join(others, ", "))
			}
			port, err := serialport.Open(found)
			return link.Endpoint{Port: port, Name: found, Serial: true}, err
		}
	default:
		return func() (link.Endpoint, error) {
			port, err := serialport.Open(path)
			return link.Endpoint{Port: port, Name: path, Serial: true}, err
		}
	}
}

// stdout : écrit sur la sortie standard ; la lecture attend la fermeture
// (rien ne revient d'un pipe vers le simulateur).
type stdout struct{ closed chan struct{} }

func newStdout() *stdout { return &stdout{closed: make(chan struct{})} }

func (s *stdout) Write(p []byte) (int, error) { return os.Stdout.Write(p) }
func (s *stdout) Read([]byte) (int, error) {
	<-s.closed
	return 0, io.EOF
}
func (s *stdout) Close() error {
	close(s.closed)
	return nil
}

func usage(w io.Writer, flags *flag.FlagSet) {
	fmt.Fprint(w, `Usage : beacon-host [options]

Alimente le Beacon par USB (protocole série v4). Tourne jusqu'à Ctrl-C ;
reprend seul après un débranchement. Mesure les quotas Claude avec le jeton
de Claude Code (lu, jamais modifié) ; -test-api les remplace par des quotas
d'essai.

Options :
`)
	flags.PrintDefaults()
}
