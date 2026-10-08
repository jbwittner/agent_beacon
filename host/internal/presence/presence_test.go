package presence

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

type fakeCreds struct {
	ok  bool
	err error
}

func (f fakeCreds) Present(context.Context) (bool, error) { return f.ok, f.err }
func (f fakeCreds) Describe() string                      { return "faux stockage" }

func service(running bool, err error) func() (bool, error) {
	return func() (bool, error) { return running, err }
}

// check vérifie que la ligne contient chaque morceau attendu.
func check(t *testing.T, line string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(line, w) {
			t.Errorf("%q absent de %q", w, line)
		}
	}
}

func TestClaudeCodeInstalledAndConnected(t *testing.T) {
	dir := t.TempDir()
	line := ClaudeCode{Dir: dir, Creds: fakeCreds{ok: true}, Sessions: true}.Check(context.Background())
	check(t, line, "Claude Code : installé ("+dir+")", "connecté (faux stockage)")
}

func TestClaudeCodeNotConnected(t *testing.T) {
	line := ClaudeCode{Dir: t.TempDir(), Creds: fakeCreds{}}.Check(context.Background())
	check(t, line, "non connecté (rien dans faux stockage)", "quotas Claude indisponibles", "/login")
}

func TestClaudeCodeCredentialsUnchecked(t *testing.T) {
	line := ClaudeCode{Dir: t.TempDir(), Creds: fakeCreds{err: errors.New("accès refusé")}}.Check(context.Background())
	check(t, line, "identifiants non vérifiés (accès refusé)")
}

func TestClaudeCodeMissingSaysWhatIsLost(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".claude")
	line := ClaudeCode{Dir: dir, Creds: fakeCreds{ok: true}, Sessions: true}.Check(context.Background())
	check(t, line, "Claude Code : introuvable ("+dir+" absent)", "quotas Claude indisponibles, agents Claude Code non comptés", "installer Claude Code")
	// Agents seulement (quotas d'essai) : les quotas ne sont pas perdus.
	line = ClaudeCode{Dir: dir, Sessions: true}.Check(context.Background())
	if strings.Contains(line, "quotas") {
		t.Errorf("quotas cités sans être mesurés : %q", line)
	}
}

func TestClaudeCodeAgentsOnlySkipsCredentials(t *testing.T) {
	line := ClaudeCode{Dir: t.TempDir(), Sessions: true}.Check(context.Background())
	if strings.Contains(line, "connecté") {
		t.Errorf("identifiants vérifiés sans quotas : %q", line)
	}
}

func TestOpenCodeAllGood(t *testing.T) {
	dir := t.TempDir()
	line := OpenCode{Dir: dir, Creds: fakeCreds{ok: true}, Service: service(true, nil)}.Check(context.Background())
	check(t, line, "OpenCode : installé ("+dir+")", "Copilot connecté (faux stockage)", "service local en marche")
}

func TestOpenCodeCopilotNotConnected(t *testing.T) {
	line := OpenCode{Dir: t.TempDir(), Creds: fakeCreds{}}.Check(context.Background())
	check(t, line, "Copilot non connecté (rien dans faux stockage)", "se connecter à Copilot dans OpenCode")
	if strings.Contains(line, "service") {
		t.Errorf("service cité sans agents suivis : %q", line)
	}
}

func TestOpenCodeServiceStoppedOrBroken(t *testing.T) {
	line := OpenCode{Dir: t.TempDir(), Service: service(false, nil)}.Check(context.Background())
	check(t, line, "service local arrêté : agents OpenCode comptés dès qu'il tourne")
	line = OpenCode{Dir: t.TempDir(), Service: service(false, errors.New("fichier du service illisible"))}.Check(context.Background())
	check(t, line, "service local inutilisable (fichier du service illisible)")
}

func TestOpenCodeMissing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "opencode")
	line := OpenCode{Dir: dir, Creds: fakeCreds{ok: true}, Service: service(true, nil)}.Check(context.Background())
	check(t, line, "OpenCode : introuvable ("+dir+" absent)", "crédits Copilot indisponibles, agents OpenCode non comptés", "installer OpenCode")
}
