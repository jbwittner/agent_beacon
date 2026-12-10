package main

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"os"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/config"
	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/logfile"
	"github.com/jbwittner/agent_beacon/server/internal/menubar"
	"github.com/jbwittner/agent_beacon/server/internal/quotas"
	"github.com/jbwittner/agent_beacon/server/internal/web"
)

// Réglages modifiés depuis la page (S16) : relus dans le fichier, validés,
// écrits d'un coup, puis appliqués à chaud clé par clé quand c'est possible
// (web.port demande un redémarrage : la page elle-même changerait de port).

// opencodeOff : raison montrée quand la source opencode est désactivée.
const opencodeOff = "désactivée (opencode.enabled = false)"

// liveConfig : la configuration du serveur en marche, vue et modifiée par
// l'onglet Réglages (web.ConfigEditor).
type liveConfig struct {
	path     string
	core     *core.Core
	logw     *logfile.Writer
	log      *log.Logger
	icon     *iconControl
	timeout  *atomic.Int64 // délai des demandes en nanosecondes (hooks, bouton)
	hooks    func() web.Check
	quotas   *quotas.Manager               // nil avec -demo : les quotas de test ne se règlent pas
	displays interface{ SetEnabled(bool) } // liaisons USB des afficheurs ; nil : rien à régler

	mu      sync.Mutex
	applied config.Config // ce qui tourne
	// windows : table des tailles de contexte qui tourne, lue sans verrou par
	// les rendus (page, instantanés) ; jamais modifiée en place.
	windows atomic.Pointer[config.ContextWindows]
}

// Form : le fichier tel qu'il est (une modification à la main y apparaît) ;
// illisible ou invalide : les réglages qui tournent.
func (l *liveConfig) Form() web.ConfigForm {
	l.mu.Lock()
	defer l.mu.Unlock()
	f := web.ConfigForm{Path: l.path, Fields: l.applied.Fields()}
	ver, err := config.ReadVersion(l.path)
	if err != nil {
		return f
	}
	f.Version, f.Found = ver, ver != config.Version(nil)
	if loaded, err := config.Load(l.path, false); err == nil {
		f.Fields = loaded.Config.Fields()
	}
	return f
}

// Save : version vérifiée, valeurs relues par-dessus le fichier, écriture,
// puis application de ce qui diffère de ce qui tourne.
func (l *liveConfig) Save(values url.Values, version string) (web.SaveResult, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var res web.SaveResult
	cur, err := config.ReadVersion(l.path)
	if err != nil {
		return res, err
	}
	if cur != version {
		return res, web.ErrConfigChanged
	}
	file, err := config.Load(l.path, false)
	if err != nil {
		return res, fmt.Errorf("%v (à corriger à la main)", err)
	}
	next, err := config.FromForm(file.Config, func(key string) (string, bool) {
		v, ok := values[key]
		if !ok || len(v) == 0 {
			return "", false
		}
		return v[0], true
	})
	if err != nil {
		return res, err
	}
	written := config.Changed(file.Config, next)
	if len(written) > 0 {
		if err := config.Save(l.path, config.Encode(next)); err != nil {
			return res, fmt.Errorf("écriture de %s : %w", l.path, err)
		}
		l.log.Printf("configuration : %s écrit (%v)", l.path, written)
	}
	res.Version, _ = config.ReadVersion(l.path)
	// Changed : ce qui est écrit, plus ce qui diffère encore de ce qui tourne
	// (fichier modifié à la main entre-temps) ; une clé à redémarrage déjà
	// écrite n'est pas redite.
	restart := map[string]bool{}
	for _, f := range next.Fields() {
		restart[f.Key] = f.Restart
	}
	running := config.Changed(l.applied, next) // ce qui diffère de ce qui tourne
	res.Changed = written
	for _, key := range running {
		if !restart[key] && !slices.Contains(res.Changed, key) {
			res.Changed = append(res.Changed, key)
		}
	}
	for _, key := range res.Changed {
		if restart[key] {
			res.Restart = append(res.Restart, key)
			continue
		}
		if !slices.Contains(running, key) {
			continue // écrite, déjà en marche
		}
		if note := l.apply(key, next); note != "" {
			res.Notes = append(res.Notes, note)
		}
	}
	// Ce qui demande un redémarrage garde son ancienne valeur dans ce qui
	// tourne.
	next.Web.Port = l.applied.Web.Port
	l.applied = next
	return res, nil
}

