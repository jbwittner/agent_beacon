package quotas

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// État gardé entre deux lancements (`<cache>/quotas/<fournisseur>.json`) :
// sans lui, chaque redémarrage ferait une requête tout de suite, et les
// quotas resteraient vides jusqu'à la mesure suivante. Aucun secret : des
// heures, des parts utilisées et un texte d'incident.
type savedState struct {
	NextAt   time.Time     `json:"next_at"`
	BackoffS int64         `json:"backoff_s"`
	Measure  *savedMeasure `json:"measure,omitempty"`
	Incident *Incident     `json:"incident,omitempty"`
}

// savedMeasure : la dernière mesure réussie (toujours réelle).
type savedMeasure struct {
	MeasuredAt time.Time          `json:"measured_at"`
	Windows    []core.QuotaWindow `json:"windows"`
}

// loadState reprend l'échéance, l'attente après 429, la dernière mesure et
// le dernier incident, puis publie la mesure reprise. Fichier absent :
// l'état en mémoire reste (vide au premier lancement : mesure immédiate) ;
// illisible : un avertissement, mesure immédiate. L'échéance est ramenée au
// plus à maintenant + 1,1 × max(intervalle, attente en cours) (intervalle
// raccourci entre-temps, aléa compris) ; une mesure de MaxStateAge ou plus
// est oubliée (fenêtres absentes plutôt que de vieilles valeurs).
func (p *Poller) loadState() {
	p.pubMu.Lock()
	defer p.pubMu.Unlock()
	p.mu.Lock()
	if p.StatePath != "" {
		data, err := os.ReadFile(p.StatePath)
		var st savedState
		if err == nil {
			err = json.Unmarshal(data, &st)
		}
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			p.logf("état %s illisible, ignoré : %v", p.StatePath, err)
			p.next, p.backoff = time.Time{}, 0
		default:
			p.next = st.NextAt.Round(0)
			p.backoff = time.Duration(max(st.BackoffS, 0)) * time.Second
			p.measure, p.incident = st.Measure, st.Incident
		}
	}
	now := p.now()
	if limit := now.Add(p.longestWait()); p.next.After(limit) {
		p.next = limit
	}
	if p.measure != nil && now.Sub(p.measure.MeasuredAt) >= MaxStateAge {
		p.measure = nil
	}
	republish := p.measure != nil
	if republish {
		p.status = core.QuotaOK
	}
	q := p.quota()
	p.mu.Unlock()
	if republish {
		p.publish(q)
	}
}

// saveState écrit l'état (sous mu) : fichier temporaire 0600 puis
// renommage, dossier 0700 ; un arrêt pendant l'écriture laisse l'ancien
// fichier entier. Une erreur est journalisée une fois, puis son retour à la
// normale.
func (p *Poller) saveState() {
	if p.StatePath == "" {
		return
	}
	err := writeStateFile(p.StatePath, savedState{NextAt: p.next, BackoffS: int64(p.backoff / time.Second),
		Measure: p.measure, Incident: p.incident})
	text := ""
	if err != nil {
		text = fmt.Sprintf("état %s non enregistré : %v", p.StatePath, err)
	}
	switch {
	case text == p.stateErr:
	case err != nil:
		p.logf("%s", text)
	default:
		p.logf("enregistrement de l'état rétabli")
	}
	p.stateErr = text
}

func writeStateFile(path string, st savedState) error { return writeJSONFile(path, st) }

// writeJSONFile écrit `v` en JSON, de façon atomique : fichier temporaire 0600
// puis renommage, dossier 0700.
func writeJSONFile(path string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // sans effet après le renommage
	_, err = tmp.Write(data)
	if err := errors.Join(err, tmp.Chmod(0o600), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
