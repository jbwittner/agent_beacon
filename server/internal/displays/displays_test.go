package displays

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jbwittner/agent_beacon/server/internal/protocol"
)

var t0 = time.Date(2026, 12, 9, 15, 40, 0, 0, time.UTC)

func hello(id string) protocol.Hello {
	return protocol.Hello{
		ID: id, Model: "round-s3", Firmware: "2.0.0", CanReply: true, Sounds: true,
		Sections: []protocol.Section{protocol.SectionQuotas, protocol.SectionAgents, protocol.SectionNotifications},
		MaxBytes: 8192,
	}
}

func newStore(t *testing.T) (*Store, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), FileName)
	return Open(p), p
}

func TestHelloCreatesCard(t *testing.T) {
	s, p := newStore(t)
	c, created, err := s.Hello(hello("rond-3c84a1f0"), t0)
	if err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if c.Name != "round-s3 a1f0" {
		t.Errorf("nom = %q", c.Name)
	}
	for _, sec := range []protocol.Section{protocol.SectionQuotas, protocol.SectionAgents, protocol.SectionNotifications, protocol.SectionSessionDetails} {
		if !c.Sections[sec] {
			t.Errorf("%s non cochée", sec)
		}
	}
	if c.Sections[protocol.SectionRequests] || c.Sections[protocol.SectionSessions] {
		t.Error("rubrique non annoncée cochée")
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal(err)
	}
	// Réouverture : la fiche est relue.
	f, _ := Open(p).Snapshot()
	if got := f.Cards["rond-3c84a1f0"]; got.Name != c.Name || !got.Seen.Equal(t0) {
		t.Errorf("relue : %+v", got)
	}
}

func TestHelloUpdatesKeepsNameAndSections(t *testing.T) {
	s, _ := newStore(t)
	mustHello(t, s, hello("rond-3c84a1f0"))
	_, v := s.Snapshot()
	if err := s.Update(v, "rond-3c84a1f0", func(c *Card) {
		c.Name = "Bureau"
		c.Sections[protocol.SectionAgents] = false
	}); err != nil {
		t.Fatal(err)
	}
	h := hello("rond-3c84a1f0")
	h.Model, h.Firmware = "round-s3b", "2.1.0"
	later := t0.Add(time.Hour)
	c, created, err := s.Hello(h, later)
	if err != nil || created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if c.Name != "Bureau" || c.Sections[protocol.SectionAgents] {
		t.Errorf("nom/rubriques perdus : %+v", c)
	}
	if c.Model != "round-s3b" || c.Firmware != "2.1.0" || !c.Seen.Equal(later) {
		t.Errorf("modèle/firmware/vu : %+v", c)
	}
}

func TestUpdateForgetExcludedExtra(t *testing.T) {
	s, _ := newStore(t)
	mustHello(t, s, hello("a"))
	_, v := s.Snapshot()
	if err := s.SetExcluded(v, "/dev/cu.usbmodem2101", true); err != nil {
		t.Fatal(err)
	}
	_, v = s.Snapshot()
	if err := s.AddExtraUSB(v, "10c4:ea60"); err != nil {
		t.Fatal(err)
	}
	_, v = s.Snapshot()
	if err := s.AddExtraUSB(v, "10C4:EA60"); err != nil { // doublon : sans effet
		t.Fatal(err)
	}
	f, v := s.Snapshot()
	if len(f.Excluded) != 1 || len(f.ExtraUSB) != 1 || f.ExtraUSB[0] != "10C4:EA60" {
		t.Fatalf("%+v", f)
	}
	if err := s.AddExtraUSB(v, "zz"); err == nil {
		t.Error("VID:PID invalide accepté")
	}
	if err := s.SetExcluded(v, "/dev/cu.usbmodem2101", false); err != nil {
		t.Fatal(err)
	}
	_, v = s.Snapshot()
	if err := s.Forget(v, "a"); err != nil {
		t.Fatal(err)
	}
	f, v = s.Snapshot()
	if len(f.Cards) != 0 || len(f.Excluded) != 0 {
		t.Errorf("%+v", f)
	}
	if err := s.Forget(v, "a"); !errors.Is(err, ErrUnknown) {
		t.Errorf("err = %v", err)
	}
	if err := s.Update(v, "a", func(*Card) {}); !errors.Is(err, ErrUnknown) {
		t.Errorf("err = %v", err)
	}
}

