// beacon-host : programme du PC qui alimente le Beacon par USB (#13, #14, #5).
//
// Il mesure les quotas Claude (#14) et les crédits Copilot (#5) et les envoie
// au Beacon selon le protocole série v5 : une ligne par fournisseur, au moins
// toutes les 10 s, recalculée à chaque fois, renvoyée dès que la carte
// redémarre, et reprise automatiquement après un débranchement.
// Documentation : docs/hote.md.
//
// Les quotas réels sont lus chez Anthropic avec le jeton de Claude Code, et
// chez GitHub avec le jeton Copilot d'OpenCode (lus en lecture seule). L'API
// de test, ouverte à la demande, les remplace par des quotas d'essai :
//
//	beacon-host                          quotas réels : Claude toutes les 10 min, Copilot toutes les 2 min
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

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/agents"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/api"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/claude"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/copilot"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/dashboard"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/feed"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/link"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/poll"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/serialport"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/single"
)

// DefaultMaxAge : âge au-delà duquel une mesure n'est plus envoyée du tout.
// En deçà, elle part avec son âge (`age_s`) et le Beacon la grise quand elle
// vieillit : une valeur de 20 min reste plus utile qu'un écran vide, ces
// pourcentages bougeant lentement.
const DefaultMaxAge = 24 * time.Hour

// minInterval : l'endpoint des quotas Claude renvoie des 429 persistants quand on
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
	uiAddr := flags.String("ui-addr", dashboard.DefaultAddr, "adresse du tableau de bord dans le navigateur (boucle locale uniquement) ; vide : fermé")
	portPath := flags.String("port", "", "port série du Beacon (détecté si absent), ou - pour la sortie standard")
	interval := flags.Duration("interval", poll.DefaultInterval, "intervalle entre deux mesures des quotas Claude")
	copilotInterval := flags.Duration("copilot-interval", copilot.DefaultInterval, "intervalle entre deux mesures des crédits Copilot")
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
	for name, value := range map[string]time.Duration{"-interval": *interval, "-copilot-interval": *copilotInterval} {
		if value < minInterval {
			return fmt.Errorf("%s %s : au moins %s", name, value, minInterval)
		}
		if !*testAPI && *maxAge <= value {
			return fmt.Errorf("-max-age %s : doit dépasser %s %s, sinon chaque mesure serait envoyée comme périmée", *maxAge, name, value)
		}
	}

	if err := checkLoopback("-test-api-addr", *testAPIAddr); *testAPI && err != nil {
		return err
	}
	if err := checkLoopback("-ui-addr", *uiAddr); *uiAddr != "" && err != nil {
		return err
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

	// Une seule source par fournisseur : quotas réels, ou quotas d'essai de
	// l'API de test. Ne jamais mélanger les deux garde l'essai distinct du réel.
	monitor := &link.Monitor{}
	// Les agents en cours sont comptés dans les deux cas : ce ne sont pas des
	// quotas, et l'essai de l'affichage en profite.
	counter, err := agents.Default(logger)
	if err != nil {
		return err
	}
	feeds := feed.Group{Agents: counter, Latest: &feed.Latest{}}
	if *uiAddr != "" {
		// Le tableau de bord est un plus : sans lui (port pris), le Beacon
		// reste alimenté.
		board := &dashboard.Server{Latest: feeds.Latest, Monitor: monitor, Now: time.Now}
		if err := serve(ctx, "tableau de bord", *uiAddr, board.Handler(), logger); err != nil {
			logger.Printf("%v ; le Beacon reste alimenté", err)
		}
	}
	if *testAPI {
		stores := api.NewStores()
		server := &api.Server{Stores: stores, Monitor: monitor, MaxAge: *maxAge, Log: logger, Now: time.Now}
		if err := serve(ctx, "API de test", *testAPIAddr, server.Handler(), logger); err != nil {
			return err
		}
		feeds.Feeds = []*feed.Feed{
			feed.New(stores[quota.Claude], quota.Claude, "Claude (API de test)", *maxAge, logger),
			feed.New(stores[quota.Copilot], quota.Copilot, "Copilot (API de test)", *maxAge, logger),
		}
		logger.Printf("source : API de test http://%s", *testAPIAddr)
	} else {
		claudeStore, err := claude.DefaultStore()
		if err != nil {
			return err
		}
		copilotStore, err := copilot.DefaultStore()
		if err != nil {
			return err
		}
		claudeSource, err := measured(quota.Claude, &claude.Meter{Store: claudeStore, Client: claude.NewClient(nil), Now: time.Now}, *interval)
		if err != nil {
			return err
		}
		copilotSource, err := measured(quota.Copilot, &copilot.Meter{Store: copilotStore, Client: copilot.NewClient(nil), Now: time.Now}, *copilotInterval)
		if err != nil {
			return err
		}
		go claudeSource.Run(ctx)
		go copilotSource.Run(ctx)
		feeds.Feeds = []*feed.Feed{
			feed.New(claudeSource, quota.Claude, "Claude", *maxAge, logger),
			feed.New(copilotSource, quota.Copilot, "Copilot", *maxAge, logger),
		}
		logger.Printf("source : quotas Claude (%s, jeton : %s) toutes les %s", claude.UsageURL, claudeStore.Describe(), *interval)
		logger.Printf("source : crédits Copilot (%s, jeton : %s) toutes les %s", copilot.UserURL, copilotStore.Describe(), *copilotInterval)
	}
	logger.Printf("agents en cours : sessions Claude Code (%s), service OpenCode (%s)", counter.ClaudeDir, counter.OpenCode.ServiceFile)
	logger.Printf("mesure périmée après %s ; émission toutes les %s", *maxAge, *heartbeat)

	err = link.Run(ctx, link.Config{Heartbeat: *heartbeat, Verbose: *verbose, Log: logger, Monitor: monitor},
		opener(*portPath, logger), feeds)
	logger.Print("arrêt")
	return err
}

// measured prépare la planification des mesures réelles d'un fournisseur,
// avec son état gardé dans le dossier de cache.
func measured(provider string, meter poll.Meter, interval time.Duration) (*poll.Source, error) {
	statePath, err := poll.DefaultStatePath(provider)
	if err != nil {
		return nil, err
	}
	return &poll.Source{Meter: meter, Provider: provider, Interval: interval, Now: time.Now, StatePath: statePath}, nil
}

// checkLoopback refuse une adresse d'écoute hors de la boucle locale.
func checkLoopback(flag, addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("%s %q : %w", flag, addr, err)
	}
	if !api.IsLoopback(host) {
		return fmt.Errorf("%s %q : boucle locale uniquement (127.0.0.1, ::1, localhost)", flag, addr)
	}
	return nil
}

// serve ouvre un serveur HTTP local (adresse vérifiée par checkLoopback),
// jusqu'à l'annulation de ctx.
func serve(ctx context.Context, name, addr string, handler http.Handler, logger *log.Logger) error {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("%s : %w", name, err)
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
			logger.Printf("%s : %v", name, err)
		}
	}()
	logger.Printf("%s sur http://%s", name, listener.Addr())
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

Alimente le Beacon par USB (protocole série v5). Tourne jusqu'à Ctrl-C ;
reprend seul après un débranchement. Mesure les quotas Claude avec le jeton
de Claude Code et les crédits Copilot avec le jeton d'OpenCode (lus, jamais
modifiés) ; -test-api les remplace par des quotas d'essai.

Options :
`)
	flags.PrintDefaults()
}
