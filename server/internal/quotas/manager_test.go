package quotas

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// --- Doublures du gestionnaire ------------------------------------------------------

// countMeter : fakeMeter qui compte aussi Present.
type countMeter struct {
	*fakeMeter
	presents atomic.Int32
}

func (m *countMeter) Present(context.Context) (bool, error) {
	m.presents.Add(1)
	return true, nil
}

// blockMeter : chaque mesure attend l'annulation de son contexte.
type blockMeter struct {
	entered chan struct{}
}

func (m *blockMeter) Measure(ctx context.Context) (Result, error) {
	m.entered <- struct{}{}
	<-ctx.Done()
	return Result{Requested: true}, ctx.Err()
}
func (m *blockMeter) Present(context.Context) (bool, error) { return true, nil }
func (m *blockMeter) Describe() string                      { return "mesureur bloqué" }

type managerKit struct {
	m       *Manager
	clock   *syncClock
	claude  *countMeter
	copilot *countMeter
	pub     *recorder
	clears  *recorder // Provider seul
}

func newManager(t *testing.T) managerKit {
	t.Helper()
	clk := &syncClock{now: t0}
	k := managerKit{clock: clk, pub: &recorder{}, clears: &recorder{},
		claude:  &countMeter{fakeMeter: &fakeMeter{clock: clk, steps: []step{{used: 0.3}}}},
		copilot: &countMeter{fakeMeter: &fakeMeter{clock: clk, steps: []step{{used: 0.5}}}}}
	k.m = &Manager{Dir: t.TempDir(), Meters: map[string]Meter{Claude: k.claude, Copilot: k.copilot},
		Publish: k.pub.publish, Clear: func(p string) { k.clears.publish(core.Quota{Provider: p}) },
		Log: log.New(&lockedBuffer{}, "", 0), Now: clk.Now,
		tick: time.Millisecond, jitter: func(d time.Duration) time.Duration { return d }}
	return k
}

// run lance Run ; la fonction rendue l'arrête et attend son retour.
func (k managerKit) run(t *testing.T, s Settings) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { k.m.Run(ctx, s); close(done) }()
	return func() {
		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("Run ne revient pas")
		}
	}
}

// of : les quotas publiés pour provider.
func of(all []core.Quota, provider string) []core.Quota {
	var out []core.Quota
	for _, q := range all {
		if q.Provider == provider {
			out = append(out, q)
		}
	}
	return out
}

func lastOf(t *testing.T, r *recorder, provider string) core.Quota {
	t.Helper()
	qs := of(r.all(), provider)
	if len(qs) == 0 {
		t.Fatalf("aucun quota publié pour %s", provider)
	}
	return qs[len(qs)-1]
}

// ticks avance l'horloge de n intervalles en laissant les planificateurs
// battre entre deux.
func ticks(clk *syncClock, n int, every time.Duration) {
	for range n {
		clk.Add(every)
		time.Sleep(20 * time.Millisecond)
	}
}

func isDisabled(q core.Quota) bool {
	return q.Status == core.QuotaDisabled && len(q.Windows) == 0
}

// --- Désactivation : aucune requête -------------------------------------------------

func TestManagerDisabledMakesNoRequest(t *testing.T) {
	k := newManager(t)
	s := Settings{ClaudeOn: false, CopilotOn: true, ClaudeEvery: 5 * time.Minute, CopilotEvery: time.Minute}
	stop := k.run(t, s)
	defer stop()

	eventually(t, "première mesure Copilot", func() bool { return k.copilot.count() == 1 })
	ticks(k.clock, 3, 5*time.Minute)
	if n := k.claude.count(); n != 0 {
		t.Fatalf("Claude désactivé mesuré %d fois", n)
	}
	if n := k.claude.presents.Load(); n != 0 {
		t.Fatalf("Claude désactivé : Present appelé %d fois", n)
	}
	if q := lastOf(t, k.pub, Claude); !isDisabled(q) {
		t.Fatalf("Claude désactivé publié %+v", q)
	}
	if d := k.m.Details(); !d[1].Enabled || d[0].Enabled || d[0].Stopped != "désactivée (quotas.claude.enabled = false)" || d[1].Stopped != "" {
		t.Fatalf("Details : %+v", d)
	}

	// Réactivé : quota oublié avant la relance, puis mesure immédiate (aucun
	// état gardé : premier lancement).
	s.ClaudeOn = true
	k.m.Apply(s)
	if c := k.clears.all(); len(c) != 1 || c[0].Provider != Claude {
		t.Fatalf("Clear : %+v", c)
	}
	eventually(t, "mesure Claude après réactivation", func() bool { return k.claude.count() == 1 })
	eventually(t, "Claude publié ok", func() bool { return lastOf(t, k.pub, Claude).Status == core.QuotaOK })
	if d := k.m.Details(); !d[0].Enabled || d[0].Stopped != "" {
		t.Fatalf("Details réactivé : %+v", d[0])
	}

	// Désactivé en marche : plus aucune mesure, `disabled` publié en dernier.
	s.ClaudeOn = false
	k.m.Apply(s)
	if q := lastOf(t, k.pub, Claude); !isDisabled(q) {
		t.Fatalf("désactivé à chaud, dernier quota %+v", q)
	}
	before := k.claude.count()
	ticks(k.clock, 3, 5*time.Minute)
	if n := k.claude.count(); n != before {
		t.Fatalf("Claude mesuré après désactivation : %d → %d", before, n)
	}
	if q := lastOf(t, k.pub, Claude); !isDisabled(q) {
		t.Fatalf("publication après désactivation : %+v", q)
	}
	if n := k.claude.presents.Load(); n != 0 {
		t.Fatalf("Present appelé par la mesure : %d", n)
	}
	if c := k.clears.all(); len(c) != 1 {
		t.Fatalf("Clear à la désactivation : %+v", c)
	}

	// Réactivé une seconde fois : état relu, échéance passée, mesure.
	s.ClaudeOn = true
	k.m.Apply(s)
	eventually(t, "mesure après la seconde réactivation", func() bool { return k.claude.count() == before+1 })
}