func TestStaleVersion(t *testing.T) {
	s, p := newStore(t)
	mustHello(t, s, hello("a"))
	_, old := s.Snapshot()
	// Édition à la main valide entre-temps.
	write(t, p, []byte(`{"ecrans":{},"ports_exclus":["/dev/cu.x"],"usb_en_plus":[]}`))
	before, _ := os.ReadFile(p)
	if err := s.SetExcluded(old, "/dev/cu.y", true); !errors.Is(err, ErrChanged) {
		t.Fatalf("err = %v", err)
	}
	after, _ := os.ReadFile(p)
	if string(before) != string(after) {
		t.Error("écrit malgré ErrChanged")
	}
	f, _ := s.Snapshot()
	if len(f.Excluded) != 1 || f.Excluded[0] != "/dev/cu.x" {
		t.Errorf("édition non adoptée : %+v", f)
	}
}

func TestBrokenFile(t *testing.T) {
	_, p := newStore(t)
	bad := []byte(`{"ecrans": [`)
	write(t, p, bad)
	s := Open(p)
	if err := s.Broken(); !errors.Is(err, ErrBroken) {
		t.Fatalf("Broken = %v", err)
	}
	_, v := s.Snapshot()
	if err := s.SetExcluded(v, "/dev/cu.x", true); !errors.Is(err, ErrBroken) {
		t.Errorf("err = %v", err)
	}
	if _, _, err := s.Hello(hello("a"), t0); !errors.Is(err, ErrBroken) {
		t.Errorf("hello : %v", err)
	}
	got, _ := os.ReadFile(p)
	if string(got) != string(bad) {
		t.Error("fichier modifié")
	}
	if s.Reload() {
		t.Error("Reload a signalé un changement sans changement")
	}
	// Corrigé à la main : adopté.
	write(t, p, []byte(`{"ecrans":{},"ports_exclus":["/dev/cu.x"],"usb_en_plus":[]}`))
	if !s.Reload() || s.Broken() != nil {
		t.Fatalf("non adopté : %v", s.Broken())
	}
	if f, _ := s.Snapshot(); len(f.Excluded) != 1 {
		t.Errorf("%+v", f)
	}
}

func TestInvalidContents(t *testing.T) {
	for name, content := range map[string]string{
		"clé inconnue":  `{"port_exclus":["/dev/cu.x"]}`,
		"vid:pid":       `{"usb_en_plus":["nope"]}`,
		"rubrique":      `{"ecrans":{"a":{"rubriques":{"zzz":true}}}}`,
		"port vide":     `{"ports_exclus":[""]}`,
		"texte en trop": `{} {}`,
		// Vide ou blanc : un fichier tronqué, pas « aucune fiche » (seul un
		// fichier absent vaut vide) ; sinon une exclusion serait levée.
		"vide":            ``,
		"blanc":           " \n\t ",
		"nom trop long":   `{"ecrans":{"a":{"nom":"` + strings.Repeat("é", 65) + `"}}}`,
		"nom de contrôle": `{"ecrans":{"a":{"nom":"Rond\u0007"}}}`,
	} {
		p := filepath.Join(t.TempDir(), FileName)
		write(t, p, []byte(content))
		if err := Open(p).Broken(); err == nil {
			t.Errorf("%s : accepté", name)
		}
	}
}

func TestReloadAdoptsValidEditThenBrokenThenFixed(t *testing.T) {
	s, p := newStore(t)
	if s.Reload() {
		t.Error("changement sans fichier")
	}
	write(t, p, []byte(`{"ports_exclus":["/dev/cu.a"]}`))
	if !s.Reload() {
		t.Fatal("édition non vue")
	}
	if f, _ := s.Snapshot(); len(f.Excluded) != 1 {
		t.Fatalf("%+v", f)
	}
	write(t, p, []byte(`{oops`))
	if !s.Reload() || s.Broken() == nil {
		t.Fatal("fichier cassé non signalé")
	}
	write(t, p, []byte(`{"ports_exclus":["/dev/cu.a"]}`)) // même contenu qu'avant la casse
	if !s.Reload() || s.Broken() != nil {
		t.Fatal("correction non vue")
	}
}

