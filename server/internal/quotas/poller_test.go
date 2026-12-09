package quotas

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// --- Doublures du planificateur ---------------------------------------------------

// syncClock : horloge factice partagée entre le test et la goroutine de Run.
type syncClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *syncClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *syncClock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// step : ce que rend une mesure du faux mesureur.
type step struct {
	used      float64 // part du mois ; ignorée si err
	err       error
	noRequest bool // aucune requête partie (identifiants absents)
	warnings  []string
	during    func() // appelé pendant la mesure (annulation…)
}

// fakeMeter rend les étapes prévues dans l'ordre (la dernière se répète),
// datées de l'horloge, et compte ses mesures.
type fakeMeter struct {
	clock *syncClock
	mu    sync.Mutex
	steps []step
	calls int
}

func (m *fakeMeter) Measure(context.Context) (Result, error) {
	m.mu.Lock()
	m.calls++
	s := m.steps[min(m.calls, len(m.steps))-1]
	m.mu.Unlock()
	if s.during != nil {
		s.during()
	}
	res := Result{Requested: !s.noRequest, Warnings: s.warnings}
	if s.err != nil {
		return res, s.err
	}
	res.Windows, res.MeasuredAt = monthWindow(s.used), m.clock.Now().Round(0)
	return res, nil
}

func (m *fakeMeter) Present(context.Context) (bool, error) { return true, nil }
func (m *fakeMeter) Describe() string                      { return "faux mesureur" }

func (m *fakeMeter) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

func (m *fakeMeter) set(steps ...step) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.steps, m.calls = steps, 0
}

func monthWindow(used float64) []core.QuotaWindow {
	return []core.QuotaWindow{{Name: core.WindowMonth, Known: true, Used: used,
		ResetAt: t0.Add(24 * time.Hour), Count: int(used * 300), Limit: 300}}
}

// recorder garde les quotas publiés.
type recorder struct {
	mu     sync.Mutex
	quotas []core.Quota
}

func (r *recorder) publish(q core.Quota) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.quotas = append(r.quotas, q)
}

func (r *recorder) all() []core.Quota {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.quotas)
}

func (r *recorder) last(t *testing.T) core.Quota {
	t.Helper()
	all := r.all()
	if len(all) == 0 {
		t.Fatal("aucun quota publié")
	}
	return all[len(all)-1]
}

// lockedBuffer : journal lu par le test pendant que Run écrit.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *lockedBuffer) lines() []string {
	text := strings.TrimSpace(b.String())
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

type pollerKit struct {
	p     *Poller
	meter *fakeMeter
	clock *syncClock
	pub   *recorder
	log   *lockedBuffer
}

func newPoller(steps ...step) pollerKit {
	clk := &syncClock{now: t0}
	k := pollerKit{meter: &fakeMeter{clock: clk, steps: steps}, clock: clk, pub: &recorder{}, log: &lockedBuffer{}}
	k.p = &Poller{Provider: Copilot, Meter: k.meter, Publish: k.pub.publish,
		Log: log.New(k.log, "", 0), Now: clk.Now, Jitter: func(d time.Duration) time.Duration { return d }}
	return k
}

var (
	dialErr = fmt.Errorf("requête de quotas : %w", &url.Error{Op: "Get", URL: "https://api.github.com",
		Err: &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: "api.github.com"}}})
	readErr      = fmt.Errorf("requête de quotas : %w", &net.OpError{Op: "read", Net: "tcp", Err: errors.New("i/o timeout")})
	err500       = &statusError{provider: "GitHub", code: 500}
	noCreds      = &Unavailable{Status: core.QuotaNoCredentials, Err: errors.New("jeton introuvable")}
	expired      = &Unavailable{Status: core.QuotaTokenExpired, Err: errors.New("jeton expiré")}
	refused      = &Unavailable{Status: core.QuotaAuthRefused, Err: errors.New("jeton refusé")}
	limited      = step{err: &RateLimited{}}
	limitedAfter = func(d time.Duration) step { return step{err: &RateLimited{RetryAfter: d}} }
)

