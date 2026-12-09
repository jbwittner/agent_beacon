// Package feed suit l'état du serveur : flux SSE /api/events de la page de
// suivi (événement « etat », l'état complet du cœur en JSON sur une ligne),
// reconnecté seul avec une attente croissante. Lecture seule.
package feed

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Snapshot : ce que l'icône lit de l'état du cœur (core.Snapshot du
// serveur ; les champs inconnus sont ignorés).
type Snapshot struct {
	Paused   bool      `json:"paused"`
	Sources  []Source  `json:"sources"`
	Sessions []Session `json:"sessions"`
	Requests []Request `json:"requests"`
	// QuotaAlert : le quota le plus proche de sa limite, calculé par le
	// serveur (niveaux des règles d'affichage) ; nil : aucun à l'alerte.
	QuotaAlert *QuotaAlert `json:"quota_alert"`
	// QuotaLines : une ligne par fenêtre de quota de chaque fournisseur, texte
	// et niveau calculés par le serveur ; l'icône les montre telles quelles.
	QuotaLines []QuotaLine `json:"quota_lines"`
	// Displays : les écrans connus sur un port ; seuls ceux dont l'état est
	// « relié » comptent.
	Displays []Display `json:"displays"`
}

// Display : un écran vu sur un port (/api/etat du serveur).
type Display struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
}

// QuotaAlert : alerte de quota donnée par le serveur.
type QuotaAlert struct {
	Level string `json:"level"` // « warning » ou « critical »
	Text  string `json:"text"`  // « Claude · 7 jours : 96 % »
	Test  bool   `json:"test"`  // données de test
}

// QuotaLine : une ligne de quota donnée par le serveur.
type QuotaLine struct {
	Provider string `json:"provider"`
	Text     string `json:"text"` // « ⚠ Copilot · Crédits du mois : 83 % (4 980 / 6 000) »
	Level    string `json:"level"`
}

// Source : nom et santé d'une source.
type Source struct {
	Name   string `json:"name"`
	Health struct {
		State  string `json:"state"`
		Reason string `json:"reason"`
	} `json:"health"`
}

// Session : une session d'agent.
type Session struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

// Request : une demande en attente.
type Request struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

// Update : nouvel état, ou perte de la liaison (Connected faux, Err dit
// pourquoi).
type Update struct {
	Connected bool
	Snap      Snapshot
	Err       error
}

// Délais de reconnexion.
const (
	FirstRetry = time.Second
	MaxRetry   = 10 * time.Second
)

// Follow suit base + "api/events" jusqu'à l'annulation de ctx et appelle
// out à chaque état reçu et à chaque perte de liaison.
func Follow(ctx context.Context, base string, out func(Update)) {
	url := strings.TrimSuffix(base, "/") + "/api/events"
	retry := FirstRetry
	for {
		got, err := follow(ctx, url, out)
		if ctx.Err() != nil {
			return
		}
		if got {
			retry = FirstRetry // la liaison a marché : on repart du début
		}
		out(Update{Err: err})
		select {
		case <-time.After(retry):
		case <-ctx.Done():
			return
		}
		retry = min(2*retry, MaxRetry)
	}
}

// follow lit un flux jusqu'à sa fin ; got : au moins un état reçu.
func follow(ctx context.Context, url string, out func(Update)) (got bool, err error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("réponse %s", resp.Status)
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 8<<20) // un état complet tient sur une ligne
	var event string
	var data []string
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if event == "etat" && data != nil {
				var snap Snapshot
				if err := json.Unmarshal([]byte(strings.Join(data, "\n")), &snap); err != nil {
					return got, fmt.Errorf("état illisible : %w", err)
				}
				got = true
				out(Update{Connected: true, Snap: snap})
			}
			event, data = "", nil
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	if err := sc.Err(); err != nil {
		return got, err
	}
	return got, fmt.Errorf("flux terminé par le serveur")
}
