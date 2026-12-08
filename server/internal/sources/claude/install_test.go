package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Un settings.json comme celui de l'auteur : d'autres réglages avant et
// après les hooks, et le hook de rtk sur PreToolUse.
const settingsRTK = `{
  "theme": "dark",
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "rtk hook claude"
          }
        ]
      }
    ]
  },
  "statusLine": {
    "type": "command",
    "command": "~/.claude/statusline.sh",
    "padding": "<a & b>"
  }
}
`

const hookPath = "/Users/x/Library/Application Support/agent-beacon/beacon-hook"

func newHooks(t *testing.T, content string) *Hooks {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if content != "" {
		if err := os.WriteFile(path, []byte(content), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	return &Hooks{Settings: path, Hook: hookPath, Timeout: 5 * time.Minute, BackupDir: filepath.Join(dir, "sauvegardes")}
}

func readSettings(t *testing.T, h *Hooks) (string, map[string]any) {
	t.Helper()
	data, err := os.ReadFile(h.Settings)
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("settings.json n'est plus du JSON : %v\n%s", err, data)
	}
	return string(data), v
}

func backups(t *testing.T, h *Hooks) []string {
	t.Helper()
	b, _ := filepath.Glob(filepath.Join(h.BackupDir, "settings-*.json"))
	return b
}

func status(t *testing.T, h *Hooks) HooksStatus {
	t.Helper()
	st, err := h.Status()
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestInstallKeepsOthers(t *testing.T) {
	h := newHooks(t, settingsRTK)
	if st := status(t, h); st.State != HooksAbsent {
		t.Fatalf("avant : %+v", st)
	}
	changed, err := h.Install()
	if err != nil || !changed {
		t.Fatalf("install : %v %v", changed, err)
	}
	text, v := readSettings(t, h)
	// Ordre des clés gardé : theme, hooks, statusLine.
	if i, j, k := strings.Index(text, `"theme"`), strings.Index(text, `"hooks"`), strings.Index(text, `"statusLine"`); !(i < j && j < k) {
		t.Errorf("ordre des clés changé :\n%s", text)
	}
	hooks := v["hooks"].(map[string]any)
	if len(hooks) != len(Events) {
		t.Errorf("%d événements", len(hooks))
	}
	pre := hooks["PreToolUse"].([]any)
	if len(pre) != 2 {
		t.Fatalf("PreToolUse : %v", pre)
	}
	rtk := pre[0].(map[string]any)
	if rtk["matcher"] != "Bash" || rtk["hooks"].([]any)[0].(map[string]any)["command"] != "rtk hook claude" {
		t.Errorf("rtk touché : %v", rtk)
	}
	if st := status(t, h); st.State != HooksInstalled {
		t.Errorf("après : %+v", st)
	}
	if b := backups(t, h); len(b) != 1 {
		t.Errorf("sauvegardes : %v", b)
	} else if data, _ := os.ReadFile(b[0]); string(data) != settingsRTK {
		t.Error("la sauvegarde n'est pas l'ancien fichier")
	}
	if st, _ := os.Stat(h.Settings); st.Mode().Perm() != 0o640 {
		t.Errorf("droits %v", st.Mode().Perm())
	}
}

// Installer deux fois : aucun doublon, aucune écriture.
func TestInstallTwice(t *testing.T) {
	h := newHooks(t, settingsRTK)
	h.Install()
	first, _ := readSettings(t, h)
	changed, err := h.Install()
	if err != nil || changed {
		t.Fatalf("seconde installation : écrite %v, %v", changed, err)
	}
	second, _ := readSettings(t, h)
	if first != second {
		t.Error("fichier changé")
	}
	if b := backups(t, h); len(b) != 1 {
		t.Errorf("sauvegardes : %d", len(b))
	}
	if n := strings.Count(second, HookName); n != len(Events) {
		t.Errorf("%d entrées beacon-hook, attendu %d", n, len(Events))
	}
}

// Autre chemin (build de dev puis service) ou autre délai : remplacé, pas
// ajouté.
func TestInstallReplaces(t *testing.T) {
	h := newHooks(t, settingsRTK)
	h.Hook = "/Users/x/agent_beacon/.build/beacon-hook"
	h.Install()
	h.Hook, h.Timeout = hookPath, 2*time.Minute
	if st := status(t, h); st.State != HooksOutdated || len(st.Commands) != 1 || !strings.Contains(st.Commands[0], ".build") {
		t.Errorf("état : %+v", st)
	}
	if changed, _ := h.Install(); !changed {
		t.Fatal("pas réécrit")
	}
	text, v := readSettings(t, h)
	if strings.Contains(text, ".build") || strings.Count(text, HookName) != len(Events) {
		t.Errorf("ancien chemin gardé ou doublon :\n%s", text)
	}
	perm := v["hooks"].(map[string]any)["PermissionRequest"].([]any)[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)
	if perm["timeout"] != float64(180) {
		t.Errorf("délai %v", perm["timeout"])
	}
	if st := status(t, h); st.State != HooksInstalled {
		t.Errorf("état : %+v", st)
	}
}

// Retrait : on retrouve exactement le fichier d'origine (à la mise en forme
// près, ici identique).
func TestUninstall(t *testing.T) {
	h := newHooks(t, settingsRTK)
	h.Install()
	changed, err := h.Uninstall()
	if err != nil || !changed {
		t.Fatalf("retrait : %v %v", changed, err)
	}
	text, _ := readSettings(t, h)
	if text != settingsRTK {
		t.Errorf("après retrait :\n%s\nattendu :\n%s", text, settingsRTK)
	}
	if changed, _ := h.Uninstall(); changed {
		t.Error("second retrait : réécrit")
	}
}

// Notre entrée partage un groupe avec celle d'un autre : seule la nôtre part.
func TestUninstallSharedGroup(t *testing.T) {
	h := newHooks(t, `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"say fini"},{"type":"command","command":"'/a/beacon-hook'","async":true}]}]}}`)
	if st := status(t, h); st.State != HooksOutdated {
		t.Errorf("état : %+v", st)
	}
	h.Uninstall()
	_, v := readSettings(t, h)
	want := map[string]any{"hooks": map[string]any{"Stop": []any{map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "say fini"}}}}}}
	if !reflect.DeepEqual(v, want) {
		t.Errorf("%v", v)
	}
}