func writeState(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// eventually attend `cond` (au plus 2 s).
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("délai dépassé : %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

// runPoller lance Run (battement de 1 ms) ; la fonction rendue l'arrête et
// attend sa fin.
func runPoller(t *testing.T, p *Poller) (stop func()) {
	t.Helper()
	p.tick = time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.Run(ctx); close(done) }()
	return func() {
		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("Run ne s'arrête pas")
		}
	}
}

// --- Attentes -----------------------------------------------------------------------

func TestPollerWaits(t *testing.T) {
	m := time.Minute
	for _, tc := range []struct {
		name     string
		interval time.Duration // 0 : défaut (10 min)
		steps    []step
		want     []time.Duration
	}{
		{"réussite", 0, []step{{used: 0.4}}, []time.Duration{10 * m}},
		{"429 doublé puis plafonné", 0, []step{limited, limited, limited}, []time.Duration{20 * m, 30 * m, 30 * m}},
		{"Retry-After respecté", 0, []step{limitedAfter(45 * m)}, []time.Duration{45 * m}},
		{"Retry-After jamais sous l'intervalle", 0, []step{limitedAfter(m)}, []time.Duration{10 * m}},
		{"plafond jamais sous l'intervalle", 15 * m, []step{limited, limited}, []time.Duration{30 * m, 30 * m}},
		{"aucune requête", 0, []step{{err: noCreds, noRequest: true}}, []time.Duration{Recheck}},
		{"connexion impossible (dial)", 0, []step{{err: dialErr}}, []time.Duration{Recheck}},
		{"erreur après connexion", 0, []step{{err: readErr}}, []time.Duration{10 * m}},
		{"erreur 500", 0, []step{{err: err500}}, []time.Duration{10 * m}},
		{"accès refusé", 0, []step{{err: refused}}, []time.Duration{10 * m}},
		{"jeton expiré après requête", 0, []step{{err: expired}}, []time.Duration{Recheck}},
		{"identifiants perdus après requête", 0, []step{{err: noCreds}}, []time.Duration{Recheck}},
		{"réussite après 429 : attente remise à zéro", 0,
			[]step{limited, limited, {used: 0.4}, limited}, []time.Duration{20 * m, 30 * m, 10 * m, 20 * m}},
		{"erreur après 429 : attente gardée", 0,
			[]step{limited, {err: err500}, limited}, []time.Duration{20 * m, 10 * m, 30 * m}},
		{"accès refusé, dial, sans identifiants après 429 : attente gardée", 0,
			[]step{limited, {err: refused}, {err: dialErr}, {err: noCreds, noRequest: true}, limited},
			[]time.Duration{20 * m, 10 * m, Recheck, Recheck, 30 * m}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := newPoller()
			if tc.interval > 0 {
				k.p.Configure(tc.interval, 0)
			}
			var got []time.Duration
			for _, s := range tc.steps {
				k.meter.set(s)
				wait := k.p.Poll(context.Background())
				got = append(got, wait)
				if next := k.p.Details().NextAt; !next.Equal(k.clock.Now().Add(wait)) {
					t.Errorf("échéance %v, attendu maintenant + %s", next, wait)
				}
				k.clock.Add(wait)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("attentes %v, attendu %v", got, tc.want)
			}
		})
	}
}

// L'aléa porte sur l'intervalle et l'attente doublée, jamais sur le réessai
// d'une minute ni sur un Retry-After.
func TestPollerJitter(t *testing.T) {
	k := newPoller()
	k.p.Jitter = func(d time.Duration) time.Duration { return d + time.Second }
	for _, tc := range []struct {
		step step
		want time.Duration
	}{
		{step{used: 0.4}, 10*time.Minute + time.Second},
		{limited, 20*time.Minute + time.Second},
		{limitedAfter(45 * time.Minute), 45 * time.Minute},
		{step{err: dialErr}, Recheck},
	} {
		k.meter.set(tc.step)
		if wait := k.p.Poll(context.Background()); wait != tc.want {
			t.Errorf("%v : attente %s, attendu %s", tc.step.err, wait, tc.want)
		}
	}

	p := &Poller{}
	for range 1000 {
		if d := p.jitter(10 * time.Minute); d < 9*time.Minute || d > 11*time.Minute {
			t.Fatalf("aléa hors de ±10 %% : %s", d)
		}
	}
}