// La publication `disabled` vient après la fin du planificateur : une
// publication en cours ne peut jamais l'écraser, et Details répond pendant
// l'attente.
func TestManagerDisabledAfterPollerPublication(t *testing.T) {
	k := newManager(t)
	release := make(chan struct{})
	blocked := make(chan struct{})
	var once sync.Once
	k.m.Publish = func(q core.Quota) {
		if q.Provider == Claude && q.Status == core.QuotaOK {
			once.Do(func() {
				close(blocked)
				<-release
			})
		}
		k.pub.publish(q)
	}
	s := Settings{ClaudeOn: true, CopilotOn: false}
	stop := k.run(t, s)
	defer stop()

	<-blocked // la mesure Claude est en train de se publier
	s.ClaudeOn = false
	applied := make(chan struct{})
	go func() { k.m.Apply(s); close(applied) }()
	time.Sleep(20 * time.Millisecond)
	select {
	case <-applied:
		t.Fatal("Apply revenu avant la fin du planificateur")
	default:
	}
	detailed := make(chan []Details)
	go func() { detailed <- k.m.Details() }()
	select {
	case d := <-detailed:
		if d[0].Enabled {
			t.Fatalf("Details pendant l'arrêt : %+v", d[0])
		}
	case <-time.After(time.Second):
		t.Fatal("Details bloqué pendant l'arrêt")
	}
	if len(of(k.pub.all(), Claude)) != 0 {
		t.Fatalf("publié avant la fin du planificateur : %+v", k.pub.all())
	}
	close(release)
	<-applied
	got := of(k.pub.all(), Claude)
	if len(got) != 2 || got[0].Status != core.QuotaOK || !isDisabled(got[1]) {
		t.Fatalf("ordre des publications : %+v", got)
	}
}

func TestManagerDisableDuringMeasure(t *testing.T) {
	k := newManager(t)
	meter := &blockMeter{entered: make(chan struct{}, 1)}
	k.m.Meters[Claude] = meter
	state := filepath.Join(k.m.Dir, "claude.json")
	writeState(t, state, `{"next_at":"2026-12-09T11:00:00Z","backoff_s":0,"measure":{"measured_at":"2026-12-09T11:50:00Z","windows":[{"name":"five_hour","known":true,"used":0.2,"reset_at":"0001-01-01T00:00:00Z","count":0,"limit":0}]}}`)
	before, _ := os.ReadFile(state)
	s := Settings{ClaudeOn: true}
	stop := k.run(t, s)
	defer stop()

	select {
	case <-meter.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("mesure jamais lancée")
	}
	s.ClaudeOn = false
	applied := make(chan struct{})
	go func() { k.m.Apply(s); close(applied) }()
	select {
	case <-applied:
	case <-time.After(2 * time.Second):
		t.Fatal("Apply ne revient pas : mesure pas abandonnée")
	}
	if after, _ := os.ReadFile(state); string(after) != string(before) {
		t.Fatalf("état modifié par la mesure abandonnée :\n%s\n%s", before, after)
	}
	if q := lastOf(t, k.pub, Claude); !isDisabled(q) {
		t.Fatalf("dernier quota %+v", q)
	}
}

// --- Réglages à chaud ---------------------------------------------------------------

