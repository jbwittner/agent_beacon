package ressources

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestParseCPUTime(t *testing.T) {
	cases := map[string]time.Duration{
		"0:00.01":    10 * time.Millisecond,
		"47:54.79":   47*time.Minute + 54790*time.Millisecond,
		"821:03.66":  821*time.Minute + 3660*time.Millisecond, // macOS : minutes sans limite
		"00:00:01":   time.Second,                             // Linux
		"02:03:04":   2*time.Hour + 3*time.Minute + 4*time.Second,
		"1-02:03:04": 26*time.Hour + 3*time.Minute + 4*time.Second,
	}
	for in, want := range cases {
		got, err := ParseCPUTime(in)
		if err != nil || got != want {
			t.Errorf("ParseCPUTime(%q) = %v, %v ; attendu %v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "12", "a:01", "1:2:3:4", "x-01:02:03", "-1:00", "1:-2"} {
		if _, err := ParseCPUTime(in); err == nil {
			t.Errorf("ParseCPUTime(%q) accepté", in)
		}
	}
}

func TestParsePS(t *testing.T) {
	got, err := ParsePS([]byte("    1  47:54.79  29264\n35299   0:00.01   3408\n\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[35299].RSS != 3408<<10 || got[1].CPU != 47*time.Minute+54790*time.Millisecond {
		t.Errorf("ParsePS = %+v", got)
	}
	for _, in := range []string{"1 0:01.00", "x 0:01.00 12", "1 0:01.00 -3", "1 zz 12"} {
		if _, err := ParsePS([]byte(in)); err == nil {
			t.Errorf("ParsePS(%q) accepté", in)
		}
	}
}

func TestReadPSOwnProcess(t *testing.T) {
	if _, err := exec.LookPath("ps"); err != nil {
		t.Skip("ps absent")
	}
	pid := os.Getpid()
	got, err := ReadPS(context.Background(), []int{pid})
	if err != nil {
		t.Fatal(err)
	}
	if u, ok := got[pid]; !ok || u.RSS <= 0 {
		t.Errorf("ReadPS(soi) = %+v", got)
	}
}

func TestReadPSMissingProcessIsNotAnError(t *testing.T) {
	if _, err := exec.LookPath("ps"); err != nil {
		t.Skip("ps absent")
	}
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Skip(err)
	}
	gone := cmd.Process.Pid // terminé et attendu : ce pid n'existe plus (sauf réemploi immédiat)
	got, err := ReadPS(context.Background(), []int{gone})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got[gone]; ok {
		t.Skip("pid déjà réemployé")
	}
}

// fakeClock et fakeReader : un temps et des relevés pilotés par le test.
type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time      { return c.t }
func (c *fakeClock) add(d time.Duration) { c.t = c.t.Add(d) }

type fakeReader struct {
	usage map[int]Usage
	err   error
	calls int
}

func (f *fakeReader) read(_ context.Context, pids []int) (map[int]Usage, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	out := map[int]Usage{}
	for _, p := range pids {
		if u, ok := f.usage[p]; ok {
			out[p] = u
		}
	}
	return out, nil
}

func newMonitor() (*Monitor, *fakeClock, *fakeReader) {
	c := &fakeClock{t: time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)}
	r := &fakeReader{usage: map[int]Usage{}}
	return &Monitor{Now: c.now, Read: r.read}, c, r
}

const mo = 1 << 20

func TestAverageOverWindow(t *testing.T) {
	m, clock, r := newMonitor()
	m.Add("serveur", func() int { return 10 })
	// 1 s de CPU par minute = 1/60 ≈ 1,67 % ; mémoire 10 puis 20 Mo.
	for i := range 6 {
		r.usage[10] = Usage{CPU: time.Duration(i) * time.Second, RSS: int64(10+10*(i%2)) * mo}
		m.Sample(context.Background())
		if i < 5 {
			clock.add(time.Minute)
		}
	}
	st := m.Stats()[0]
	if st.Span != 5*time.Minute || st.Samples != 6 || !st.Running || st.PID != 10 {
		t.Fatalf("stat = %+v", st)
	}
	if !st.HasCPU || st.CPU < 1.66 || st.CPU > 1.67 {
		t.Errorf("CPU = %v, attendu ≈ 1,67", st.CPU)
	}
	if st.RSSAvg != 15*mo || st.RSSPeak != 20*mo || st.RSS != 20*mo {
		t.Errorf("mémoire = %d / %d / %d", st.RSSAvg, st.RSSPeak, st.RSS)
	}

	// Une minute de plus : le premier relevé sort de la fenêtre.
	clock.add(time.Minute)
	r.usage[10] = Usage{CPU: 35 * time.Second, RSS: 10 * mo} // 30 s de CPU en une minute
	m.Sample(context.Background())
	st = m.Stats()[0]
	if st.Samples != 6 || st.Span != 5*time.Minute {
		t.Errorf("fenêtre glissante : %+v", st)
	}
	if want := 100 * 34.0 / 300; st.CPU < want-0.01 || st.CPU > want+0.01 {
		t.Errorf("CPU = %v, attendu %v", st.CPU, want)
	}
}

func TestFirstSampleHasNoCPU(t *testing.T) {
	m, _, r := newMonitor()
	r.usage[10] = Usage{CPU: time.Hour, RSS: mo}
	m.Add("serveur", func() int { return 10 })
	m.Sample(context.Background())
	st := m.Stats()[0]
	if st.HasCPU || st.CPU != 0 || st.Samples != 1 || st.RSS != mo {
		t.Errorf("un seul relevé : %+v", st)
	}
}

func TestRestartedProcessStartsOver(t *testing.T) {
	m, clock, r := newMonitor()
	pid := 20
	m.Add("icône", func() int { return pid })
	r.usage[20] = Usage{CPU: time.Minute, RSS: 30 * mo}
	m.Sample(context.Background())
	clock.add(10 * time.Second)
	pid = 21 // relancée : nouveau pid, temps CPU repart de zéro
	r.usage[21] = Usage{CPU: 0, RSS: 5 * mo}
	m.Sample(context.Background())
	st := m.Stats()[0]
	if st.PID != 21 || st.Samples != 1 || st.RSSPeak != 5*mo || st.HasCPU {
		t.Errorf("après relance : %+v", st)
	}
}

func TestStoppedProcess(t *testing.T) {
	m, clock, r := newMonitor()
	pid := 20
	m.Add("icône", func() int { return pid })
	r.usage[20] = Usage{RSS: mo}
	m.Sample(context.Background())
	clock.add(10 * time.Second)

	delete(r.usage, 20) // a disparu sans que le lanceur le sache encore
	m.Sample(context.Background())
	if st := m.Stats()[0]; st.Running || st.Samples != 0 {
		t.Errorf("disparue : %+v", st)
	}

	pid = 0 // arrêtée : pas de relevé demandé
	calls := r.calls
	m.Sample(context.Background())
	if st := m.Stats()[0]; st.Running || st.PID != 0 || r.calls != calls {
		t.Errorf("arrêtée : %+v, %d appels", st, r.calls-calls)
	}
}

func TestReadErrorKeepsSamples(t *testing.T) {
	m, clock, r := newMonitor()
	m.Add("serveur", func() int { return 10 })
	r.usage[10] = Usage{RSS: mo}
	m.Sample(context.Background())
	clock.add(10 * time.Second)
	r.err = errors.New("ps introuvable")
	m.Sample(context.Background())
	if m.Err() == nil {
		t.Error("erreur perdue")
	}
	if st := m.Stats()[0]; st.Samples != 1 || !st.Running {
		t.Errorf("relevés perdus sur erreur : %+v", st)
	}
	r.err = nil
	m.Sample(context.Background())
	if m.Err() != nil {
		t.Error("erreur gardée après un relevé réussi")
	}
}

func TestRunSamplesUntilCancelled(t *testing.T) {
	m, _, r := newMonitor()
	m.Every = time.Millisecond
	m.Add("serveur", func() int { return 10 })
	r.usage[10] = Usage{RSS: mo}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	deadline := time.Now().Add(2 * time.Second)
	for m.Stats()[0].Samples < 1 {
		if time.Now().After(deadline) {
			t.Fatal("aucun relevé")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run ne s'arrête pas")
	}
}