func TestPollerDefaults(t *testing.T) {
	k := newPoller(step{used: 0.4})
	if d := k.p.Details(); d.Interval != 10*time.Minute || d.Provider != Copilot || d.Origin != "faux mesureur" ||
		!d.NextAt.IsZero() || d.Backoff != 0 || d.Incident != nil {
		t.Errorf("détail initial %+v", d)
	}
	k.p.Configure(0, 0) // zéro : inchangé
	k.p.Poll(context.Background())
	if q := k.pub.last(t); q.StaleAfterS != 1200 || !q.NextAt.Equal(t0.Add(10*time.Minute)) {
		t.Errorf("valeurs par défaut : %+v", q)
	}
}

// --- Publication --------------------------------------------------------------------

func TestPollerPublishes(t *testing.T) {
	k := newPoller(step{used: 0.4})
	k.p.Poll(context.Background())
	want := core.Quota{Provider: Copilot, Status: core.QuotaOK, Windows: monthWindow(0.4), MeasuredAt: t0,
		NextAt: t0.Add(10 * time.Minute), StaleAfterS: 1200}
	if got := k.pub.last(t); !reflect.DeepEqual(got, want) {
		t.Errorf("publié %+v\nattendu %+v", got, want)
	}

	// Erreur passagère : la dernière mesure reste, sans rajeunir.
	k.clock.Add(10 * time.Minute)
	k.meter.set(step{err: err500})
	k.p.Poll(context.Background())
	want.NextAt = t0.Add(20 * time.Minute)
	if got := k.pub.last(t); !reflect.DeepEqual(got, want) {
		t.Errorf("après une erreur : %+v\nattendu %+v", got, want)
	}
	inc := k.p.Details().Incident
	if inc == nil || !inc.At.Equal(t0.Add(10*time.Minute)) || !inc.RetryAt.Equal(t0.Add(20*time.Minute)) ||
		!strings.Contains(inc.Text, "500") {
		t.Errorf("incident %+v", inc)
	}

	// Aucune mesure réussie : indisponible, sans fenêtres.
	k = newPoller(step{err: err500})
	k.p.Poll(context.Background())
	if got := k.pub.last(t); got.Status != core.QuotaUnavailable || got.Windows != nil || !got.MeasuredAt.IsZero() || got.Test {
		t.Errorf("sans mesure : %+v", got)
	}

	// Action de l'utilisateur nécessaire : son statut.
	k = newPoller(step{err: noCreds, noRequest: true})
	k.p.Poll(context.Background())
	if got := k.pub.last(t); got.Status != core.QuotaNoCredentials || !got.NextAt.Equal(t0.Add(Recheck)) {
		t.Errorf("sans identifiants : %+v", got)
	}
}

