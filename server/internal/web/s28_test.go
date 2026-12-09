package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/quotas"
)

// Statut : la reprise de beacon-host se lit dans le témoin du dossier des
// quotas ; sans témoin, aucune ligne.
func TestStatusReprise(t *testing.T) {
	s, _, _ := quotaSetup(t)
	s.QuotaDir = t.TempDir()
	body := get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String()
	if strings.Contains(body, "Reprise de beacon-host") {
		t.Error("ligne de reprise sans témoin")
	}

	r := quotas.Reprise{At: t0.Add(-time.Hour),
		History: quotas.RepriseHistory{Read: 120, Imported: 100, Skipped: 18, Unreadable: 2},
		State:   map[string]string{"claude": quotas.StateTaken, "copilot": quotas.StateAbsent}}
	data, _ := json.Marshal(r)
	if err := os.WriteFile(filepath.Join(s.QuotaDir, quotas.RepriseFile), data, 0o600); err != nil {
		t.Fatal(err)
	}
	body = get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String()
	for _, want := range []string{"Reprise de beacon-host", ">09:00:00</time>", "100 mesures reprises", "Claude : repris", "Copilot : absent"} {
		if !strings.Contains(body, want) {
			t.Errorf("Statut sans %q", want)
		}
	}

	// Témoin illisible : pas de ligne, pas d'erreur.
	if err := os.WriteFile(filepath.Join(s.QuotaDir, quotas.RepriseFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if body := get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String(); strings.Contains(body, "Reprise de beacon-host") {
		t.Error("ligne de reprise avec un témoin illisible")
	}
}
