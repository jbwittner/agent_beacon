package feed

import (
	"bytes"
	"errors"
	"io"
	"log"
	"slices"
	"strings"
	"testing"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/protocol"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

var t0 = time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)

// fakeSource rend ce que le test lui donne, une fois.
type fakeSource struct {
	snap    *quota.Snapshot
	next    time.Time
	changed bool
	err     error
}

func (s *fakeSource) Refresh(time.Time) (bool, []string, error) {
	changed := s.changed
	s.changed = false
	return changed, nil, s.err
}

func (s *fakeSource) Current() *quota.Snapshot { return s.snap }
func (s *fakeSource) NextAt() time.Time        { return s.next }

func newFeed(src *fakeSource) (*Feed, *bytes.Buffer) {
	var logs bytes.Buffer
	return New(src, quota.Claude, "API de test", 5*time.Minute, log.New(&logs, "", 0)), &logs
}

func TestNoDataThenSnapshot(t *testing.T) {
	src := &fakeSource{}
	f, logs := newFeed(src)
	f.Refresh(t0)
	if line := f.Line(t0); line != `{"provider":"claude"}` {
		t.Errorf("sans donnée : %s", line)
	}
	if !strings.Contains(logs.String(), "aucune mesure valide") {
		t.Errorf("état initial non journalisé : %q", logs.String())
	}

	src.snap = &quota.Snapshot{Provider: "claude", AcquiredAt: t0, FiveHour: &quota.Window{Used: 0.5}}
	src.changed = true
	if !f.Refresh(t0) {
		t.Error("un nouvel instantané doit partir tout de suite")
	}
	if line := f.Line(t0); !strings.Contains(line, `"used":0.5`) {
		t.Errorf("instantané non transmis : %s", line)
	}
}

func TestBecomingStaleIsSentImmediately(t *testing.T) {
	src := &fakeSource{snap: &quota.Snapshot{Provider: "claude", AcquiredAt: t0,
		FiveHour: &quota.Window{Used: 0.5}}}
	f, logs := newFeed(src)
	f.Refresh(t0)
	if f.Refresh(t0.Add(time.Minute)) {
		t.Error("rien n'a changé : pas d'émission anticipée")
	}
	if !f.Refresh(t0.Add(6 * time.Minute)) {
		t.Error("le passage à périmé doit partir sans attendre le battement")
	}
	if line := f.Line(t0.Add(6 * time.Minute)); !strings.Contains(line, `"five_hour":null`) {
		t.Errorf("mesure périmée envoyée comme actuelle : %s", line)
	}
	if !strings.Contains(logs.String(), "mesure périmée (6m0s, limite 5m0s)") {
		t.Errorf("passage à périmé non journalisé : %q", logs.String())
	}
	if f.Refresh(t0.Add(7 * time.Minute)) {
		t.Error("déjà périmé : pas de nouvelle émission anticipée")
	}
}

func TestSameErrorLoggedOnce(t *testing.T) {
	src := &fakeSource{err: errors.New("fichier introuvable")}
	f, logs := newFeed(src)
	for range 5 {
		f.Refresh(t0)
	}
	if n := strings.Count(logs.String(), "fichier introuvable"); n != 1 {
		t.Errorf("erreur journalisée %d fois, attendu 1 : %q", n, logs.String())
	}
}

func TestDescribe(t *testing.T) {
	if got := Describe(nil); got != "aucun" {
		t.Errorf("Describe(nil) = %q", got)
	}
	got := Describe(&quota.Snapshot{Test: true, AcquiredAt: t0, FiveHour: &quota.Window{Used: 0.62}})
	for _, part := range []string{"données de test", "5 h used=0.62", "7 jours absente"} {
		if !strings.Contains(got, part) {
			t.Errorf("%q ne contient pas %q", got, part)
		}
	}
}

func blocked(status quota.Status) error {
	return &quota.UnavailableError{Status: status, Err: errors.New(string(status))}
}

