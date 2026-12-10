// Commande agent-beacon : le serveur local d'Agent Beacon.
//
//	agent-beacon [-config fichier] [-demo]  lance le serveur (Ctrl-C ou SIGTERM pour l'arrêter) ;
//	                                        -demo ajoute la source de démonstration
//	agent-beacon check [-config fichier]    vérifie la configuration et les outils, puis s'arrête
//	agent-beacon devices                    liste les afficheurs branchés et les simulateurs, sans ouvrir leur port
//	agent-beacon decide [-m msg] <id> <allow|deny>  décide une demande (serveur en marche, jeton local)
//	agent-beacon dismiss <id>               acquitte une notification (une permission acquittée reste en attente)
//	agent-beacon pause on|off                met en pause (aucune décision acceptée) ou reprend
//	agent-beacon afficheur liberer|reprendre <port>  libère le port d'un afficheur (flashage) ou le rend au serveur
//	agent-beacon afficheur attendu <modèle> <version>  note le firmware compilé pour ce modèle (./dev.sh firmware)
//	agent-beacon hooks [-hook chemin]       affiche le bloc « hooks » de settings.json pour Claude Code (essai)
//	agent-beacon hooks install|uninstall|status  pose, retire ou vérifie ces hooks dans ~/.claude/settings.json
//	agent-beacon scenario [-port p | -sim nom] fichier  rejoue un scénario vers un afficheur, à la place du serveur
//	agent-beacon version                    affiche la version
//
// Le serveur tient un verrou (une instance par utilisateur), écrit son
// journal plafonné dans paths.LogDir, et le recopie sur la sortie d'erreur
// quand elle est un terminal. La page de suivi est servie sur
// 127.0.0.1 (web.port). Voir docs/serveur.md et docs/interface.md.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/access"
	"github.com/jbwittner/agent_beacon/server/internal/config"
	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/display"
	"github.com/jbwittner/agent_beacon/server/internal/displays"
	"github.com/jbwittner/agent_beacon/server/internal/link"
	"github.com/jbwittner/agent_beacon/server/internal/logfile"
	"github.com/jbwittner/agent_beacon/server/internal/menubar"
	"github.com/jbwittner/agent_beacon/server/internal/paths"
	"github.com/jbwittner/agent_beacon/server/internal/presence"
	"github.com/jbwittner/agent_beacon/server/internal/protocol"
	"github.com/jbwittner/agent_beacon/server/internal/quotas"
	"github.com/jbwittner/agent_beacon/server/internal/ressources"
	"github.com/jbwittner/agent_beacon/server/internal/sims"
	"github.com/jbwittner/agent_beacon/server/internal/single"
	"github.com/jbwittner/agent_beacon/server/internal/sources/claude"
	"github.com/jbwittner/agent_beacon/server/internal/sources/demo"
	"github.com/jbwittner/agent_beacon/server/internal/sources/opencode"
	"github.com/jbwittner/agent_beacon/server/internal/usb"
	"github.com/jbwittner/agent_beacon/server/internal/web"
)

// version : `git describe`, injecté par dev.sh (-ldflags -X main.version=…).
var version = "dev"

// LogFile : nom du journal, dans paths.LogDir.
const LogFile = "agent-beacon.log"

func main() {
	args := os.Args[1:]
	cmd := "serve"
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve(args)
	case "check":
		err = check(args)
	case "devices":
		err = devices(args)
	case "decide":
		err = decide(args)
	case "dismiss":
		err = dismiss(args)
	case "pause":
		err = pause(args)
	case "afficheur":
		err = afficheur(args)
	case "hooks":
		err = hooks(args)
	case "scenario":
		err = scenarioCmd(args)
	case "version":
		fmt.Println(version)
	default:
		err = fmt.Errorf("commande inconnue %q (serve, check, devices, decide, dismiss, pause, afficheur, hooks, scenario, version)", cmd)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "agent-beacon :", err)
		os.Exit(exitCode(err))
	}
}

// exitCode : 3 quand aucun serveur ne répond (errUnreachable), 1 pour
// toute autre erreur.
func exitCode(err error) int {
	if errors.Is(err, errUnreachable) {
		return 3
	}
	return 1
}

