//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/access"
	"github.com/jbwittner/agent_beacon/server/internal/displays"
	"github.com/jbwittner/agent_beacon/server/internal/usb"
)

// TestSimulateur : le simulateur console (displays/console, C++ de
// displays/common) relié par pty à un serveur de test qui joue la démo. Il
// doit être trouvé par le serveur (dossier des simulateurs du cache), reçu
// comme un écran (hello, instantanés), et ses gestes doivent arriver au
// cœur : une décision sur la permission de la démo, un acquittement.
// ./dev.sh e2e sim ; ni Claude ni opencode, aucun token.
func TestSimulateur(t *testing.T) {
	build := os.Getenv("BEACON_E2E_BUILD")
	if build == "" || !filepath.IsAbs(build) {
		t.Fatal("BEACON_E2E_BUILD (chemin absolu de .build) absent : lancer par ./dev.sh e2e sim")
	}
	logs := filepath.Join(build, "e2e", "sim-"+time.Now().Format("20060102-150405"))
	home := filepath.Join(logs, "home")
	must(t, os.MkdirAll(filepath.Join(home, "config"), 0o700))
	cfg := fmt.Sprintf(`{"logs":{"max_size_mb":5,"keep":1},"web":{"port":%d},"menubar":{"enabled":false},"opencode":{"enabled":false},"quotas":{"claude":{"enabled":false},"copilot":{"enabled":false}}}`, freePort(t))
	must(t, os.WriteFile(filepath.Join(home, "config", "config.json"), []byte(cfg), 0o600))
	// Les vraies cartes branchées sur le poste restent à l'écart : exclues
	// d'avance, le serveur de test ne les ouvre jamais (seul le simulateur
	// l'intéresse).
	real, _ := usb.List()
	excluded := []string{}
	for _, p := range real {
		excluded = append(excluded, p.Path)
	}
	cards, err := json.Marshal(map[string]any{"ports_exclus": excluded})
	must(t, err)
	must(t, os.WriteFile(filepath.Join(home, "config", displays.FileName), cards, 0o600))
	// CLAUDE_CONFIG_DIR vide : seules les sessions de la démo, pas celles du
	// poste (le cas du détail en dépend).
	must(t, os.MkdirAll(filepath.Join(home, "claude"), 0o700))
	env := append(os.Environ(), "AGENT_BEACON_HOME="+home, "CLAUDE_CONFIG_DIR="+filepath.Join(home, "claude"))
	keep := true
	defer func() {
		if !t.Failed() && !keep {
			os.RemoveAll(logs)
		} else {
			t.Logf("journal du serveur et sortie du simulateur gardés dans %s", logs)
		}
	}()

	// Serveur de test avec la démo (une permission décidable par tour).
	server := exec.Command(filepath.Join(build, "agent-beacon"), "serve", "-demo")
	server.Env = env
	must(t, server.Start())
	defer stopProcess(t, server, "serveur de test")
	waitUntil(t, "fichier d'accès du serveur de test", 10*time.Second, func() bool {
		_, err := access.Read(filepath.Join(home, "cache", access.FileName))
		return err == nil
	})

	// Simulateur : commandes sur l'entrée, sortie gardée.
	out := &screen{}
	sim := exec.Command(filepath.Join(build, "sim-console"), "-id", "sim-e2e")
	sim.Env = env
	sim.Stdout, sim.Stderr = io.MultiWriter(out, logFile(t, filepath.Join(logs, "simulateur.txt"))), out
	stdin, err := sim.StdinPipe()
	must(t, err)
	must(t, sim.Start())
	defer stopProcess(t, sim, "simulateur")
	say := func(cmd string) {
		t.Helper()
		_, err := io.WriteString(stdin, cmd+"\n")
		must(t, err)
	}

	// Le serveur relit le dossier des simulateurs toutes les 10 s.
	waitUntil(t, "simulateur relié par le serveur", 30*time.Second, func() bool {
		return strings.Contains(out.text(0), "== relié")
	})
	waitUntil(t, "un instantané avec les quotas de test", 10*time.Second, func() bool {
		return strings.Contains(out.text(0), "-- instantané") && strings.Contains(out.text(0), "(test)")
	})

	// Décision : « a 1 » tant que la permission de la démo n'est pas
	// décidée (la première demande peut être une question, ou absente).
	retry(t, "décision acceptée par le serveur", 90*time.Second, func() bool {
		mark := out.mark()
		say("a 1")
		time.Sleep(1500 * time.Millisecond)
		return strings.Contains(out.text(mark), "<- résultat decision demo/p") && strings.Contains(out.text(mark), " : ok")
	})
	serverLog := filepath.Join(home, "logs", "agent-beacon.log")
	waitUntil(t, "décision reçue par la source démo", 5*time.Second, func() bool {
		b, _ := os.ReadFile(serverLog)
		return strings.Contains(string(b), "demo : décision allow_once sur")
	})

	// Acquittement de la première notification.
	retry(t, "acquittement accepté par le serveur", 90*time.Second, func() bool {
		mark := out.mark()
		say("x 1")
		time.Sleep(1500 * time.Millisecond)
		return strings.Contains(out.text(mark), "<- résultat dismiss") && strings.Contains(out.text(mark), " : ok")
	})

	// Détail d'une session (S35) : « f 1 » ouvre le détail de la première
	// session listée ; le serveur envoie le champ focus (démo : prompt et
	// actions), puis « f » le ferme.
	retry(t, "détail d'une session reçu", 60*time.Second, func() bool {
		mark := out.mark()
		say("f 1")
		time.Sleep(2500 * time.Millisecond)
		return strings.Contains(out.text(mark), "focus : demo/") && strings.Contains(out.text(mark), " actions")
	})
	mark := out.mark()
	say("f")
	waitUntil(t, "détail fermé", 5*time.Second, func() bool { return strings.Contains(out.text(mark), "-> détail fermé : envoyé") })

	b, _ := os.ReadFile(serverLog)
	for _, want := range []string{"sim-e2e", "relié"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("journal du serveur sans %q", want)
		}
	}
	say("q")
	keep = false
}

// retry : ok jusqu'à vrai, ou échec après within.
func retry(t *testing.T, what string, within time.Duration, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("délai dépassé (%v) : %s", within, what)
		}
	}
}

func logFile(t *testing.T, path string) io.Writer {
	t.Helper()
	f, err := os.Create(path)
	must(t, err)
	t.Cleanup(func() { f.Close() })
	return f
}

// stopProcess : SIGTERM, puis tué après 10 s.
func stopProcess(t *testing.T, c *exec.Cmd, what string) {
	c.Process.Signal(syscall.SIGTERM)
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		c.Process.Kill()
		<-done
		t.Errorf("%s tué après SIGTERM sans effet", what)
	}
}