func TestManagerApplyInterval(t *testing.T) {
	k := newManager(t)
	s := Settings{CopilotOn: true, CopilotEvery: 15 * time.Minute}
	stop := k.run(t, s)
	defer stop()
	eventually(t, "première mesure", func() bool { return k.copilot.count() == 1 })
	eventually(t, "échéance posée", func() bool { return k.m.Details()[1].NextAt.Equal(t0.Add(15 * time.Minute)) })

	s.CopilotEvery = 5 * time.Minute
	k.m.Apply(s)
	d := k.m.Details()[1]
	if d.Interval != 5*time.Minute || !d.NextAt.Equal(t0.Add(5*time.Minute)) {
		t.Fatalf("après Apply : intervalle %v, échéance %v", d.Interval, d.NextAt)
	}
	// Allongé : l'échéance n'est pas repoussée.
	s.CopilotEvery = 10 * time.Minute
	k.m.Apply(s)
	if d := k.m.Details()[1]; d.Interval != 10*time.Minute || !d.NextAt.Equal(t0.Add(5*time.Minute)) {
		t.Fatalf("allongé : intervalle %v, échéance %v", d.Interval, d.NextAt)
	}
}

func TestManagerApplyStale(t *testing.T) {
	k := newManager(t)
	s := Settings{ClaudeOn: true, CopilotOn: true}
	stop := k.run(t, s)
	defer stop()
	eventually(t, "premières mesures", func() bool { return k.claude.count() == 1 && k.copilot.count() == 1 })
	eventually(t, "premières publications", func() bool {
		return len(of(k.pub.all(), Claude)) > 0 && len(of(k.pub.all(), Copilot)) > 0
	})

	s.StaleAfter = 60 * time.Minute
	k.m.Apply(s)
	for _, p := range []string{Claude, Copilot} {
		if q := lastOf(t, k.pub, p); q.StaleAfterS != 3600 || q.Status != core.QuotaOK || len(q.Windows) == 0 {
			t.Errorf("%s republié : %+v", p, q)
		}
	}
}

// Hors de Run : réglages retenus, rien lancé ni publié.
func TestManagerApplyOutsideRun(t *testing.T) {
	k := newManager(t)
	k.m.Apply(Settings{ClaudeOn: true, CopilotOn: true})
	time.Sleep(20 * time.Millisecond)
	if k.claude.count() != 0 || k.copilot.count() != 0 || len(k.pub.all()) != 0 {
		t.Fatalf("mesuré ou publié hors de Run : %d %d %+v", k.claude.count(), k.copilot.count(), k.pub.all())
	}
	if d := k.m.Details(); len(d) != 2 || !d[0].Enabled || d[0].Origin != "faux mesureur" {
		t.Fatalf("Details : %+v", d)
	}

	// Après Run : plus rien ne tourne.
	stop := k.run(t, Settings{ClaudeOn: true})
	eventually(t, "mesure", func() bool { return k.claude.count() == 1 })
	stop()
	k.m.Apply(Settings{ClaudeOn: true, CopilotOn: true})
	ticks(k.clock, 2, 10*time.Minute)
	if k.claude.count() != 1 || k.copilot.count() != 0 {
		t.Fatalf("mesuré après Run : %d %d", k.claude.count(), k.copilot.count())
	}
}

func TestManagerSince(t *testing.T) {
	k := newManager(t)
	h, err := OpenHistory("", t0, nil)
	if err != nil {
		t.Fatal(err)
	}
	h.Record(Claude, t0, claudeWindows(0.1, 0.2))
	k.m.History = h
	if got := k.m.Since(Claude, t0.Add(-time.Hour)); len(got) != 1 {
		t.Fatalf("Since : %+v", got)
	}
	k.m.History = nil
	if got := k.m.Since(Claude, t0.Add(-time.Hour)); got != nil {
		t.Fatalf("sans historique : %+v", got)
	}
}