// Seuls nos hooks : retirés, le bloc « hooks » disparaît.
func TestUninstallOnlyOurs(t *testing.T) {
	h := newHooks(t, `{"model":"opus"}`)
	h.Install()
	h.Uninstall()
	if text, _ := readSettings(t, h); text != "{\n  \"model\": \"opus\"\n}\n" {
		t.Errorf("%q", text)
	}
}

func TestInstallNoFile(t *testing.T) {
	h := newHooks(t, "")
	if st := status(t, h); st.State != HooksAbsent {
		t.Errorf("état : %+v", st)
	}
	if changed, err := h.Install(); err != nil || !changed {
		t.Fatalf("install : %v %v", changed, err)
	}
	if b := backups(t, h); len(b) != 0 {
		t.Errorf("sauvegarde d'un fichier absent : %v", b)
	}
	if status(t, h).State != HooksInstalled {
		t.Error("pas installés")
	}
	if changed, _ := h.Uninstall(); !changed {
		t.Error("pas retirés")
	}
	if text, _ := readSettings(t, h); text != "{}\n" {
		t.Errorf("%q", text)
	}
}

// Fichier illisible ou d'une forme inattendue : rien n'est écrit.
func TestInstallRefusesBadFile(t *testing.T) {
	for _, content := range []string{`{"hooks": [}`, `[1, 2]`, `{"hooks": []}`, `{"hooks": {"Stop": {}}}`} {
		h := newHooks(t, content)
		if _, err := h.Install(); err == nil {
			t.Errorf("%s : pas d'erreur", content)
		}
		if data, _ := os.ReadFile(h.Settings); string(data) != content {
			t.Errorf("%s : fichier modifié", content)
		}
		if b := backups(t, h); len(b) != 0 {
			t.Errorf("%s : sauvegarde", content)
		}
	}
}

// settings.json lien vers un dépôt de configuration : le lien reste, sa
// cible est réécrite.
func TestInstallSymlink(t *testing.T) {
	h := newHooks(t, "")
	real := filepath.Join(t.TempDir(), "dotfiles-settings.json")
	os.WriteFile(real, []byte(settingsRTK), 0o600)
	os.Symlink(real, h.Settings)
	if _, err := h.Install(); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Lstat(h.Settings); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatal("le lien a été remplacé")
	}
	if data, _ := os.ReadFile(real); !strings.Contains(string(data), HookName) {
		t.Error("cible non réécrite")
	}
}

func TestBackupsPruned(t *testing.T) {
	h := newHooks(t, settingsRTK)
	tick := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	h.Now = func() time.Time { tick = tick.Add(time.Second); return tick }
	for i := range KeepBackups + 3 {
		h.Timeout = time.Duration(i+1) * time.Second // un changement à chaque fois (sous le plafond)
		if _, err := h.Install(); err != nil {
			t.Fatal(err)
		}
	}
	if b := backups(t, h); len(b) != KeepBackups {
		t.Errorf("%d sauvegardes", len(b))
	}
}

// Le bloc affiché par Settings (essai dans un projet) et celui que pose
// Install sont les mêmes.
func TestInstallMatchesSettings(t *testing.T) {
	h := newHooks(t, "")
	h.Install()
	_, v := readSettings(t, h)
	want, _ := json.Marshal(Settings(hookPath, 5*time.Minute))
	var w map[string]any
	json.Unmarshal(want, &w)
	if !reflect.DeepEqual(v, w) {
		t.Errorf("install :\n%v\nSettings :\n%v", v, w)
	}
}

func TestOurs(t *testing.T) {
	for cmd, want := range map[string]bool{
		"'/Users/x/Library/Application Support/agent-beacon/beacon-hook'": true,
		"/opt/beacon-hook":       true,
		`"/a b/beacon-hook" --x`: true,
		"rtk hook claude":        false,
		"beacon-hook-autre":      false,
		"/bin/echo beacon-hook":  false,
		"":                       false,
	} {
		if got := ours(cmd); got != want {
			t.Errorf("ours(%q) = %v", cmd, got)
		}
	}
}
