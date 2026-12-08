package presence

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func env(vars map[string]string) Env {
	return func(k string) string { return vars[k] }
}

func TestAgentsDefaultPaths(t *testing.T) {
	tools := Agents("/maison", env(nil))
	if tools[0].Path != "/maison/.claude" {
		t.Errorf("Claude Code : %s", tools[0].Path)
	}
	if tools[1].Path != "/maison/.local/state/opencode/service.json" {
		t.Errorf("opencode : %s", tools[1].Path)
	}
}

func TestAgentsHonourEnvironment(t *testing.T) {
	tools := Agents("/maison", env(map[string]string{
		"CLAUDE_CONFIG_DIR": "/ailleurs/claude",
		"XDG_STATE_HOME":    "/etat",
	}))
	if tools[0].Path != "/ailleurs/claude" || tools[1].Path != "/etat/opencode/service.json" {
		t.Errorf("chemins : %s, %s", tools[0].Path, tools[1].Path)
	}
}

func TestCheckLines(t *testing.T) {
	home := t.TempDir()
	os.Mkdir(filepath.Join(home, ".claude"), 0o700)
	results := Check(Agents(home, env(nil)))

	if !results[0].Found || !strings.HasPrefix(results[0].Line(), "Claude Code : installé (") {
		t.Errorf("présent : %s", results[0].Line())
	}
	if results[1].Found || !strings.Contains(results[1].Line(), "introuvable") || !strings.Contains(results[1].Line(), "installer opencode") {
		t.Errorf("absent : %s", results[1].Line())
	}
}
