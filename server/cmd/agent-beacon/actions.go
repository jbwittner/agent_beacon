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
	"strings"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/access"
	"github.com/jbwittner/agent_beacon/server/internal/displays"
	"github.com/jbwittner/agent_beacon/server/internal/paths"
	"github.com/jbwittner/agent_beacon/server/internal/sources/claude"
	"github.com/jbwittner/agent_beacon/server/internal/web"
)

// HookBinary : nom du programme des hooks de Claude Code, à côté du serveur.
const HookBinary = "beacon-hook"

// errUnreachable : pas de serveur en marche à qui parler (pas d'acces.json,
// ou rien n'écoute à son adresse) ; la commande sort alors avec le code 3
// (./dev.sh flash flashe directement : personne ne tient le port).
var errUnreachable = errors.New("serveur injoignable")

// readAccess lit le fichier d'accès du serveur en marche.
func readAccess() (access.Access, error) {
	dir, err := paths.CacheDir()
	if err != nil {
		return access.Access{}, err
	}
	a, err := access.Read(filepath.Join(dir, access.FileName))
	if errors.Is(err, os.ErrNotExist) {
		return a, fmt.Errorf("%w : serveur arrêté (pas de fichier d'accès) : ./dev.sh status", errUnreachable)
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
	if err := postAction(web.DecisionPath, map[string]string{"request_id": id, "answer": answer, "message": *msg, "from": "commande"}); err != nil {
		return fmt.Errorf("demande %s : %w", id, err)
	}
	verb := "autorisée une fois"
	if answer == "deny" {
		verb = "refusée"
	}
	fmt.Printf("demande %s : %s\n", id, verb)
	return nil
}

// hooks : « agent-beacon hooks [print|install|uninstall|status] [-config f]
// [-hook chemin] [-settings fichier] ». print (défaut) affiche le bloc
// « hooks » pour un essai dans le settings.json d'un projet ; install,
// uninstall et status agissent sur ~/.claude/settings.json (ou -settings),
// sans toucher aux autres hooks, avec une sauvegarde avant chaque écriture.
func hooks(args []string) error {
	action := "print"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		action, args = args[0], args[1:]
	}
	switch action {
	case "print", "install", "uninstall", "status":
	default:
		return fmt.Errorf("hooks %s : print, install, uninstall ou status", action)
	}
	hookPath, settings := "", ""
	cfg, err := loadConfig("hooks "+action, args, func(fs *flag.FlagSet) {
		fs.StringVar(&hookPath, "hook", "", "chemin de beacon-hook (défaut : à côté de ce programme)")
		fs.StringVar(&settings, "settings", "", "settings.json de Claude Code (défaut : ~/.claude/settings.json, ou $CLAUDE_CONFIG_DIR)")
	})
	if err != nil {
		return err
	}
	if hookPath == "" {
		if hookPath, err = defaultHook(); err != nil {
			return err
		}
	}
	if !filepath.IsAbs(hookPath) {
		return fmt.Errorf("%s : chemin absolu attendu", hookPath)
	}
	timeout := time.Duration(cfg.Requests.TimeoutS) * time.Second
	if action == "print" {
		if _, err := os.Stat(hookPath); err != nil {
			fmt.Fprintf(os.Stderr, "attention : %v (./dev.sh build le compile)\n", err)
		}
		out, err := json.MarshalIndent(claude.Settings(hookPath, timeout), "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(out))
		return nil
	}
	h, err := newHooks(settings, hookPath, timeout)
	if err != nil {
		return err
	}
	switch action {
	case "status":
		st, err := h.Status()
		if err != nil {
			return err
		}
		fmt.Printf("hooks d'Agent Beacon dans %s : %s\n", h.Settings, st.Text())
		if st.State == claude.HooksOutdated {
			fmt.Printf("attendu : %s ; ./dev.sh hooks install les remet à jour\n", hookPath)
		}
	case "install":
		if _, err := os.Stat(hookPath); err != nil {
			return fmt.Errorf("%v : ./dev.sh build ou ./dev.sh install d'abord", err)
		}
		changed, err := h.Install()
		if err != nil {
			return err
		}
		if !changed {
			fmt.Printf("hooks d'Agent Beacon déjà installés dans %s : rien à faire\n", h.Settings)
			return nil
		}
		fmt.Printf("hooks d'Agent Beacon installés dans %s (beacon-hook : %s)\n", h.Settings, hookPath)
		fmt.Printf("ancien fichier sauvegardé dans %s ; autres hooks laissés tels quels\n", h.BackupDir)
	case "uninstall":
		changed, err := h.Uninstall()
		if err != nil {
			return err
		}
		if !changed {
			fmt.Printf("aucun hook d'Agent Beacon dans %s : rien à faire\n", h.Settings)
			return nil
		}
		fmt.Printf("hooks d'Agent Beacon retirés de %s (ancien fichier sauvegardé dans %s)\n", h.Settings, h.BackupDir)
	}
	return nil
}

// defaultHook : beacon-hook à côté de ce programme (le service, ou .build).
func defaultHook() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return filepath.Join(filepath.Dir(exe), HookBinary), nil
}

