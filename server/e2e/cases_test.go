//go:build e2e

package e2e

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// Les cas tournent dans l'ordre, dans la même session Claude ; chacun
// commence et finit sur un tour terminé (session done, aucune demande).

func TestE2E(t *testing.T) {
	e := setup(t)
	if s := e.sessionState(); s != core.Done {
		t.Fatalf("session au démarrage : %q, attendu done", s)
	}
	steps := []struct {
		name string
		run  func(*testing.T, *env)
	}{
		{"session", caseSession},
		{"autorisée par le serveur", caseAllowByServer},
		{"transcript lu", caseTranscript},
		{"refusée par le serveur avec message", caseDenyByServer},
		{"autorisée dans le dialogue", caseAllowInDialog},
		{"refusée dans le dialogue (Échap)", caseDenyInDialog},
		{"délai du serveur dépassé", caseTimeout},
		{"question jamais décidée", caseQuestion},
		{"serveur arrêté : Claude silencieux", caseServerStopped},
	}
	for _, s := range steps {
		if !t.Run(s.name, func(t *testing.T) { s.run(t, e) }) {
			return // la session n'est plus dans un état connu
		}
	}
}

// La session est suivie : outil, origine (lancée dans un terminal), projet.
func caseSession(t *testing.T, e *env) {
	x, ok := e.session()
	if !ok {
		t.Fatal("session du projet d'essai introuvable")
	}
	if x.Tool != "claude-code" || x.Origin != "Terminal" || x.Project != "projet" || x.Provider != "claude" {
		t.Errorf("session : %+v", x)
	}
}

func caseAllowByServer(t *testing.T, e *env) {
	msg, path := e.touch("autorisee-serveur")
	e.say(t, msg)
	r := e.request(t)
	if r.Kind != core.Permission || !strings.Contains(r.Text, path) || !r.Decidable() {
		t.Fatalf("demande : %+v", r)
	}
	if st := e.sessionState(); st != core.Waiting {
		t.Errorf("session pendant la demande : %s", st)
	}
	if code := e.decide(t, r.ID, core.AllowOnce, ""); code != http.StatusOK {
		t.Fatalf("décision : %d", code)
	}
	e.idle(t)
	if !exists(path) {
		t.Error("commande autorisée mais fichier absent")
	}
	if code := e.decide(t, r.ID, core.AllowOnce, ""); code != http.StatusNotFound {
		t.Errorf("seconde décision : %d, attendu 404", code)
	}
}

func caseDenyByServer(t *testing.T, e *env) {
	msg, path := e.touch("refusee-serveur")
	mark := e.scr.mark()
	e.say(t, msg)
	r := e.request(t)
	const reason = "REFUS-E2E-42"
	if code := e.decide(t, r.ID, core.Deny, reason); code != http.StatusOK {
		t.Fatalf("décision : %d", code)
	}
	e.idle(t)
	if exists(path) {
		t.Error("commande refusée mais fichier créé")
	}
	if !e.scr.contains(mark, reason) {
		t.Errorf("message de refus %q absent de l'écran de Claude", reason)
	}
}

func caseAllowInDialog(t *testing.T, e *env) {
	msg, path := e.touch("autorisee-dialogue")
	mark := e.scr.mark()
	e.say(t, msg)
	r := e.request(t)
	e.dialog(t, mark)
	e.keys(t, "\r") // « Yes », choix par défaut
	e.noRequest(t, "demande retirée après « Yes » dans le dialogue", 30*time.Second)
	// Claude 2.1.323 ne coupe pas le hook : c'est l'exécution qui la retire.
	if by := e.removedBy(r.ID); by != "répondue dans Claude (PostToolUse)" && by != "hook coupé par Claude" {
		t.Errorf("retirée par %q", by)
	} else {
		t.Logf("retirée : %s", by)
	}
	e.idle(t)
	if !exists(path) {
		t.Error("autorisée dans le dialogue mais fichier absent")
	}
}

func caseDenyInDialog(t *testing.T, e *env) {
	msg, path := e.touch("refusee-dialogue")
	mark := e.scr.mark()
	e.say(t, msg)
	r := e.request(t)
	e.dialog(t, mark)
	e.keys(t, "\x1b") // Échap : non
	time.Sleep(3 * time.Second)
	if exists(path) {
		t.Fatal("refusée dans le dialogue mais fichier créé")
	}
	// Un refus ne laisse aucun autre hook : la demande part au message suivant.
	e.say(t, "Réponds seulement : OK")
	e.noRequest(t, "demande retirée (hook coupé ou message suivant)", 30*time.Second)
	t.Logf("retirée : %s", e.removedBy(r.ID))
	e.idle(t)
	if code := e.decide(t, r.ID, core.AllowOnce, ""); code != http.StatusNotFound {
		t.Errorf("décision après refus dans le dialogue : %d, attendu 404", code)
	}
}

