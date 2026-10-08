// Package history garde les mesures réelles des quotas sur le disque, pour
// les courbes du tableau de bord : une ligne JSON par mesure dans
// <cache>/agent-beacon/history.jsonl, les plus anciennes oubliées après
// Keep. Aucune requête de plus : seules les mesures déjà faites pour le
// Beacon sont gardées. Aucun secret : des heures et des parts utilisées.
package history

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

const (
	// DefaultKeep : un mois de Copilot entier, avec de la marge.
	DefaultKeep = 35 * 24 * time.Hour
	// DefaultMinGap : une mesure aux mêmes valeurs que la précédente n'est
	// gardée qu'à cet intervalle (Copilot est mesuré toutes les 2 min).
	DefaultMinGap = 10 * time.Minute
)

// Clés des fenêtres, comme dans le protocole.
const (
	FiveHour = "five_hour"
	SevenDay = "seven_day"
	Month    = "month"
)

// Point : une mesure gardée.
type Point struct {
	At       time.Time        `json:"at"`
	Provider string           `json:"provider"`
	Windows  map[string]Value `json:"windows"` // fenêtre absente : pas de clé
}

// Value : une fenêtre d'une mesure.
type Value struct {
	Used     float64   `json:"used"` // part utilisée, peut dépasser 1
	ResetsAt time.Time `json:"resets_at,omitzero"`
}

// History : les mesures gardées. Écrit par la liaison (Record), lu par le
// tableau de bord (Since) depuis une autre goroutine.
type History struct {
	path   string
	keep   time.Duration
	minGap time.Duration
	log    *log.Logger

	mu      sync.Mutex
	points  []Point // dans l'ordre des dates, par fournisseur mêlés
	lastErr string
}

// DefaultPath : <cache>/agent-beacon/history.jsonl, à côté de l'état des
// mesures.
func DefaultPath() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("dossier de cache introuvable : %w", err)
	}
	return filepath.Join(dir, "agent-beacon", "history.jsonl"), nil
}

// Open relit le fichier `path` (absent : historique vide) et oublie les
// mesures de plus de `keep`. Une ligne illisible est sautée.
func Open(path string, keep time.Duration, now time.Time, logger *log.Logger) (*History, error) {
	if keep <= 0 {
		keep = DefaultKeep
	}
	if logger == nil {
		logger = log.New(discard{}, "", 0)
	}
	h := &History{path: path, keep: keep, minGap: DefaultMinGap, log: logger}
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return h, nil
	}
	if err != nil {
		return nil, fmt.Errorf("historique illisible : %w", err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 4096), 1<<16)
	skipped := 0
	for scanner.Scan() {
		var p Point
		if json.Unmarshal(scanner.Bytes(), &p) != nil || p.At.IsZero() || p.Provider == "" {
			skipped++
			continue
		}
		h.points = append(h.points, p)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("historique illisible : %w", err)
	}
	slices.SortStableFunc(h.points, func(a, b Point) int { return a.At.Compare(b.At) })
	if skipped > 0 {
		logger.Printf("historique : %d ligne(s) illisible(s) ignorée(s)", skipped)
	}
	if h.prune(now) || skipped > 0 {
		h.report(h.rewrite())
	}
	return h, nil
}

// Record garde une mesure réelle si elle est nouvelle : plus récente que la
// dernière du fournisseur, et différente d'elle ou séparée d'au moins
// DefaultMinGap. Une donnée de test n'est jamais gardée. Appelé à chaque
// relecture de la source : la même mesure revient sans être gardée deux fois.
func (h *History) Record(s *quota.Snapshot) {
	if h == nil || s == nil || s.Test || s.AcquiredAt.IsZero() {
		return
	}
	p := Point{At: s.AcquiredAt.UTC(), Provider: s.Provider, Windows: map[string]Value{}}
	for key, w := range map[string]*quota.Window{FiveHour: s.FiveHour, SevenDay: s.SevenDay, Month: s.Month} {
		if w != nil {
			p.Windows[key] = Value{Used: w.Used, ResetsAt: w.ResetsAt.UTC()}
		}
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if last := h.last(s.Provider); last != nil {
		if !p.At.After(last.At) {
			return
		}
		if sameValues(*last, p) && p.At.Sub(last.At) < h.minGap {
			return
		}
	}
	// Rangée à sa date : les fournisseurs sont mesurés chacun à son rythme.
	i := sort.Search(len(h.points), func(i int) bool { return h.points[i].At.After(p.At) })
	h.points = slices.Insert(h.points, i, p)
	if h.prune(p.At.Add(-24 * time.Hour)) { // au plus une réécriture par jour
		h.report(h.rewrite())
		return
	}
	h.report(h.append(p))
}

// Since rend les mesures de `provider` depuis `from`, de la plus ancienne à
// la plus récente.
func (h *History) Since(provider string, from time.Time) []Point {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	start, _ := slices.BinarySearchFunc(h.points, from, func(p Point, t time.Time) int { return p.At.Compare(t) })
	var out []Point
	for _, p := range h.points[start:] {
		if p.Provider == provider {
			out = append(out, p)
		}
	}
	return out
}

func (h *History) last(provider string) *Point {
	for i := len(h.points) - 1; i >= 0; i-- {
		if h.points[i].Provider == provider {
			return &h.points[i]
		}
	}
	return nil
}

func sameValues(a, b Point) bool {
	if len(a.Windows) != len(b.Windows) {
		return false
	}
	for key, v := range a.Windows {
		if w, ok := b.Windows[key]; !ok || w.Used != v.Used || !w.ResetsAt.Equal(v.ResetsAt) {
			return false
		}
	}
	return true
}

// prune oublie les mesures de plus de keep à `now` ; vrai s'il en a oublié.
func (h *History) prune(now time.Time) bool {
	limit := now.Add(-h.keep)
	n := 0
	for n < len(h.points) && h.points[n].At.Before(limit) {
		n++
	}
	h.points = h.points[n:]
	return n > 0
}

// append ajoute une ligne au fichier.
func (h *History) append(p Point) error {
	line, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(h.path), 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(h.path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	_, err = file.Write(append(line, '\n'))
	return errors.Join(err, file.Close())
}

// rewrite remplace le fichier par les mesures gardées (fichier temporaire
// puis renommage : jamais à moitié écrit).
func (h *History) rewrite() error {
	if err := os.MkdirAll(filepath.Dir(h.path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(h.path), ".history-*.jsonl")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // sans effet après le renommage
	writer := bufio.NewWriter(tmp)
	encoder := json.NewEncoder(writer)
	for _, p := range h.points {
		if err := encoder.Encode(p); err != nil {
			tmp.Close()
			return err
		}
	}
	if err := errors.Join(writer.Flush(), tmp.Chmod(0o600), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), h.path)
}

// report journalise une erreur d'écriture la première fois, et son retour
// à la normale. L'historique en mémoire reste juste.
func (h *History) report(err error) {
	text := ""
	if err != nil {
		text = err.Error()
	}
	switch {
	case text == h.lastErr:
	case err != nil:
		h.log.Printf("historique : écriture impossible (%v), courbes gardées en mémoire seulement", err)
	default:
		h.log.Print("historique : écriture rétablie")
	}
	h.lastErr = text
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }
