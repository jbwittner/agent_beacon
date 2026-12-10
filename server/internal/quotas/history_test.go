package quotas

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

var h0 = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

func claudeWindows(five, seven float64) []core.QuotaWindow {
	return []core.QuotaWindow{
		{Name: core.WindowFiveHour, Known: true, Used: five, ResetAt: h0.Add(3 * time.Hour)},
		{Name: core.WindowSevenDay, Known: true, Used: seven, ResetAt: h0.Add(72 * time.Hour)},
	}
}

func openHistory(t *testing.T, path string, now time.Time, logger *log.Logger) *History {
	t.Helper()
	h, err := OpenHistory(path, now, logger)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestHistoryRecordAndReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sous-dossier", HistoryFile)
	h := openHistory(t, path, h0, nil)
	h.Record(Claude, h0, claudeWindows(0.1, 0.4))
	h.Record(Copilot, h0.Add(time.Minute), []core.QuotaWindow{
		{Name: core.WindowMonth, Known: true, Used: 0.3, ResetAt: h0.Add(100 * time.Hour), Count: 90, Limit: 300},
		{Name: "autre", Known: false, Used: 0.9},
	})
	h.Record(Claude, h0.Add(20*time.Minute), claudeWindows(0.2, 0.4))

	again := openHistory(t, path, h0.Add(time.Hour), nil)
	got := again.Since(Claude, time.Time{})
	if len(got) != 2 || !got[0].At.Before(got[1].At) || got[1].Windows[core.WindowFiveHour].Used != 0.2 {
		t.Fatalf("Claude : %+v", got)
	}
	cop := again.Since(Copilot, time.Time{})
	v := cop[0].Windows[core.WindowMonth]
	if len(cop) != 1 || len(cop[0].Windows) != 1 || v.Count != 90 || v.Limit != 300 || v.Used != 0.3 || !v.ResetAt.Equal(h0.Add(100*time.Hour)) {
		t.Fatalf("Copilot : %+v", cop)
	}
	if got := again.Since(Claude, h0.Add(10*time.Minute)); len(got) != 1 {
		t.Errorf("depuis +10 min : %+v", got)
	}
	if got := again.Since(Claude, time.Time{}); got[0].At.Location() != time.UTC {
		t.Errorf("heure non UTC : %v", got[0].At.Location())
	}
}

func TestHistoryDedup(t *testing.T) {
	h := openHistory(t, "", h0, nil)
	h.Record(Claude, h0, claudeWindows(0.1, 0.4))
	h.Record(Claude, h0.Add(5*time.Minute), claudeWindows(0.1, 0.4))  // même valeur, trop tôt
	h.Record(Claude, h0.Add(10*time.Minute), claudeWindows(0.1, 0.4)) // même valeur, assez tard
	h.Record(Claude, h0.Add(11*time.Minute), claudeWindows(0.2, 0.4)) // valeur différente
	h.Record(Claude, h0.Add(5*time.Minute), claudeWindows(0.3, 0.4))  // plus ancienne que la dernière
	// Un compteur différent compte comme une valeur différente.
	w := claudeWindows(0.2, 0.4)
	w[0].Count = 5
	h.Record(Claude, h0.Add(12*time.Minute), w)

	got := h.Since(Claude, time.Time{})
	if len(got) != 4 || !got[1].At.Equal(h0.Add(10*time.Minute)) || !got[2].At.Equal(h0.Add(11*time.Minute)) {
		t.Fatalf("points : %+v", got)
	}
}

func TestHistoryPrune(t *testing.T) {
	path := filepath.Join(t.TempDir(), HistoryFile)
	h := openHistory(t, path, h0, nil)
	h.Record(Claude, h0.Add(-36*24*time.Hour), claudeWindows(0.1, 0.1))
	h.Record(Claude, h0.Add(-time.Hour), claudeWindows(0.2, 0.2))

	again := openHistory(t, path, h0, nil)
	if got := again.Since(Claude, time.Time{}); len(got) != 1 || got[0].Windows[core.WindowFiveHour].Used != 0.2 {
		t.Fatalf("points : %+v", got)
	}
	data, _ := os.ReadFile(path)
	if n := strings.Count(string(data), "\n"); n != 1 {
		t.Errorf("fichier réécrit : %d lignes\n%s", n, data)
	}
}

func TestHistorySkipsBadLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), HistoryFile)
	good := `{"at":"2026-12-09T12:00:00Z","provider":"claude","windows":{"five_hour":{"used":0.5}}}`
	content := "{\n\n" + `{"at":"2026-12-09T12:00:00Z","windows":{}}` + "\n" + good + "\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	h := openHistory(t, path, h0, log.New(&logs, "", 0))
	if got := h.Since(Claude, time.Time{}); len(got) != 1 || got[0].Windows[core.WindowFiveHour].Used != 0.5 {
		t.Errorf("points : %+v", got)
	}
	if !strings.Contains(logs.String(), "3 ligne(s) illisible(s)") {
		t.Errorf("journal : %q", logs.String())
	}
}

func TestHistoryWriteFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, HistoryFile)
	var logs bytes.Buffer
	h := openHistory(t, path, h0, log.New(&logs, "", 0))
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	h.Record(Claude, h0, claudeWindows(0.1, 0.1))
	h.Record(Claude, h0.Add(time.Hour), claudeWindows(0.2, 0.1))
	if os.Geteuid() == 0 {
		t.Skip("root écrit malgré la lecture seule")
	}
	if n := strings.Count(logs.String(), "écriture impossible"); n != 1 {
		t.Errorf("%d erreurs journalisées : %q", n, logs.String())
	}
	if got := h.Since(Claude, time.Time{}); len(got) != 2 {
		t.Errorf("mémoire : %+v", got)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	h.Record(Claude, h0.Add(2*time.Hour), claudeWindows(0.3, 0.1))
	if !strings.Contains(logs.String(), "écriture rétablie") {
		t.Errorf("retour non journalisé : %q", logs.String())
	}
}

func TestHistoryFileMode(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cache")
	path := filepath.Join(dir, HistoryFile)
	h := openHistory(t, path, h0, nil)
	h.Record(Claude, h0, claudeWindows(0.1, 0.1))
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("fichier : %v, %v", info, err)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("dossier : %v, %v", info, err)
	}
}

func TestHistoryMemory(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	h := openHistory(t, "", h0, nil)
	h.Record(Claude, h0, claudeWindows(0.1, 0.1))
	if got := h.Since(Claude, time.Time{}); len(got) != 1 {
		t.Errorf("points : %+v", got)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("fichiers créés : %v", entries)
	}
	var nilHistory *History
	if nilHistory.Since(Claude, time.Time{}) != nil {
		t.Error("h nil doit rendre nil")
	}
}

// Un point toutes les 10 min pendant 50 jours : le fichier n'est réécrit en
// entier qu'au plus une fois par jour, et garde toujours au moins 35 jours.
func TestHistoryRewriteAtMostDaily(t *testing.T) {
	path := filepath.Join(t.TempDir(), HistoryFile)
	h := openHistory(t, path, h0, nil)
	perDay := map[int]int{}
	for i := range 50 * 144 {
		at := h0.Add(time.Duration(i) * 10 * time.Minute)
		before := h.rewrites
		h.Record(Claude, at, claudeWindows(float64(i%2)/10, 0.1))
		if h.rewrites != before {
			perDay[i/144]++
		}
	}
	total := 0
	for day, n := range perDay {
		total += n
		if n > 1 {
			t.Errorf("jour %d : %d réécritures", day, n)
		}
	}
	if total == 0 || total > 15 {
		t.Errorf("%d réécritures en 50 jours", total)
	}
	end := h0.Add(50*24*time.Hour - 10*time.Minute)
	got := h.Since(Claude, time.Time{})
	if len(got) == 0 || got[0].At.After(end.Add(-HistoryKeep)) || got[0].At.Before(end.Add(-HistoryKeep-24*time.Hour)) {
		t.Fatalf("plus ancien point : %v (fin %v)", got[0].At, end)
	}
}

// Une ligne de plus de 64 Kio est une ligne illisible : sautée, comptée, et le
// fichier réécrit sans elle ; l'historique n'est pas perdu.
func TestHistoryLongLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), HistoryFile)
	good := `{"at":"2026-12-09T12:00:00Z","provider":"claude","windows":{"five_hour":{"used":0.5}}}`
	later := `{"at":"2026-12-09T12:10:00Z","provider":"claude","windows":{"five_hour":{"used":0.6}}}`
	long := `{"at":"2026-12-09T12:05:00Z","provider":"` + strings.Repeat("x", 200<<10) + `","windows":{}}`
	if err := os.WriteFile(path, []byte(good+"\n"+long+"\n"+later+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	h, err := OpenHistory(path, h0, log.New(&logs, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	if got := h.Since(Claude, time.Time{}); len(got) != 2 || got[1].Windows[core.WindowFiveHour].Used != 0.6 {
		t.Errorf("points : %+v", got)
	}
	if !strings.Contains(logs.String(), "1 ligne(s) illisible(s)") {
		t.Errorf("journal : %q", logs.String())
	}
	if data, _ := os.ReadFile(path); len(data) > 1024 || strings.Count(string(data), "\n") != 2 {
		t.Errorf("fichier non réécrit : %d octets", len(data))
	}
}

func TestManagerSamples(t *testing.T) {
	h := openHistory(t, filepath.Join(t.TempDir(), HistoryFile), h0, nil)
	h.Record(Claude, h0, claudeWindows(0.1, 0.4))
	h.Record(Claude, h0.Add(20*time.Minute), claudeWindows(0.2, 0.4))
	m := &Manager{History: h}
	got := m.Samples(Claude, h0.Add(time.Minute))
	if len(got) != 1 || !got[0].At.Equal(h0.Add(20*time.Minute)) || got[0].Used[core.WindowFiveHour] != 0.2 || got[0].Used[core.WindowSevenDay] != 0.4 {
		t.Fatalf("Samples = %+v", got)
	}
	if got := (&Manager{}).Samples(Claude, h0); got != nil {
		t.Fatalf("sans historique : %+v", got)
	}
}
