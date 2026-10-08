// beacon-host : programme du PC qui alimente le Beacon par USB.
//
// Il mesure les quotas Claude et les crédits Copilot et les envoie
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
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/agents"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/api"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/claude"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/config"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/copilot"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/dashboard"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/feed"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/history"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/link"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/logtail"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/poll"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/presence"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/serialport"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/single"
)

// version : git describe du dépôt, injecté à la compilation par ./dev.sh
// (-ldflags -X main.version=…) ; vide : compilé autrement.
var version string

// firmware : empreinte (SHA-256, 8 caractères) du firmware compilé dans le
// dépôt au moment de compiler ce programme, injectée par ./dev.sh ; vide :
// aucun firmware compilé. Comparée à celle que la carte annonce.
var firmware string

// logs : derniers logs, montrés par le tableau de bord.
var logs = &logtail.Tail{}

func main() {
	// Date et heure : le service tourne des jours (./dev.sh install).
	log.SetFlags(log.Ldate | log.Ltime)
	log.SetPrefix("beacon-host ")
	log.SetOutput(io.MultiWriter(os.Stderr, logs))
	if err := run(os.Args[1:]); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

// options : la ligne de commande. Les réglages partagés avec config.json
// partent des valeurs par défaut (affichées par -h) et ne s'appliquent que
// s'ils sont donnés.
type options struct {
	testAPI    bool
	check      bool
	configPath string
	settings   config.Config
}

func parseOptions(args []string) (*options, *flag.FlagSet, error) {
	opts := &options{settings: config.Default()}
	s := &opts.settings
	flags := flag.NewFlagSet("beacon-host", flag.ContinueOnError)
	flags.Usage = func() { usage(flags.Output(), flags) }
	flags.BoolVar(&opts.testAPI, "test-api", false, "ouvre l'API de test (quotas d'essai, état de la liaison) à la place des quotas réels ; fermée par défaut")
	flags.BoolVar(&opts.check, "check", false, "vérifie les options et config.json, puis s'arrête (utilisé par ./dev.sh install)")
	flags.StringVar(&opts.configPath, "config", "", "fichier de configuration (défaut : config.json dans le dossier de configuration de l'utilisateur)")
	flags.StringVar(&s.TestAPIAddr, "test-api-addr", s.TestAPIAddr, "adresse d'écoute de l'API de test (boucle locale uniquement)")
	flags.StringVar(&s.UIAddr, "ui-addr", s.UIAddr, "adresse du tableau de bord dans le navigateur (boucle locale uniquement) ; vide : fermé")
	flags.StringVar(&s.Port, "port", s.Port, "port série du Beacon (détecté si absent), ou - pour la sortie standard")
	flags.DurationVar(&s.Interval, "interval", s.Interval, "intervalle entre deux mesures des quotas Claude")
	flags.DurationVar(&s.CopilotInterval, "copilot-interval", s.CopilotInterval, "intervalle entre deux mesures des crédits Copilot")
	flags.DurationVar(&s.MaxAge, "max-age", s.MaxAge, "âge au-delà duquel une mesure n'est plus envoyée (fenêtres absentes)")
	flags.DurationVar(&s.Heartbeat, "heartbeat", s.Heartbeat, "intervalle maximal entre deux émissions (le Beacon coupe après 30 s)")
	flags.BoolVar(&s.Verbose, "v", s.Verbose, "journalise chaque ligne envoyée et reçue")
	if err := flags.Parse(args); err != nil {
		return nil, flags, err
	}
	if flags.NArg() > 0 {
		return nil, flags, fmt.Errorf("argument inattendu : %s", flags.Arg(0))
	}
	return opts, flags, nil
}

// loadConfig : config.json, puis les options données, qui priment.
func loadConfig(opts *options, flags *flag.FlagSet) (config.Config, error) {
	path, required := opts.configPath, opts.configPath != ""
	if !required {
		var err error
		if path, err = config.DefaultPath(); err != nil {
			return config.Config{}, err
		}
	}
	cfg, err := config.Load(path, required)
	if err != nil {
		return cfg, err
	}
	given := opts.settings
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "test-api-addr":
			cfg.TestAPIAddr = given.TestAPIAddr
		case "ui-addr":
			cfg.UIAddr = given.UIAddr
		case "port":
			cfg.Port = given.Port
		case "interval":
			cfg.Interval = given.Interval
		case "copilot-interval":
			cfg.CopilotInterval = given.CopilotInterval
		case "max-age":
			cfg.MaxAge = given.MaxAge
		case "heartbeat":
			cfg.Heartbeat = given.Heartbeat
		case "v":
			cfg.Verbose = given.Verbose
		default:
			return // pas un réglage de config.json
		}
		cfg.FromFlag(f.Name)
	})
	return cfg, cfg.Validate(opts.testAPI)
}

