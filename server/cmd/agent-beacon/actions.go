package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/access"
	"github.com/jbwittner/agent_beacon/server/internal/paths"
	"github.com/jbwittner/agent_beacon/server/internal/sources/claude"
	"github.com/jbwittner/agent_beacon/server/internal/web"
)

// HookBinary : nom du programme des hooks de Claude Code, à côté du serveur.
const HookBinary = "beacon-hook"

// readAccess lit le fichier d'accès du serveur en marche.
func readAccess() (access.Access, error) {
	dir, err := paths.CacheDir()
	if err != nil {
		return access.Access{}, err
	}
	a, err := access.Read(filepath.Join(dir, access.FileName))
	if errors.Is(err, os.ErrNotExist) {
		return a, errors.New("serveur arrêté (pas de fichier d'accès) : ./dev.sh status")
	}
	return a, err
}

// decide : « agent-beacon decide [-m message] <demande> <allow|deny> »,
// décision envoyée au serveur en marche avec le jeton local.
func decide(args []string) error {
	fs := flag.NewFlagSet("decide", flag.ContinueOnError)
	msg := fs.String("m", "", "message joint au refus, transmis à l'agent")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "usage : agent-beacon decide [-m message] <demande> <allow|deny>")
		fmt.Fprintln(fs.Output(), "  <demande> : identifiant montré par la page de suivi (claude-code/r3…)")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 2 {
		fs.Usage()
		return errors.New("demande et réponse attendues")
	}
	id, answer := fs.Arg(0), fs.Arg(1)
	switch answer {
	case "allow", "allow_once":
		answer = "allow_once"
	case "deny":
	default:
		return fmt.Errorf("réponse %q : allow ou deny", answer)
	}
	a, err := readAccess()
	if err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]string{"request_id": id, "answer": answer, "message": *msg, "from": "commande"})
	req, err := http.NewRequest(http.MethodPost, a.Endpoint(web.DecisionPath), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	a.Set(req)
	client := &http.Client{Timeout: time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("serveur injoignable : %v", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var res struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	json.Unmarshal(data, &res)
	if resp.StatusCode != http.StatusOK || !res.OK {
		if res.Error == "" {
			res.Error = fmt.Sprintf("%s %s", resp.Status, bytes.TrimSpace(data))
		}
		return fmt.Errorf("demande %s : %s", id, res.Error)
	}
	verb := "autorisée une fois"
	if answer == "deny" {
		verb = "refusée"
	}
	fmt.Printf("demande %s : %s\n", id, verb)
	return nil
}

// hooks : « agent-beacon hooks [-config f] [-hook chemin] », le bloc
// « hooks » de settings.json qui branche Claude Code sur le serveur, pour
// un essai (settings.json d'un projet) ; l'installation dans
// ~/.claude/settings.json arrive avec S9.
func hooks(args []string) error {
	hookPath := ""
	cfg, err := loadConfig("hooks", args, func(fs *flag.FlagSet) {
		fs.StringVar(&hookPath, "hook", "", "chemin de beacon-hook (défaut : à côté de ce programme)")
	})
	if err != nil {
		return err
	}
	if hookPath == "" {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		if real, err := filepath.EvalSymlinks(exe); err == nil {
			exe = real
		}
		hookPath = filepath.Join(filepath.Dir(exe), HookBinary)
	}
	if !filepath.IsAbs(hookPath) {
		return fmt.Errorf("%s : chemin absolu attendu", hookPath)
	}
	if _, err := os.Stat(hookPath); err != nil {
		fmt.Fprintf(os.Stderr, "attention : %v (./dev.sh build le compile)\n", err)
	}
	out, err := json.MarshalIndent(claude.Settings(hookPath, time.Duration(cfg.Requests.TimeoutS)*time.Second), "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	return nil
}