// Configure republie seulement pendant Run : arrêté (désactivé), le cœur
// garde ce que le gestionnaire y a mis.
func TestPollerConfigureRepublishes(t *testing.T) {
	k := newPoller(step{used: 0.4})
	k.p.Configure(0, 30*time.Minute) // jamais lancé : rien à republier
	stop := runPoller(t, k.p)
	eventually(t, "première mesure", func() bool { return len(k.pub.all()) == 1 })
	if q := k.pub.last(t); q.StaleAfterS != 1800 {
		t.Errorf("seuil %d s, attendu 1800", q.StaleAfterS)
	}
	k.p.Configure(0, 40*time.Minute)
	all := k.pub.all()
	if len(all) != 2 || all[1].StaleAfterS != 2400 || !reflect.DeepEqual(all[1].Windows, monthWindow(0.4)) {
		t.Errorf("republication %+v", all)
	}
	k.p.Configure(0, 40*time.Minute) // inchangé : rien
	if n := len(k.pub.all()); n != 2 {
		t.Errorf("%d publications, attendu 2", n)
	}
	// Intervalle raccourci : l'échéance publiée suit.
	k.p.Configure(5*time.Minute, 0)
	if q := k.pub.last(t); len(k.pub.all()) != 3 || !q.NextAt.Equal(t0.Add(5*time.Minute)) {
		t.Errorf("échéance republiée %v (%d publications)", q.NextAt, len(k.pub.all()))
	}
	stop()

	// Run revenu : Configure change les réglages sans rien publier.
	k.p.Configure(2*time.Minute, 50*time.Minute)
	if n := len(k.pub.all()); n != 3 {
		t.Errorf("%d publication(s) après l'arrêt", n-3)
	}
	if d := k.p.Details(); d.Interval != 2*time.Minute || !d.NextAt.Equal(t0.Add(2*time.Minute)) {
		t.Errorf("réglages non pris à l'arrêt : %+v", d)
	}

	// Jamais lancé, même après une mesure publiée par Poll : rien.
	k = newPoller(step{used: 0.4})
	k.p.Poll(context.Background())
	k.p.Configure(5*time.Minute, 40*time.Minute)
	if n := len(k.pub.all()); n != 1 {
		t.Errorf("%d publications sans Run, attendu 1 (la mesure)", n)
	}
}

// Details.Backoff : seulement pendant une attente après 429 ; l'attente
// gardée pour le doublement ne s'y montre pas.
func TestPollerDetailsBackoff(t *testing.T) {
	k := newPoller(limited)
	k.p.Poll(context.Background())
	if b := k.p.Details().Backoff; b != 20*time.Minute {
		t.Errorf("après 429 : %s, attendu 20 min", b)
	}
	for _, s := range []step{{err: err500}, {err: expired}, {err: dialErr}} {
		k.meter.set(s)
		k.p.Poll(context.Background())
		if b := k.p.Details().Backoff; b != 0 {
			t.Errorf("après %v : %s, attendu 0", s.err, b)
		}
	}
	k.meter.set(limited)
	if wait := k.p.Poll(context.Background()); wait != 30*time.Minute || k.p.Details().Backoff != 30*time.Minute {
		t.Errorf("429 suivant : attente %s, détail %s, attendu 30 min", wait, k.p.Details().Backoff)
	}
	k.meter.set(step{used: 0.4})
	k.p.Poll(context.Background())
	if b := k.p.Details().Backoff; b != 0 {
		t.Errorf("après réussite : %s", b)
	}
}

func TestPollerRecordsHistory(t *testing.T) {
	h, err := OpenHistory(filepath.Join(t.TempDir(), "quotas", HistoryFile), t0, nil)
	if err != nil {
		t.Fatal(err)
	}
	k := newPoller(step{used: 0.4})
	k.p.History = h
	k.p.Poll(context.Background())
	points := h.Since(Copilot, time.Time{})
	if len(points) != 1 || !points[0].At.Equal(t0) || points[0].Windows[core.WindowMonth].Used != 0.4 {
		t.Fatalf("historique %+v", points)
	}
	k.clock.Add(time.Hour)
	for _, s := range []step{{err: err500}, limited, {err: noCreds, noRequest: true}} {
		k.meter.set(s)
		k.p.Poll(context.Background())
	}
	if n := len(h.Since(Copilot, time.Time{})); n != 1 {
		t.Errorf("%d points, une erreur ne doit rien garder", n)
	}
}

// --- État gardé ---------------------------------------------------------------------

