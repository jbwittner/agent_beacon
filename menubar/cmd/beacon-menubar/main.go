// Commande beacon-menubar : l'icône d'Agent Beacon dans la barre des menus
// de macOS. Lancée et relancée par le serveur (agent-beacon), qui lui donne
// l'adresse de sa page de suivi et son fichier d'accès :
//
//	beacon-menubar -url http://127.0.0.1:7342/ [-parent pid] [-acces fichier]
//
// Elle suit l'état du serveur (/api/events) : nombre de demandes en attente à
// côté de l'icône, sessions, sources, pause, quotas (une ligne par fenêtre de chaque
// fournisseur, écrite par le serveur ; l'icône prend la couleur du niveau
// d'alerte donné par le serveur : orange en alerte, rouge critique). Menu : Pause / Reprendre (action à jeton, lu dans -acces),
// ouvrir la page de suivi, quitter. « Quitter Agent Beacon » arrête le
// serveur (SIGTERM au processus parent, s'il est bien celui donné par
// -parent), puis l'icône ; lancée à la main, elle ne quitte qu'elle-même.
// Compilée à part (cgo, AppKit) pour que le serveur reste en Go pur. Voir
// docs/interface.md.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"

	"fyne.io/systray"

	"github.com/jbwittner/agent_beacon/menubar/internal/control"
	"github.com/jbwittner/agent_beacon/menubar/internal/feed"
	"github.com/jbwittner/agent_beacon/menubar/internal/icon"
	"github.com/jbwittner/agent_beacon/menubar/internal/menu"
)

func main() {
	url := flag.String("url", "http://127.0.0.1:7342/", "page de suivi du serveur")
	parent := flag.Int("parent", 0, "pid du serveur qui a lancé l'icône (Quitter l'arrête)")
	accessPath := flag.String("acces", "", "fichier d'accès du serveur (acces.json : jeton de la Pause) ; vide : Pause inactive")
	flag.Parse()

	ctx, cancel := context.WithCancel(context.Background())
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, os.Interrupt)
	go func() {
		<-sig
		systray.Quit()
	}()
	// systray.Run garde le fil principal pour AppKit et rend la main après
	// systray.Quit.
	systray.Run(func() { ready(ctx, *url, *parent, *accessPath) }, nil)
	cancel()
}

// items : les entrées du menu mises à jour par le flux.
type items struct {
	requests, sessions, sources, displays, paused, quotasTitle, pause *systray.MenuItem
	quotas                                                            [menu.MaxQuotaLines]*systray.MenuItem
}

// ready : construit l'icône et le menu, puis suit le serveur.
func ready(ctx context.Context, url string, parent int, accessPath string) {
	tpl := icon.Template()
	systray.SetTemplateIcon(tpl, tpl)
	systray.SetTooltip("Agent Beacon")

	it := items{
		requests: systray.AddMenuItem("Connexion au serveur…", ""),
		sessions: systray.AddMenuItem("", ""),
		sources:  systray.AddMenuItem("", ""),
		displays: systray.AddMenuItem("", ""),
		paused:   systray.AddMenuItem("En pause : aucune décision acceptée", ""),
	}
	// Une barre sépare les quotas de l'état du serveur au-dessus. Les entrées
	// de quota sont créées ici, une fois : systray ne sait qu'en cacher ou en
	// montrer.
	systray.AddSeparator()
	it.quotasTitle = systray.AddMenuItem("Quotas", "")
	for i := range it.quotas {
		it.quotas[i] = systray.AddMenuItem("", "")
		it.quotas[i].Disable()
		it.quotas[i].Hide()
	}
	for _, m := range []*systray.MenuItem{it.requests, it.sessions, it.sources, it.displays, it.paused, it.quotasTitle} {
		m.Disable()
	}
	it.sessions.Hide()
	it.sources.Hide()
	it.displays.Hide()
	it.paused.Hide()
	it.quotasTitle.Hide()
	systray.AddSeparator()
	it.pause = systray.AddMenuItem(menu.PauseOn, "plus aucune décision acceptée, la surveillance continue")
	it.pause.Disable()
	if accessPath == "" {
		it.pause.Hide() // pas de jeton : pas d'action
	}
	open := systray.AddMenuItem("Ouvrir la page de suivi", url)
	systray.AddSeparator()
	ownsServer := parent > 0 && parent == os.Getppid()
	quitLabel := "Quitter l'icône"
	if ownsServer {
		quitLabel = "Quitter Agent Beacon"
	}
	quit := systray.AddMenuItem(quitLabel, "")

	// paused : dernier état connu, pour savoir quoi demander au clic.
	var mu sync.Mutex
	paused := false

	go func() {
		for {
			select {
			case <-open.ClickedCh:
				if err := exec.Command("open", url).Start(); err != nil {
					fmt.Println("ouverture de la page impossible :", err)
				}
			case <-it.pause.ClickedCh:
				mu.Lock()
				want := !paused
				mu.Unlock()
				if err := control.SetPaused(ctx, accessPath, want); err != nil {
					fmt.Println("pause impossible :", err)
				}
				// le nouvel état revient par le flux
			case <-quit.ClickedCh:
				if ownsServer {
					fmt.Println("Quitter : arrêt du serveur demandé")
					syscall.Kill(parent, syscall.SIGTERM)
				}
				systray.Quit()
				return
			case <-ctx.Done():
				return
			}
		}
	}()

	go func() {
		connected := false
		level := ""
		feed.Follow(ctx, url, func(u feed.Update) {
			if u.Connected != connected {
				connected = u.Connected
				if connected {
					fmt.Println("connectée à", url)
				} else {
					fmt.Println("serveur injoignable :", u.Err)
				}
			}
			l := menu.For(u)
			mu.Lock()
			paused = l.Paused
			mu.Unlock()
			if l.AlertLevel != level {
				level = l.AlertLevel
				setIcon(level)
			}
			show(l, it, accessPath != "")
		})
	}()
}

// setIcon : gabarit sans alerte, icône colorée sinon.
func setIcon(level string) {
	switch level {
	case "critical":
		systray.SetIcon(icon.Colored(icon.Critical))
	case "warning":
		systray.SetIcon(icon.Colored(icon.Warning))
	default:
		tpl := icon.Template()
		systray.SetTemplateIcon(tpl, tpl)
	}
}

func show(l menu.Labels, it items, canPause bool) {
	systray.SetTitle(l.Title)
	systray.SetTooltip(l.Tooltip)
	it.requests.SetTitle(l.Requests)
	it.sessions.SetTitle(l.Sessions)
	it.sessions.Show()
	toggle(it.sources, l.Sources)
	toggle(it.displays, l.Displays)
	if len(l.Quotas) > 0 {
		it.quotasTitle.Show()
	} else {
		it.quotasTitle.Hide()
	}
	for i, m := range it.quotas {
		if i < len(l.Quotas) {
			toggle(m, l.Quotas[i])
		} else {
			m.Hide()
		}
	}
	if l.Paused {
		it.paused.Show()
	} else {
		it.paused.Hide()
	}
	if !canPause {
		return
	}
	if l.Pause == "" {
		it.pause.Disable()
		return
	}
	it.pause.SetTitle(l.Pause)
	it.pause.Enable()
}

// toggle : montre l'entrée avec ce titre, ou la cache s'il est vide.
func toggle(m *systray.MenuItem, title string) {
	if title == "" {
		m.Hide()
		return
	}
	m.SetTitle(title)
	m.Show()
}
