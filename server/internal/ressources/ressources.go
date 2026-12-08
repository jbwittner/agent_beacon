// Package ressources mesure ce que consomment les processus d'Agent Beacon
// (le serveur, l'icône de barre des menus) : temps processeur et mémoire
// résidente, relevés toutes les 10 s par un seul appel à ps, gardés sur
// une fenêtre glissante de 5 min. Le processeur moyen est le temps CPU
// consommé divisé par le temps écoulé sur la fenêtre (100 % = un cœur,
// comme top), pas le %cpu de ps qui décroît avec le temps. Un processus
// qui change de pid (icône relancée) repart de zéro. Aucune donnée n'est
// écrite sur disque. Voir docs/serveur.md.
package ressources

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Valeurs par défaut du Monitor.
const (
	DefaultEvery  = 10 * time.Second
	DefaultWindow = 5 * time.Minute
)

// Usage : un relevé d'un processus.
type Usage struct {
	CPU time.Duration // temps processeur cumulé (utilisateur + système)
	RSS int64         // mémoire résidente, en octets
}

// Reader relève les processus demandés ; un pid absent du résultat n'existe
// plus. Erreur : relevé impossible (ps introuvable…).
type Reader func(ctx context.Context, pids []int) (map[int]Usage, error)

// Stat : ce qu'un processus a consommé sur la fenêtre.
type Stat struct {
	Name    string        `json:"name"`
	PID     int           `json:"pid"`         // 0 : pas lancé
	Running bool          `json:"running"`     // pid connu et vu au dernier relevé
	Samples int           `json:"samples"`     // relevés dans la fenêtre
	Span    time.Duration `json:"span_ns"`     // durée couverte par les relevés (fenêtre au plus)
	CPU     float64       `json:"cpu_percent"` // moyenne sur Span, 100 = un cœur ; il faut 2 relevés
	HasCPU  bool          `json:"has_cpu"`
	RSS     int64         `json:"rss_bytes"`      // dernier relevé
	RSSAvg  int64         `json:"rss_avg_bytes"`  // moyenne des relevés
	RSSPeak int64         `json:"rss_peak_bytes"` // plus haut relevé
}

// Monitor relève périodiquement les processus ajoutés par Add.
type Monitor struct {
	Every  time.Duration    // entre deux relevés ; DefaultEvery
	Window time.Duration    // fenêtre des moyennes ; DefaultWindow
	Read   Reader           // nil : ReadPS
	Now    func() time.Time // nil : time.Now

	mu    sync.Mutex
	procs []*proc
	err   error // dernier relevé raté, nil sinon
}

type proc struct {
	name    string
	pid     func() int
	cur     int // pid des relevés gardés
	seen    bool
	samples []sample
}

type sample struct {
	at time.Time
	Usage
}

// Add suit un processus ; pid donne son pid courant (0 : pas lancé).
func (m *Monitor) Add(name string, pid func() int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.procs = append(m.procs, &proc{name: name, pid: pid})
}

func (m *Monitor) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (m *Monitor) window() time.Duration {
	if m.Window > 0 {
		return m.Window
	}
	return DefaultWindow
}