// newHooks : l'installation des hooks dans settings (vide :
// settings.json du dossier de Claude Code), sauvegardes dans le cache.
func newHooks(settings, hookPath string, timeout time.Duration) (*claude.Hooks, error) {
	if settings == "" {
		dir, err := claude.ConfigDir()
		if err != nil {
			return nil, err
		}
		settings = filepath.Join(dir, "settings.json")
	}
	cache, err := paths.CacheDir()
	if err != nil {
		return nil, err
	}
	return &claude.Hooks{Settings: settings, Hook: hookPath, Timeout: timeout, BackupDir: filepath.Join(cache, claude.BackupDirName)}, nil
}

// hooksCheck : l'état des hooks de Claude Code pour la page de suivi,
// relu dans settings.json à chaque affichage.
func hooksCheck(timeout func() time.Duration) func() web.Check {
	hookPath, err := defaultHook()
	var h *claude.Hooks
	if err == nil {
		h, err = newHooks("", hookPath, timeout())
	}
	return func() web.Check {
		if err != nil {
			return web.Check{Text: err.Error()}
		}
		hh := *h
		hh.Timeout = timeout() // réglage modifiable en marche ; copie : appelée de plusieurs flux à la fois
		st, err := hh.Status()
		switch {
		case err != nil:
			return web.Check{Text: err.Error()}
		case st.State == claude.HooksInstalled:
			return web.Check{OK: true, Text: fmt.Sprintf("dans %s, vers %s", h.Settings, hookPath)}
		case st.State == claude.HooksAbsent:
			return web.Check{Optional: true, Text: fmt.Sprintf("dans %s : sessions vues seulement par sessions/<pid>.json, sans demandes ; ./dev.sh hooks install", h.Settings)}
		}
		return web.Check{Text: fmt.Sprintf("dans %s, %s ; attendu %s : ./dev.sh hooks install", h.Settings, st.Text(), hookPath)}
	}
}

