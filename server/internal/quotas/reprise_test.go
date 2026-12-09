package quotas

import (
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// h0 (12:00 UTC le 9 déc. 2026) sert de « maintenant » : les anciens
// fichiers d'exemple de testdata/beacon-host sont datés autour.

var oldFiles = []string{"history.jsonl", "claude-state.json", "copilot-state.json"}

// oldCache copie les anciens fichiers d'exemple dans un cache neuf ; `extra`
// est ajouté à la fin de l'ancien historique.
func oldCache(t *testing.T, extra string) (cache, quotaDir string) {
	t.Helper()
	cache = t.TempDir()
	for _, name := range oldFiles {
		data, err := os.ReadFile(filepath.Join("testdata", "beacon-host", name))
		if err != nil {
			t.Fatal(err)
		}
		if name == "history.jsonl" {
			data = append(data, extra...)
		}
		if err := os.WriteFile(filepath.Join(cache, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return cache, filepath.Join(cache, "quotas")
}

func hashes(t *testing.T, dir string) map[string][32]byte {
	t.Helper()
	out := map[string][32]byte{}
	for _, name := range oldFiles {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		out[name] = sha256.Sum256(data)
	}
	return out
}

func TestRepriseHistorique(t *testing.T) {
	long := `{"at":"2026-12-08T09:00:00Z","provider":"claude","pad":"` + strings.Repeat("x", 70<<10) + "\"}\n"
	cache, quotaDir := oldCache(t, long)
	h := openHistory(t, filepath.Join(quotaDir, HistoryFile), h0, nil)
	// Même instant (à la seconde) qu'un ancien point : le nouveau l'emporte.
	h.Record(Claude, time.Date(2026, 12, 8, 9, 0, 0, 900_000_000, time.UTC), claudeWindows(0.9, 0.9))
	h.Record(Claude, h0.Add(-3*time.Hour), claudeWindows(0.3, 0.3))

	r, err := ReprendreBeaconHost(cache, quotaDir, h, h0)
	if err != nil || r == nil {
		t.Fatalf("reprise : %v %v", r, err)
	}
	// Lues : 6 (une trop vieille, une « autre », 4 bonnes) ; illisibles : 2.
	want := RepriseHistory{Read: 6, Imported: 3, Skipped: 3, Unreadable: 2}
	if r.History != want {
		t.Fatalf("historique %+v, attendu %+v", r.History, want)
	}
	got := h.Since(Claude, time.Time{})
	if len(got) != 3 {
		t.Fatalf("Claude : %+v", got)
	}
	if !got[0].At.Equal(time.Date(2026, 11, 20, 10, 0, 0, 500_000_000, time.UTC)) {
		t.Errorf("premier point : %v", got[0].At)
	}
	if v := got[0].Windows[core.WindowFiveHour]; v.Used != 0.25 || !v.ResetAt.Equal(time.Date(2026, 11, 20, 13, 30, 0, 39384000, time.UTC)) {
		t.Errorf("resets_at non repris : %+v", v)
	}
	if got[1].Windows[core.WindowFiveHour].Used != 0.9 {
		t.Errorf("le point déjà présent doit rester : %+v", got[1])
	}
	cop := h.Since(Copilot, time.Time{})
	if len(cop) != 2 || !cop[0].At.Before(cop[1].At) || cop[1].Windows[core.WindowMonth].Used != 0.82 {
		t.Errorf("Copilot : %+v", cop)
	}
	if n := len(h.Since("autre", time.Time{})); n != 0 {
		t.Errorf("fournisseur inconnu repris : %d", n)
	}

	// Rechargé depuis le disque : même contenu, rien d'écrit à moitié.
	again := openHistory(t, filepath.Join(quotaDir, HistoryFile), h0, nil)
	if n := len(again.Since(Claude, time.Time{})); n != 3 {
		t.Errorf("relu : %d points Claude", n)
	}
}

func TestRepriseEtat(t *testing.T) {
	cache, quotaDir := oldCache(t, "")
	// Nouvel état Copilot déjà présent : à garder tel quel.
	copilotPath := filepath.Join(quotaDir, "copilot.json")
	writeState(t, copilotPath, `{"next_at":"2026-12-09T13:00:00Z","backoff_s":0}`)
	before, _ := os.ReadFile(copilotPath)

	r, err := ReprendreBeaconHost(cache, quotaDir, openHistory(t, "", h0, nil), h0)
	if err != nil || r == nil {
		t.Fatalf("reprise : %v %v", r, err)
	}
	if r.State["claude"] != "repris" || r.State["copilot"] != "déjà présent" {
		t.Fatalf("états : %v", r.State)
	}
	if after, _ := os.ReadFile(copilotPath); string(after) != string(before) {
		t.Errorf("état Copilot modifié : %s", after)
	}
	info, err := os.Stat(filepath.Join(quotaDir, "claude.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("claude.json : %v %v", info, err)
	}

	// Relu par un planificateur : mesure publiée, échéance ramenée.
	k := newPoller()
	k.p.Provider, k.p.StatePath = Claude, filepath.Join(quotaDir, "claude.json")
	k.clock.now = h0
	k.p.loadState()
	q := k.pub.last(t)
	if q.Status != core.QuotaOK || !q.MeasuredAt.Equal(time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)) || len(q.Windows) != 2 {
		t.Fatalf("mesure reprise : %+v", q)
	}
	if q.Windows[0].Name != core.WindowFiveHour || q.Windows[0].Used != 0.11 || !q.Windows[0].Known || q.Windows[1].Name != core.WindowSevenDay {
		t.Errorf("fenêtres : %+v", q.Windows)
	}
	if next := k.p.Details().NextAt; next.After(h0.Add(time.Hour)) {
		t.Errorf("échéance non ramenée : %v", next)
	}
}

func TestRepriseEtatCopilotEtIllisible(t *testing.T) {
	cache, quotaDir := oldCache(t, "")
	if err := os.WriteFile(filepath.Join(cache, "claude-state.json"), []byte("{pas du json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(cache, "history.jsonl")); err != nil {
		t.Fatal(err)
	}
	r, err := ReprendreBeaconHost(cache, quotaDir, nil, h0)
	if err != nil || r == nil {
		t.Fatalf("reprise : %v %v", r, err)
	}
	if r.State["claude"] != "illisible" || r.State["copilot"] != "repris" {
		t.Fatalf("états : %v", r.State)
	}
	if _, err := os.Stat(filepath.Join(quotaDir, "claude.json")); err == nil {
		t.Error("état illisible : rien ne doit être écrit")
	}
	data, err := os.ReadFile(filepath.Join(quotaDir, "copilot.json"))
	if err != nil {
		t.Fatal(err)
	}
	var st savedState
	if err := json.Unmarshal(data, &st); err != nil || st.Measure == nil || len(st.Measure.Windows) != 1 {
		t.Fatalf("état Copilot : %s %v", data, err)
	}
	w := st.Measure.Windows[0]
	if w.Name != core.WindowMonth || !w.Known || w.Count != 12321 || w.Limit != 15000 || w.Used != 0.8214266666666666 {
		t.Errorf("fenêtre : %+v", w)
	}
	if !st.Measure.MeasuredAt.Equal(time.Date(2026, 12, 8, 10, 34, 6, 329797000, time.UTC)) {
		t.Errorf("measured_at : %v", st.Measure.MeasuredAt)
	}
	if !st.NextAt.Equal(time.Date(2026, 12, 8, 10, 36, 18, 94029666, time.UTC)) {
		t.Errorf("next_at : %v", st.NextAt)
	}
}

func TestRepriseTemoin(t *testing.T) {
	cache, quotaDir := oldCache(t, "")
	h := openHistory(t, filepath.Join(quotaDir, HistoryFile), h0, nil)
	r, err := ReprendreBeaconHost(cache, quotaDir, h, h0)
	if err != nil || r == nil {
		t.Fatalf("reprise : %v %v", r, err)
	}
	path := filepath.Join(quotaDir, RepriseFile)
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("témoin : %v %v", info, err)
	}
	read, err := ReadReprise(quotaDir)
	if err != nil || read == nil || !read.At.Equal(h0) || read.History != r.History || read.State["claude"] != "repris" {
		t.Fatalf("témoin relu : %+v %v", read, err)
	}
	before := snapshotDir(t, quotaDir)
	if r2, err := ReprendreBeaconHost(cache, quotaDir, h, h0.Add(time.Hour)); r2 != nil || err != nil {
		t.Fatalf("deuxième reprise : %v %v", r2, err)
	}
	if after := snapshotDir(t, quotaDir); after != before {
		t.Errorf("fichiers changés :\n%s\n%s", before, after)
	}
}

func snapshotDir(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		data, _ := os.ReadFile(filepath.Join(dir, e.Name()))
		b.WriteString(e.Name() + "=" + string(data) + "\n")
	}
	return b.String()
}

func TestReadRepriseAbsent(t *testing.T) {
	if r, err := ReadReprise(t.TempDir()); r != nil || err != nil {
		t.Fatalf("%v %v", r, err)
	}
}

func TestRepriseRien(t *testing.T) {
	cache := t.TempDir()
	quotaDir := filepath.Join(cache, "quotas")
	h := openHistory(t, "", h0, nil)
	if r, err := ReprendreBeaconHost(cache, quotaDir, h, h0); r != nil || err != nil {
		t.Fatalf("%v %v", r, err)
	}
	if entries, _ := os.ReadDir(cache); len(entries) != 0 {
		t.Errorf("fichiers créés : %v", entries)
	}
}

func TestRepriseAnciensIntacts(t *testing.T) {
	cache, quotaDir := oldCache(t, "")
	before := hashes(t, cache)
	h := openHistory(t, filepath.Join(quotaDir, HistoryFile), h0, nil)
	if r, err := ReprendreBeaconHost(cache, quotaDir, h, h0); err != nil || r == nil {
		t.Fatalf("%v %v", r, err)
	}
	after := hashes(t, cache)
	for name, sum := range before {
		if after[name] != sum {
			t.Errorf("%s modifié", name)
		}
	}
}

func TestRepriseRefaiteSansDoublon(t *testing.T) {
	cache, quotaDir := oldCache(t, "")
	path := filepath.Join(quotaDir, HistoryFile)
	h := openHistory(t, path, h0, nil)
	first, err := ReprendreBeaconHost(cache, quotaDir, h, h0)
	if err != nil || first == nil || first.History.Imported != 4 {
		t.Fatalf("%+v %v", first, err)
	}
	if err := os.Remove(filepath.Join(quotaDir, RepriseFile)); err != nil {
		t.Fatal(err)
	}
	second, err := ReprendreBeaconHost(cache, quotaDir, h, h0)
	if err != nil || second == nil || second.History.Imported != 0 || second.History.Skipped != second.History.Read {
		t.Fatalf("%+v %v", second, err)
	}
	if n := len(h.Since(Claude, time.Time{})) + len(h.Since(Copilot, time.Time{})); n != 4 {
		t.Errorf("%d points en mémoire", n)
	}
	again := openHistory(t, path, h0, nil)
	if n := len(again.Since(Claude, time.Time{})) + len(again.Since(Copilot, time.Time{})); n != 4 {
		t.Errorf("%d points relus", n)
	}
}

func TestHistoryMergeRules(t *testing.T) {
	path := filepath.Join(t.TempDir(), HistoryFile)
	h := openHistory(t, path, h0, nil)
	h.Record(Claude, h0.Add(-time.Hour), claudeWindows(0.1, 0.1))
	v := map[string]Value{core.WindowFiveHour: {Used: 0.5}}
	n, err := h.Merge([]Point{
		{At: h0.Add(-time.Hour).Add(300 * time.Millisecond), Provider: Claude, Windows: v}, // doublon (seconde)
		{At: h0.Add(-2 * time.Hour), Provider: Claude, Windows: v},
		{At: h0.Add(-2 * time.Hour), Provider: Claude, Windows: v}, // doublon dans le lot
		{At: h0.Add(-36 * 24 * time.Hour), Provider: Claude, Windows: v},
		{Provider: Claude, Windows: v},
		{At: h0, Windows: v},
	}, h0)
	if err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	rewrites := h.rewrites
	if n, err := h.Merge(nil, h0); n != 0 || err != nil || h.rewrites != rewrites {
		t.Errorf("fusion vide : %d %v, %d réécritures", n, err, h.rewrites-rewrites)
	}
	if got := h.Since(Claude, time.Time{}); len(got) != 2 || !got[0].At.Equal(h0.Add(-2*time.Hour)) {
		t.Errorf("points : %+v", got)
	}
	var none *History
	if n, err := none.Merge([]Point{{At: h0, Provider: Claude, Windows: v}}, h0); n != 0 || err != nil {
		t.Errorf("historique nil : %d %v", n, err)
	}
}

func TestRepriseErreur(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignore les droits")
	}
	cache, quotaDir := oldCache(t, "")
	h := openHistory(t, filepath.Join(quotaDir, HistoryFile), h0, nil)
	if err := os.MkdirAll(quotaDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(quotaDir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(quotaDir, 0o700)
	r, err := ReprendreBeaconHost(cache, quotaDir, h, h0)
	if err == nil || r != nil {
		t.Fatalf("erreur attendue : %v %v", r, err)
	}
	if _, err := os.Stat(filepath.Join(quotaDir, RepriseFile)); err == nil {
		t.Error("témoin écrit malgré l'erreur")
	}
	if n := len(h.Since(Claude, time.Time{})); n != 0 {
		t.Errorf("mémoire modifiée malgré l'échec de l'écriture : %d", n)
	}
	// Nouvel essai une fois le dossier réparé.
	if err := os.Chmod(quotaDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if r, err := ReprendreBeaconHost(cache, quotaDir, h, h0); err != nil || r == nil || r.History.Imported != 4 {
		t.Fatalf("nouvel essai : %+v %v", r, err)
	}
}

// Historique non ouvert (h nil) avec un ancien historique : les états sont
// repris, mais ni témoin ni historique ; le démarrage suivant réessaie.
func TestRepriseHistoriqueNonOuvert(t *testing.T) {
	cache, quotaDir := oldCache(t, "")
	r, err := ReprendreBeaconHost(cache, quotaDir, nil, h0)
	if err == nil || r != nil {
		t.Fatalf("erreur attendue : %v %v", r, err)
	}
	if _, err := os.Stat(filepath.Join(quotaDir, RepriseFile)); err == nil {
		t.Fatal("témoin écrit")
	}
	if _, err := os.Stat(filepath.Join(quotaDir, "claude.json")); err != nil {
		t.Errorf("état non repris : %v", err)
	}
	h := openHistory(t, filepath.Join(quotaDir, HistoryFile), h0, nil)
	r, err = ReprendreBeaconHost(cache, quotaDir, h, h0)
	if err != nil || r == nil || r.History.Imported != 4 || r.State["claude"] != "déjà présent" {
		t.Fatalf("deuxième essai : %+v %v", r, err)
	}
	if w, err := ReadReprise(quotaDir); err != nil || w == nil {
		t.Errorf("témoin : %v %v", w, err)
	}
	// Sans ancien historique, h nil n'empêche pas le témoin.
	cache2, quotaDir2 := oldCache(t, "")
	if err := os.Remove(filepath.Join(cache2, "history.jsonl")); err != nil {
		t.Fatal(err)
	}
	if r, err := ReprendreBeaconHost(cache2, quotaDir2, nil, h0); err != nil || r == nil {
		t.Errorf("sans historique : %v %v", r, err)
	}
}

// Un ancien état illisible à côté d'un nouvel état déjà là : « déjà présent »,
// pas « illisible » (le nouvel état n'est pas touché).
func TestRepriseEtatIllisibleNouveauPresent(t *testing.T) {
	cache, quotaDir := oldCache(t, "")
	if err := os.WriteFile(filepath.Join(cache, "claude-state.json"), []byte("{pas du json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(cache, "history.jsonl")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(quotaDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(quotaDir, "claude.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := ReprendreBeaconHost(cache, quotaDir, nil, h0)
	if err != nil || r == nil {
		t.Fatalf("reprise : %v %v", r, err)
	}
	if r.State["claude"] != StatePresent {
		t.Errorf("état : %v", r.State)
	}
}