// Run relève tout de suite puis toutes les Every, jusqu'à l'annulation de ctx.
func (m *Monitor) Run(ctx context.Context) {
	every := m.Every
	if every <= 0 {
		every = DefaultEvery
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		m.Sample(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Sample fait un relevé de tous les processus suivis.
func (m *Monitor) Sample(ctx context.Context) {
	m.mu.Lock()
	pids := make([]int, len(m.procs))
	var ask []int
	for i, p := range m.procs {
		pids[i] = p.pid()
		if pids[i] > 0 {
			ask = append(ask, pids[i])
		}
	}
	read := m.Read
	m.mu.Unlock()
	if read == nil {
		read = ReadPS
	}

	var got map[int]Usage
	var err error
	if len(ask) > 0 {
		got, err = read(ctx, ask)
	}
	now := m.now()

	m.mu.Lock()
	defer m.mu.Unlock()
	m.err = err
	limit := now.Add(-m.window())
	for i, p := range m.procs {
		if pids[i] != p.cur {
			p.cur, p.samples, p.seen = pids[i], nil, false // relancé ou arrêté : repart de zéro
		}
		if err != nil {
			continue // relevé raté : on garde les précédents, la fenêtre les écartera
		}
		u, ok := got[pids[i]]
		p.seen = ok
		if !ok {
			p.samples = nil
			continue
		}
		p.samples = append(p.samples, sample{now, u})
		drop := 0
		for drop < len(p.samples) && p.samples[drop].at.Before(limit) {
			drop++
		}
		p.samples = p.samples[drop:]
	}
}

// Err : erreur du dernier relevé, nil s'il a réussi.
func (m *Monitor) Err() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.err
}

// Stats : la consommation de chaque processus suivi, dans l'ordre d'Add.
func (m *Monitor) Stats() []Stat {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Stat, 0, len(m.procs))
	for _, p := range m.procs {
		st := Stat{Name: p.name, PID: p.cur, Running: p.cur > 0 && p.seen, Samples: len(p.samples)}
		if n := len(p.samples); n > 0 {
			first, last := p.samples[0], p.samples[n-1]
			st.RSS = last.RSS
			var sum int64
			for _, s := range p.samples {
				sum += s.RSS
				st.RSSPeak = max(st.RSSPeak, s.RSS)
			}
			st.RSSAvg = sum / int64(n)
			st.Span = last.at.Sub(first.at)
			if st.Span > 0 {
				st.HasCPU = true
				st.CPU = max(0, 100*float64(last.CPU-first.CPU)/float64(st.Span))
			}
		}
		out = append(out, st)
	}
	return out
}

// ReadPS relève les processus avec « ps -o pid=,time=,rss= -p … »
// (macOS et Linux). ps sort avec le code 1 quand aucun pid n'existe :
// résultat vide, pas une erreur.
func ReadPS(ctx context.Context, pids []int) (map[int]Usage, error) {
	list := make([]string, len(pids))
	for i, p := range pids {
		list[i] = strconv.Itoa(p)
	}
	cmd := exec.CommandContext(ctx, "ps", "-o", "pid=,time=,rss=", "-p", strings.Join(list, ","))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1 && stderr.Len() == 0) {
		return nil, fmt.Errorf("ps : %v %s", err, strings.TrimSpace(stderr.String()))
	}
	return ParsePS(out)
}

// ParsePS lit les lignes « pid temps rss » de ps (rss en Kio).
func ParsePS(out []byte) (map[int]Usage, error) {
	got := map[int]Usage{}
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if len(f) != 3 {
			return nil, fmt.Errorf("ps : ligne inattendue %q", strings.TrimSpace(line))
		}
		pid, err := strconv.Atoi(f[0])
		if err != nil {
			return nil, fmt.Errorf("ps : pid %q", f[0])
		}
		cpu, err := ParseCPUTime(f[1])
		if err != nil {
			return nil, err
		}
		kb, err := strconv.ParseInt(f[2], 10, 64)
		if err != nil || kb < 0 {
			return nil, fmt.Errorf("ps : rss %q", f[2])
		}
		got[pid] = Usage{CPU: cpu, RSS: kb << 10}
	}
	return got, nil
}

// ParseCPUTime lit le temps cumulé de ps : « 12:03.66 » (macOS : minutes
// sans limite, secondes et centièmes) ou « 1-02:03:04 » (Linux : jours,
// heures, minutes, secondes).
func ParseCPUTime(s string) (time.Duration, error) {
	bad := fmt.Errorf("ps : temps %q", s)
	var days int64
	if d, rest, ok := strings.Cut(s, "-"); ok {
		n, err := strconv.ParseInt(d, 10, 64)
		if err != nil || n < 0 {
			return 0, bad
		}
		days, s = n, rest
	}
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, bad
	}
	sec, err := strconv.ParseFloat(parts[len(parts)-1], 64)
	if err != nil || sec < 0 {
		return 0, bad
	}
	total := time.Duration(sec * float64(time.Second))
	unit := time.Minute
	for i := len(parts) - 2; i >= 0; i-- {
		n, err := strconv.ParseInt(parts[i], 10, 64)
		if err != nil || n < 0 {
			return 0, bad
		}
		total += time.Duration(n) * unit
		unit = time.Hour
	}
	return total + time.Duration(days)*24*time.Hour, nil
}
