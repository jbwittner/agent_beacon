package poll

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

// État gardé entre deux lancements de beacon-host : sans lui, chaque
// redémarrage (mise à jour, réveil du service) ferait une requête tout de
// suite, et le Beacon resterait vide jusqu'à la mesure suivante. Aucun secret :
// des heures et des pourcentages.
type savedState struct {
	NextAt   time.Time      `json:"next_at"`
	BackoffS int64          `json:"backoff_s"`
	Snapshot *savedSnapshot `json:"snapshot,omitempty"`
}

// Format propre au fichier d'état : seule une mesure réelle y est gardée.
type savedSnapshot struct {
	AcquiredAt time.Time    `json:"acquired_at"`
	FiveHour   *savedWindow `json:"five_hour,omitempty"`
	SevenDay   *savedWindow `json:"seven_day,omitempty"`
	Month      *savedWindow `json:"month,omitempty"`
}

type savedWindow struct {
	Used     float64      `json:"used"`
	ResetsAt time.Time    `json:"resets_at,omitzero"`
	Count    *quota.Count `json:"count,omitempty"`
}

func toSaved(s *quota.Snapshot) *savedSnapshot {
	if s == nil || s.Test {
		return nil
	}
	return &savedSnapshot{AcquiredAt: s.AcquiredAt, FiveHour: toSavedWindow(s.FiveHour),
		SevenDay: toSavedWindow(s.SevenDay), Month: toSavedWindow(s.Month)}
}

func toSavedWindow(w *quota.Window) *savedWindow {
	if w == nil {
		return nil
	}
	return &savedWindow{Used: w.Used, ResetsAt: w.ResetsAt, Count: w.Count}
}

func (s *savedSnapshot) snapshot(provider string) *quota.Snapshot {
	return &quota.Snapshot{Provider: provider, AcquiredAt: s.AcquiredAt,
		FiveHour: s.FiveHour.window(), SevenDay: s.SevenDay.window(), Month: s.Month.window()}
}

func (w *savedWindow) window() *quota.Window {
	if w == nil {
		return nil
	}
	return &quota.Window{Used: w.Used, ResetsAt: w.ResetsAt, Count: w.Count}
}

// DefaultStatePath : ~/Library/Caches/agent-beacon/<provider>-state.json sous
// macOS, ~/.cache/agent-beacon/… sous Linux.
func DefaultStatePath(provider string) (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("dossier de cache introuvable : %w", err)
	}
	return filepath.Join(dir, "agent-beacon", provider+"-state.json"), nil
}

// loadState reprend l'échéance, le backoff et la dernière mesure réelle. Un
// fichier absent ou illisible laisse l'état vide : mesure immédiate.
func (s *Source) loadState() {
	if s.StatePath == "" {
		return
	}
	data, err := os.ReadFile(s.StatePath)
	if os.IsNotExist(err) {
		return
	}
	var st savedState
	if err == nil {
		err = json.Unmarshal(data, &st)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.warnings = append(s.warnings, fmt.Sprintf("état %s illisible, ignoré : %v", s.StatePath, err))
		return
	}
	s.backoff = time.Duration(st.BackoffS) * time.Second
	// Une échéance prévue avec un intervalle plus long (option changée,
	// ancienne version) ne retarde pas la mesure au-delà de l'attente
	// actuelle : l'intervalle, ou le backoff en cours, jitter compris.
	limit := s.Now().Round(0).Add(time.Duration(float64(max(s.interval(), s.backoff)) * 1.1))
	s.next = st.NextAt
	if s.next.After(limit) {
		s.next = limit
	}
	if st.Snapshot != nil {
		s.current, s.changed = st.Snapshot.snapshot(s.Provider), true
	}
}

// saveState écrit l'état (appelé sous s.mu). Écriture atomique : un arrêt
// pendant l'écriture laisse l'ancien fichier entier.
func (s *Source) saveState() {
	if s.StatePath == "" {
		return
	}
	data, err := json.Marshal(savedState{NextAt: s.next, BackoffS: int64(s.backoff / time.Second), Snapshot: toSaved(s.current)})
	if err == nil {
		err = os.MkdirAll(filepath.Dir(s.StatePath), 0o700)
	}
	tmp := s.StatePath + ".tmp"
	if err == nil {
		err = os.WriteFile(tmp, data, 0o600)
	}
	if err == nil {
		err = os.Rename(tmp, s.StatePath)
	}
	text := ""
	if err != nil {
		text = fmt.Sprintf("état %s non enregistré : %v", s.StatePath, err)
	}
	if text != s.saveErr && text != "" {
		s.warnings = append(s.warnings, text)
	}
	s.saveErr = text
}