// ContextWindows : la table des tailles de contexte qui tourne (à lire
// seulement) ; nil : aucune.
func (l *liveConfig) ContextWindows() config.ContextWindows {
	if p := l.windows.Load(); p != nil {
		return *p
	}
	return nil
}

func (l *liveConfig) setWindows(w config.ContextWindows) { l.windows.Store(&w) }

// apply applique une clé ; renvoie ce qui reste à faire, s'il y a lieu.
func (l *liveConfig) apply(key string, c config.Config) string {
	switch key {
	case "logs.max_size_mb", "logs.keep":
		if l.logw != nil {
			if err := l.logw.SetLimits(int64(c.Logs.MaxSizeMB)<<20, c.Logs.Keep); err != nil {
				return err.Error()
			}
		}
	case "requests.timeout_s":
		d := time.Duration(c.Requests.TimeoutS) * time.Second
		l.core.SetTimeout(d)
		l.timeout.Store(int64(d))
		if l.hooks != nil {
			if st := l.hooks(); !st.OK && !st.Optional {
				return "Les hooks de Claude Code gardent l'ancien délai : les réinstaller (onglet Statut, bouton Réinstaller)."
			}
		}
	case "menubar.enabled":
		if l.icon != nil {
			l.icon.Set(c.Menubar.Enabled)
		}
	case "notifications.permission", "notifications.question", "notifications.failed", "notifications.done":
		l.core.SetDisabledNotices(disabledNotices(c.Notifications))
	case "opencode.enabled":
		if err := l.core.SetEnabled("opencode", c.Opencode.Enabled, opencodeOff); err != nil {
			return err.Error()
		}
	case "displays.enabled":
		if l.displays != nil {
			l.displays.SetEnabled(c.Displays.Enabled)
		}
	case "context.windows":
		l.setWindows(c.Context.Windows)
	case "quotas.claude.enabled", "quotas.claude.interval_min", "quotas.copilot.enabled", "quotas.copilot.interval_min", "quotas.stale_min":
		if l.quotas == nil {
			return key + " : sans effet avec -demo."
		}
		l.quotas.Apply(settingsFrom(c.Quotas))
	default:
		return key + " : pris en compte au prochain démarrage."
	}
	l.log.Printf("configuration : %s appliqué à chaud", key)
	return ""
}

// iconControl : l'icône de barre des menus, démarrée ou arrêtée en marche
// (menubar.enabled).
type iconControl struct {
	ctx  context.Context // vie du serveur
	cfg  func(enabled bool) (path, status string)
	args []string
	log  *log.Logger

	mu       sync.Mutex
	launcher *menubar.Launcher
	cancel   context.CancelFunc
	done     chan struct{}
	status   string
}

// Set lance (on) ou arrête l'icône.
func (ic *iconControl) Set(on bool) {
	ic.mu.Lock()
	defer ic.mu.Unlock()
	path, status := ic.cfg(on)
	ic.status = status
	if !on || path == "" {
		ic.stopLocked()
		ic.log.Print("icône : " + status)
		return
	}
	if ic.launcher != nil {
		return // déjà lancée
	}
	ctx, cancel := context.WithCancel(ic.ctx)
	l := &menubar.Launcher{Path: path, Args: ic.args, Log: ic.log}
	done := make(chan struct{})
	go func() {
		l.Run(ctx)
		close(done)
	}()
	ic.launcher, ic.cancel, ic.done = l, cancel, done
}

func (ic *iconControl) stopLocked() {
	if ic.launcher == nil {
		return
	}
	ic.cancel()
	<-ic.done
	ic.launcher, ic.cancel, ic.done = nil, nil, nil
}

// Stop arrête l'icône (arrêt du serveur) et attend sa fin.
func (ic *iconControl) Stop() {
	ic.mu.Lock()
	defer ic.mu.Unlock()
	ic.stopLocked()
}

// PID : pid de l'icône en marche, 0 sinon.
func (ic *iconControl) PID() int {
	ic.mu.Lock()
	defer ic.mu.Unlock()
	if ic.launcher == nil {
		return 0
	}
	return ic.launcher.PID()
}

// Status : ce qu'il en est de l'icône, pour la page.
func (ic *iconControl) Status() string {
	ic.mu.Lock()
	defer ic.mu.Unlock()
	return ic.status
}

// iconArgs : arguments de l'icône (adresse de la page, pid du serveur, et
// fichier d'accès pour la Pause, s'il a été écrit).
func iconArgs(url string, accessPath string) []string {
	args := []string{"-url", url, "-parent", strconv.Itoa(os.Getpid())}
	if accessPath != "" {
		args = append(args, "-acces", accessPath)
	}
	return args
}
