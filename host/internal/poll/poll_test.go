package poll

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

var t0 = time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)

// result : ce que rend une mesure du faux Meter.
type result struct {
	used      float64 // valeur du mois ; ignorée si err
	err       error
	noRequest bool // identifiants absents : aucune requête
	warnings  []string
}

// fakeMeter rend les résultats prévus dans l'ordre (le dernier se répète),
// datés de l'horloge, et compte les mesures.
type fakeMeter struct {
	results []result
	clock   *clock
	calls   int
}

func (m *fakeMeter) Measure(context.Context) (*quota.Snapshot, []string, bool, error) {
	m.calls++
	r := m.results[min(m.calls, len(m.results))-1]
	if r.err != nil {
		return nil, r.warnings, !r.noRequest, r.err
	}
	snap := &quota.Snapshot{Provider: quota.Copilot, AcquiredAt: m.clock.now,
		Month: &quota.Window{Used: r.used, ResetsAt: t0.Add(24 * time.Hour), Count: &quota.Count{Used: int64(r.used * 100), Limit: 100}}}
	return snap, r.warnings, true, nil
}

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

func noJitter(d time.Duration) time.Duration { return d }

func newSource(results ...result) (*Source, *fakeMeter, *clock) {
	c := &clock{now: t0}
	m := &fakeMeter{results: results, clock: c}
	return &Source{Meter: m, Provider: quota.Copilot, Interval: time.Minute, Now: c.Now, Jitter: noJitter}, m, c
}

func TestSameValuesRefreshTheDateWithoutChange(t *testing.T) {
	src, _, c := newSource(result{used: 0.4})
	if wait := src.Poll(context.Background()); wait != time.Minute {
		t.Errorf("prochaine mesure dans %s, attendu l'intervalle", wait)
	}
	if changed, _, err := src.Refresh(t0); !changed || err != nil {
		t.Fatalf("première mesure : changed=%v err=%v", changed, err)
	}

	c.now = t0.Add(time.Minute)
	src.Poll(context.Background())
	// Mêmes valeurs : pas d'émission anticipée, mais la mesure est rajeunie.
	if changed, _, _ := src.Refresh(c.now); changed {
		t.Error("valeurs identiques signalées comme nouvelles")
	}
	if !src.Current().AcquiredAt.Equal(c.now) {
		t.Errorf("date de mesure non mise à jour : %v", src.Current().AcquiredAt)
	}
}

func TestNoRequestRechecksCredentialsEveryMinute(t *testing.T) {
	missing := &quota.UnavailableError{Status: quota.NoCredentials, Err: errors.New("absent")}
	src, _, _ := newSource(result{err: missing, noRequest: true})
	if wait := src.Poll(context.Background()); wait != CredentialRecheck {
		t.Errorf("attente %s, attendu CredentialRecheck", wait)
	}
	if _, _, err := src.Refresh(t0); !errors.Is(err, missing) {
		t.Errorf("erreur de la mesure : %v", err)
	}
}

func TestNetworkErrorKeepsLastSuccess(t *testing.T) {
	src, _, c := newSource(result{used: 0.4}, result{err: errors.New("connexion refusée")})
	src.Poll(context.Background())
	src.Refresh(t0)

	c.now = t0.Add(time.Minute)
	if wait := src.Poll(context.Background()); wait != time.Minute {
		t.Errorf("prochaine mesure dans %s", wait)
	}
	changed, _, err := src.Refresh(c.now)
	if err == nil || changed {
		t.Errorf("une erreur réseau n'est pas un changement : %v", err)
	}
	if snap := src.Current(); snap == nil || !snap.AcquiredAt.Equal(t0) {
		t.Errorf("dernière mesure perdue ou rajeunie : %+v", snap)
	}
}

// Au réveil de l'ordinateur, la mesure due part avant le retour du réseau :
// sans requête arrivée chez le fournisseur, on réessaie vite.
func TestUnreachableNetworkRetriesSoon(t *testing.T) {
	dns := &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: "api.anthropic.com"}}
	wrapped := fmt.Errorf("requête quotas Claude : %w", &url.Error{Op: "Get", URL: "https://api.anthropic.com", Err: dns})
	src, _, _ := newSource(result{err: wrapped})
	src.Interval = 10 * time.Minute
	if wait := src.Poll(context.Background()); wait != CredentialRecheck {
		t.Errorf("réseau injoignable : attente %s, attendu CredentialRecheck", wait)
	}

	// Une erreur après la connexion a pu être comptée : l'intervalle.
	timeout := &net.OpError{Op: "read", Net: "tcp", Err: errors.New("i/o timeout")}
	src, _, _ = newSource(result{err: fmt.Errorf("requête quotas Claude : %w", timeout)})
	src.Interval = 10 * time.Minute
	if wait := src.Poll(context.Background()); wait != 10*time.Minute {
		t.Errorf("erreur après connexion : attente %s, attendu l'intervalle", wait)
	}
}