func TestSettings(t *testing.T) {
	s, _ := newStore(t)
	h := hello("a")
	mustHello(t, s, h)
	_, v := s.Snapshot()
	if err := s.Update(v, "a", func(c *Card) {
		c.Sections[protocol.SectionAgents] = false
		c.Sections[protocol.SectionRequests] = true // cochée mais non annoncée
	}); err != nil {
		t.Fatal(err)
	}
	st := s.Settings("a", h)
	if !st.Sections[protocol.SectionQuotas] || st.Sections[protocol.SectionAgents] || st.Sections[protocol.SectionRequests] {
		t.Errorf("%v", st.Sections)
	}
	if !st.Sections[protocol.SectionSessionDetails] {
		t.Error("session_details coché et proposé : absent")
	}
	if st.MaxBytes != 8192 || !st.CanReply || !st.Sounds {
		t.Errorf("%+v", st)
	}
	// Id inconnu : défauts d'une nouvelle fiche.
	st = s.Settings("zzz", h)
	if !st.Sections[protocol.SectionAgents] || len(st.Sections) != 4 {
		t.Errorf("%v", st.Sections)
	}
	h.CanReply, h.Sounds, h.MaxBytes = false, false, 0
	if st := s.Settings("a", h); st.CanReply || st.Sounds || st.MaxBytes != h.Limit() {
		t.Errorf("%+v", st)
	}
	// Son coupé sur la fiche : plus de sons même si l'écran sonne ; rien
	// d'autre ne change.
	h.Sounds = true
	_, v = s.Snapshot()
	if err := s.Update(v, "a", func(c *Card) { c.Muted = true }); err != nil {
		t.Fatal(err)
	}
	if st := s.Settings("a", h); st.Sounds || !st.Sections[protocol.SectionQuotas] {
		t.Errorf("muet : %+v", st)
	}
	if st := s.Settings("zzz", h); !st.Sounds {
		t.Error("fiche inconnue : sons attendus")
	}
}

func TestModeAndSymlinkKept(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "reel.json")
	write(t, real, []byte(`{}`))
	if err := os.Chmod(real, 0o640); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, FileName)
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	s := Open(link)
	if _, _, err := s.Hello(hello("a"), t0); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Lstat(link); st.Mode()&os.ModeSymlink == 0 {
		t.Error("lien remplacé")
	}
	if st, _ := os.Stat(real); st.Mode().Perm() != 0o640 {
		t.Errorf("mode = %v", st.Mode().Perm())
	}
	// Nouveau fichier : 0600.
	p := filepath.Join(t.TempDir(), FileName)
	mustHello(t, Open(p), hello("a"))
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 {
		t.Errorf("mode neuf = %v", st.Mode().Perm())
	}
}