// loadConfig lit -config, ou config.json du dossier de configuration.
// extra : options propres à la commande (nil : aucune).
func loadConfig(name string, args []string, extra func(*flag.FlagSet)) (config.Loaded, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	if extra != nil {
		extra(fs)
	}
	path := fs.String("config", "", "fichier de configuration (défaut : config.json du dossier de configuration)")
	if err := fs.Parse(args); err != nil {
		return config.Loaded{}, err
	}
	if fs.NArg() > 0 {
		return config.Loaded{}, fmt.Errorf("argument en trop : %s", fs.Arg(0))
	}
	if *path != "" {
		return config.Load(*path, true)
	}
	dir, err := paths.ConfigDir()
	if err != nil {
		return config.Loaded{}, err
	}
	return config.Load(config.Path(dir), false)
}

func describe(c config.Loaded) string {
	if !c.Found {
		return fmt.Sprintf("configuration : %s absent, valeurs par défaut", c.Path)
	}
	return fmt.Sprintf("configuration : %s", c.Path)
}

// logQuotaStartup journalise une ligne par fournisseur de quotas
// (identifiants présents, absents, ou désactivé). Pas dans info.Tools : figée
// au démarrage, elle contredirait l'onglet Statut après un changement à chaud
// (les lignes des planificateurs y suivent l'état).
func logQuotaStartup(ctx context.Context, m *quotas.Manager, s quotas.Settings, logger *log.Logger) {
	for _, line := range m.StartupLines(ctx, s) {
		logger.Print(line)
	}
}

// toolResults : les outils d'agents, et sur macOS leurs apps Desktop.
func toolResults() []presence.Result {
	home, _ := os.UserHomeDir()
	tools := presence.Agents(home, os.Getenv)
	if runtime.GOOS == "darwin" {
		tools = append(tools, presence.DesktopApps(home)...)
	}
	return presence.Check(tools)
}