// postAction envoie une action au serveur en marche, avec le jeton local.
func postAction(path string, payload any) error {
	a, err := readAccess()
	if err != nil {
		return err
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequest(http.MethodPost, a.Endpoint(path), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	a.Set(req)
	client := &http.Client{Timeout: time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%w : %v", errUnreachable, err)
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
		return errors.New(res.Error)
	}
	return nil
}

// dismiss : « agent-beacon dismiss <notification> », acquitte une
// notification du serveur en marche (une permission acquittée reste en
// attente : rien n'est refusé).
func dismiss(args []string) error {
	fs := flag.NewFlagSet("dismiss", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "usage : agent-beacon dismiss <notification>")
		fmt.Fprintln(fs.Output(), "  <notification> : identifiant montré par la page de suivi (claude-code/r3, claude-code/<session>#<n>…)")
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return errors.New("notification attendue")
	}
	id := fs.Arg(0)
	if err := postAction(web.DismissPath, map[string]string{"id": id}); err != nil {
		return fmt.Errorf("notification %s : %w", id, err)
	}
	fmt.Printf("notification %s : acquittée\n", id)
	return nil
}

// hooksAction : le bouton Installer / Retirer des hooks de la page, comme
// agent-beacon hooks install | uninstall (beacon-hook à côté du serveur).
func hooksAction(timeout func() time.Duration) func(install bool) (string, error) {
	return func(install bool) (string, error) {
		hookPath, err := defaultHook()
		if err != nil {
			return "", err
		}
		h, err := newHooks("", hookPath, timeout())
		if err != nil {
			return "", err
		}
		if !install {
			changed, err := h.Uninstall()
			switch {
			case err != nil:
				return "", err
			case !changed:
				return fmt.Sprintf("Aucun hook d'Agent Beacon dans %s : rien à retirer.", h.Settings), nil
			}
			return fmt.Sprintf("Hooks d'Agent Beacon retirés de %s (sauvegarde dans le cache).", h.Settings), nil
		}
		if _, err := os.Stat(hookPath); err != nil {
			return "", fmt.Errorf("beacon-hook introuvable (%v) : ./dev.sh install d'abord", err)
		}
		changed, err := h.Install()
		switch {
		case err != nil:
			return "", err
		case !changed:
			return fmt.Sprintf("Hooks d'Agent Beacon déjà installés dans %s : rien à faire.", h.Settings), nil
		}
		return fmt.Sprintf("Hooks d'Agent Beacon installés dans %s (sauvegarde dans le cache).", h.Settings), nil
	}
}

// afficheur : « agent-beacon afficheur liberer|reprendre <port> », libère un
// port d'afficheur du serveur en marche (esptool peut l'ouvrir pour flasher)
// ou le lui rend ; « agent-beacon afficheur attendu <modèle> <version> » note
// le firmware que ./dev.sh vient de compiler pour ce modèle (F45 : le serveur
// signale un écran qui en tourne un autre), sans serveur en marche.
func afficheur(args []string) error {
	if len(args) == 3 && args[0] == "attendu" {
		cache, err := paths.CacheDir()
		if err != nil {
			return err
		}
		if err := displays.RecordExpected(filepath.Join(cache, displays.ExpectedFile), args[1], args[2]); err != nil {
			return fmt.Errorf("afficheur attendu : %w", err)
		}
		return nil
	}
	if len(args) != 2 || (args[0] != "liberer" && args[0] != "reprendre") {
		return errors.New("usage : agent-beacon afficheur liberer|reprendre <port> | attendu <modèle> <version>")
	}
	op, port := args[0], args[1]
	if err := postAction(web.DisplayPath, map[string]string{"op": op, "port": port}); err != nil {
		return fmt.Errorf("afficheur : %w", err)
	}
	if op == "liberer" {
		fmt.Printf("%s libéré : le serveur ne l'ouvre plus avant « agent-beacon afficheur reprendre » ou un rebranchement\n", port)
	} else {
		fmt.Printf("%s repris : le serveur le rouvre\n", port)
	}
	return nil
}

// pause : « agent-beacon pause on|off », met le serveur en marche en pause
// (aucune décision acceptée, la surveillance continue) ou la lève.
func pause(args []string) error {
	if len(args) != 1 || (args[0] != "on" && args[0] != "off") {
		return errors.New("usage : agent-beacon pause on|off")
	}
	on := args[0] == "on"
	if err := postAction(web.PausePath, map[string]any{"paused": on, "from": "commande"}); err != nil {
		return fmt.Errorf("pause : %w", err)
	}
	if on {
		fmt.Println("en pause : aucune décision acceptée, la surveillance continue")
	} else {
		fmt.Println("pause levée : décisions de nouveau acceptées")
	}
	return nil
}