func TestBlockedSourceReplacesQuotasImmediately(t *testing.T) {
	src := &fakeSource{snap: &quota.Snapshot{Provider: "claude", AcquiredAt: t0, FiveHour: &quota.Window{Used: 0.5}}}
	f, logs := newFeed(src)
	f.Refresh(t0)

	src.err = blocked(quota.TokenExpired)
	if !f.Refresh(t0) {
		t.Error("le blocage doit partir sans attendre le battement")
	}
	if line := f.Line(t0); !strings.Contains(line, `"status":"token_expired"`) || strings.Contains(line, "0.5") {
		t.Errorf("mesure récente envoyée malgré le blocage : %s", line)
	}
	if strings.Contains(logs.String(), "dernière mesure valide est conservée") {
		t.Errorf("un blocage n'est pas une erreur passagère : %q", logs.String())
	}

	src.err = blocked(quota.AuthRefused)
	if !f.Refresh(t0) {
		t.Error("un autre motif de blocage doit partir tout de suite")
	}
	if line := f.Line(t0); !strings.Contains(line, `"status":"auth_refused"`) {
		t.Errorf("motif non mis à jour : %s", line)
	}
	if f.Refresh(t0) {
		t.Error("même blocage : pas d'émission anticipée")
	}

	src.err = nil
	if !f.Refresh(t0) {
		t.Error("la reprise doit partir tout de suite")
	}
	if line := f.Line(t0); strings.Contains(line, "status") || !strings.Contains(line, `"used":0.5`) {
		t.Errorf("reprise : %s", line)
	}
	if !strings.Contains(logs.String(), "récupération rétablie") {
		t.Errorf("reprise non journalisée : %q", logs.String())
	}
}

func TestTransientErrorDoesNotBlock(t *testing.T) {
	src := &fakeSource{snap: &quota.Snapshot{Provider: "claude", AcquiredAt: t0, FiveHour: &quota.Window{Used: 0.5}},
		err: errors.New("connexion refusée")}
	f, _ := newFeed(src)
	f.Refresh(t0)
	if line := f.Line(t0); !strings.Contains(line, `"used":0.5`) || strings.Contains(line, "status") {
		t.Errorf("erreur passagère : la dernière mesure doit rester : %s", line)
	}
}

func TestNewScheduleIsSentWithoutLogging(t *testing.T) {
	src := &fakeSource{snap: &quota.Snapshot{Provider: "claude", AcquiredAt: t0, FiveHour: &quota.Window{Used: 0.5}},
		next: t0.Add(10 * time.Minute)}
	f, logs := newFeed(src)
	f.Refresh(t0)
	before := logs.Len()
	src.next = t0.Add(20 * time.Minute) // mesure faite, mêmes valeurs
	if !f.Refresh(t0) {
		t.Error("nouvelle échéance : le minuteur du Beacon doit suivre tout de suite")
	}
	if logs.Len() != before {
		t.Errorf("une nouvelle échéance n'a pas à être journalisée : %q", logs.String()[before:])
	}
	if line := f.Line(t0); !strings.Contains(line, `"next_in_s":1200`) {
		t.Errorf("échéance non transmise : %s", line)
	}
}

func TestGroupSendsOneLinePerProvider(t *testing.T) {
	claude := &fakeSource{}
	copilot := &fakeSource{err: blocked(quota.NoCredentials)}
	var logs bytes.Buffer
	logger := log.New(&logs, "", 0)
	group := Group{Feeds: []*Feed{New(claude, quota.Claude, "Claude", time.Hour, logger), New(copilot, quota.Copilot, "Copilot", time.Hour, logger)}}

	group.Refresh(t0)
	lines := group.Lines(t0)
	want := []string{`{"provider":"claude"}`, `{"quota":{"provider":"copilot","test":false,"status":"no_credentials","month":null}}`}
	if !slices.Equal(lines, want) {
		t.Errorf("lignes %v\nattendu %v", lines, want)
	}
	if !strings.Contains(logs.String(), "Copilot : quotas illisibles (no_credentials)") {
		t.Errorf("logs sans le fournisseur :\n%s", logs.String())
	}

	// Un changement chez l'un fait partir les deux lignes tout de suite.
	claude.snap = &quota.Snapshot{Provider: quota.Claude, AcquiredAt: t0, FiveHour: &quota.Window{Used: 0.5}}
	claude.changed = true
	if !group.Refresh(t0) {
		t.Error("changement de Claude non signalé")
	}
}

