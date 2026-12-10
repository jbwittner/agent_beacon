package main

import (
	"context"
	"errors"
	"io"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/config"
	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/quotas"
	"github.com/jbwittner/agent_beacon/server/internal/sources/fake"
	"github.com/jbwittner/agent_beacon/server/internal/web"
)

// formOf : le formulaire tel que la page l'envoie pour c.
func formOf(c config.Config) url.Values {
	v := url.Values{}
	for _, f := range c.Fields() {
		switch {
		case f.Kind == config.KindInt:
			v.Set(f.Key, f.Value)
		case f.Kind == config.KindTable:
			v.Set(f.Key, f.Table)
		case f.Bool:
			v.Set(f.Key, "on")
		}
	}
	return v
}

func TestLiveConfigSaveAndApply(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	c := core.New(core.Options{RestartDelay: 10 * time.Millisecond})
	src := fake.New("opencode", core.Capabilities{ReplyPermission: true})
	c.Add(src)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	if !src.WaitStarted(2 * time.Second) {
		t.Fatal("source jamais lancée")
	}
	var timeout atomic.Int64
	timeout.Store(int64(300 * time.Second))
	l := &liveConfig{path: path, core: c, log: log.New(io.Discard, "", 0), timeout: &timeout, applied: config.Default()}

	form := l.Form()
	if form.Found || form.Version != "absent" {
		t.Fatalf("fichier absent : %+v", form)
	}
	v := formOf(config.Default())
	v.Del("opencode.enabled")
	v.Set("requests.timeout_s", "120")
	v.Set("web.port", "7400")
	v.Del("notifications.done")
	res, err := l.Save(v, form.Version)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"requests.timeout_s", "web.port", "notifications.done", "opencode.enabled"}
	if !slices.Equal(res.Changed, want) || !slices.Equal(res.Restart, []string{"web.port"}) {
		t.Fatalf("Changed %v, Restart %v", res.Changed, res.Restart)
	}
	data, _ := os.ReadFile(path)
	back, err := config.Parse(data)
	if err != nil || back.Web.Port != 7400 || back.Opencode.Enabled || back.Requests.TimeoutS != 120 || back.Notifications.Done {
		t.Fatalf("fichier écrit : %s (%v)", data, err)
	}
	if time.Duration(timeout.Load()) != 120*time.Second {
		t.Errorf("délai des hooks non suivi : %v", time.Duration(timeout.Load()))
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		h := c.Snapshot().Sources[0].Health
		if h.State == core.Stopped && h.Reason == opencodeOff {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("opencode pas arrêtée : %+v", h)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if l.applied.Web.Port != 7342 {
		t.Errorf("port appliqué à chaud : %d", l.applied.Web.Port)
	}

	// Ancienne empreinte : rien écrit.
	if _, err := l.Save(formOf(config.Default()), form.Version); !errors.Is(err, web.ErrConfigChanged) {
		t.Fatalf("empreinte périmée : %v", err)
	}
	// Valeur hors bornes : rien écrit.
	cur := l.Form()
	bad := formOf(back)
	bad.Set("logs.keep", "99")
	if _, err := l.Save(bad, cur.Version); err == nil || !strings.Contains(err.Error(), "logs.keep") {
		t.Fatalf("valeur refusée : %v", err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(data) {
		t.Fatal("fichier touché malgré le refus")
	}
	// Réactiver opencode : relancée.
	again := formOf(back)
	again.Set("opencode.enabled", "on")
	if _, err := l.Save(again, cur.Version); err != nil {
		t.Fatal(err)
	}
	if !src.WaitStarted(2 * time.Second) {
		t.Fatal("opencode pas relancée")
	}
	// Rien de changé : rien d'écrit ni d'appliqué (web.port, écrit, n'est
	// pas redit même s'il attend le redémarrage).
	if res, err := l.Save(again, l.Form().Version); err != nil || len(res.Changed) != 0 {
		t.Fatalf("sans changement : %+v %v", res, err)
	}
}

// quotaMeter : faux mesureur, une mesure réussie à chaque appel.
type quotaMeter struct{ calls atomic.Int32 }

func (m *quotaMeter) Measure(context.Context) (quotas.Result, error) {
	m.calls.Add(1)
	return quotas.Result{Requested: true, MeasuredAt: time.Now().Round(0),
		Windows: []core.QuotaWindow{{Name: core.WindowMonth, Known: true, Used: 0.5}}}, nil
}
func (m *quotaMeter) Present(context.Context) (bool, error) { return true, nil }
func (m *quotaMeter) Describe() string                      { return "faux mesureur" }

func TestLiveApplyQuotas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	c := core.New(core.Options{})
	claudeMeter, copilotMeter := &quotaMeter{}, &quotaMeter{}
	m := &quotas.Manager{Dir: t.TempDir(), Meters: map[string]quotas.Meter{quotas.Claude: claudeMeter, quotas.Copilot: copilotMeter},
		Publish: func(q core.Quota) { c.SetQuota(q) }, Clear: c.ClearQuota}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx, settingsFrom(config.Default().Quotas)); close(done) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(2 * time.Second)
	for copilotMeter.calls.Load() == 0 || claudeMeter.calls.Load() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("aucune mesure au lancement")
		}
		time.Sleep(time.Millisecond)
	}

	var timeout atomic.Int64
	l := &liveConfig{path: path, core: c, log: log.New(io.Discard, "", 0), timeout: &timeout, applied: config.Default(), quotas: m}
	v := formOf(config.Default())
	v.Del("quotas.copilot.enabled")
	v.Set("quotas.stale_min", "60")
	res, err := l.Save(v, l.Form().Version)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Changed, []string{"quotas.copilot.enabled", "quotas.stale_min"}) || len(res.Notes) != 0 {
		t.Fatalf("Changed %v, Notes %v", res.Changed, res.Notes)
	}
	d := m.Details()
	if !d[0].Enabled || d[1].Enabled || d[1].Stopped == "" {
		t.Fatalf("Details : %+v", d)
	}
	for _, q := range c.Snapshot().Quotas {
		switch q.Provider {
		case quotas.Copilot:
			if q.Status != core.QuotaDisabled || len(q.Windows) != 0 {
				t.Errorf("Copilot désactivé : %+v", q)
			}
		case quotas.Claude:
			if q.StaleAfterS != 3600 {
				t.Errorf("Claude, seuil périmé non suivi : %+v", q)
			}
		}
	}
	calls := copilotMeter.calls.Load()
	time.Sleep(20 * time.Millisecond)
	if copilotMeter.calls.Load() != calls {
		t.Fatal("Copilot mesuré après désactivation")
	}

	// -demo : aucun gestionnaire, la clé est écrite mais sans effet.
	demo := &liveConfig{path: filepath.Join(t.TempDir(), "config.json"), core: c, log: log.New(io.Discard, "", 0), timeout: &timeout, applied: config.Default()}
	res, err = demo.Save(v, demo.Form().Version)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Notes, []string{"quotas.copilot.enabled : sans effet avec -demo.", "quotas.stale_min : sans effet avec -demo."}) {
		t.Fatalf("notes en -demo : %q", res.Notes)
	}
}