func TestPollerStateReload(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "quotas")
	path := filepath.Join(dir, "copilot.json")
	first := newPoller(step{used: 0.4})
	first.p.StatePath = path
	first.p.Poll(context.Background())
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("fichier d'état : %v %v", info, err)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("dossier d'état : %v %v", info, err)
	}

	// Nouveau planificateur avant l'échéance : aucune mesure, la mesure
	// gardée est publiée au chargement.
	again := newPoller(step{used: 0.5})
	again.clock.Add(2 * time.Minute)
	again.p.StatePath = path
	stop := runPoller(t, again.p)
	eventually(t, "publication au chargement", func() bool { return len(again.pub.all()) > 0 })
	time.Sleep(30 * time.Millisecond) // une trentaine de battements
	stop()
	if n := again.meter.count(); n != 0 {
		t.Errorf("%d mesure(s) avant l'échéance gardée", n)
	}
	want := core.Quota{Provider: Copilot, Status: core.QuotaOK, Windows: monthWindow(0.4), MeasuredAt: t0,
		NextAt: t0.Add(10 * time.Minute), StaleAfterS: 1200}
	if got := again.pub.all()[0]; !reflect.DeepEqual(got, want) {
		t.Errorf("mesure reprise %+v\nattendu %+v", got, want)
	}
}

func TestPollerStateRules(t *testing.T) {
	path := filepath.Join(t.TempDir(), "copilot.json")

	// Mesure de plus de 24 h : ignorée, rien de publié.
	writeState(t, path, `{"next_at":"2026-12-09T12:05:00Z","backoff_s":0,`+
		`"measure":{"measured_at":"2026-12-08T11:00:00Z","windows":[{"name":"month","known":true,"used":0.4}]}}`)
	k := newPoller()
	k.p.StatePath = path
	k.p.loadState()
	if n := len(k.pub.all()); n != 0 {
		t.Errorf("mesure de 25 h publiée : %+v", k.pub.all())
	}
	if next := k.p.Details().NextAt; !next.Equal(t0.Add(5 * time.Minute)) {
		t.Errorf("échéance %v", next)
	}

	// Échéance lointaine (intervalle raccourci entre-temps) : ramenée à
	// 1,1 × l'intervalle.
	writeState(t, path, `{"next_at":"2026-12-09T15:00:00Z","backoff_s":0}`)
	k = newPoller()
	k.p.StatePath = path
	k.p.loadState()
	if next := k.p.Details().NextAt; !next.Equal(t0.Add(11 * time.Minute)) {
		t.Errorf("échéance %v, attendu ramenée à maintenant + 11 min", next)
	}

	// Attente après 429 reprise : respectée, puis doublée au 429 suivant.
	writeState(t, path, `{"next_at":"2026-12-09T12:20:00Z","backoff_s":1200,`+
		`"incident":{"at":"2026-12-09T11:40:00Z","text":"trop de requêtes (429)","retry_at":"2026-12-09T12:20:00Z","rate_limited":true}}`)
	k = newPoller(limited)
	k.p.Configure(5*time.Minute, 0)
	k.p.StatePath = path
	k.p.loadState()
	d := k.p.Details()
	if !d.NextAt.Equal(t0.Add(20*time.Minute)) || d.Backoff != 20*time.Minute {
		t.Errorf("attente reprise : %+v", d)
	}
	wantInc := &Incident{At: t0.Add(-20 * time.Minute), Text: "trop de requêtes (429)",
		RetryAt: t0.Add(20 * time.Minute), RateLimited: true}
	if !reflect.DeepEqual(d.Incident, wantInc) {
		t.Errorf("incident repris %+v", d.Incident)
	}
	if wait := k.p.Poll(context.Background()); wait != 30*time.Minute {
		t.Errorf("429 après reprise : attente %s, attendu 30 min (20 doublé, plafonné)", wait)
	}

	// Attente gardée mais dernier incident autre qu'un 429 : pas d'attente
	// en cours au détail, doublement repris au 429 suivant.
	writeState(t, path, `{"next_at":"2026-12-09T12:05:00Z","backoff_s":1200,`+
		`"incident":{"at":"2026-12-09T11:55:00Z","text":"mesure impossible : réponse HTTP 500 de GitHub","retry_at":"2026-12-09T12:05:00Z"}}`)
	k = newPoller(limited)
	k.p.StatePath = path
	k.p.loadState()
	if d := k.p.Details(); d.Backoff != 0 || !d.NextAt.Equal(t0.Add(5*time.Minute)) {
		t.Errorf("après un 500 gardé : %+v", d)
	}
	if wait := k.p.Poll(context.Background()); wait != 30*time.Minute {
		t.Errorf("429 après reprise d'un 500 : attente %s, attendu 30 min", wait)
	}

	// Fichier absent : mesure immédiate, sans avertissement.
	k = newPoller()
	k.p.StatePath = filepath.Join(t.TempDir(), "absent.json")
	k.p.loadState()
	if !k.p.Details().NextAt.IsZero() || k.log.String() != "" {
		t.Errorf("fichier absent : %v %q", k.p.Details().NextAt, k.log.String())
	}
}

