package agents

import (
	"bytes"
	"cmp"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/protocol"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

// claudeSession : fichier de session de Claude Code.
func claudeSession(pid int, status, waitingFor string, updated time.Time) string {
	return fmt.Sprintf(`{"pid":%d,"sessionId":"s%d","cwd":"/Users/jb/workspace/agent_beacon","kind":"interactive","name":"agent-beacon-%d","status":%q,"waitingFor":%q,"statusUpdatedAt":%d}`,
		pid, pid, pid, status, waitingFor, updated.UnixMilli())
}

// step : relevé suivant, l'intervalle écoulé.
func step(i int) time.Time { return t0.Add(time.Duration(i) * DefaultEvery) }

// beacons : ce qu'une carte tiendrait des événements de chaque Counter de
// test, par fournisseur.
var beacons = map[*Counter]map[string][]protocol.Notice{}

// notices : prend les événements en attente de `provider` et rend les
// notifications qu'une carte garderait, dans l'ordre où elle les montre
// (sorte, puis la plus ancienne).
func notices(c *Counter, provider string) []protocol.Notice {
	if beacons[c] == nil {
		beacons[c] = map[string][]protocol.Notice{}
	}
	kept := beacons[c][provider]
	for {
		added, cleared := c.TakeNotices(provider)
		if len(added) == 0 && len(cleared) == 0 {
			break
		}
		kept = slices.DeleteFunc(kept, func(n protocol.Notice) bool { return slices.Contains(cleared, n.Seq) })
		kept = append(kept, added...)
	}
	rank := []string{protocol.NoticePermission, protocol.NoticeQuestion, protocol.NoticeFailed, protocol.NoticeDone}
	slices.SortStableFunc(kept, func(a, b protocol.Notice) int {
		return cmp.Or(cmp.Compare(slices.Index(rank, a.Kind), slices.Index(rank, b.Kind)), a.Since.Compare(b.Since))
	})
	beacons[c][provider] = kept
	return slices.Clone(kept)
}

// refresh : un relevé puis un envoi, comme le fait la liaison : vrai si le
// relevé signale un changement.
func refresh(c *Counter, now time.Time) bool {
	changed := c.Refresh(now)
	notices(c, quota.Claude)
	notices(c, quota.Copilot)
	return changed
}

// first : la notification que le Beacon montre d'abord pour `provider` ;
// nil : aucune.
func first(c *Counter, provider string) *protocol.Notice {
	if kept := notices(c, provider); len(kept) > 0 {
		return &kept[0]
	}
	return nil
}
func TestClaudeWaitingForPermission(t *testing.T) {
	c, dir := newCounter(t)
	write(t, dir, "10.json", claudeSession(10, "waiting", "permission prompt", t0.Add(-3*time.Minute)))

	if !refresh(c, t0) {
		t.Error("notification non signalée")
	}
	want := protocol.Notice{Kind: protocol.NoticePermission, Project: "agent_beacon", Session: "agent-beacon-10", Since: t0.Add(-3 * time.Minute), Seq: uint32(t0.Unix())}
	got := notices(c, quota.Claude)
	if len(got) == 1 {
		got[0].Since = got[0].Since.UTC()
	}
	if len(got) != 1 || got[0] != want {
		t.Errorf("notifications %+v\nattendu %+v", got, want)
	}
	if first(c, quota.Copilot) != nil {
		t.Error("rien attendu sur l'écran Copilot")
	}
	// Seul le temps passe : rien à renvoyer en avance.
	if refresh(c, step(1)) {
		t.Error("changement signalé sans changement")
	}
}

func TestClaudeOtherWaitsAreQuestions(t *testing.T) {
	for _, waitingFor := range []string{"input needed", "dialog open", "goal proposal", "", "nouvelle raison"} {
		c, dir := newCounter(t)
		write(t, dir, "10.json", claudeSession(10, "waiting", waitingFor, t0))
		refresh(c, t0)
		if n := first(c, quota.Claude); n == nil || n.Kind != protocol.NoticeQuestion {
			t.Errorf("%q : %+v", waitingFor, n)
		}
	}
	for _, waitingFor := range []string{"sandbox request", "worker request"} {
		c, dir := newCounter(t)
		write(t, dir, "10.json", claudeSession(10, "waiting", waitingFor, t0))
		refresh(c, t0)
		if n := first(c, quota.Claude); n == nil || n.Kind != protocol.NoticePermission {
			t.Errorf("%q : %+v", waitingFor, n)
		}
	}
}

func TestClaudeTurnDone(t *testing.T) {
	c, dir := newCounter(t)
	write(t, dir, "10.json", claudeSession(10, "busy", "", t0))
	refresh(c, t0)
	if first(c, quota.Claude) != nil {
		t.Fatal("rien pendant le travail")
	}

	// Fin du tour vue par l'hôte : « Tour terminé », daté de la fin.
	write(t, dir, "10.json", claudeSession(10, "idle", "", step(1).Add(-time.Second)))
	if !refresh(c, step(1)) {
		t.Error("fin du tour non signalée")
	}
	n := first(c, quota.Claude)
	if n == nil || n.Kind != protocol.NoticeDone || !n.Since.Equal(step(1).Add(-time.Second)) {
		t.Fatalf("fin du tour : %+v", n)
	}

	// Gardée tant que la session reste au repos…
	if refresh(c, step(2)) || first(c, quota.Claude) == nil {
		t.Error("fin du tour perdue au repos")
	}
	// … levée quand elle repart.
	write(t, dir, "10.json", claudeSession(10, "busy", "", step(3)))
	if !refresh(c, step(3)) || first(c, quota.Claude) != nil {
		t.Errorf("reprise : %+v", first(c, quota.Claude))
	}

	// Nouveau tour fini : numéro plus grand, le Beacon la montre à nouveau.
	write(t, dir, "10.json", claudeSession(10, "idle", "", step(4)))
	refresh(c, step(4))
	if next := first(c, quota.Claude); next == nil || next.Seq <= n.Seq {
		t.Errorf("deuxième fin : %+v (première %d)", next, n.Seq)
	}

	// Session fermée : oubliée.
	os.Remove(dir + "/10.json")
	if !refresh(c, step(5)) || first(c, quota.Claude) != nil {
		t.Errorf("session fermée : %+v", first(c, quota.Claude))
	}
}

func TestClaudeNothingForSessionsAlreadyIdle(t *testing.T) {
	// Hôte démarré après la fin du tour : rien à signaler.
	c, dir := newCounter(t)
	write(t, dir, "10.json", claudeSession(10, "idle", "", t0.Add(-time.Hour)))
	refresh(c, t0)
	refresh(c, step(1))
	if first(c, quota.Claude) != nil {
		t.Errorf("au repos depuis le départ : %+v", first(c, quota.Claude))
	}
}

func TestClaudeAnsweredWaitIsNotATurnEnd(t *testing.T) {
	// Attente puis repos (refus, Échap) : l'utilisateur était là.
	c, dir := newCounter(t)
	write(t, dir, "10.json", claudeSession(10, "busy", "", t0))
	refresh(c, t0)
	write(t, dir, "10.json", claudeSession(10, "waiting", "permission prompt", step(1)))
	refresh(c, step(1))
	write(t, dir, "10.json", claudeSession(10, "idle", "", step(2)))
	if !refresh(c, step(2)) || first(c, quota.Claude) != nil {
		t.Errorf("après l'attente : %+v", first(c, quota.Claude))
	}
}

func TestClaudeNewWaitGetsANewSeq(t *testing.T) {
	c, dir := newCounter(t)
	write(t, dir, "10.json", claudeSession(10, "waiting", "permission prompt", t0))
	refresh(c, t0)
	before := first(c, quota.Claude).Seq
	write(t, dir, "10.json", claudeSession(10, "waiting", "permission prompt", step(1)))
	refresh(c, step(1))
	if second := first(c, quota.Claude).Seq; second <= before {
		t.Errorf("nouvelle attente : %d puis %d", before, second)
	}
}

func TestClaudeIgnoresNonInteractiveAndDeadSessions(t *testing.T) {
	c, dir := newCounter(t)
	write(t, dir, "10.json", strings.Replace(claudeSession(10, "waiting", "permission prompt", t0), "interactive", "print", 1))
	write(t, dir, "500.json", claudeSession(500, "waiting", "permission prompt", t0)) // processus mort
	refresh(c, t0)
	if first(c, quota.Claude) != nil {
		t.Errorf("notification %+v", first(c, quota.Claude))
	}

	// Plantage pendant une attente : levée.
	write(t, dir, "11.json", claudeSession(11, "waiting", "input needed", t0))
	refresh(c, step(1))
	alive := c.Alive
	c.Alive = func(pid int) bool { return pid != 11 && alive(pid) }
	if !refresh(c, step(2)) || first(c, quota.Claude) != nil {
		t.Errorf("processus mort : %+v", first(c, quota.Claude))
	}
}

func TestNoticesInPriorityOrder(t *testing.T) {
	c, dir := newCounter(t)
	write(t, dir, "10.json", claudeSession(10, "busy", "", t0))
	write(t, dir, "11.json", claudeSession(11, "waiting", "input needed", t0.Add(-time.Hour)))
	write(t, dir, "12.json", claudeSession(12, "waiting", "permission prompt", t0.Add(-time.Minute)))
	write(t, dir, "13.json", claudeSession(13, "waiting", "permission prompt", t0.Add(-2*time.Minute)))
	refresh(c, t0)
	write(t, dir, "10.json", claudeSession(10, "idle", "", step(1)))
	refresh(c, step(1))

	// Autorisations d'abord, la plus ancienne en tête, puis la question,
	// puis la fin du tour ; chacune son numéro.
	var sessions []string
	seqs := map[uint32]bool{}
	for _, n := range notices(c, quota.Claude) {
		sessions = append(sessions, n.Session)
		seqs[n.Seq] = true
	}
	want := []string{"agent-beacon-13", "agent-beacon-12", "agent-beacon-11", "agent-beacon-10"}
	if !slices.Equal(sessions, want) || len(seqs) != 4 {
		t.Errorf("ordre %v, attendu %v ; numéros %v", sessions, want, seqs)
	}
}

func TestNoticesAreLogged(t *testing.T) {
	c, dir := newCounter(t)
	var logs bytes.Buffer
	c.Log = log.New(&logs, "", 0)
	write(t, dir, "10.json", claudeSession(10, "waiting", "permission prompt", t0))
	refresh(c, t0)
	write(t, dir, "10.json", claudeSession(10, "busy", "", step(1)))
	refresh(c, step(1))
	want := "notification Claude : autorisation demandée, agent_beacon (agent-beacon-10)\nnotification Claude levée : agent_beacon (agent-beacon-10)\n"
	if logs.String() != want {
		t.Errorf("logs :\n%s\nattendu :\n%s", logs.String(), want)
	}
}

// openCodeSession : réponse de GET /api/session/<id>, complète.
func openCodeSessionJSON(provider, parent, title, outcome string, idle time.Time) string {
	return fmt.Sprintf(`{"data":{"id":"x","parentID":%q,"title":%q,"outcome":%q,"model":{"id":"m","providerID":%q},"location":{"directory":"/Users/jb/workspace/site-vitrine"},"time":{"created":1,"updated":%d,"idle":%d}}}`,
		parent, title, outcome, provider, idle.UnixMilli(), idle.UnixMilli())
}

// openCodeCounter : relevé du faux service OpenCode seul.
func openCodeCounter(t *testing.T, oc *fakeOpenCode) *Counter {
	return &Counter{OpenCode: &OpenCode{ServiceFile: serviceFile(t, oc.serve(t).URL, os.Getpid())}}
}

func TestOpenCodePermissionAndForm(t *testing.T) {
	oc := &fakeOpenCode{
		active: `{"data":{"ses_a":{"type":"running"}}}`,
		sessions: map[string]string{
			"ses_a":            openCodeSessionJSON("github-copilot", "", "Refonte de la page d'accueil", "", t0),
			"ses_a/permission": `{"data":[{"id":"per_1","sessionID":"ses_a","action":"bash","resources":["git push"]}]}`,
			"ses_a/form":       `{"data":[{"id":"frm_1","sessionID":"ses_a","title":"Quelle branche ?","fields":{}}]}`,
		},
	}
	c := openCodeCounter(t, oc)
	if !refresh(c, t0) {
		t.Error("notification non signalée")
	}
	// Autorisation avant la question.
	want := protocol.Notice{Kind: protocol.NoticePermission, Project: "site-vitrine", Session: "Refonte de la page d'accueil", Since: t0, Seq: uint32(t0.Unix())}
	if n := first(c, quota.Copilot); n == nil || *n != want {
		t.Errorf("notification %+v\nattendu %+v", n, want)
	}

	// Autorisation donnée : reste la question, nouvelle notification.
	oc.sessions["ses_a/permission"] = `{"data":[]}`
	refresh(c, step(1))
	if n := first(c, quota.Copilot); n == nil || n.Kind != protocol.NoticeQuestion || !n.Since.Equal(step(1)) || n.Seq <= want.Seq {
		t.Errorf("question : %+v", n)
	}
	// Répondue : plus rien pendant le travail.
	oc.sessions["ses_a/form"] = `{"data":[]}`
	if !refresh(c, step(2)) || first(c, quota.Copilot) != nil {
		t.Errorf("après réponse : %+v", first(c, quota.Copilot))
	}
}

func TestOpenCodeTurnEnds(t *testing.T) {
	for _, tc := range []struct {
		outcome string
		want    string // vide : aucune notification
	}{
		{"succeeded", protocol.NoticeDone},
		{"failed", protocol.NoticeFailed},
		{"interrupted", ""},
	} {
		oc := &fakeOpenCode{
			active:   `{"data":{"ses_a":{"type":"running"}}}`,
			sessions: map[string]string{"ses_a": openCodeSessionJSON("github-copilot", "", "Titre", "", t0)},
		}
		c := openCodeCounter(t, oc)
		refresh(c, t0)
		oc.active = `{"data":{}}`
		ended := step(1).Add(-time.Second)
		oc.sessions["ses_a"] = openCodeSessionJSON("github-copilot", "", "Titre", tc.outcome, ended)
		refresh(c, step(1))
		n := first(c, quota.Copilot)
		switch {
		case tc.want == "" && n != nil:
			t.Errorf("%s : %+v", tc.outcome, n)
		case tc.want != "" && (n == nil || n.Kind != tc.want || !n.Since.Equal(ended)):
			t.Errorf("%s : %+v", tc.outcome, n)
		}
	}
}

func TestOpenCodeEndKeptUntilRestartOrDeletion(t *testing.T) {
	oc := &fakeOpenCode{
		active:   `{"data":{"ses_a":{"type":"running"}}}`,
		sessions: map[string]string{"ses_a": openCodeSessionJSON("github-copilot", "", "Titre", "", t0)},
	}
	c := openCodeCounter(t, oc)
	refresh(c, t0)
	oc.active = `{"data":{}}`
	oc.sessions["ses_a"] = openCodeSessionJSON("github-copilot", "", "Titre", "succeeded", t0)
	refresh(c, step(1))
	if refresh(c, step(2)) || first(c, quota.Copilot) == nil {
		t.Fatal("fin du tour perdue")
	}
	// Repart : levée.
	oc.active = `{"data":{"ses_a":{"type":"running"}}}`
	if !refresh(c, step(3)) || first(c, quota.Copilot) != nil {
		t.Errorf("reprise : %+v", first(c, quota.Copilot))
	}
	// Finie puis supprimée : oubliée.
	oc.active = `{"data":{}}`
	refresh(c, step(4))
	delete(oc.sessions, "ses_a")
	if !refresh(c, step(5)) || first(c, quota.Copilot) != nil {
		t.Errorf("supprimée : %+v", first(c, quota.Copilot))
	}
}

func TestOpenCodeEndForgottenAfterRetention(t *testing.T) {
	oc := &fakeOpenCode{
		active:   `{"data":{"ses_a":{"type":"running"}}}`,
		sessions: map[string]string{"ses_a": openCodeSessionJSON("github-copilot", "", "Titre", "", t0)},
	}
	c := openCodeCounter(t, oc)
	refresh(c, t0)
	oc.active = `{"data":{}}`
	oc.sessions["ses_a"] = openCodeSessionJSON("github-copilot", "", "Titre", "succeeded", t0)
	refresh(c, step(1))
	if !refresh(c, t0.Add(noticeRetention+time.Minute)) || first(c, quota.Copilot) != nil {
		t.Errorf("après %s : %+v", noticeRetention, first(c, quota.Copilot))
	}
}

func TestOpenCodeSubagentWaitShowsUnderItsRoot(t *testing.T) {
	oc := &fakeOpenCode{
		active: `{"data":{"ses_root":{"type":"running"},"ses_sub":{"type":"running"},"ses_ant":{"type":"running"}}}`,
		sessions: map[string]string{
			"ses_root":           openCodeSessionJSON("github-copilot", "", "Refonte", "", t0),
			"ses_sub":            openCodeSessionJSON("github-copilot", "ses_root", "Sous-tâche", "", t0),
			"ses_sub/permission": `{"data":[{"id":"per_9"}]}`,
			"ses_ant":            openCodeSessionJSON("anthropic", "", "Pas d'écran", "", t0),
			"ses_ant/permission": `{"data":[{"id":"per_1"}]}`,
		},
	}
	c := openCodeCounter(t, oc)
	refresh(c, t0)
	if n := first(c, quota.Copilot); n == nil || n.Session != "Refonte" || n.Kind != protocol.NoticePermission || len(notices(c, quota.Copilot)) != 1 {
		t.Errorf("notification %+v", n)
	}
	if first(c, quota.Claude) != nil || c.Counts() != (Counts{Copilot: 1}) {
		t.Errorf("Claude %+v, compte %v", first(c, quota.Claude), c.Counts())
	}
	// Fin du sous-agent : jamais « Tour terminé » pour lui.
	oc.active = `{"data":{"ses_root":{"type":"running"}}}`
	delete(oc.sessions, "ses_sub/permission")
	if !refresh(c, step(1)) || first(c, quota.Copilot) != nil {
		t.Errorf("fin du sous-agent : %+v", first(c, quota.Copilot))
	}
}

func TestOpenCodeErrorSendsNoEvent(t *testing.T) {
	oc := &fakeOpenCode{
		active: `{"data":{"ses_a":{"type":"running"}}}`,
		sessions: map[string]string{
			"ses_a":            openCodeSessionJSON("github-copilot", "", "Titre", "", t0),
			"ses_a/permission": `{"data":[{"id":"per_1"}]}`,
		},
	}
	c := openCodeCounter(t, oc)
	refresh(c, t0)
	seq := first(c, quota.Copilot).Seq

	// Relevé en erreur : compte à zéro, mais ni levée ni fausse fin : la
	// notification reste sur le Beacon…
	oc.active = `pas du json`
	if !c.Refresh(step(1)) || c.pending() {
		t.Error("en erreur : compte inchangé ou événement envoyé")
	}
	// … et la même attente, retrouvée, ne repart pas (même numéro).
	oc.active = `{"data":{"ses_a":{"type":"running"}}}`
	if c.Refresh(step(2)); c.pending() {
		t.Error("événement renvoyé au retour")
	}
	if n := first(c, quota.Copilot); n == nil || n.Seq != seq {
		t.Errorf("rétabli : %+v (numéro %d attendu)", n, seq)
	}
}

func TestEventsAreSentOnce(t *testing.T) {
	c, dir := newCounter(t)
	write(t, dir, "10.json", claudeSession(10, "waiting", "permission prompt", t0))
	c.Refresh(t0)
	added, cleared := c.TakeNotices(quota.Claude)
	if len(added) != 1 || added[0].Kind != protocol.NoticePermission || len(cleared) != 0 {
		t.Fatalf("apparue : %+v, levées %v", added, cleared)
	}
	seq := added[0].Seq
	// Déjà prise : ne repart pas.
	if added, cleared := c.TakeNotices(quota.Claude); len(added)+len(cleared) != 0 || c.pending() {
		t.Errorf("renvoyée : %+v %v", added, cleared)
	}

	// Une autre attente de la même session : l'ancienne levée, la nouvelle
	// apparue, sur la même ligne.
	write(t, dir, "10.json", claudeSession(10, "waiting", "input needed", step(1)))
	c.Refresh(step(1))
	added, cleared = c.TakeNotices(quota.Claude)
	if len(added) != 1 || added[0].Kind != protocol.NoticeQuestion || added[0].Seq == seq || !slices.Equal(cleared, []uint32{seq}) {
		t.Errorf("remplacée : %+v, levées %v", added, cleared)
	}

	// Répondue : levée.
	write(t, dir, "10.json", claudeSession(10, "busy", "", step(2)))
	c.Refresh(step(2))
	if added, cleared = c.TakeNotices(quota.Claude); len(added) != 0 || len(cleared) != 1 {
		t.Errorf("répondue : %+v, levées %v", added, cleared)
	}
}

func TestEventLiftedBeforeBeingSentIsDropped(t *testing.T) {
	c, dir := newCounter(t)
	write(t, dir, "10.json", claudeSession(10, "waiting", "permission prompt", t0))
	c.Refresh(t0)
	write(t, dir, "10.json", claudeSession(10, "busy", "", step(1)))
	// Apparue puis levée sans envoi entre les deux : rien à envoyer.
	if c.Refresh(step(1)) && c.pending() {
		t.Error("événements en attente")
	}
	if added, cleared := c.TakeNotices(quota.Claude); len(added)+len(cleared) != 0 {
		t.Errorf("envoyés : %+v %v", added, cleared)
	}
}

func TestEventsBeyondALineWaitForTheNext(t *testing.T) {
	c, dir := newCounter(t)
	for pid := 10; pid < 10+protocol.MaxNotices+1; pid++ {
		write(t, dir, fmt.Sprintf("%d.json", pid), claudeSession(pid, "waiting", "permission prompt", t0))
	}
	c.Refresh(t0)
	if added, _ := c.TakeNotices(quota.Claude); len(added) != protocol.MaxNotices {
		t.Errorf("première ligne : %d apparues", len(added))
	}
	// Le reste attend : le relevé suivant, même trop tôt, le signale.
	if !c.Refresh(t0.Add(time.Millisecond)) {
		t.Error("reste non signalé")
	}
	if added, _ := c.TakeNotices(quota.Claude); len(added) != 1 || c.pending() {
		t.Errorf("seconde ligne : %d apparues", len(added))
	}
}

// inApp : la session `pid` tourne dans l'app 900 (terminal), au premier plan
// tant que `*front` vaut 900.
func inApp(c *Counter, front *int, pids ...int) {
	parents := map[int]int{900: 1}
	for _, pid := range pids {
		parents[pid] = 901 // shell
	}
	parents[901] = 900
	c.focus = focus{front: func() int { return *front }, parents: func() map[int]int { return parents }}
}

func TestFocusedSessionPushesNothing(t *testing.T) {
	c, dir := newCounter(t)
	front := 900
	inApp(c, &front, 10)
	write(t, dir, "10.json", claudeSession(10, "waiting", "permission prompt", t0))
	refresh(c, t0)
	if n := first(c, quota.Claude); n != nil {
		t.Errorf("au premier plan : %+v", n)
	}
	// L'utilisateur passe à autre chose, la question attend toujours : elle
	// apparaît.
	front = 42
	refresh(c, step(1))
	if n := first(c, quota.Claude); n == nil || n.Kind != protocol.NoticePermission {
		t.Errorf("en arrière-plan : %+v", n)
	}
	// Il revient : levée.
	front = 900
	if !refresh(c, step(2)) || first(c, quota.Claude) != nil {
		t.Errorf("revenu : %+v", first(c, quota.Claude))
	}
}

func TestFocusedTurnEndIsNotPushedAndLiftedOnFocus(t *testing.T) {
	c, dir := newCounter(t)
	front := 900
	inApp(c, &front, 10, 11)
	write(t, dir, "10.json", claudeSession(10, "busy", "", t0))
	write(t, dir, "11.json", claudeSession(11, "busy", "", t0))
	refresh(c, t0)
	// Fin de tour devant l'utilisateur : rien.
	write(t, dir, "10.json", claudeSession(10, "idle", "", step(1)))
	refresh(c, step(1))
	if n := first(c, quota.Claude); n != nil {
		t.Errorf("fin au premier plan : %+v", n)
	}
	// Fin de tour pendant qu'il regarde ailleurs : affichée, puis levée
	// quand l'app revient au premier plan.
	front = 42
	write(t, dir, "11.json", claudeSession(11, "idle", "", step(2)))
	refresh(c, step(2))
	if n := first(c, quota.Claude); n == nil || n.Session != "agent-beacon-11" {
		t.Errorf("fin en arrière-plan : %+v", n)
	}
	front = 900
	refresh(c, step(3))
	if n := first(c, quota.Claude); n != nil {
		t.Errorf("revenu : %+v", n)
	}
}

// L'app au premier plan n'est lue que si une session peut pousser ou lever
// une notification : pas pour une session au travail ou au repos.
func TestFrontAppReadOnlyWhenItMatters(t *testing.T) {
	c, dir := newCounter(t)
	reads := 0
	c.focus.front = func() int { reads++; return 0 }
	write(t, dir, "10.json", claudeSession(10, "idle", "", t0))
	write(t, dir, "11.json", claudeSession(11, "busy", "", t0))
	refresh(c, t0)
	refresh(c, step(1))
	if reads != 0 {
		t.Errorf("%d lectures au travail et au repos, attendu 0", reads)
	}
	// Fin de tour : lue au relevé qui la voit, puis tant qu'elle est affichée.
	write(t, dir, "11.json", claudeSession(11, "idle", "", step(2)))
	refresh(c, step(2))
	refresh(c, step(3))
	if reads != 2 {
		t.Errorf("%d lectures avec une fin affichée, attendu 2", reads)
	}
	// Attente : lue.
	reads = 0
	write(t, dir, "10.json", claudeSession(10, "waiting", "permission prompt", step(4)))
	refresh(c, step(4))
	if reads != 1 {
		t.Errorf("%d lectures avec une attente, attendu 1", reads)
	}
}

func TestFocusFollowsTheSessionApp(t *testing.T) {
	parents := map[int]int{10: 20, 20: 30, 30: 1, 11: 40, 40: 1}
	f := focus{front: func() int { return 30 }, parents: func() map[int]int { return parents }}
	f.refresh([]int{10, 11})
	if !f.focused(10) || f.focused(11) {
		t.Errorf("session 10 dans l'app 30 : %v, session 11 ailleurs : %v", f.focused(10), f.focused(11))
	}
	// App au premier plan inconnue : jamais au premier plan.
	f.front = func() int { return 0 }
	if f.refresh([]int{10}); f.focused(10) {
		t.Error("inconnue : au premier plan")
	}
	// Ascendants relus une fois par session, oubliés avec elle.
	reads := 0
	f.parents = func() map[int]int { reads++; return parents }
	f.refresh([]int{10})
	f.refresh([]int{10, 11})
	if reads != 1 {
		t.Errorf("%d lectures de ps, attendu 1", reads)
	}
}
