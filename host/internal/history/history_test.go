package history

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

var t0 = time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)

func claude(at time.Time, fiveHour, sevenDay float64) *quota.Snapshot {
	return &quota.Snapshot{Provider: quota.Claude, AcquiredAt: at,
		FiveHour: &quota.Window{Used: fiveHour, ResetsAt: t0.Add(3 * time.Hour)},
		SevenDay: &quota.Window{Used: sevenDay, ResetsAt: t0.Add(72 * time.Hour)}}
}

func open(t *testing.T, path string, now time.Time) *History {
	t.Helper()
	h, err := Open(path, 0, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestRecordKeepsNewMeasuresOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sous-dossier", "history.jsonl")
	h := open(t, path, t0)
	h.Record(claude(t0, 0.10, 0.40))
	h.Record(claude(t0, 0.10, 0.40))                    // même mesure relue
	h.Record(claude(t0.Add(-time.Minute), 0.05, 0.40))  // plus ancienne
	h.Record(claude(t0.Add(2*time.Minute), 0.10, 0.40)) // inchangée, trop tôt
	h.Record(claude(t0.Add(4*time.Minute), 0.12, 0.40)) // changée
	h.Record(claude(t0.Add(15*time.Minute), 0.12, 0.40))
	test := claude(t0.Add(20*time.Minute), 0.9, 0.9)
	test.Test = true
	h.Record(test)
	h.Record(&quota.Snapshot{Provider: quota.Copilot, AcquiredAt: t0.Add(time.Minute), Month: &quota.Window{Used: 0.3}})

	points := h.Since(quota.Claude, t0.Add(-time.Hour))
	if len(points) != 3 || !points[1].At.Equal(t0.Add(4*time.Minute)) || points[1].Windows[FiveHour].Used != 0.12 {
		t.Fatalf("points : %+v", points)
	}
	if got := h.Since(quota.Claude, t0.Add(4*time.Minute)); len(got) != 2 {
		t.Errorf("depuis 12:04 : %+v", got)
	}
	copilot := h.Since(quota.Copilot, time.Time{})
	if len(copilot) != 1 || copilot[0].Windows[Month].Used != 0.3 || len(copilot[0].Windows) != 1 {
		t.Errorf("Copilot : %+v", copilot)
	}

	// Relu au redémarrage, dans l'ordre des dates.
	again := open(t, path, t0.Add(time.Hour))
	if got := again.Since(quota.Claude, time.Time{}); len(got) != 3 || !got[2].At.Equal(t0.Add(15*time.Minute)) {
		t.Errorf("relu : %+v", got)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("fichier : %v, %v", info, err)
	}
}

func TestOldMeasuresAreForgotten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	h := open(t, path, t0)
	h.Record(claude(t0, 0.1, 0.1))
	h.Record(claude(t0.Add(DefaultKeep/2), 0.2, 0.2))
	h.Record(claude(t0.Add(DefaultKeep+25*time.Hour), 0.3, 0.3)) // la première a plus de Keep + 1 jour
	if got := h.Since(quota.Claude, time.Time{}); len(got) != 2 {
		t.Errorf("en mémoire : %+v", got)
	}
	data, _ := os.ReadFile(path)
	if n := strings.Count(string(data), "\n"); n != 2 {
		t.Errorf("fichier réécrit : %d lignes\n%s", n, data)
	}
	// À l'ouverture, la limite est Keep exactement.
	if got := open(t, path, t0.Add(DefaultKeep*2)).Since(quota.Claude, time.Time{}); len(got) != 1 {
		t.Errorf("après ouverture : %+v", got)
	}
}

func TestUnreadableLinesAreSkipped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	os.WriteFile(path, []byte("pas du json\n{\"at\":\"2026-10-08T12:00:00Z\",\"provider\":\"claude\",\"windows\":{\"five_hour\":{\"used\":0.5}}}\n"), 0o600)
	var logs bytes.Buffer
	h, err := Open(path, 0, t0, log.New(&logs, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	if got := h.Since(quota.Claude, time.Time{}); len(got) != 1 || got[0].Windows[FiveHour].Used != 0.5 {
		t.Errorf("points : %+v", got)
	}
	if !strings.Contains(logs.String(), "1 ligne(s) illisible(s)") {
		t.Errorf("logs : %q", logs.String())
	}
}

func TestWriteErrorIsLoggedOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	var logs bytes.Buffer
	h, err := Open(path, 0, t0, log.New(&logs, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	os.Mkdir(path, 0o700) // un dossier à la place du fichier
	h.Record(claude(t0, 0.1, 0.1))
	h.Record(claude(t0.Add(time.Hour), 0.2, 0.1))
	if n := strings.Count(logs.String(), "écriture impossible"); n != 1 {
		t.Errorf("%d erreurs journalisées : %q", n, logs.String())
	}
	if got := h.Since(quota.Claude, time.Time{}); len(got) != 2 {
		t.Errorf("mémoire : %+v", got)
	}
	os.Remove(path)
	h.Record(claude(t0.Add(2*time.Hour), 0.3, 0.1))
	if !strings.Contains(logs.String(), "écriture rétablie") {
		t.Errorf("retour non journalisé : %q", logs.String())
	}
}