func TestPollerCorruptState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "copilot.json")
	writeState(t, path, `{"next_at":`)
	k := newPoller(step{used: 0.4})
	k.p.StatePath = path
	stop := runPoller(t, k.p)
	eventually(t, "mesure immédiate", func() bool { return k.meter.count() == 1 })
	stop()
	if lines := k.log.lines(); len(lines) != 1 || !strings.Contains(lines[0], "illisible") {
		t.Errorf("journal %q, attendu un avertissement", lines)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var st savedState
	if err := json.Unmarshal(data, &st); err != nil || !st.NextAt.Equal(t0.Add(10*time.Minute)) || st.Measure == nil {
		t.Errorf("fichier non réécrit : %v %s", err, data)
	}
}

func TestPollerCancelledMeasure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "copilot.json")
	h, _ := OpenHistory("", t0, nil)
	k := newPoller(step{used: 0.4})
	k.p.StatePath, k.p.History = path, h
	k.p.Poll(context.Background())
	before, _ := os.ReadFile(path)
	published := len(k.pub.all())
	details := k.p.Details()

	k.clock.Add(time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	k.meter.set(step{err: context.Canceled, during: cancel})
	if wait := k.p.Poll(ctx); wait != 0 {
		t.Errorf("mesure coupée : attente %s, attendu 0", wait)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Errorf("état modifié par une mesure coupée :\n%s\n%s", before, after)
	}
	if n := len(k.pub.all()); n != published {
		t.Errorf("%d publication(s) après une mesure coupée", n-published)
	}
	if !reflect.DeepEqual(k.p.Details(), details) {
		t.Errorf("détail modifié : %+v", k.p.Details())
	}
	if n := len(h.Since(Copilot, time.Time{})); n != 1 {
		t.Errorf("historique : %d points", n)
	}
}

// Veille de l'ordinateur : l'horloge murale saute de 2 h, une seule mesure
// part au battement suivant.
func TestPollerWallClockAfterSleep(t *testing.T) {
	k := newPoller(step{used: 0.4})
	stop := runPoller(t, k.p)
	defer stop()
	eventually(t, "première mesure", func() bool { return k.meter.count() == 1 })
	time.Sleep(20 * time.Millisecond)
	if n := k.meter.count(); n != 1 {
		t.Fatalf("%d mesures avant l'échéance", n)
	}
	k.clock.Add(2 * time.Hour)
	eventually(t, "mesure au réveil", func() bool { return k.meter.count() == 2 })
	time.Sleep(30 * time.Millisecond)
	if n := k.meter.count(); n != 2 {
		t.Errorf("%d mesures, attendu une seule au réveil", n)
	}
}

func TestPollerIntervalChangeKeepsBackoff(t *testing.T) {
	k := newPoller(limited)
	k.p.Poll(context.Background())
	k.p.Poll(context.Background()) // attente de 30 min
	next := k.p.Details().NextAt
	if !next.Equal(t0.Add(30 * time.Minute)) {
		t.Fatalf("échéance %v", next)
	}
	k.p.Configure(5*time.Minute, 0)
	if got := k.p.Details().NextAt; !got.Equal(next) {
		t.Errorf("un intervalle raccourci écourte l'attente après 429 : %v", got)
	}

	k = newPoller(step{used: 0.4})
	k.p.Poll(context.Background())
	k.p.Configure(5*time.Minute, 0)
	if got := k.p.Details().NextAt; got.After(t0.Add(5 * time.Minute)) {
		t.Errorf("échéance %v, attendu au plus maintenant + 5 min", got)
	}
	// Intervalle allongé : l'échéance prévue ne recule pas.
	k.p.Configure(15*time.Minute, 0)
	if got := k.p.Details().NextAt; got.After(t0.Add(5 * time.Minute)) {
		t.Errorf("échéance repoussée par un intervalle allongé : %v", got)
	}
	if d := k.p.Details(); d.Interval != 15*time.Minute {
		t.Errorf("intervalle %s", d.Interval)
	}
}