// --- Lignes de démarrage ------------------------------------------------------------

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestStartupLinesNeverRead(t *testing.T) {
	var requests atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		requests.Add(1)
		return nil, errors.New("aucune requête attendue")
	})}
	claudeStore := &fakeClaudeStore{creds: []ClaudeCreds{validClaude("jeton-secret")}}
	copilotStore := &fakeCopilotStore{err: errCopilotMissing}
	cm := NewClaudeMeter("test")
	cm.Store, cm.HTTP = claudeStore, client
	gm := NewCopilotMeter("test")
	gm.Store, gm.HTTP = copilotStore, client
	m := &Manager{Meters: map[string]Meter{Claude: cm, Copilot: gm}}

	lines := m.Startup(context.Background(), Settings{ClaudeOn: true, CopilotOn: true})
	want := []StartupLine{
		{Provider: Claude, Text: "quotas Claude : identifiants présents (faux magasin)", OK: true},
		{Provider: Copilot, Text: "quotas Copilot : identifiants absents (faux magasin)", Optional: true},
	}
	if !slices.Equal(lines, want) {
		t.Fatalf("lignes :\n%+v\nattendu :\n%+v", lines, want)
	}
	if claudeStore.reads != 0 || copilotStore.reads != 0 || requests.Load() != 0 {
		t.Fatalf("lecture ou requête : %d %d %d", claudeStore.reads, copilotStore.reads, requests.Load())
	}
	if claudeStore.presents != 1 || copilotStore.presents != 1 {
		t.Fatalf("Present : %d %d", claudeStore.presents, copilotStore.presents)
	}

	// Désactivés : rien appelé du tout.
	texts := m.StartupLines(context.Background(), Settings{})
	if !slices.Equal(texts, []string{"quotas Claude : désactivés (quotas.claude.enabled = false)",
		"quotas Copilot : désactivés (quotas.copilot.enabled = false)"}) {
		t.Fatalf("désactivés : %q", texts)
	}
	if claudeStore.presents != 1 || copilotStore.presents != 1 || claudeStore.reads != 0 || copilotStore.reads != 0 {
		t.Fatal("identifiants consultés pour un fournisseur désactivé")
	}
	if d := m.Startup(context.Background(), Settings{}); !d[0].Optional || d[0].OK {
		t.Fatalf("désactivé : %+v", d[0])
	}

	// Présence illisible : ni OK ni facultatif ; le texte ne cite aucun secret.
	cm.Store = &deniedStore{claudeStore}
	l := m.Startup(context.Background(), Settings{ClaudeOn: true})[0]
	if l.OK || l.Optional || !strings.HasPrefix(l.Text, "quotas Claude : identifiants illisibles (") || strings.Contains(l.Text, "jeton-secret") {
		t.Fatalf("illisible : %+v", l)
	}
}

// deniedStore : Present en erreur.
type deniedStore struct{ *fakeClaudeStore }

func (s *deniedStore) Present(context.Context) (bool, error) { return false, errClaudeDenied }

// --- Démo ---------------------------------------------------------------------------

func TestDemoHistory(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	now := t0
	d := NewDemo(now)

	claude := d.Since(Claude, now.Add(-7*24*time.Hour))
	if len(claude) < 7*24*6-1 {
		t.Fatalf("Claude : %d points", len(claude))
	}
	high := 0.0
	for i, p := range claude {
		five, ok5 := p.Windows[core.WindowFiveHour]
		seven, ok7 := p.Windows[core.WindowSevenDay]
		if !ok5 || !ok7 || p.Provider != Claude || p.At.After(now) {
			t.Fatalf("point Claude %d : %+v", i, p)
		}
		if i > 0 && p.At.Sub(claude[i-1].At) != 10*time.Minute {
			t.Fatalf("écart entre points %d : %v", i, p.At.Sub(claude[i-1].At))
		}
		if five.Used < 0 || five.Used > 1 || seven.Used < 0 || seven.Used > 1 || !five.ResetAt.After(p.At) || !seven.ResetAt.After(p.At) {
			t.Fatalf("valeurs du point %d : %+v", i, p)
		}
		high = max(high, five.Used)
	}
	if high < 0.8 {
		t.Errorf("aucune session 5 h au-dessus de 80 %% (max %.2f)", high)
	}
	if last := claude[len(claude)-1].Windows[core.WindowSevenDay]; !last.ResetAt.Equal(now.Add(76 * time.Hour).UTC()) {
		t.Errorf("réinitialisation 7 jours : %v", last.ResetAt)
	}

	copilot := d.Since(Copilot, now.Add(-30*24*time.Hour))
	if len(copilot) < 30*24*6-1 {
		t.Fatalf("Copilot : %d points", len(copilot))
	}
	for i, p := range copilot {
		m, ok := p.Windows[core.WindowMonth]
		if !ok || len(p.Windows) != 1 || m.Limit != 6000 || m.Count < 0 || m.Count > 6000 || m.Used != float64(m.Count)/6000 {
			t.Fatalf("point Copilot %d : %+v", i, p)
		}
	}
	if got := d.Since(Copilot, now.Add(-time.Hour)); len(got) != 7 {
		t.Errorf("Since sur une heure : %d points", len(got))
	}
	if got := d.Since("autre", now.Add(-time.Hour)); got != nil {
		t.Errorf("fournisseur inconnu : %+v", got)
	}
	details := d.Details()
	if len(details) != 2 || details[0].Provider != Claude || details[1].Provider != Copilot ||
		details[0].Origin != "données de test" || !details[1].Enabled {
		t.Fatalf("Details : %+v", details)
	}
	// Intervalles par défaut de la configuration : Claude 10 min, Copilot 2 min.
	if details[0].Interval != 10*time.Minute || details[1].Interval != 2*time.Minute {
		t.Errorf("intervalles : Claude %v, Copilot %v", details[0].Interval, details[1].Interval)
	}

	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("fichiers créés : %v", entries)
	}
}
