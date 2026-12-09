package quotas

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// Reprise, une seule fois, de ce que beacon-host (supprimé en S5) a laissé
// dans le dossier de cache : l'historique des mesures et le dernier état de
// chaque fournisseur, traduits dans les formats de ce paquet. Les anciens
// fichiers sont lus, jamais modifiés ni supprimés ; aucune requête réseau.

// RepriseFile : le témoin, dans le dossier des quotas. Présent, la reprise
// n'est jamais refaite.
const RepriseFile = "reprise-beacon-host.json"

// Anciens fichiers de beacon-host, dans le dossier de cache.
const (
	oldHistoryFile = "history.jsonl"
	oldStateSuffix = "-state.json" // claude-state.json, copilot-state.json
)

// États repris, dans Reprise.State.
const (
	StateTaken   = "repris"
	StatePresent = "déjà présent"
	StateAbsent  = "absent"
	StateBroken  = "illisible"
)

// Reprise : le témoin, et le bilan de la reprise.
type Reprise struct {
	At      time.Time         `json:"at"`
	History RepriseHistory    `json:"history"`
	State   map[string]string `json:"state"` // claude, copilot → StateTaken…
}

// RepriseHistory : ce que la reprise a fait de l'ancien historique.
// Read : lignes lues ; Imported : ajoutées ; Skipped : lues mais écartées
// (trop vieilles, autre fournisseur, déjà présentes) ; Unreadable : lignes
// illisibles, trop longues ou incomplètes (sans date ou sans fournisseur).
type RepriseHistory struct {
	Read       int `json:"read"`
	Imported   int `json:"imported"`
	Skipped    int `json:"skipped"`
	Unreadable int `json:"unreadable"`
}

