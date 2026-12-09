//go:build e2e

// Tests de bout en bout avec le vrai Claude Code : ./dev.sh e2e.
//
// Un serveur agent-beacon de test tourne à part (AGENT_BEACON_HOME dans un
// dossier temporaire, autre port, sans icône), un projet d'essai déclare
// beacon-hook dans son .claude/settings.json, et un vrai « claude » interactif
// (modèle haiku) tourne dans un terminal virtuel. Le test tape les messages
// et les réponses aux dialogues (Entrée, Échap…) comme au clavier, et vérifie
// sur l'état du serveur (/api/etat) et sur le disque que chaque cas se passe
// comme prévu. Il faut un Claude Code connecté ; chaque passage consomme un
// peu de tokens. Jamais lancé par ./dev.sh test.
//
// En cas d'échec, l'écran de Claude et le journal du serveur sont gardés dans
// .build/e2e/ (le chemin est affiché).
package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/access"
	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/pty"
)

// Délais.
const (
	serverTimeoutS = 10               // requests.timeout_s du serveur de test (minimum accepté)
	stepTimeout    = 90 * time.Second // une étape (réponse de haiku comprise)
	poll           = 100 * time.Millisecond
)

// env : le banc d'essai partagé par les cas, dans l'ordre.
type env struct {
	build   string // dossier des programmes (.build)
	home    string // AGENT_BEACON_HOME du serveur de test
	project string // projet d'essai, dossier de travail de Claude
	files   string // fichiers créés par les commandes des cas
	logs    string // écran et journal gardés

	server *exec.Cmd
	acc    access.Access

	claude *exec.Cmd
	master *os.File
	scr    *screen
}

var bench *env

func TestMain(m *testing.M) {
	code := m.Run()
	if bench != nil {
		bench.stop()
	}
	os.Exit(code)
}

// setup monte le banc au premier cas.
func setup(t *testing.T) *env {
	t.Helper()
	if bench != nil {
		return bench
	}
	build := os.Getenv("BEACON_E2E_BUILD")
	if build == "" || !filepath.IsAbs(build) {
		t.Fatal("BEACON_E2E_BUILD (chemin absolu de .build) absent : lancer par ./dev.sh e2e")
	}
	if _, err := exec.LookPath("claude"); err != nil {
		t.Fatal("claude introuvable dans le PATH")
	}
	e := &env{build: build}
	stamp := time.Now().Format("20060102-150405")
	e.logs = filepath.Join(build, "e2e", stamp)
	e.home = filepath.Join(e.logs, "home")
	e.project = filepath.Join(build, "e2e", "projet") // fixe : la confiance de Claude reste acquise
	e.files = filepath.Join(os.TempDir(), "beacon-e2e-"+stamp)
	for _, d := range []string{e.home + "/config", e.project + "/.claude", e.files} {
		must(t, os.MkdirAll(d, 0o700))
	}
	bench = e

	port := freePort(t)
	cfg := fmt.Sprintf(`{"logs":{"max_size_mb":5,"keep":1},"requests":{"timeout_s":%d},"web":{"port":%d},"menubar":{"enabled":false},"opencode":{"enabled":false},"displays":{"enabled":false},"quotas":{"claude":{"enabled":false},"copilot":{"enabled":false}}}`, serverTimeoutS, port)
	must(t, os.WriteFile(filepath.Join(e.home, "config", "config.json"), []byte(cfg), 0o600))

	// Hooks du projet d'essai, vers le beacon-hook compilé.
	out, err := e.cmd("agent-beacon", "hooks", "-hook", filepath.Join(build, "beacon-hook")).Output()
	must(t, err)
	must(t, os.WriteFile(filepath.Join(e.project, ".claude", "settings.json"), out, 0o600))
	must(t, os.WriteFile(filepath.Join(e.project, "CLAUDE.md"), []byte(projectRules), 0o600))

	e.startServer(t)
	e.startClaude(t)
	return e
}

// projectRules : consignes du projet d'essai, pour que haiku fasse
// exactement ce que demande chaque cas.
const projectRules = `# Projet d'essai d'Agent Beacon

Ce dossier sert aux tests automatiques. Règles :

- Quand on te demande de lancer une commande, lance-la telle quelle avec l'outil Bash, en un seul appel, sans la modifier, sans rien vérifier avant ni après, sans autre outil.
- Si la commande est refusée, ne réessaie pas et ne propose rien : réponds seulement « refusé » suivi du message de refus s'il y en a un.
- Réponses courtes, une ligne.
`

func (e *env) cmd(name string, args ...string) *exec.Cmd {
	c := exec.Command(filepath.Join(e.build, name), args...)
	c.Env = append(os.Environ(), "AGENT_BEACON_HOME="+e.home)
	return c
}