func TestConcurrent(t *testing.T) {
	s, _ := newStore(t)
	var wg sync.WaitGroup
	errs := make(chan error, 8*10)
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id := string(rune('a' + i))
			for range 10 {
				// Pas de t.Fatal hors de la goroutine du test : l'erreur remonte.
				if _, _, err := s.Hello(hello(id), t0); err != nil {
					errs <- err
				}
				s.Settings(id, hello(id))
				s.Snapshot()
				s.Reload()
				s.Broken()
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if f, _ := s.Snapshot(); len(f.Cards) != 8 {
		t.Errorf("%d fiches", len(f.Cards))
	}
}

func mustHello(t *testing.T, s *Store, h protocol.Hello) {
	t.Helper()
	if _, _, err := s.Hello(h, t0); err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, p string, data []byte) {
	t.Helper()
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestHelloDoesNotStaleVersion(t *testing.T) {
	s, _ := newStore(t)
	mustHello(t, s, hello("a"))
	_, v := s.Snapshot()
	h := hello("a")
	h.Firmware = "9.9.9"
	if _, _, err := s.Hello(h, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.SetExcluded(v, "/dev/cu.x", true); err != nil {
		t.Fatalf("version périmée par un hello : %v", err)
	}
}

func TestHandEditNameStalesVersion(t *testing.T) {
	s, p := newStore(t)
	mustHello(t, s, hello("a"))
	_, v := s.Snapshot()
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	write(t, p, []byte(strings.Replace(string(data), "round-s3 ", "Mon ", 1)))
	if err := s.SetExcluded(v, "/dev/cu.x", true); !errors.Is(err, ErrChanged) {
		t.Fatalf("err = %v", err)
	}
}

func TestInvalidID(t *testing.T) {
	s, p := newStore(t)
	for _, id := range []string{"", "a b", "é", "a/b", strings.Repeat("x", 65)} {
		if _, _, err := s.Hello(hello(id), t0); err == nil {
			t.Errorf("id %q accepté", id)
		}
	}
	if _, err := os.Stat(p); err == nil {
		t.Error("fichier écrit")
	}
	bad := filepath.Join(t.TempDir(), FileName)
	write(t, bad, []byte(`{"ecrans":{"a b":{}}}`))
	if Open(bad).Broken() == nil {
		t.Error("id de fiche invalide accepté")
	}
}

// « Nouvel écran » : fiche créée par un hello depuis le démarrage, jusqu'à
// son premier enregistrement depuis la page ou son oubli.
func TestNew(t *testing.T) {
	s, p := newStore(t)
	mustHello(t, s, hello("a"))
	mustHello(t, s, hello("b"))
	if !s.New("a") || !s.New("b") || s.New("c") {
		t.Fatalf("a %v b %v c %v", s.New("a"), s.New("b"), s.New("c"))
	}
	mustHello(t, s, hello("a")) // reconnexion : toujours nouvelle
	if !s.New("a") {
		t.Error("a n'est plus nouvelle après une reconnexion")
	}
	_, v := s.Snapshot()
	if err := s.Update(v, "a", func(c *Card) { c.Name = "Rond" }); err != nil {
		t.Fatal(err)
	}
	if s.New("a") {
		t.Error("a encore nouvelle après enregistrement")
	}
	_, v = s.Snapshot()
	if err := s.Forget(v, "b"); err != nil {
		t.Fatal(err)
	}
	if s.New("b") {
		t.Error("b encore nouvelle après oubli")
	}
	// Relue au démarrage : pas nouvelle.
	if Open(p).New("a") {
		t.Error("fiche relue marquée nouvelle")
	}
}

// Le nom créé au premier hello reste un nom valide (64 caractères, pas de
// caractère de contrôle) même si le modèle annoncé est bizarre : le fichier
// écrit doit se relire.
func TestHelloNameAlwaysValid(t *testing.T) {
	s, p := newStore(t)
	h := hello("rond-1")
	h.Model = "rond\u0007" + strings.Repeat("m", 100)
	c, _, err := s.Hello(h, t0)
	if err != nil {
		t.Fatal(err)
	}
	if utf8.RuneCountInString(c.Name) > MaxName || strings.ContainsFunc(c.Name, unicode.IsControl) {
		t.Errorf("nom %q", c.Name)
	}
	if err := Open(p).Broken(); err != nil {
		t.Errorf("fichier écrit illisible : %v", err)
	}
	ok := filepath.Join(t.TempDir(), FileName)
	write(t, ok, []byte(`{"ecrans":{"a":{"nom":"`+strings.Repeat("é", MaxName)+`"}}}`))
	if err := Open(ok).Broken(); err != nil {
		t.Errorf("nom de %d caractères refusé : %v", MaxName, err)
	}
}

// Son coupé : « muet » n'est écrit que vrai, et une édition à la main est
// adoptée comme une coupure depuis la page.
func TestMutedFile(t *testing.T) {
	s, p := newStore(t)
	h := hello("a")
	h.Sounds = true
	mustHello(t, s, h)
	if got, _ := os.ReadFile(p); strings.Contains(string(got), "muet") {
		t.Errorf("muet écrit sans coupure : %s", got)
	}
	_, v := s.Snapshot()
	if err := s.Update(v, "a", func(c *Card) { c.Muted = true }); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p); !strings.Contains(string(got), `"muet": true`) {
		t.Errorf("muet absent : %s", got)
	}
	write(t, p, []byte(`{"ecrans":{"a":{"nom":"Rond","rubriques":{"quotas":true}}}}`))
	if !s.Reload() || s.Settings("a", h).Sounds != true {
		t.Error("son non rendu par l'édition à la main")
	}
	write(t, p, []byte(`{"ecrans":{"a":{"nom":"Rond","rubriques":{"quotas":true},"muet":true}}}`))
	if !s.Reload() || s.Settings("a", h).Sounds {
		t.Error("muet à la main non adopté")
	}
}