// fakeAgents : compte fixe par fournisseur et événements de notification
// pris une fois, changement signalé une fois.
type fakeAgents struct {
	busy    map[string]int
	added   map[string][]protocol.Notice
	cleared map[string][]uint32
	changed bool
}

func (a *fakeAgents) Refresh(time.Time) bool {
	changed := a.changed
	a.changed = false
	return changed
}

func (a *fakeAgents) Busy(provider string) int { return a.busy[provider] }

func (a *fakeAgents) TakeNotices(provider string) ([]protocol.Notice, []uint32) {
	added, cleared := a.added[provider], a.cleared[provider]
	delete(a.added, provider)
	delete(a.cleared, provider)
	return added, cleared
}

func TestGroupSendsAgentsPerProvider(t *testing.T) {
	claude := &fakeSource{}
	copilot := &fakeSource{err: blocked(quota.NoCredentials)}
	logger := log.New(&bytes.Buffer{}, "", 0)
	counter := &fakeAgents{busy: map[string]int{quota.Claude: 2}}
	group := Group{Feeds: []*Feed{New(claude, quota.Claude, "Claude", time.Hour, logger), New(copilot, quota.Copilot, "Copilot", time.Hour, logger)}, Agents: counter}

	group.Refresh(t0)
	want := []string{`{"provider":"claude","agents":2}`, `{"quota":{"provider":"copilot","test":false,"status":"no_credentials","month":null},"agents":0}`}
	if lines := group.Lines(t0); !slices.Equal(lines, want) {
		t.Errorf("lignes %v\nattendu %v", lines, want)
	}

	// Un agent qui démarre fait partir les lignes tout de suite.
	counter.busy[quota.Copilot], counter.changed = 1, true
	if !group.Refresh(t0) {
		t.Error("changement des agents non signalé")
	}
	if lines := group.Lines(t0); !strings.HasSuffix(lines[1], `"agents":1}`) {
		t.Errorf("Copilot : %s", lines[1])
	}
}

func TestGroupSendsNoticeEventsOnce(t *testing.T) {
	logger := log.New(&bytes.Buffer{}, "", 0)
	counter := &fakeAgents{busy: map[string]int{}}
	group := Group{Feeds: []*Feed{New(&fakeSource{}, quota.Claude, "Claude", time.Hour, logger), New(&fakeSource{}, quota.Copilot, "Copilot", time.Hour, logger)}, Agents: counter}
	group.Refresh(t0)

	// Des événements partent tout de suite, sur la ligne de leur
	// fournisseur seulement.
	counter.added = map[string][]protocol.Notice{quota.Copilot: {{Kind: protocol.NoticeQuestion, Project: "beacon", Since: t0, Seq: 9}}}
	counter.cleared = map[string][]uint32{quota.Copilot: {8}}
	counter.changed = true
	if !group.Refresh(t0.Add(time.Second)) {
		t.Error("notification non signalée")
	}
	want := []string{`{"provider":"claude","agents":0}`, `{"provider":"copilot","agents":0,"notif":[{"kind":"question","project":"beacon","since_s":5,"seq":9}],"notif_clear":[8]}`}
	if lines := group.Lines(t0.Add(5 * time.Second)); !slices.Equal(lines, want) {
		t.Errorf("lignes %v\nattendu %v", lines, want)
	}

	// Une seule fois : la ligne suivante ne les porte plus.
	if lines := group.Lines(t0); strings.Contains(lines[1], "notif") {
		t.Errorf("Copilot : %s", lines[1])
	}
}

