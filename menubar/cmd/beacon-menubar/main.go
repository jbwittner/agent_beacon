// Commande beacon-menubar : l'icône d'Agent Beacon dans la barre des menus
// de macOS. Lancée et relancée par le serveur (agent-beacon), qui lui donne
// l'adresse de sa page de suivi :
//
//	beacon-menubar -url http://127.0.0.1:7342/ [-parent pid]
//
// Elle suit l'état du serveur (/api/events) : nombre de demandes en attente à
// côté de l'icône, sessions, sources, pause. Menu : ouvrir la page de suivi,
// quitter. « Quitter Agent Beacon » arrête le serveur (SIGTERM au processus
// parent, s'il est bien celui donné par -parent), puis l'icône ; lancée à la
// main, elle ne quitte qu'elle-même. Lecture seule : la pause viendra avec
// les actions à jeton. Compilée à part (cgo, AppKit) pour que le serveur
// reste en Go pur. Voir docs/interface.md.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"fyne.io/systray"

	"github.com/jbwittner/agent_beacon/menubar/internal/feed"
	"github.com/jbwittner/agent_beacon/menubar/internal/icon"
	"github.com/jbwittner/agent_beacon/menubar/internal/menu"
)

func main() {
	url := flag.String("url", "http://127.0.0.1:7342/", "page de suivi du serveur")
	parent := flag.Int("parent", 0, "pid du serveur qui a lancé l'icône (Quitter l'arrête)")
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
	systray.Run(func() { ready(ctx, *url, *parent) }, nil)
	cancel()
}

// ready : construit l'icône et le menu, puis suit le serveur.
func ready(ctx context.Context, url string, parent int) {
	tpl := icon.Template()
	systray.SetTemplateIcon(tpl, tpl)
	systray.SetTooltip("Agent Beacon")

	requests := systray.AddMenuItem("Connexion au serveur…", "")
	sessions := systray.AddMenuItem("", "")
	sources := systray.AddMenuItem("", "")
	paused := systray.AddMenuItem("En pause : aucune décision acceptée", "")
	for _, m := range []*systray.MenuItem{requests, sessions, sources, paused} {
		m.Disable()
	}
	sessions.Hide()
	sources.Hide()
	paused.Hide()
	systray.AddSeparator()
	open := systray.AddMenuItem("Ouvrir la page de suivi", url)
	systray.AddSeparator()
	ownsServer := parent > 0 && parent == os.Getppid()
	quitLabel := "Quitter l'icône"
	if ownsServer {
		quitLabel = "Quitter Agent Beacon"
	}
	quit := systray.AddMenuItem(quitLabel, "")

	go func() {
		for {
			select {
			case <-open.ClickedCh:
				if err := exec.Command("open", url).Start(); err != nil {
					fmt.Println("ouverture de la page impossible :", err)
				}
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
		feed.Follow(ctx, url, func(u feed.Update) {
			if u.Connected != connected {
				connected = u.Connected
				if connected {
					fmt.Println("connectée à", url)
				} else {
					fmt.Println("serveur injoignable :", u.Err)
				}
			}
			show(menu.For(u), requests, sessions, sources, paused)
		})
	}()
}

func show(l menu.Labels, requests, sessions, sources, paused *systray.MenuItem) {
	systray.SetTitle(l.Title)
	systray.SetTooltip(l.Tooltip)
	requests.SetTitle(l.Requests)
	sessions.SetTitle(l.Sessions)
	sessions.Show()
	if l.Sources != "" {
		sources.SetTitle(l.Sources)
		sources.Show()
	} else {
		sources.Hide()
	}
	if l.Paused {
		paused.Show()
	} else {
		paused.Hide()
	}
}
