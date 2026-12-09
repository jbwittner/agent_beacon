package quotas

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// Historique des mesures : une ligne JSON par mesure, pour les courbes de la
// page. Aucun secret : des heures et des parts utilisées.
const (
	// HistoryKeep : un mois de Copilot entier, avec de la marge.
	HistoryKeep = 35 * 24 * time.Hour
	// HistoryMinGap : une mesure aux mêmes valeurs que la précédente n'est
	// gardée qu'à cet intervalle.
	HistoryMinGap = 10 * time.Minute
	// HistoryFile : nom du fichier, dans le dossier de cache.
	HistoryFile = "historique.jsonl"
)

// Point : une mesure gardée.
type Point struct {
	At       time.Time        `json:"at"`
	Provider string           `json:"provider"`
	Windows  map[string]Value `json:"windows"` // fenêtre inconnue : pas de clé
}

// Value : une fenêtre d'une mesure.
type Value struct {
	Used    float64   `json:"used"` // part utilisée, peut dépasser 1
	ResetAt time.Time `json:"reset_at,omitzero"`
	Count   int       `json:"count,omitempty"`
	Limit   int       `json:"limit,omitempty"`
}

// History : les mesures gardées. Écrit par l'ordonnanceur (Record), lu par la
// page (Since) depuis une autre goroutine.
type History struct {
	path string
	log  *log.Logger

	mu       sync.Mutex
	points   []Point // dans l'ordre des dates, fournisseurs mêlés
	lastErr  string
	rewrites int // réécritures complètes réussies (vues par les tests)
}

// OpenHistory relit le fichier `path` (absent : historique vide) et oublie les
// mesures de plus de HistoryKeep. Une ligne illisible ou de plus de 64 Kio est
// sautée (comptée, fichier réécrit). `path` vide :
// en mémoire seulement. `log` nil : rien n'est journalisé.
func OpenHistory(path string, now time.Time, logger *log.Logger) (*History, error) {
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	h := &History{path: path, log: logger}
	if path == "" {
		return h, nil
	}
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return h, nil
	}
	if err != nil {
		return nil, fmt.Errorf("historique illisible : %w", err)
	}
	defer file.Close()
	reader := bufio.NewReaderSize(file, historyMaxLine)
	skipped := 0
	for {
		line, tooLong, err := readLine(reader)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("historique illisible : %w", err)
		}
		var p Point
		if tooLong || json.Unmarshal(line, &p) != nil || p.At.IsZero() || p.Provider == "" {
			skipped++
			continue
		}
		h.points = append(h.points, p)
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

// Record garde une mesure si elle est nouvelle : plus récente que la dernière
// du fournisseur, et différente d'elle ou séparée d'au moins HistoryMinGap.
// Les fenêtres Known=false sont omises ; sans fenêtre connue, rien n'est gardé.
func (h *History) Record(provider string, at time.Time, windows []core.QuotaWindow) {
	if h == nil || provider == "" || at.IsZero() {
		return
	}
	p := Point{At: at.UTC(), Provider: provider, Windows: map[string]Value{}}
	for _, w := range windows {
		if w.Known {
			p.Windows[w.Name] = Value{Used: w.Used, ResetAt: w.ResetAt.UTC(), Count: w.Count, Limit: w.Limit}
		}
	}
	if len(p.Windows) == 0 {
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if last := h.last(provider); last != nil {
		if !p.At.After(last.At) {
			return
		}
		if sameValues(*last, p) && p.At.Sub(last.At) < HistoryMinGap {
			return
		}
	}
	// Rangée à sa date : chaque fournisseur est mesuré à son rythme.
	i := sort.Search(len(h.points), func(i int) bool { return h.points[i].At.After(p.At) })
	h.points = slices.Insert(h.points, i, p)
	// Au plus une réécriture par jour : seulement quand le plus ancien point a
	// dépassé HistoryKeep d'un jour, puis coupe à HistoryKeep (couper au
	// déclencheur réécrirait à chaque point suivant).
	if h.points[0].At.Before(p.At.Add(-HistoryKeep - 24*time.Hour)) {
		h.prune(p.At)
		h.report(h.rewrite())
		return
	}
	h.report(h.append(p))
}

// Since rend les mesures de `provider` depuis `from`, de la plus ancienne à la
// plus récente. h nil : nil.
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
		w, ok := b.Windows[key]
		if !ok || w.Used != v.Used || !w.ResetAt.Equal(v.ResetAt) || w.Count != v.Count || w.Limit != v.Limit {
			return false
		}
	}
	return true
}

// prune oublie les mesures de plus de HistoryKeep à `now` ; vrai s'il en a
// oublié.
func (h *History) prune(now time.Time) bool {
	limit := now.Add(-HistoryKeep)
	n := 0
	for n < len(h.points) && h.points[n].At.Before(limit) {
		n++
	}
	h.points = h.points[n:]
	return n > 0
}

// append ajoute une ligne au fichier.
func (h *History) append(p Point) error {
	if h.path == "" {
		return nil
	}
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
	if h.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(h.path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(h.path), ".historique-*.jsonl")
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
	if err := os.Rename(tmp.Name(), h.path); err != nil {
		return err
	}
	h.rewrites++
	return nil
}

// report journalise une erreur d'écriture la première fois, puis le retour à
// la normale. L'historique en mémoire reste juste.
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

// historyMaxLine : au-delà, une ligne est illisible (sautée sans être gardée
// en mémoire).
const historyMaxLine = 64 << 10

// readLine lit une ligne sans sa fin ; trop longue, elle est lue jusqu'au bout
// sans être gardée et `tooLong` est vrai. io.EOF seulement quand il n'y a plus
// rien (une dernière ligne sans fin est rendue).
func readLine(r *bufio.Reader) (line []byte, tooLong bool, err error) {
	line, isPrefix, err := r.ReadLine()
	for isPrefix && err == nil {
		tooLong = true
		_, isPrefix, err = r.ReadLine()
	}
	if tooLong {
		if err == io.EOF {
			err = nil
		}
		return nil, true, err
	}
	return line, false, err
}

// Merge ajoute des mesures venues d'ailleurs (reprise de beacon-host) : celles
// de plus de HistoryKeep à `now`, sans fournisseur ou sans date, ou déjà
// présentes (même fournisseur, même seconde UTC) sont écartées, et une
// mesure déjà gardée l'emporte. Le résultat est trié par date et écrit d'un
// coup (une seule réécriture atomique, aucune s'il n'y a rien à ajouter) ;
// si l'écriture échoue, la mémoire reste comme avant. Rend le nombre de
// mesures ajoutées. h nil : rien.
func (h *History) Merge(points []Point, now time.Time) (imported int, err error) {
	if h == nil {
		return 0, nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	type key struct {
		provider string
		second   int64
	}
	seen := make(map[key]struct{}, len(h.points)+len(points))
	for _, p := range h.points {
		seen[key{p.Provider, p.At.UTC().Unix()}] = struct{}{}
	}
	limit := now.Add(-HistoryKeep)
	merged := slices.Clone(h.points)
	for _, p := range points {
		k := key{p.Provider, p.At.UTC().Unix()}
		if _, dup := seen[k]; dup || p.Provider == "" || p.At.IsZero() || p.At.Before(limit) {
			continue
		}
		seen[k] = struct{}{}
		p.At = p.At.UTC()
		merged = append(merged, p)
		imported++
	}
	if imported == 0 {
		return 0, nil
	}
	slices.SortStableFunc(merged, func(a, b Point) int { return a.At.Compare(b.At) })
	old := h.points
	h.points = merged
	if err := h.rewrite(); err != nil {
		h.points = old
		return 0, err
	}
	return imported, nil
}