// ReadReprise relit le témoin de `quotaDir` (pour la page). Absent : nil, nil.
func ReadReprise(quotaDir string) (*Reprise, error) {
	data, err := os.ReadFile(filepath.Join(quotaDir, RepriseFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r Reprise
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("témoin de reprise illisible : %w", err)
	}
	return &r, nil
}

// ReprendreBeaconHost reprend l'historique et l'état de beacon-host laissés
// dans `cacheDir` : l'historique est fusionné dans `h` (nil : pas repris, et alors,
// avec un ancien historique, erreur sans témoin pour réessayer),
// l'état de chaque fournisseur est écrit dans `quotaDir` seulement si le
// nouveau n'existe pas. Puis le témoin est écrit. Rend nil, nil si le témoin
// existe déjà ou si rien de beacon-host n'existe (aucun fichier créé). En cas
// d'erreur, pas de témoin : la reprise sera retentée, sans doublon.
func ReprendreBeaconHost(cacheDir, quotaDir string, h *History, now time.Time) (*Reprise, error) {
	witness := filepath.Join(quotaDir, RepriseFile)
	if _, err := os.Stat(witness); err == nil {
		return nil, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	providers := []string{Claude, Copilot}
	found := exists(filepath.Join(cacheDir, oldHistoryFile))
	for _, name := range providers {
		found = found || exists(filepath.Join(cacheDir, name+oldStateSuffix))
	}
	if !found {
		return nil, nil
	}

	r := &Reprise{At: now.UTC(), State: map[string]string{}}
	if h != nil {
		hist, err := reprendreHistorique(filepath.Join(cacheDir, oldHistoryFile), h, now)
		if err != nil {
			return nil, err
		}
		r.History = hist
	}
	for _, name := range providers {
		state, err := reprendreEtat(filepath.Join(cacheDir, name+oldStateSuffix), filepath.Join(quotaDir, name+".json"))
		if err != nil {
			return nil, err
		}
		r.State[name] = state
	}
	if h == nil && exists(filepath.Join(cacheDir, oldHistoryFile)) {
		// Pas de témoin : l'historique sera repris au prochain démarrage.
		return nil, errors.New("historique non ouvert : reprise de l'historique remise au prochain démarrage")
	}
	if err := writeJSONFile(witness, r); err != nil {
		return nil, err
	}
	return r, nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// oldPoint : une ligne de l'ancien history.jsonl (v1.4.0).
type oldPoint struct {
	At       time.Time           `json:"at"`
	Provider string              `json:"provider"`
	Windows  map[string]oldValue `json:"windows"`
}

type oldValue struct {
	Used     float64   `json:"used"`
	ResetsAt time.Time `json:"resets_at,omitzero"`
}

// reprendreHistorique lit l'ancien historique (même tolérance qu'OpenHistory :
// ligne illisible ou de plus de 64 Kio sautée, comptée) et le fusionne dans h.
// Fichier absent : rien.
func reprendreHistorique(path string, h *History, now time.Time) (RepriseHistory, error) {
	var out RepriseHistory
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, fmt.Errorf("ancien historique illisible : %w", err)
	}
	defer file.Close()
	reader := bufio.NewReaderSize(file, historyMaxLine)
	var points []Point
	for {
		line, tooLong, err := readLine(reader)
		if err == io.EOF {
			break
		}
		if err != nil {
			return out, fmt.Errorf("ancien historique illisible : %w", err)
		}
		if !tooLong && len(line) == 0 {
			continue
		}
		var op oldPoint
		if tooLong || json.Unmarshal(line, &op) != nil || op.At.IsZero() || op.Provider == "" {
			out.Unreadable++
			continue
		}
		out.Read++
		if op.Provider != Claude && op.Provider != Copilot {
			continue
		}
		p := Point{At: op.At, Provider: op.Provider, Windows: make(map[string]Value, len(op.Windows))}
		for name, v := range op.Windows {
			p.Windows[name] = Value{Used: v.Used, ResetAt: v.ResetsAt}
		}
		points = append(points, p)
	}
	imported, err := h.Merge(points, now)
	if err != nil {
		return out, fmt.Errorf("historique non écrit : %w", err)
	}
	out.Imported = imported
	out.Skipped = out.Read - imported
	return out, nil
}

// oldState : l'ancien `<fournisseur>-state.json` (v1.4.0).
type oldState struct {
	NextAt   time.Time `json:"next_at"`
	BackoffS int64     `json:"backoff_s"`
	Snapshot *struct {
		AcquiredAt time.Time  `json:"acquired_at"`
		FiveHour   *oldWindow `json:"five_hour"`
		SevenDay   *oldWindow `json:"seven_day"`
		Month      *oldWindow `json:"month"`
	} `json:"snapshot"`
}

type oldWindow struct {
	Used     float64   `json:"used"`
	ResetsAt time.Time `json:"resets_at,omitzero"`
	Count    *struct {
		Used  int `json:"used"`
		Limit int `json:"limit"`
	} `json:"count"`
}

// reprendreEtat traduit l'ancien état `from` en `to` (format S27), sauf si
// `to` existe déjà. Rend l'état de la reprise.
func reprendreEtat(from, to string) (string, error) {
	data, err := os.ReadFile(from)
	if errors.Is(err, fs.ErrNotExist) {
		return StateAbsent, nil
	}
	if err != nil {
		return StateBroken, nil
	}
	if _, err := os.Stat(to); err == nil {
		return StatePresent, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	var old oldState
	if json.Unmarshal(data, &old) != nil {
		return StateBroken, nil
	}
	st := savedState{NextAt: old.NextAt, BackoffS: max(old.BackoffS, 0)}
	if s := old.Snapshot; s != nil && !s.AcquiredAt.IsZero() {
		m := &savedMeasure{MeasuredAt: s.AcquiredAt}
		for _, w := range []struct {
			name string
			win  *oldWindow
		}{{core.WindowFiveHour, s.FiveHour}, {core.WindowSevenDay, s.SevenDay}, {core.WindowMonth, s.Month}} {
			if w.win == nil {
				continue
			}
			qw := core.QuotaWindow{Name: w.name, Known: true, Used: w.win.Used, ResetAt: w.win.ResetsAt}
			if c := w.win.Count; c != nil {
				qw.Count, qw.Limit = c.Used, c.Limit
			}
			m.Windows = append(m.Windows, qw)
		}
		if len(m.Windows) > 0 {
			st.Measure = m
		}
	}
	if err := writeStateFile(to, st); err != nil {
		return "", err
	}
	return StateTaken, nil
}