func run(args []string) error {
	opts, flags, err := parseOptions(args)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	cfg, err := loadConfig(opts, flags)
	if err != nil {
		return err
	}
	if opts.check {
		// Affiché aussi par ./dev.sh install : ce qui manquerait sur cet
		// ordinateur se voit avant de lancer le service.
		checkTools(cfg, opts.testAPI, log.Default())
		return nil
	}
	started := time.Now()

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
	logger.Printf("démarrage %s", describeVersion())
	if cfg.Found {
		logger.Printf("configuration : %s", cfg.Path)
	} else {
		logger.Printf("configuration : %s absent, valeurs par défaut", cfg.Path)
	}
	checkTools(cfg, opts.testAPI, logger)

	// Une seule source par fournisseur : quotas réels, ou quotas d'essai de
	// l'API de test. Ne jamais mélanger les deux garde l'essai distinct du réel.
	monitor := &link.Monitor{}
	feeds := feed.Group{Latest: &feed.Latest{}}
	info := &dashboard.HostInfo{Version: version, Firmware: firmware, Started: started, Config: cfg}
	info.Home, _ = os.UserHomeDir()
	var sessions func() []agents.Session // liste du tableau de bord ; nil : aucun outil suivi
	// Les agents en cours sont comptés dans les deux cas : ce ne sont pas des
	// quotas, et l'essai de l'affichage en profite.
	if cfg.Agents.ClaudeCode || cfg.Agents.OpenCode {
		counter, err := agents.Default(logger)
		if err != nil {
			return err
		}
		if !cfg.Agents.ClaudeCode {
			counter.ClaudeDir = ""
		}
		if !cfg.Agents.OpenCode {
			counter.OpenCode = nil
		}
		counter.Muted = map[agents.Kind]bool{
			agents.Permission: !cfg.Notifications.Permission,
			agents.Question:   !cfg.Notifications.Question,
			agents.Failed:     !cfg.Notifications.Failed,
			agents.Done:       !cfg.Notifications.Done,
		}
		feeds.Agents = counter
		sessions = counter.Sessions
		info.ClaudeSessions = counter.ClaudeDir
		if counter.OpenCode != nil {
			info.OpenCode = counter.OpenCode.ServiceFile
		}
		logger.Printf("agents en cours : sessions Claude Code (%s), service OpenCode (%s)", orOff(info.ClaudeSessions), orOff(info.OpenCode))
	} else {
		logger.Print("agents en cours : non suivis (config.json)")
	}
	if cfg.UIAddr != "" {
		// Le tableau de bord est un plus : sans lui (port pris), le Beacon
		// reste alimenté.
		board := &dashboard.Server{Latest: feeds.Latest, Monitor: monitor, Now: time.Now, Info: info, Logs: logs, Sessions: sessions}
		// Historique des mesures réelles, pour les courbes du tableau de
		// bord : sans lui (fichier illisible), le reste de la page tient.
		if h := openHistory(logger); h != nil {
			feeds.History, board.History = h, h
		}
		if err := serve(ctx, "tableau de bord", cfg.UIAddr, board.Handler(), logger); err != nil {
			logger.Printf("%v ; le Beacon reste alimenté", err)
		}
	}
	if opts.testAPI {
		stores := api.NewStores()
		server := &api.Server{Stores: stores, Monitor: monitor, MaxAge: cfg.MaxAge, Log: logger, Now: time.Now}
		if err := serve(ctx, "API de test", cfg.TestAPIAddr, server.Handler(), logger); err != nil {
			return err
		}
		feeds.Feeds = []*feed.Feed{
			newFeed(cfg.Providers.Claude, stores[quota.Claude], quota.Claude, "Claude (API de test)", cfg.MaxAge, logger),
			newFeed(cfg.Providers.Copilot, stores[quota.Copilot], quota.Copilot, "Copilot (API de test)", cfg.MaxAge, logger),
		}
		info.Source = "API de test http://" + cfg.TestAPIAddr
		logger.Printf("source : API de test http://%s", cfg.TestAPIAddr)
	} else {
		var claudeFeed, copilotFeed *feed.Feed
		if cfg.Providers.Claude {
			store, err := claude.DefaultStore()
			if err != nil {
				return err
			}
			source, err := measured(quota.Claude, &claude.Meter{Store: store, Client: claude.NewClient(nil), Now: time.Now}, cfg.Interval)
			if err != nil {
				return err
			}
			go source.Run(ctx)
			claudeFeed = feed.New(source, quota.Claude, "Claude", cfg.MaxAge, logger)
			logger.Printf("source : quotas Claude (%s, jeton : %s) toutes les %s", claude.UsageURL, store.Describe(), cfg.Interval)
		} else {
			claudeFeed = feed.New(feed.Disabled{}, quota.Claude, "Claude", cfg.MaxAge, logger)
		}
		if cfg.Providers.Copilot {
			store, err := copilot.DefaultStore()
			if err != nil {
				return err
			}
			source, err := measured(quota.Copilot, &copilot.Meter{Store: store, Client: copilot.NewClient(nil), Now: time.Now}, cfg.CopilotInterval)
			if err != nil {
				return err
			}
			go source.Run(ctx)
			copilotFeed = feed.New(source, quota.Copilot, "Copilot", cfg.MaxAge, logger)
			logger.Printf("source : crédits Copilot (%s, jeton : %s) toutes les %s", copilot.UserURL, store.Describe(), cfg.CopilotInterval)
		} else {
			copilotFeed = feed.New(feed.Disabled{}, quota.Copilot, "Copilot", cfg.MaxAge, logger)
		}
		feeds.Feeds = []*feed.Feed{claudeFeed, copilotFeed}
		info.Source = "quotas réels (Anthropic, GitHub)"
	}
	logger.Printf("mesure périmée après %s ; émission toutes les %s", cfg.MaxAge, cfg.Heartbeat)

	err = link.Run(ctx, link.Config{Heartbeat: cfg.Heartbeat, Verbose: cfg.Verbose, Log: logger, Monitor: monitor, Firmware: firmware},
		opener(cfg.Port, logger), feeds)
	logger.Print("arrêt")
	return err
}

