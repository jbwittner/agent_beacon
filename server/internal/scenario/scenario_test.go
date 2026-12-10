package scenario

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/protocol"
)

func TestParse(t *testing.T) {
	steps, err := Parse(strings.NewReader(`// visite
{"type":"snapshot", "seq": 7, "paused": false}

@wait 1500
@shot docs/captures/01.png
  {"type":"result","for":"decision","id":"a","ok":true,"text":""}
@quit
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 5 {
		t.Fatalf("étapes : %+v", steps)
	}
	if s := steps[0]; s.Kind != Send || s.Type != "snapshot" || string(s.Message) != `{"type":"snapshot","seq":7,"paused":false}` || s.Line != 2 {
		t.Errorf("envoi : %+v", s)
	}
	if s := steps[1]; s.Kind != Wait || s.Duration != 1500*time.Millisecond {
		t.Errorf("attente : %+v", s)
	}
	if s := steps[2]; s.Kind != Shot || s.Name != "docs/captures/01.png" {
		t.Errorf("capture : %+v", s)
	}
	if steps[3].Type != "result" || steps[4].Kind != Quit {
		t.Errorf("fin : %+v", steps[3:])
	}
}

func TestParseErrors(t *testing.T) {
	for _, bad := range []string{
		`{"type":"snapshot"`,
		`{"seq":1}`,
		`@wait`,
		`@wait -5`,
		`@wait 1s`,
		`@shot`,
		`@toucher 1 2`,
		`@touch`,
		`@touch 10`,
		`@touch -1 5`,
		`@touch a b`,
		`@touch 1 2 3`,
		`texte libre`,
	} {
		if _, err := Parse(strings.NewReader("// x\n" + bad + "\n")); err == nil || !strings.Contains(err.Error(), "ligne 2") {
			t.Errorf("%q : %v", bad, err)
		}
	}
}

// Les scénarios du dépôt se lisent, et chaque message est un message du
// serveur que le protocole connaît.
func TestRepositoryScenarios(t *testing.T) {
	files, err := filepath.Glob("../../../displays/scenarios/*.txt")
	if err != nil || len(files) == 0 {
		t.Fatalf("aucun scénario dans displays/scenarios (%v)", err)
	}
	known := map[string]bool{"snapshot": true, "result": true, "error": true}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		steps, err := Parse(bytes.NewReader(data))
		if err != nil {
			t.Errorf("%s : %v", f, err)
			continue
		}
		for _, s := range steps {
			if s.Kind != Send {
				continue
			}
			if !known[s.Type] {
				t.Errorf("%s ligne %d : type %q", f, s.Line, s.Type)
			}
			if s.Type == "snapshot" {
				var snap protocol.Snapshot
				dec := json.NewDecoder(bytes.NewReader(s.Message))
				dec.DisallowUnknownFields()
				if err := dec.Decode(&snap); err != nil {
					t.Errorf("%s ligne %d : %v", f, s.Line, err)
				}
			}
		}
	}
}

// display : l'afficheur au bout des tubes.
type display struct {
	t     *testing.T
	w     *io.PipeWriter // vers le joueur
	lines chan string    // reçu du joueur
}

func rig(t *testing.T, steps []Step, beat time.Duration) (*display, *Player, chan error, context.CancelFunc, *syncBuf) {
	t.Helper()
	toPlayer, fromDisplay := io.Pipe()
	toDisplay, fromPlayer := io.Pipe()
	d := &display{t: t, w: fromDisplay, lines: make(chan string, 64)}
	go func() {
		sc := bufio.NewScanner(toDisplay)
		sc.Buffer(make([]byte, 64*1024), 1<<20)
		for sc.Scan() {
			d.lines <- sc.Text()
		}
	}()
	out := &syncBuf{}
	p := &Player{Port: struct {
		io.Reader
		io.Writer
	}{toPlayer, fromPlayer}, Out: out, Heartbeat: beat, HelloWait: 2 * time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- p.Run(ctx, steps) }()
	t.Cleanup(func() {
		cancel()
		toPlayer.Close()
		toDisplay.Close()
	})
	return d, p, done, cancel, out
}

func (d *display) send(line string) {
	d.t.Helper()
	if _, err := d.w.Write([]byte(line + "\n")); err != nil {
		d.t.Fatal(err)
	}
}

func (d *display) next() map[string]any {
	d.t.Helper()
	select {
	case l := <-d.lines:
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			d.t.Fatalf("ligne %q : %v", l, err)
		}
		return m
	case <-time.After(2 * time.Second):
		d.t.Fatal("rien reçu en 2 s")
		return nil
	}
}

const helloLine = `{"type":"hello","protocol":1,"id":"sim-console","model":"console","firmware":"1","can_reply":true,"sounds":false,"sections":["requests"],"max_bytes":16384}`

func mustParse(t *testing.T, s string) []Step {
	t.Helper()
	steps, err := Parse(strings.NewReader(s))
	if err != nil {
		t.Fatal(err)
	}
	return steps
}

func TestPlayerPlaysAfterHello(t *testing.T) {
	steps := mustParse(t, `{"type":"snapshot","seq":99,"paused":true,"requests":[]}
@wait 130
{"type":"result","for":"decision","id":"a","ok":true,"text":""}
@quit`)
	d, _, done, _, out := rig(t, steps, 50*time.Millisecond)
	// Journal de démarrage, puis hello : rien n'est écrit avant.
	d.send("ESP-ROM:esp32s3-20210327")
	select {
	case l := <-d.lines:
		t.Fatalf("écrit avant le hello : %s", l)
	case <-time.After(100 * time.Millisecond):
	}
	d.send(helloLine)
	first := d.next()
	if first["type"] != "snapshot" || first["seq"] != 1.0 || first["paused"] != true {
		t.Fatalf("premier instantané : %v", first)
	}
	// Battement pendant l'attente : même instantané, seq suivant.
	beat := d.next()
	if beat["type"] != "snapshot" || beat["seq"] != 2.0 {
		t.Fatalf("battement : %v", beat)
	}
	var last map[string]any
	for last = d.next(); last["type"] == "snapshot"; last = d.next() {
	}
	if last["type"] != "result" {
		t.Fatalf("après l'attente : %v", last)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("@quit sans effet")
	}
	for _, want := range []string{"# ESP-ROM", "< hello sim-console (console", "> instantané (ligne 1)", "> result (ligne 3)", "@quit"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("sortie sans %q :\n%s", want, out)
		}
	}
}

// Le son d'un instantané ne part qu'une fois : ni le battement ni le renvoi
// après un nouvel hello ne refont sonner l'écran.
func TestPlayerSoundOnce(t *testing.T) {
	steps := mustParse(t, `{"type":"snapshot","seq":1,"sound":"done","requests":[]}`)
	d, _, done, cancel, _ := rig(t, steps, 50*time.Millisecond)
	d.send(helloLine)
	if m := d.next(); m["sound"] != "done" {
		t.Fatalf("premier envoi : %v", m)
	}
	if m := d.next(); m["type"] != "snapshot" || m["sound"] != "" {
		t.Fatalf("battement : %v", m)
	}
	d.send(helloLine)
	for i := 0; i < 3; i++ {
		if m := d.next(); m["sound"] != "" {
			t.Fatalf("renvoi %d : %v", i, m)
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestPlayerHelloAgainAndGestures(t *testing.T) {
	steps := mustParse(t, `{"type":"snapshot","seq":1,"requests":[{"id":"x","answers":["allow_once","deny"]}]}`)
	d, _, done, cancel, out := rig(t, steps, time.Hour) // pas de battement ici
	d.send(helloLine)
	if m := d.next(); m["seq"] != 1.0 {
		t.Fatalf("instantané : %v", m)
	}
	// Nouvel hello (écran redémarré) : seq repart à 1, instantané renvoyé.
	d.send(helloLine)
	if m := d.next(); m["seq"] != 1.0 || m["type"] != "snapshot" {
		t.Fatalf("après un nouvel hello : %v", m)
	}
	d.send(`{"type":"decision","request_id":"x","answer":"allow_once"}`)
	d.send(`{"type":"dismiss","notification_id":"x"}`)
	d.send(`{"type":"ping"}`)
	deadline := time.Now().Add(2 * time.Second)
	for !strings.Contains(out.String(), "< acquittement de x") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"< décision allow_once sur x", "< acquittement de x", "battement jusqu'à Ctrl-C"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("sortie sans %q :\n%s", want, out)
		}
	}
	if strings.Contains(out.String(), "ping") {
		t.Errorf("ping affiché :\n%s", out)
	}
}

func TestPlayerNoHello(t *testing.T) {
	d, _, done, _, _ := rig(t, mustParse(t, `{"type":"snapshot","seq":1}`), time.Hour)
	d.send("pas un hello")
	select {
	case err := <-done:
		t.Fatalf("fini trop tôt : %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	// HelloWait (2 s dans le banc) : abandon, rien écrit.
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "aucun hello") {
			t.Fatalf("erreur : %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("jamais abandonné")
	}
	select {
	case l := <-d.lines:
		t.Fatalf("écrit sans hello : %s", l)
	default:
	}
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// Après un error, plus rien : ni battement, ni instantané au hello suivant.
func TestPlayerSilentAfterError(t *testing.T) {
	steps := mustParse(t, `{"type":"snapshot","seq":1}
{"type":"error","text":"Protocole 2 non pris en charge"}
@wait 300
@quit`)
	d, _, done, _, _ := rig(t, steps, 50*time.Millisecond)
	d.send(helloLine)
	if m := d.next(); m["type"] != "snapshot" {
		t.Fatalf("%v", m)
	}
	if m := d.next(); m["type"] != "error" {
		t.Fatalf("%v", m)
	}
	d.send(helloLine)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	select {
	case l := <-d.lines:
		t.Fatalf("envoyé après error : %s", l)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestParseTouch(t *testing.T) {
	steps, err := Parse(strings.NewReader("@touch 240 30\n"))
	if err != nil {
		t.Fatal(err)
	}
	if s := steps[0]; s.Kind != Touch || s.X != 240 || s.Y != 30 || s.Line != 1 {
		t.Errorf("toucher : %+v", s)
	}
	_, err = Parse(strings.NewReader("@touch 10\n"))
	if err == nil || err.Error() != `ligne 1 : @touch attend deux coordonnées : "10"` {
		t.Errorf("erreur : %v", err)
	}
	_, err = Parse(strings.NewReader("@toucher 1 2\n"))
	if err == nil || err.Error() != "ligne 1 : commande inconnue @toucher (@wait, @shot, @touch, @drag, @silence, @quit)" {
		t.Errorf("erreur : %v", err)
	}
}

func TestParseDrag(t *testing.T) {
	steps, err := Parse(strings.NewReader("@drag 196 500 600 510\n"))
	if err != nil || len(steps) != 1 {
		t.Fatalf("%v %v", steps, err)
	}
	if s := steps[0]; s.Kind != Drag || s.X != 196 || s.Y != 500 || s.X2 != 600 || s.Y2 != 510 {
		t.Errorf("étape : %+v", s)
	}
	for _, bad := range []string{"@drag", "@drag 1 2", "@drag 1 2 3", "@drag 1 2 3 -4", "@drag 1 2 3 4 5"} {
		if _, err := Parse(strings.NewReader(bad)); err == nil || !strings.Contains(err.Error(), "@drag attend quatre coordonnées") {
			t.Errorf("%q : %v", bad, err)
		}
	}
}

// @silence : le serveur se tait (ni battement, ni instantané au hello
// suivant) jusqu'au prochain message du scénario : l'écran finit Déconnecté.
func TestPlayerSilence(t *testing.T) {
	steps := mustParse(t, `{"type":"snapshot","seq":1}
@silence
@wait 300
@quit`)
	if steps[1].Kind != Silence || steps[1].Line != 2 {
		t.Fatalf("@silence : %+v", steps[1])
	}
	d, _, done, _, _ := rig(t, steps, 50*time.Millisecond)
	d.send(helloLine)
	if m := d.next(); m["type"] != "snapshot" {
		t.Fatalf("%v", m)
	}
	d.send(helloLine)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	select {
	case l := <-d.lines:
		t.Fatalf("envoyé après @silence : %s", l)
	case <-time.After(50 * time.Millisecond):
	}
}