// --- Journal ------------------------------------------------------------------------

func TestPollerLogs(t *testing.T) {
	k := newPoller(limited)
	k.p.Poll(context.Background())
	k.p.Poll(context.Background())
	lines := k.log.lines()
	if len(lines) != 2 || !strings.Contains(lines[0], "prochaine tentative à 12:20") ||
		!strings.Contains(lines[1], "prochaine tentative à 12:30") {
		t.Errorf("429 : %q", lines)
	}

	k = newPoller(step{used: 0.4, warnings: []string{"reset inconnu"}})
	k.p.Poll(context.Background())
	k.p.Poll(context.Background())
	if lines := k.log.lines(); len(lines) != 1 || !strings.Contains(lines[0], "reset inconnu") {
		t.Errorf("avertissement répété : %q", lines)
	}

	// Changement de statut : une ligne ; même statut : rien.
	k = newPoller(step{used: 0.4})
	k.p.Poll(context.Background())
	for _, s := range []step{{err: err500}, {err: err500}, {used: 0.4}, {used: 0.4}, {err: expired}, {err: expired}} {
		k.meter.set(s)
		k.p.Poll(context.Background())
	}
	lines = k.log.lines()
	if len(lines) != 3 || !strings.Contains(lines[0], "500") || !strings.Contains(lines[1], "rétablie") ||
		!strings.Contains(lines[2], "expiré") {
		t.Errorf("changements de statut : %q", lines)
	}
	for _, line := range lines {
		if !strings.HasPrefix(line, "quotas copilot : ") {
			t.Errorf("ligne sans préfixe : %q", line)
		}
	}
}

// Avec un vrai mesureur : ni le journal, ni le fichier d'état, ni l'incident
// ne citent le jeton ou le corps des réponses.
func TestPollerNeverLeaksToken(t *testing.T) {
	srv := newScripted(t,
		httpReply{status: 500, body: fakeToken},
		httpReply{status: 429, header: map[string]string{"Retry-After": "120"}, body: fakeToken},
		httpReply{status: 401, body: fakeToken},
		httpReply{status: 200, body: claudeOK},
	)
	clk := &clock{t0}
	meter := newTestClaude(&fakeClaudeStore{creds: []ClaudeCreds{validClaude(fakeToken)}, warnings: []string{"fichier ouvert"}}, srv, clk)
	k := newPoller()
	k.p.Provider, k.p.Meter, k.p.Now = Claude, meter, clk.Now
	k.p.StatePath = filepath.Join(t.TempDir(), "claude.json")
	for range 5 {
		k.p.Poll(context.Background())
		clk.now = clk.now.Add(time.Hour)
	}
	state, _ := os.ReadFile(k.p.StatePath)
	inc := k.p.Details().Incident
	for what, text := range map[string]string{"journal": k.log.String(), "état": string(state), "incident": fmt.Sprint(inc)} {
		if strings.Contains(text, fakeToken) {
			t.Errorf("%s cite le jeton : %s", what, text)
		}
	}
	if k.log.String() == "" || inc == nil {
		t.Errorf("rien de journalisé (%q) ou pas d'incident", k.log.String())
	}
}

// --- Concurrence --------------------------------------------------------------------