// checkTools dit ce qui manque de Claude Code et d'OpenCode pour ce que
// config.json demande, sans rien bloquer. Les identifiants ne sont vérifiés
// que pour les quotas réels.
func checkTools(cfg config.Config, testAPI bool, logger *log.Logger) {
	ctx := context.Background()
	for _, t := range []struct {
		name  string
		check func(context.Context, config.Config, bool) (string, error)
	}{{"Claude Code", checkClaudeCode}, {"OpenCode", checkOpenCode}} {
		line, err := t.check(ctx, cfg, testAPI)
		if err != nil {
			logger.Printf("%s : %v", t.name, err)
		} else if line != "" {
			logger.Print(line)
		}
	}
}

// checkClaudeCode : vide si Claude Code ne sert à rien d'après config.json.
func checkClaudeCode(ctx context.Context, cfg config.Config, testAPI bool) (string, error) {
	quotas := cfg.Providers.Claude && !testAPI
	if !quotas && !cfg.Agents.ClaudeCode {
		return "", nil
	}
	dir, err := claude.ConfigDir()
	if err != nil {
		return "", err
	}
	tool := presence.ClaudeCode{Dir: dir, Sessions: cfg.Agents.ClaudeCode}
	if quotas {
		if tool.Creds, err = claude.DefaultStore(); err != nil {
			return "", err
		}
	}
	return tool.Check(ctx), nil
}

// checkOpenCode : vide si OpenCode ne sert à rien d'après config.json.
func checkOpenCode(ctx context.Context, cfg config.Config, testAPI bool) (string, error) {
	quotas := cfg.Providers.Copilot && !testAPI
	if !quotas && !cfg.Agents.OpenCode {
		return "", nil
	}
	store, err := copilot.DefaultStore()
	if err != nil {
		return "", err
	}
	tool := presence.OpenCode{Dir: filepath.Dir(store.Path)}
	if quotas {
		tool.Creds = store
	}
	if cfg.Agents.OpenCode {
		file, err := agents.OpenCodeServiceFile()
		if err != nil {
			return "", err
		}
		tool.Service = (&agents.OpenCode{ServiceFile: file}).Running
	}
	return tool.Check(ctx), nil
}

// openHistory ouvre l'historique des mesures ; nil (journalisé) s'il ne
// peut pas être lu.
func openHistory(logger *log.Logger) *history.History {
	path, err := history.DefaultPath()
	if err == nil {
		var h *history.History
		if h, err = history.Open(path, history.DefaultKeep, time.Now(), logger); err == nil {
			logger.Printf("historique des mesures : %s (%s gardés)", path, dashboard.Duration(history.DefaultKeep))
			return h
		}
	}
	logger.Printf("historique des mesures indisponible : %v ; courbes absentes du tableau de bord", err)
	return nil
}

// newFeed : le feed d'un fournisseur, ou celui d'un fournisseur désactivé.
func newFeed(enabled bool, src feed.Source, provider, name string, maxAge time.Duration, logger *log.Logger) *feed.Feed {
	if !enabled {
		src = feed.Disabled{}
	}
	return feed.New(src, provider, name, maxAge, logger)
}

func describeVersion() string {
	if version == "" {
		return "(version inconnue : compilé hors de ./dev.sh)"
	}
	if firmware != "" {
		return version + " (firmware attendu " + firmware + ")"
	}
	return version
}

func orOff(path string) string {
	if path == "" {
		return "non suivi"
	}
	return path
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

// serve ouvre un serveur HTTP local (adresse vérifiée par config.Validate),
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