// 401 puis relecture : jeton expiré ou absent. La mesure suivante relit sans
// requête, elle peut partir dans la minute ; un refus attend l'intervalle.
func TestCredentialsLostAfterRequestRecheckSoon(t *testing.T) {
	for status, want := range map[quota.Status]time.Duration{
		quota.TokenExpired:  CredentialRecheck,
		quota.NoCredentials: CredentialRecheck,
		quota.AuthRefused:   10 * time.Minute,
	} {
		src, _, _ := newSource(result{err: &quota.UnavailableError{Status: status, Err: errors.New("401")}})
		src.Interval = 10 * time.Minute
		if wait := src.Poll(context.Background()); wait != want {
			t.Errorf("%s après requête : attente %s, attendu %s", status, wait, want)
		}
	}
}

// Arrêt du programme pendant une mesure : l'échéance enregistrée ne bouge
// pas, le redémarrage mesure aussitôt si elle était due.
func TestCanceledMeasureKeepsSchedule(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	src, _, _ := newSource(result{err: context.Canceled})
	src.StatePath = path
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	src.Poll(ctx)
	if !src.NextAt().IsZero() {
		t.Errorf("échéance déplacée par une mesure interrompue : %v", src.NextAt())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("état écrit par une mesure interrompue : %v", err)
	}
}

func TestRateLimitBackoff(t *testing.T) {
	limited := &quota.RateLimitError{}
	src, m, _ := newSource(result{err: limited})

	var waits []time.Duration
	for range 6 {
		waits = append(waits, src.Poll(context.Background()))
	}
	want := []time.Duration{2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 16 * time.Minute, 30 * time.Minute, 30 * time.Minute}
	if !slices.Equal(waits, want) {
		t.Errorf("attentes %v, attendu %v", waits, want)
	}
	if _, _, err := src.Refresh(t0); err == nil {
		t.Error("429 : erreur attendue")
	}

	limited.RetryAfter = 45 * time.Minute
	if wait := src.Poll(context.Background()); wait != 45*time.Minute {
		t.Errorf("Retry-After ignoré : %s", wait)
	}
	limited.RetryAfter = 5 * time.Second
	if wait := src.Poll(context.Background()); wait != time.Minute {
		t.Errorf("jamais moins que l'intervalle : %s", wait)
	}

	m.results = []result{{used: 0.4}}
	if wait := src.Poll(context.Background()); wait != time.Minute {
		t.Errorf("après succès, retour à l'intervalle : %s", wait)
	}
	if _, _, err := src.Refresh(t0); err != nil {
		t.Errorf("succès : %v", err)
	}
}

func TestWarningsReportedOnce(t *testing.T) {
	src, _, _ := newSource(result{used: 0.4, warnings: []string{"reset inconnu"}})
	src.Poll(context.Background())
	if _, warnings, _ := src.Refresh(t0); len(warnings) != 1 {
		t.Errorf("avertissement attendu : %v", warnings)
	}
	src.Poll(context.Background())
	if _, warnings, _ := src.Refresh(t0); len(warnings) != 0 {
		t.Errorf("même avertissement répété : %v", warnings)
	}
}

// blockingMeter attend le feu vert : une requête lente.
type blockingMeter struct{ release chan struct{} }

func (m *blockingMeter) Measure(context.Context) (*quota.Snapshot, []string, bool, error) {
	<-m.release
	return &quota.Snapshot{Provider: quota.Copilot, AcquiredAt: t0}, nil, true, nil
}

func TestRefreshNeverWaitsForTheNetwork(t *testing.T) {
	meter := &blockingMeter{release: make(chan struct{})}
	src := &Source{Meter: meter, Interval: time.Hour, Now: func() time.Time { return t0 }}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go src.Run(ctx)

	done := make(chan struct{})
	go func() {
		src.Refresh(t0)
		src.Current()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Refresh bloqué par une requête en cours")
	}
	close(meter.release)
}

func TestRunStopsOnCancel(t *testing.T) {
	src, _, _ := newSource(result{used: 0.4})
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		src.Run(ctx)
		close(stopped)
	}()
	cancel()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("Run ne s'arrête pas")
	}
}

func TestPollSchedulesNextMeasure(t *testing.T) {
	src, _, c := newSource(result{used: 0.4})
	if !src.NextAt().IsZero() {
		t.Error("au démarrage, mesure immédiate attendue")
	}
	src.Poll(context.Background())
	if next := src.NextAt(); !next.Equal(c.now.Add(time.Minute)) {
		t.Errorf("prochaine mesure %v, attendu dans l'intervalle", next)
	}
}

func TestDefaultJitterStaysWithin10Percent(t *testing.T) {
	src := &Source{}
	for range 1000 {
		if d := src.jitter(10 * time.Minute); d < 9*time.Minute || d > 11*time.Minute {
			t.Fatalf("jitter hors de ±10 %% : %s", d)
		}
	}
}

func TestStateSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent-beacon", "copilot-state.json")
	first, m, c := newSource(result{err: &quota.RateLimitError{}})
	first.StatePath = path
	first.Poll(context.Background()) // 429 : backoff
	m.results = []result{{used: 0.4}}
	first.Poll(context.Background()) // succès : mesure gardée
	m.results = []result{{err: &quota.RateLimitError{}}}
	first.Poll(context.Background()) // 429 de nouveau : backoff gardé, mesure aussi

	again, meter, _ := newSource(result{used: 0.5})
	again.Now = c.Now
	again.StatePath = path
	again.loadState()
	if !again.NextAt().Equal(first.NextAt()) || again.backoff != first.backoff {
		t.Errorf("échéance %v / backoff %s, attendu %v / %s", again.NextAt(), again.backoff, first.NextAt(), first.backoff)
	}
	changed, _, _ := again.Refresh(c.now)
	snap := again.Current()
	if !changed || snap == nil || snap.Provider != quota.Copilot || snap.Month == nil || snap.Month.Used != 0.4 ||
		snap.Month.Count == nil || *snap.Month.Count != (quota.Count{Used: 40, Limit: 100}) || !snap.AcquiredAt.Equal(t0) {
		t.Errorf("dernière mesure non reprise : changed=%v %+v", changed, snap)
	}

	// Avant l'échéance, un redémarrage ne fait aucune requête.
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { again.Run(ctx); close(done) }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	<-done
	if meter.calls != 0 {
		t.Errorf("%d mesure(s) avant l'échéance gardée", meter.calls)
	}
}

func TestOldClaudeStateIsStillRead(t *testing.T) {
	// Fichier écrit avant Copilot : fenêtres de Claude, sans fournisseur.
	path := filepath.Join(t.TempDir(), "claude-state.json")
	os.WriteFile(path, []byte(`{"next_at":"2026-10-08T12:10:00Z","backoff_s":0,"snapshot":{"acquired_at":"2026-10-08T12:00:00Z",`+
		`"five_hour":{"used":0.03,"resets_at":"2026-10-08T15:00:00Z"},"seven_day":null}}`), 0o600)
	src, _, _ := newSource()
	src.Provider = quota.Claude
	src.StatePath = path
	src.loadState()
	snap := src.Current()
	if snap == nil || snap.Provider != quota.Claude || snap.FiveHour == nil || snap.FiveHour.Used != 0.03 || snap.SevenDay != nil {
		t.Errorf("ancien état mal relu : %+v", snap)
	}
}

func TestDueAfterRestartMeasuresAtOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "copilot-state.json")
	os.WriteFile(path, []byte(`{"next_at":"2026-10-08T11:00:00Z","backoff_s":0}`), 0o600) // passée
	src, m, _ := newSource(result{used: 0.4})
	src.StatePath = path
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { src.Run(ctx); close(done) }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	<-done
	if m.calls != 1 {
		t.Errorf("%d mesure(s), attendu une mesure immédiate", m.calls)
	}
}

func TestUnreadableStateAndFixturesAreIgnored(t *testing.T) {
	corrupt := filepath.Join(t.TempDir(), "corrompu.json")
	os.WriteFile(corrupt, []byte("{"), 0o600)
	src, _, _ := newSource()
	src.StatePath = corrupt
	src.loadState()
	if _, warnings, _ := src.Refresh(t0); len(warnings) != 1 || !src.NextAt().IsZero() {
		t.Errorf("état illisible : avertissement et mesure immédiate attendus (%v)", warnings)
	}

	// Une donnée de test n'est jamais écrite : rien à reprendre.
	if toSaved(&quota.Snapshot{Provider: quota.Copilot, Test: true}) != nil {
		t.Error("une donnée de test ne doit jamais être gardée comme mesure réelle")
	}
}

func TestShorterIntervalCapsSavedDeadline(t *testing.T) {
	// Échéance gardée par une version qui mesurait toutes les 10 min ; la
	// source mesure maintenant chaque minute (newSource).
	path := filepath.Join(t.TempDir(), "copilot-state.json")
	os.WriteFile(path, []byte(`{"next_at":"2026-10-08T12:09:00Z","backoff_s":0}`), 0o600)
	src, _, c := newSource(result{used: 0.4})
	src.StatePath = path
	src.loadState()
	if limit := c.now.Add(66 * time.Second); !src.NextAt().Equal(limit) {
		t.Errorf("échéance %v, attendu au plus l'intervalle actuel jitter compris (%v)", src.NextAt(), limit)
	}

	// Un backoff en cours (429) reste respecté.
	os.WriteFile(path, []byte(`{"next_at":"2026-10-08T12:20:00Z","backoff_s":1200}`), 0o600)
	src, _, _ = newSource(result{used: 0.4})
	src.StatePath = path
	src.loadState()
	if want := t0.Add(20 * time.Minute); !src.NextAt().Equal(want) {
		t.Errorf("backoff : échéance %v, attendu %v", src.NextAt(), want)
	}
}