func TestEveryMeasureIsLogged(t *testing.T) {
	snap := &quota.Snapshot{Provider: quota.Copilot, AcquiredAt: t0, Month: &quota.Window{Used: 0.4, Count: &quota.Count{Used: 2400, Limit: 6000}}}
	src := &fakeSource{snap: snap, changed: true, next: t0.Add(2 * time.Minute)}
	f, logs := newFeed(src)
	f.Refresh(t0)
	if !strings.Contains(logs.String(), "nouvel instantané") || !strings.Contains(logs.String(), "(2400/6000)") {
		t.Errorf("première mesure :\n%s", logs.String())
	}

	// Mêmes valeurs, mesure plus récente : une ligne, sans émission anticipée.
	logs.Reset()
	src.snap = &quota.Snapshot{Provider: quota.Copilot, AcquiredAt: t0.Add(2 * time.Minute), Month: snap.Month}
	f.Refresh(t0.Add(2 * time.Minute))
	if lines := strings.Count(logs.String(), "mesure inchangée"); lines != 1 || !strings.Contains(logs.String(), "prochaine à ") {
		t.Errorf("mesure inchangée :\n%s", logs.String())
	}

	// Pas de nouvelle mesure : rien.
	logs.Reset()
	f.Refresh(t0.Add(2*time.Minute + time.Second))
	if logs.Len() != 0 {
		t.Errorf("rien attendu :\n%s", logs.String())
	}
}

func TestGroupPublishesReports(t *testing.T) {
	snap := &quota.Snapshot{Provider: quota.Claude, AcquiredAt: t0, FiveHour: &quota.Window{Used: 0.5}}
	claude := &fakeSource{snap: snap, changed: true, next: t0.Add(10 * time.Minute)}
	copilot := &fakeSource{err: blocked(quota.NoCredentials)}
	logger := log.New(&bytes.Buffer{}, "", 0)
	counter := &fakeAgents{busy: map[string]int{quota.Claude: 2}}
	latest := &Latest{}
	group := Group{Feeds: []*Feed{New(claude, quota.Claude, "Claude", time.Hour, logger), New(copilot, quota.Copilot, "Copilot", time.Hour, logger)}, Agents: counter, Latest: latest}

	if reports, _ := latest.Get(); reports != nil {
		t.Fatalf("rien avant la première relecture : %+v", reports)
	}
	group.Refresh(t0)
	reports, at := latest.Get()
	if len(reports) != 2 || !at.Equal(t0) {
		t.Fatalf("relecture du %s : %+v", at, reports)
	}
	c, p := reports[0], reports[1]
	if c.Provider != quota.Claude || c.State != protocol.Fresh || c.Snapshot != snap || !c.NextAt.Equal(t0.Add(10*time.Minute)) || c.Agents == nil || *c.Agents != 2 {
		t.Errorf("Claude : %+v", c)
	}
	if p.Provider != quota.Copilot || p.Status != quota.NoCredentials || p.Error == "" || p.Agents == nil || *p.Agents != 0 {
		t.Errorf("Copilot : %+v", p)
	}
}

func TestDisabledProviderSendsItsStatus(t *testing.T) {
	var logs bytes.Buffer
	f := New(Disabled{}, quota.Copilot, "Copilot", 5*time.Minute, log.New(&logs, "", 0))
	f.Refresh(t0)
	line := f.Line(t0)
	if !strings.Contains(line, `"status":"disabled"`) || !strings.Contains(line, `"provider":"copilot"`) {
		t.Errorf("ligne : %s", line)
	}
	f.Refresh(t0.Add(time.Second))
	if n := strings.Count(logs.String(), "\n"); n != 2 || !strings.Contains(logs.String(), "retire de la rotation") {
		t.Errorf("logs, une fois chacun :\n%s", logs.String())
	}
}

type recorder struct{ got []*quota.Snapshot }

func (r *recorder) Record(s *quota.Snapshot) { r.got = append(r.got, s) }

func TestGroupHandsMeasuresToHistory(t *testing.T) {
	claude := &fakeSource{snap: &quota.Snapshot{Provider: quota.Claude, AcquiredAt: t0}}
	logger := log.New(io.Discard, "", 0)
	history := &recorder{}
	group := Group{Feeds: []*Feed{New(claude, quota.Claude, "Claude", time.Hour, logger), New(&fakeSource{}, quota.Copilot, "Copilot", time.Hour, logger)}, History: history}
	group.Refresh(t0)
	// Chaque relecture : la mesure courante de chaque fournisseur, nil compris.
	if len(history.got) != 2 || history.got[0] != claude.snap || history.got[1] != nil {
		t.Errorf("reçu : %+v", history.got)
	}
}