func serve(args []string) error {
	var withDemo bool
	cfg, err := loadConfig("serve", args, func(fs *flag.FlagSet) {
		fs.BoolVar(&withDemo, "demo", false, "ajoute la source de démonstration (scénario inventé)")
	})
	if err != nil {
		return err
	}
	cache, err := paths.CacheDir()
	if err != nil {
		return err
	}
	lock, err := single.Acquire(filepath.Join(cache, single.FileName))
	if err != nil {
		return err
	}
	defer lock.Release()

	logDir, err := paths.LogDir()
	if err != nil {
		return err
	}
	logPath := filepath.Join(logDir, LogFile)
	file, err := logfile.Open(logPath, int64(cfg.Logs.MaxSizeMB)<<20, cfg.Logs.Keep)
	if err != nil {
		return err
	}
	defer file.Close()
	// Journal : fichier plafonné, dernières lignes en mémoire (onglet
	// Journal), et la sortie d'erreur quand elle est un terminal.
	recent := logfile.NewRecent(logfile.DefaultRecent)
	var out io.Writer = io.MultiWriter(file, recent)
	if isTerminal(os.Stderr) {
		out = io.MultiWriter(file, recent, os.Stderr)
	}
	logger := log.New(out, "", log.LstdFlags)

	logger.Printf("agent-beacon %s démarré (pid %d)", version, os.Getpid())
	logger.Print(describe(cfg))
	logger.Printf("journal : %s (%d Mo, %d anciens gardés)", logPath, cfg.Logs.MaxSizeMB, cfg.Logs.Keep)
	info := web.Info{Started: time.Now(), PID: os.Getpid(), Config: strings.TrimPrefix(describe(cfg), "configuration : "), Log: logPath}
	for _, s := range cfg.Settings() {
		info.Settings = append(info.Settings, [2]string{s.Key, s.Value})
	}
	for _, r := range toolResults() {
		logger.Print(r.Line())
		info.Tools = append(info.Tools, web.Check{OK: r.Found && r.Err == nil, Optional: r.Optional, Text: r.Line()})
	}

	// Cœur et sources : Claude Code (hooks relayés par beacon-hook sur la
	// page) et opencode (service local) ; opencode.enabled = false la laisse
	// arrêtée, réactivable depuis la page sans redémarrer.
	timeout := time.Duration(cfg.Requests.TimeoutS) * time.Second
	var liveTimeout atomic.Int64
	liveTimeout.Store(int64(timeout))
	currentTimeout := func() time.Duration { return time.Duration(liveTimeout.Load()) }
	c := core.New(core.Options{Timeout: timeout, Log: logger, Disabled: disabledNotices(cfg.Notifications)})
	claudeDir, err := claude.ConfigDir()
	if err != nil {
		logger.Printf("dossier de Claude Code introuvable, ni amorçage ni transcript sans hook : %v", err)
	}
	claudeSrc := &claude.Source{Log: logger, ClaudeDir: claudeDir}
	hooksCheck := hooksCheck(currentTimeout)
	if hc := hooksCheck(); hc.OK {
		logger.Printf("hooks de Claude Code : installés %s", hc.Text)
	} else if hc.Optional {
		logger.Printf("hooks de Claude Code : absents %s", hc.Text)
	} else {
		logger.Printf("hooks de Claude Code : à revoir, %s", hc.Text)
	}
	if err := c.Add(claudeSrc); err != nil {
		return err
	}
	if err := c.Add(&opencode.Source{Log: logger}); err != nil {
		return err
	}
	if !cfg.Opencode.Enabled {
		c.SetEnabled("opencode", false, opencodeOff)
	}
	if withDemo {
		if err := c.Add(&demo.Source{Log: logger, Quotas: func(q core.Quota) { c.SetQuota(q) }}); err != nil {
			return err
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Quotas Claude et Copilot : un planificateur par fournisseur activé,
	// réglable à chaud. Avec -demo, aucun : ni identifiant lu ni requête,
	// seulement les quotas de test de la source de démonstration.
	var quotaManager *quotas.Manager
	// quotaDetails : onglet Quotas de la page, jamais un *quotas.Manager nil
	// (interface non nulle qui planterait au premier rendu).
	var quotaDetails web.QuotaDetails
	// reprise : bilan de la reprise de beacon-host, lu une fois ici ; nil avec -demo ou sans témoin.
	var reprise *quotas.Reprise
	quotaSettings := settingsFrom(cfg.Quotas)
	if withDemo {
		logger.Print("quotas : données de test (-demo), aucune mesure")
		quotaDetails = quotas.NewDemo(time.Now()) // historique de test en mémoire, jamais écrit
	} else {
		quotaDir := filepath.Join(cache, "quotas")
		history, err := quotas.OpenHistory(filepath.Join(quotaDir, quotas.HistoryFile), time.Now(), logger)
		if err != nil {
			logger.Printf("quotas : %v ; courbes vides jusqu'au prochain démarrage", err)
			history = nil
		}
		logReprise(cache, quotaDir, history, logger)
		reprise, _ = quotas.ReadReprise(quotaDir)
		quotaManager = &quotas.Manager{Dir: quotaDir, Meters: quotaMeters(), History: history, Log: logger,
			Publish: func(q core.Quota) { c.SetQuota(q) }, Clear: c.ClearQuota}
		quotaDetails = quotaManager
		logQuotaStartup(ctx, quotaManager, quotaSettings, logger)
	}

	// Icône de barre des menus : programme à part, relancé s'il plante,
	// lancé ou arrêté en marche (menubar.enabled).
	icon := &iconControl{ctx: ctx, log: logger, cfg: func(enabled bool) (string, string) {
		cc := cfg.Config
		cc.Menubar.Enabled = enabled
		return iconProgram(cc)
	}}
	_, info.Icon = iconProgram(cfg.Config)

	// Ports série USB (afficheurs branchés) et simulateurs d'afficheur
	// vivants, relus toutes les 10 s sans en ouvrir aucun.
	ports := &usb.Watcher{List: portLister(sims.Dir(cache))}

	// Liaisons USB : fiches des écrans dans afficheurs.json (dossier de
	// configuration), une liaison par port candidat ; displays.enabled = false
	// ne laisse rien ouvert.
	cfgDir, err := paths.ConfigDir()
	if err != nil {
		return err
	}
	links := &link.Manager{Core: c, Store: displays.Open(filepath.Join(cfgDir, displays.FileName)), Version: version, Log: logger}
	// Détail de la session qu'un écran ouvre (message focus) : demandé à sa
	// source seulement tant que le focus est posé.
	links.Detail = c.Detail
	// Firmware compilé sur ce poste pour chaque modèle (./dev.sh firmware),
	// relu à chaque comparaison : un écran qui en tourne un autre est signalé.
	expectedPath := filepath.Join(cache, displays.ExpectedFile)
	links.Expected = func(model string) string { return displays.ReadExpected(expectedPath)[model] }
	if !cfg.Displays.Enabled {
		links.SetEnabled(false)
	}

	// Consommation du serveur et de l'icône (ps toutes les 10 s, moyenne sur
	// 5 min).
	usage := &ressources.Monitor{}
	usage.Add("serveur", os.Getpid)
	usage.Add("icône", icon.PID)

	// Page de suivi et point d'écoute des hooks : un port pris ne bloque pas
	// le serveur. Le fichier d'accès (adresse et jeton) n'est écrit qu'une
	// fois le port à nous, et retiré à l'arrêt.
	token, err := access.NewToken()
	if err != nil {
		return err
	}
	// Jeton des boutons de la page : distinct de celui d'acces.json, écrit
	// seulement dans la page.
	pageToken, err := access.NewToken()
	if err != nil {
		return err
	}
	live := &liveConfig{path: cfg.Path, core: c, logw: file, log: logger, icon: icon, timeout: &liveTimeout, hooks: hooksCheck, applied: cfg.Config, quotas: quotaManager, displays: links}
	live.setWindows(cfg.Config.Context.Windows)
	links.Input = func(snap core.Snapshot, now time.Time) protocol.Input {
		return protocol.Input{Core: snap, Quotas: snap.Quotas, Now: now, ContextWindows: live.ContextWindows(), Samples: samplesOf(quotaDetails)}
	}
	page := &web.Server{Core: c, Version: version, Port: cfg.Web.Port, Log: logger, Info: info, Usage: usage, Token: token, Claude: claudeSrc, Hooks: hooksCheck,
		PageToken: pageToken, Reprise: reprise, HooksAction: hooksAction(currentTimeout), Journal: recent, USB: ports, Config: live, IconStatus: icon.Status, Quotas: quotaDetails, Links: links, Displays: links.Store, ContextWindows: live.ContextWindows}
	ports.OnChange = func() {
		linkPorts(links, ports)
		page.Refresh()
	}
	// Une liaison qui change d'état (reliée, perdue, libérée…) prévient la
	// page et l'icône aussitôt.
	links.OnChange = page.Refresh
	accessWritten := ""
	var ln net.Listener
	if cfg.Web.Port == 0 {
		logger.Print("page de suivi : fermée (web.port = 0)")
		claudeSrc.Closed = "point d'écoute des hooks fermé (web.port = 0)"
	} else if ln, err = page.Listen(); err != nil {
		logger.Printf("page de suivi fermée : %v", err)
		claudeSrc.Closed = fmt.Sprintf("point d'écoute des hooks fermé : %v", err)
	} else {
		accessPath := filepath.Join(cache, access.FileName)
		if err := access.Write(accessPath, access.Access{URL: page.URL(), Token: token}); err != nil {
			logger.Printf("fichier d'accès %s : %v", accessPath, err)
			claudeSrc.Closed = fmt.Sprintf("fichier d'accès impossible à écrire : %v", err)
		} else {
			logger.Printf("fichier d'accès : %s (jeton local, 0600)", accessPath)
			accessWritten = accessPath
			defer access.Remove(accessPath, token)
		}
	}

	logger.Printf("cœur : %d source(s), délai des demandes %v", len(c.Snapshot().Sources), timeout)
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	linksDone := make(chan struct{})
	go func() {
		links.Run(ctx)
		close(linksDone)
	}()
	quotasDone := make(chan struct{})
	if quotaManager != nil {
		go func() {
			quotaManager.Run(ctx, quotaSettings)
			close(quotasDone)
		}()
	} else {
		close(quotasDone)
	}

	if ln != nil {
		logger.Printf("page de suivi : %s", page.URL())
		go func() {
			if err := page.Serve(ctx, ln); err != nil {
				logger.Printf("page de suivi fermée : %v", err)
			}
		}()
	}

	icon.args = iconArgs(page.URL(), accessWritten)
	icon.Set(cfg.Menubar.Enabled)
	if cfg.Web.Port != 0 {
		go usage.Run(ctx) // montrée par la page seulement
	}
	// Le relevé USB et les liaisons tournent avec ou sans page : le gestionnaire
	// rouvre les ports perdus et relit afficheurs.json à chaque relevé, toutes
	// les 10 s, qu'il y ait eu un changement ou non.
	go ports.Run(ctx)
	go watchLinks(ctx, links, ports, page.Refresh)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	sig := <-stop
	logger.Printf("arrêt (%v)", sig)
	cancel()
	err = <-done
	<-linksDone  // ports fermés (fermeture bornée à quelques secondes)
	<-quotasDone // planificateurs arrêtés, une mesure en cours abandonnée
	icon.Stop()  // l'icône est arrêtée avant de sortir
	return err
}

// quotaMeters : les mesureurs réels (construits sans rien lire).
func quotaMeters() map[string]quotas.Meter {
	return map[string]quotas.Meter{quotas.Claude: quotas.NewClaudeMeter(version), quotas.Copilot: quotas.NewCopilotMeter(version)}
}

// settingsFrom traduit les clés quotas.* de la configuration.
func settingsFrom(q config.Quotas) quotas.Settings {
	return quotas.Settings{
		ClaudeOn: q.Claude.Enabled, CopilotOn: q.Copilot.Enabled,
		ClaudeEvery: time.Duration(q.Claude.IntervalMin) * time.Minute, CopilotEvery: time.Duration(q.Copilot.IntervalMin) * time.Minute,
		StaleAfter: time.Duration(q.StaleMin) * time.Minute,
	}
}

// iconProgram : le programme de l'icône à lancer (vide : pas d'icône) et
// ce qu'il en est, pour le journal et la page.
func iconProgram(cfg config.Config) (path, status string) {
	switch {
	case !cfg.Menubar.Enabled:
		return "", "désactivée (menubar.enabled = false)"
	case runtime.GOOS != "darwin":
		return "", "macOS seulement"
	case cfg.Web.Port == 0:
		return "", "désactivée, elle lit la page de suivi (web.port = 0)"
	}
	path, err := menubar.Find()
	if err != nil {
		return "", fmt.Sprintf("%s introuvable (%v) : ./dev.sh build le compile", menubar.BinaryName, err)
	}
	return path, "lancée par le serveur, relancée si elle plante (" + path + ")"
}

// check : configuration et outils, sans verrou ni journal (utilisable pendant
// que le service tourne). Configuration invalide : erreur.
func check(args []string) error {
	cfg, err := loadConfig("check", args, nil)
	if err != nil {
		return err
	}
	fmt.Println(describe(cfg))
	for _, s := range cfg.Settings() {
		fmt.Printf("  %-18s = %s\n", s.Key, s.Value)
	}
	for _, r := range toolResults() {
		fmt.Println(r.Line())
	}
	// Quotas : présence des identifiants seulement, aucune requête.
	qm := &quotas.Manager{Meters: quotaMeters()}
	for _, line := range qm.StartupLines(context.Background(), settingsFrom(cfg.Quotas)) {
		fmt.Println(line)
	}
	return nil
}

// devices : les ports série USB et les simulateurs d'afficheur vivants,
// sans en ouvrir aucun.
func devices(args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("argument en trop : %s", args[0])
	}
	cache, err := paths.CacheDir()
	if err != nil {
		return err
	}
	ports, err := portLister(sims.Dir(cache))()
	if err != nil {
		return err
	}
	if len(ports) == 0 {
		fmt.Println("Aucun port série USB, aucun simulateur.")
		return nil
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "PORT\tVID:PID\tAPPAREIL\tMODÈLE PROBABLE")
	for _, p := range ports {
		model := usb.Guess(p)
		if model == "" {
			model = "-"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", p.Path, p.ID(), p.Product, model)
	}
	tw.Flush()
	fmt.Println("Le VID/PID ne prouve pas le modèle : seul le « hello » de l'afficheur le fera.")
	return nil
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// disabledNotices : les sortes de notifications désactivées dans la config.
func disabledNotices(n config.Notifications) map[core.NoticeKind]bool {
	return map[core.NoticeKind]bool{
		core.NoticePermission: !n.Permission,
		core.NoticeQuestion:   !n.Question,
		core.NoticeFailed:     !n.Failed,
		core.NoticeDone:       !n.Done,
	}
}

// logReprise : reprise, une seule fois, de l'historique et de l'état laissés
// par beacon-host. Jamais bloquante : une erreur est journalisée et la
// reprise sera retentée au prochain démarrage ; rien à reprendre ou déjà
// faite, rien dans le journal.
func logReprise(cache, quotaDir string, h *quotas.History, logger *log.Logger) {
	r, err := quotas.ReprendreBeaconHost(cache, quotaDir, h, time.Now())
	if err != nil {
		logger.Printf("reprise de beacon-host : %v", err)
		return
	}
	if r == nil {
		return
	}
	logger.Printf("reprise de beacon-host : historique %d ligne(s) lue(s), %d reprise(s), %d écartée(s), %d illisible(s) ; état claude : %s, copilot : %s",
		r.History.Read, r.History.Imported, r.History.Skipped, r.History.Unreadable, r.State[quotas.Claude], r.State[quotas.Copilot])
}

// portLister : les ports USB (ioreg) suivis des simulateurs d'afficheur
// vivants du dossier simDir (internal/sims). Relevé USB en erreur : erreur,
// pour que les liaisons gardent leurs ports (linkPorts) ; sur un système
// dont les ports USB ne sont pas lus (Linux), les simulateurs seuls. Dossier
// des simulateurs illisible : les ports USB seuls.
func portLister(simDir string) func() ([]usb.Port, error) {
	return func() ([]usb.Port, error) {
		ports, err := usb.List()
		if errors.Is(err, usb.ErrUnsupported) {
			ports, err = nil, nil
		}
		if err != nil {
			return nil, err
		}
		simulated, _ := sims.List(simDir)
		return append(ports, simulated...), nil
	}
}

// portsSink : ce que linkPorts appelle du gestionnaire des liaisons.
type portsSink interface {
	Ports([]usb.Port)
	Reload()
}

// linkPorts passe le dernier relevé USB au gestionnaire. Relevé en erreur
// (ioreg illisible) ou pas encore fait : afficheurs.json seul est relu ; les
// liaisons et les blocages restent (une liste vide fermerait tout et
// oublierait qu'un écran a été libéré pour être flashé).
func linkPorts(links portsSink, w *usb.Watcher) {
	ports, err, at := w.Ports()
	if err != nil || at.IsZero() {
		links.Reload()
		return
	}
	links.Ports(ports)
}

// watchLinks passe le relevé USB au gestionnaire toutes les 10 s, qu'il ait
// changé ou non : les ports perdus sont rouverts et afficheurs.json relu
// (une modification à la main est adoptée) seulement par cet appel.
func watchLinks(ctx context.Context, links *link.Manager, w *usb.Watcher, changed func()) {
	t := time.NewTicker(usb.DefaultEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			linkPorts(links, w)
			changed()
		}
	}
}

// samplesOf : les mesures gardées des quotas (vraies ou de démo), pour la
// rubrique quota_history des afficheurs.
func samplesOf(d web.QuotaDetails) func(string, time.Time) []display.Sample {
	return func(provider string, from time.Time) []display.Sample {
		return quotas.Samples(d.Since(provider, from))
	}
}