func (e *env) startServer(t *testing.T) {
	t.Helper()
	e.server = e.cmd("agent-beacon", "serve")
	must(t, e.server.Start())
	path := filepath.Join(e.home, "cache", access.FileName)
	waitUntil(t, "fichier d'accès du serveur de test", 10*time.Second, func() bool {
		a, err := access.Read(path)
		if err == nil {
			e.acc = a
		}
		return err == nil
	})
	waitUntil(t, "source claude-code branchée", 10*time.Second, func() bool {
		s, err := e.state()
		return err == nil && len(s.Sources) > 0 && s.Sources[0].Health.State == core.OK
	})
}

// stopServer arrête le serveur de test (SIGTERM : il retire son fichier
// d'accès).
func (e *env) stopServer(t *testing.T) {
	t.Helper()
	if e.server == nil {
		return
	}
	e.server.Process.Signal(syscall.SIGTERM)
	done := make(chan error, 1)
	go func() { done <- e.server.Wait() }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		e.server.Process.Kill()
		<-done
		t.Error("serveur de test tué après SIGTERM sans effet")
	}
	e.server = nil
}

// claudeEnv : l'environnement d'un claude lancé depuis un terminal ordinaire
// (sans les variables d'une session Claude parente), branché sur le serveur
// de test.
func (e *env) claudeEnv() []string {
	var out []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		session := k == "CLAUDECODE" || (strings.HasPrefix(k, "CLAUDE_CODE_") &&
			k != "CLAUDE_CODE_OAUTH_TOKEN" && !strings.HasPrefix(k, "CLAUDE_CODE_USE_")) // garder l'authentification (CI)
		if session || k == "TERM" || k == "AGENT_BEACON_HOME" {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "TERM=xterm-256color", "AGENT_BEACON_HOME="+e.home)
}

func (e *env) startClaude(t *testing.T) {
	t.Helper()
	// Réglages du projet d'essai seulement : si les hooks d'Agent Beacon sont
	// aussi installés dans ~/.claude/settings.json (./dev.sh hooks install),
	// beacon-hook tournerait deux fois par événement et chaque permission
	// ferait deux demandes.
	c := exec.Command("claude", "--model", "haiku", "--permission-mode", "default", "--setting-sources", "project,local")
	c.Dir = e.project
	c.Env = e.claudeEnv()
	master, err := pty.Start(c, 40, 140)
	must(t, err)
	e.claude, e.master, e.scr = c, master, &screen{}
	go io.Copy(e.scr, master)

	// Prêt quand la session apparaît (SessionStart) ; le dialogue de
	// confiance du dossier, au premier lancement, est accepté. Claude non
	// connecté : arrêt tout de suite, avec la raison.
	trusted := false
	waitUntil(t, "session Claude sur le serveur", stepTimeout, func() bool {
		if !trusted && e.scr.contains(0, "trust") {
			trusted = true
			time.Sleep(time.Second) // dialogue affiché en entier
			if e.scr.contains(0, "No, exit") {
				// Claude ≥ 2.1.33x, dossier qui déclare des hooks : « No, exit »
				// est le choix par défaut, « Yes » est en dessous.
				e.keys(t, "\x1b[B")
				time.Sleep(300 * time.Millisecond)
			}
			e.keys(t, "\r")
		}
		if e.scr.contains(0, "select login method") || e.scr.contains(0, "invalid api key") || e.scr.contains(0, "please run /login") {
			t.Fatalf("Claude n'est pas connecté (claude /login, ou CLAUDE_CODE_OAUTH_TOKEN / ANTHROPIC_API_KEY en CI) :\n%s", e.scr.text(0))
		}
		_, ok := e.session()
		return ok
	})
	time.Sleep(2 * time.Second) // la zone de saisie s'affiche
}

func (e *env) stop() {
	if e.claude != nil {
		e.claude.Process.Signal(syscall.SIGTERM)
		done := make(chan struct{})
		go func() { e.claude.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			e.claude.Process.Kill()
		}
		e.master.Close()
		os.WriteFile(filepath.Join(e.logs, "ecran.txt"), []byte(e.scr.text(0)), 0o600)
	}
	if e.server != nil {
		e.server.Process.Signal(syscall.SIGTERM)
		e.server.Wait()
	}
	os.RemoveAll(e.files)
	fmt.Printf("écran de Claude et journal du serveur : %s\n", e.logs)
}

// --- état du serveur --------------------------------------------------------

func (e *env) state() (core.Snapshot, error) {
	var s core.Snapshot
	resp, err := http.Get(e.acc.Endpoint("api/etat"))
	if err != nil {
		return s, err
	}
	defer resp.Body.Close()
	return s, json.NewDecoder(resp.Body).Decode(&s)
}

// request : la seule demande ouverte, attendue.
func (e *env) request(t *testing.T) core.Request {
	t.Helper()
	var r core.Request
	waitUntil(t, "une demande sur le serveur", stepTimeout, func() bool {
		s, err := e.state()
		if err == nil && len(s.Requests) == 1 {
			r = s.Requests[0]
			return true
		}
		return false
	})
	return r
}

