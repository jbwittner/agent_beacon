// Commande agent-beacon : le serveur local d'Agent Beacon.
//
//	agent-beacon [-config fichier]          lance le serveur (Ctrl-C ou SIGTERM pour l'arrêter)
//	agent-beacon check [-config fichier]    vérifie la configuration et les outils, puis s'arrête
//	agent-beacon devices                    liste les afficheurs branchés, sans ouvrir leur port
//	agent-beacon version                    affiche la version
//
// Le serveur tient un verrou (une instance par utilisateur), écrit son
// journal plafonné dans paths.LogDir, et le recopie sur la sortie d'erreur
// quand elle est un terminal. Voir docs/serveur.md.
package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"text/tabwriter"

	"forgejo.wittner.tech/jbwittner/agent_beacon/server/internal/config"
	"forgejo.wittner.tech/jbwittner/agent_beacon/server/internal/logfile"
	"forgejo.wittner.tech/jbwittner/agent_beacon/server/internal/paths"
	"forgejo.wittner.tech/jbwittner/agent_beacon/server/internal/presence"
	"forgejo.wittner.tech/jbwittner/agent_beacon/server/internal/single"
	"forgejo.wittner.tech/jbwittner/agent_beacon/server/internal/usb"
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
	case "version":
		fmt.Println(version)
	default:
		err = fmt.Errorf("commande inconnue %q (serve, check, devices, version)", cmd)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "agent-beacon :", err)
		os.Exit(1)
	}
}

// loadConfig lit -config, ou config.json du dossier de configuration.
func loadConfig(name string, args []string) (config.Loaded, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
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

func toolResults() []presence.Result {
	home, _ := os.UserHomeDir()
	return presence.Check(presence.Agents(home, os.Getenv))
}

func serve(args []string) error {
	cfg, err := loadConfig("serve", args)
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
	var out io.Writer = file
	if isTerminal(os.Stderr) {
		out = io.MultiWriter(file, os.Stderr)
	}
	logger := log.New(out, "", log.LstdFlags)

	logger.Printf("agent-beacon %s démarré (pid %d)", version, os.Getpid())
	logger.Print(describe(cfg))
	logger.Printf("journal : %s (%d Mo, %d anciens gardés)", logPath, cfg.Logs.MaxSizeMB, cfg.Logs.Keep)
	for _, r := range toolResults() {
		logger.Print(r.Line())
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	sig := <-stop
	logger.Printf("arrêt (%v)", sig)
	return nil
}

// check : configuration et outils, sans verrou ni journal (utilisable pendant
// que le service tourne). Configuration invalide : erreur.
func check(args []string) error {
	cfg, err := loadConfig("check", args)
	if err != nil {
		return err
	}
	fmt.Println(describe(cfg))
	fmt.Printf("  logs.max_size_mb = %d\n  logs.keep        = %d\n", cfg.Logs.MaxSizeMB, cfg.Logs.Keep)
	for _, r := range toolResults() {
		fmt.Println(r.Line())
	}
	return nil
}

func devices(args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("argument en trop : %s", args[0])
	}
	ports, err := usb.List()
	if err != nil {
		return err
	}
	if len(ports) == 0 {
		fmt.Println("Aucun port série USB.")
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