// Configure et Details depuis d'autres goroutines pendant Run (go test -race).
func TestPollerConcurrentAccess(t *testing.T) {
	k := newPoller(step{used: 0.4}, step{err: err500}, limited, step{used: 0.5})
	k.p.StatePath = filepath.Join(t.TempDir(), "copilot.json")
	stop := runPoller(t, k.p)
	eventually(t, "première mesure", func() bool { return k.meter.count() > 0 })
	var wg sync.WaitGroup
	for i := range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 200 {
				k.p.Configure(time.Duration(1+(i+j)%15)*time.Minute, time.Duration(20+j%100)*time.Minute)
				_ = k.p.Details()
				k.clock.Add(time.Minute)
			}
		}()
	}
	wg.Wait()
	stop()
	if k.meter.count() == 0 {
		t.Error("aucune mesure")
	}
}

// Écriture d'état impossible : une ligne, puis une ligne au retour à la
// normale ; les mesures continuent.
func TestPollerStateWriteError(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "quotas")
	writeState(t, blocker, "un fichier, pas un dossier")
	k := newPoller(step{used: 0.4})
	k.p.StatePath = filepath.Join(blocker, "copilot.json")
	k.p.Poll(context.Background())
	k.p.Poll(context.Background())
	if lines := k.log.lines(); len(lines) != 1 || !strings.Contains(lines[0], "non enregistré") {
		t.Errorf("erreur d'écriture : %q", lines)
	}
	if q := k.pub.last(t); q.Status != core.QuotaOK || len(q.Windows) != 1 {
		t.Errorf("mesure non publiée : %+v", q)
	}
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	k.p.Poll(context.Background())
	if lines := k.log.lines(); len(lines) != 2 || !strings.Contains(lines[1], "rétabli") {
		t.Errorf("retour à la normale : %q", lines)
	}
}

// Horloge reculée d'un jour pendant Run : l'échéance est ramenée à chaque
// tour au plus à maintenant + 1,1 × l'intervalle ; la mesure reprend au
// bout d'un intervalle, pas d'un jour. L'attente après un trousseau refusé
// (30 min) n'est pas écourtée par cette borne.
func TestPollerClockBackwards(t *testing.T) {
	k := newPoller(step{used: 0.4})
	stop := runPoller(t, k.p)
	defer stop()
	eventually(t, "première mesure", func() bool { return k.meter.count() == 1 })
	k.clock.Add(-24 * time.Hour)
	eventually(t, "échéance ramenée", func() bool {
		return !k.p.Details().NextAt.After(k.clock.Now().Add(11 * time.Minute))
	})
	k.clock.Add(11 * time.Minute)
	eventually(t, "mesure après l'horloge reculée", func() bool { return k.meter.count() == 2 })
}

func TestPollerClockBoundKeepsKeychainWait(t *testing.T) {
	denied := &Unavailable{Status: core.QuotaKeychainDenied, Err: errors.New("accès au trousseau refusé")}
	k := newPoller(step{err: denied, noRequest: true})
	stop := runPoller(t, k.p)
	defer stop()
	eventually(t, "première mesure", func() bool { return k.meter.count() == 1 })
	k.clock.Add(12 * time.Minute)
	time.Sleep(30 * time.Millisecond) // des dizaines de tours de Run
	if n := k.meter.count(); n != 1 {
		t.Fatalf("%d lectures avant 30 min", n)
	}
	if next := k.p.Details().NextAt; !next.Equal(t0.Add(KeychainRecheck)) {
		t.Errorf("échéance %v, attendu +30 min", next)
	}
}

// Un intervalle raccourci pendant l'attente après un trousseau refusé ne
// rapproche pas la prochaine demande d'autorisation (même borne que Run).
func TestPollerConfigureKeepsKeychainWait(t *testing.T) {
	denied := &Unavailable{Status: core.QuotaKeychainDenied, Err: errors.New("accès au trousseau refusé")}
	k := newPoller(step{err: denied, noRequest: true})
	if wait := k.p.Poll(context.Background()); wait != KeychainRecheck {
		t.Fatalf("attente %s", wait)
	}
	k.p.Configure(5*time.Minute, 0)
	if next := k.p.Details().NextAt; !next.Equal(t0.Add(KeychainRecheck)) {
		t.Errorf("échéance %v, attendu +30 min", next)
	}
}