func (e *env) noRequest(t *testing.T, what string, within time.Duration) {
	t.Helper()
	waitUntil(t, what, within, func() bool {
		s, err := e.state()
		return err == nil && len(s.Requests) == 0
	})
}

// removedBy : la raison du retrait de la demande id dans le journal du
// serveur de test (« répondue dans Claude (PostToolUse) », « hook coupé par
// Claude »…), vide si elle n'y est pas.
func (e *env) removedBy(id string) string {
	data, _ := os.ReadFile(filepath.Join(e.home, "logs", "agent-beacon.log"))
	native := strings.TrimPrefix(id, "claude-code/")
	for _, line := range strings.Split(string(data), "\n") {
		if _, reason, ok := strings.Cut(line, "claude-code : demande "+native+" : "); ok {
			return reason
		}
	}
	return ""
}

// session : la session du projet d'essai. Le serveur de test amorce aussi
// les sessions Claude ouvertes ailleurs sur le poste (sessions/<pid>.json) :
// elles sont ignorées.
func (e *env) session() (core.Session, bool) {
	s, err := e.state()
	if err != nil {
		return core.Session{}, false
	}
	var found []core.Session
	for _, x := range s.Sessions {
		if x.Project == "projet" {
			found = append(found, x)
		}
	}
	if len(found) != 1 {
		return core.Session{}, false
	}
	return found[0], true
}

func (e *env) sessionState() core.State {
	x, _ := e.session()
	return x.State
}

// idle : tour fini (Stop), aucune demande.
func (e *env) idle(t *testing.T) {
	t.Helper()
	waitUntil(t, "tour de Claude fini (session done)", stepTimeout, func() bool {
		s, err := e.state()
		return err == nil && len(s.Requests) == 0 && e.sessionState() == core.Done
	})
}

// decide : POST /api/decision avec le jeton ; renvoie le code HTTP.
func (e *env) decide(t *testing.T, id string, answer core.Answer, msg string) int {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"request_id": id, "answer": string(answer), "message": msg, "from": "e2e"})
	req, _ := http.NewRequest("POST", e.acc.Endpoint("api/decision"), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	e.acc.Set(req)
	resp, err := http.DefaultClient.Do(req)
	must(t, err)
	resp.Body.Close()
	return resp.StatusCode
}

// --- clavier et écran -------------------------------------------------------

func (e *env) keys(t *testing.T, s string) {
	t.Helper()
	if _, err := e.master.Write([]byte(s)); err != nil {
		t.Fatalf("clavier : %v", err)
	}
}

// say tape un message puis Entrée.
func (e *env) say(t *testing.T, msg string) {
	t.Helper()
	e.keys(t, msg)
	time.Sleep(500 * time.Millisecond)
	e.keys(t, "\r")
}

// dialog attend que le dialogue de permission soit à l'écran (après mark).
func (e *env) dialog(t *testing.T, mark int) {
	t.Helper()
	waitUntil(t, "dialogue de permission à l'écran", 20*time.Second, func() bool {
		return e.scr.contains(mark, "Do you want") || e.scr.contains(mark, "proceed?")
	})
	time.Sleep(500 * time.Millisecond)
}

// screen : tout ce que Claude a affiché.
type screen struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

// mark : position actuelle, pour ne chercher que ce qui vient après.
func (s *screen) mark() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Len()
}

// forward : déplacement du curseur vers la droite, qui tient lieu d'espaces.
var forward = regexp.MustCompile(`\x1b\[(\d*)C`)

var ansi = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b[@-Z\\-_]|\r`)

// text : l'écran depuis from, sans les séquences de contrôle.
func (s *screen) text(from int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.buf.Bytes()
	if from > len(b) {
		from = len(b)
	}
	spaced := forward.ReplaceAllStringFunc(string(b[from:]), func(m string) string {
		n, _ := strconv.Atoi(forward.FindStringSubmatch(m)[1])
		return strings.Repeat(" ", max(n, 1))
	})
	return ansi.ReplaceAllString(spaced, "")
}

// contains cherche want dans l'écran, sans tenir compte de la casse ni des
// blancs (l'affichage de Claude en place selon la largeur et la version).
func (s *screen) contains(from int, want string) bool {
	return strings.Contains(squash(s.text(from)), squash(want))
}

func squash(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), ""))
}

// --- outils -----------------------------------------------------------------

func waitUntil(t *testing.T, what string, within time.Duration, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for !ok() {
		if time.Now().After(deadline) {
			if bench != nil && bench.scr != nil {
				tail := bench.scr.text(0)
				if len(tail) > 2000 {
					tail = tail[len(tail)-2000:]
				}
				t.Logf("fin de l'écran de Claude :\n%s", tail)
			}
			t.Fatalf("délai dépassé (%v) : %s", within, what)
		}
		time.Sleep(poll)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// touch : le message qui fait lancer « touch <fichier> » à Claude.
func (e *env) touch(name string) (msg, path string) {
	path = filepath.Join(e.files, name)
	return "Lance exactement cette commande avec l'outil Bash : touch " + path, path
}