func caseTimeout(t *testing.T, e *env) {
	msg, path := e.touch("delai")
	mark := e.scr.mark()
	e.say(t, msg)
	e.request(t)
	e.dialog(t, mark)
	start := time.Now()
	e.noRequest(t, "demande retirée au délai du serveur", (serverTimeoutS+15)*time.Second)
	if d := time.Since(start); d > (serverTimeoutS+5)*time.Second {
		t.Errorf("retirée après %v, délai %d s", d, serverTimeoutS)
	}
	if st := e.sessionState(); st != core.Waiting {
		t.Errorf("après le délai : session %s, attendu waiting (le dialogue attend encore)", st)
	}
	time.Sleep(time.Second)
	if exists(path) {
		t.Fatal("délai dépassé mais commande lancée : autorisation implicite")
	}
	// Le dialogue de Claude est toujours là : on le refuse pour finir.
	e.keys(t, "\x1b")
	time.Sleep(2 * time.Second)
	e.say(t, "Réponds seulement : OK")
	e.idle(t)
	if exists(path) {
		t.Error("fichier créé après refus")
	}
}

func caseQuestion(t *testing.T, e *env) {
	mark := e.scr.mark()
	e.say(t, "Utilise l'outil AskUserQuestion pour me demander de choisir entre « rouge » et « bleu » (une seule question), puis réponds seulement avec mon choix.")
	r := e.request(t)
	if r.Kind != core.Question || r.Decidable() {
		t.Fatalf("question : %+v", r)
	}
	if code := e.decide(t, r.ID, core.AllowOnce, ""); code != http.StatusConflict {
		t.Errorf("décision sur une question : %d, attendu 409", code)
	}
	waitUntil(t, "question à l'écran", 20*time.Second, func() bool { return e.scr.contains(mark, "rouge") })
	time.Sleep(time.Second)
	// Entrée choisit la première option ; certaines versions demandent une
	// confirmation : Entrée encore, tant que la demande reste.
	for i := 0; i < 4; i++ {
		e.keys(t, "\r")
		time.Sleep(3 * time.Second)
		if s, err := e.state(); err == nil && len(s.Requests) == 0 {
			break
		}
	}
	e.noRequest(t, "question retirée après la réponse", 30*time.Second)
	if by := e.removedBy(r.ID); by != "répondue dans Claude (PostToolUse)" {
		t.Errorf("question retirée par %q, attendu à l'exécution de AskUserQuestion", by)
	}
	e.idle(t)
}

func caseServerStopped(t *testing.T, e *env) {
	e.stopServer(t)
	msg, path := e.touch("sans-serveur")
	mark := e.scr.mark()
	e.say(t, msg)
	e.dialog(t, mark) // le dialogue normal, seul juge
	e.keys(t, "\r")
	waitUntil(t, "commande lancée sans serveur", stepTimeout, func() bool { return exists(path) })
	time.Sleep(5 * time.Second) // fin du tour : Stop, sans serveur
	out := strings.ToLower(e.scr.text(mark))
	for _, bad := range []string{"hook error", "econnrefused", "beacon-hook", "failed with"} {
		if strings.Contains(out, bad) {
			t.Errorf("Claude affiche %q sans serveur", bad)
		}
	}
}

// Après une réponse, le transcript a donné modèle, branche (le projet
// d'essai est dans le dépôt), contexte et début ; origine Terminal.
func caseTranscript(t *testing.T, e *env) {
	var x core.Session
	waitUntil(t, "session enrichie par le transcript", stepTimeout, func() bool {
		var ok bool
		x, ok = e.session()
		return ok && strings.Contains(x.Model, "haiku") && x.ContextTokens > 0 && x.Branch != ""
	})
	if x.Origin != "Terminal" || x.Autonomous || x.Started.IsZero() || x.Started.After(time.Now()) {
		t.Errorf("session : %+v", x)
	}
	// Détail de la session (S34) : le prompt du cas précédent et sa
	// commande Bash, sur la page /?session=.
	var page string
	waitUntil(t, "détail de la session sur la page", stepTimeout, func() bool {
		resp, err := http.Get(e.acc.Endpoint("?session=" + url.QueryEscape(x.ID)))
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		page = string(b)
		return strings.Contains(page, "autorisee-serveur") && strings.Contains(page, "<code>Bash(touch ")
	})
	if !strings.Contains(page, `class="detail"`) || !strings.Contains(page, "❯ ") {
		t.Errorf("panneau de détail sans prompt")
	}
}