func TestSettingsFrom(t *testing.T) {
	got := settingsFrom(config.Quotas{Claude: config.QuotaProvider{Enabled: true, IntervalMin: 7},
		Copilot: config.QuotaProvider{IntervalMin: 3}, StaleMin: 45})
	want := quotas.Settings{ClaudeOn: true, ClaudeEvery: 7 * time.Minute, CopilotEvery: 3 * time.Minute, StaleAfter: 45 * time.Minute}
	if got != want {
		t.Fatalf("%+v", got)
	}
}

// Les lignes de démarrage des quotas vont au journal seulement : figées,
// elles contrediraient l'onglet Statut après une réactivation à chaud (les
// lignes des planificateurs y suivent l'état).
func TestQuotaStartupJournalOnly(t *testing.T) {
	m := &quotas.Manager{Dir: t.TempDir(), Meters: map[string]quotas.Meter{quotas.Claude: &quotaMeter{}, quotas.Copilot: &quotaMeter{}}}
	s := settingsFrom(config.Default().Quotas)
	s.CopilotOn = false
	var logs strings.Builder
	logQuotaStartup(context.Background(), m, s, log.New(&logs, "", 0))
	for _, want := range []string{"quotas Claude : identifiants présents (faux mesureur)", "quotas Copilot : désactivés (quotas.copilot.enabled = false)"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("journal sans %q : %q", want, logs.String())
		}
	}
}

type fakeToggle struct{ calls []bool }

func (f *fakeToggle) SetEnabled(on bool) { f.calls = append(f.calls, on) }

func TestLiveConfigDisplaysEnabled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	c := core.New(core.Options{})
	tog := &fakeToggle{}
	l := &liveConfig{path: path, core: c, log: log.New(io.Discard, "", 0), timeout: new(atomic.Int64), applied: config.Default(), displays: tog}
	form := l.Form()
	v := formOf(config.Default())
	v.Del("displays.enabled")
	res, err := l.Save(v, form.Version)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Changed, []string{"displays.enabled"}) || len(res.Notes) != 0 {
		t.Fatalf("Changed %v, Notes %v", res.Changed, res.Notes)
	}
	if !slices.Equal(tog.calls, []bool{false}) {
		t.Fatalf("SetEnabled : %v", tog.calls)
	}
	v = formOf(config.Default())
	if _, err := l.Save(v, res.Version); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(tog.calls, []bool{false, true}) {
		t.Fatalf("SetEnabled : %v", tog.calls)
	}
}

func TestLiveConfigContextWindows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	l := &liveConfig{path: path, core: core.New(core.Options{}), log: log.New(io.Discard, "", 0), timeout: new(atomic.Int64), applied: config.Default()}
	l.setWindows(config.Default().Context.Windows)
	if got := l.ContextWindows(); got["claude-"] != 200000 {
		t.Fatalf("au départ : %v", got)
	}
	v := formOf(config.Default())
	v.Set("context.windows", "gpt-5 = 400000")
	res, err := l.Save(v, l.Form().Version)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Changed, []string{"context.windows"}) || len(res.Notes) != 0 {
		t.Fatalf("Changed %v, Notes %v", res.Changed, res.Notes)
	}
	if got := l.ContextWindows(); len(got) != 1 || got["gpt-5"] != 400000 {
		t.Fatalf("après : %v", got)
	}
}
