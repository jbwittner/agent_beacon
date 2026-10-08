package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMissingFileGivesDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	c, err := Load(path, false)
	if err != nil || c.Found || c.Interval != 10*time.Minute || !c.Providers.Copilot || !c.Notifications.Done {
		t.Fatalf("défauts : %+v, %v", c, err)
	}
	if err := c.Validate(false); err != nil {
		t.Errorf("défauts refusés : %v", err)
	}
	if _, err := Load(path, true); err == nil {
		t.Error("fichier demandé explicitement mais absent : accepté")
	}
}

func TestFileOverridesSomeKeys(t *testing.T) {
	c, err := Load(write(t, `{
		"interval": "15m",
		"ui_addr": "",
		"providers": {"copilot": false},
		"notifications": {"done": false},
		"agents": {"opencode": false}
	}`), false)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Found || c.Interval != 15*time.Minute || c.UIAddr != "" || c.Providers.Copilot || !c.Providers.Claude ||
		c.Notifications.Done || !c.Notifications.Permission || c.Agents.OpenCode || !c.Agents.ClaudeCode {
		t.Errorf("réglages : %+v", c)
	}
	if c.Source("interval") != FromFile || c.Source("copilot_interval") != FromDefault || c.Source("providers.copilot") != FromFile {
		t.Errorf("sources : %v", c.sources)
	}
	c.FromFlag("max-age")
	if c.Source("max_age") != FromFlag {
		t.Errorf("option : %v", c.sources)
	}
}

func TestBadFilesAreRefused(t *testing.T) {
	for content, want := range map[string]string{
		`{"intervale": "15m"}`:            "intervale",
		`{"interval": 600}`:               "durée attendue",
		`{"interval": "dix minutes"}`:     "invalide",
		`{"providers": {"gemini": true}}`: "gemini",
		`{} {}`:                           "après l'objet",
		`[`:                               "EOF",
	} {
		if _, err := Load(write(t, content), false); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s : %v, attendu %q", content, err, want)
		}
	}
}

func TestValidateNamesWhereTheValueCameFrom(t *testing.T) {
	c, _ := Load(write(t, `{"interval": "30s"}`), false)
	if err := c.Validate(false); err == nil || !strings.Contains(err.Error(), "interval (config.json) 30s") {
		t.Errorf("fichier : %v", err)
	}
	c = Default()
	c.MaxAge = 5 * time.Minute
	c.FromFlag("max-age")
	if err := c.Validate(false); err == nil || !strings.Contains(err.Error(), "-max-age 5m0s : doit dépasser interval 10m0s") {
		t.Errorf("option : %v", err)
	}
	// Claude désactivé : son intervalle ne compte plus face à max_age.
	c.Providers.Claude = false
	c.CopilotInterval = 2 * time.Minute
	if err := c.Validate(false); err != nil {
		t.Errorf("Claude désactivé : %v", err)
	}
	c.Providers.Copilot = false
	if err := c.Validate(false); err == nil || !strings.Contains(err.Error(), "au moins un fournisseur") {
		t.Errorf("aucun fournisseur : %v", err)
	}
	c = Default()
	c.UIAddr = "0.0.0.0:7342"
	if err := c.Validate(false); err == nil || !strings.Contains(err.Error(), "boucle locale") {
		t.Errorf("adresse : %v", err)
	}
}

func TestSettingsShowValuesAndSources(t *testing.T) {
	c, _ := Load(write(t, `{"max_age": "36h", "port": "-"}`), false)
	got := map[string]Setting{}
	for _, s := range c.Settings() {
		got[s.Key] = s
	}
	for key, want := range map[string]Setting{
		"max_age":           {"max_age", "36h", FromFile},
		"interval":          {"interval", "10m", FromDefault},
		"heartbeat":         {"heartbeat", "10s", FromDefault},
		"port":              {"port", "-", FromFile},
		"ui_addr":           {"ui_addr", "127.0.0.1:7342", FromDefault},
		"providers.copilot": {"providers.copilot", "true", FromDefault},
	} {
		if got[key] != want {
			t.Errorf("%s : %+v, attendu %+v", key, got[key], want)
		}
	}
	if formatDuration(90*time.Minute) != "1h30m" {
		t.Errorf("1h30 : %s", formatDuration(90*time.Minute))
	}
}

// L'exemple de la documentation donne toutes les clés, aux valeurs par défaut.
func TestExampleHasEveryKeyAtItsDefault(t *testing.T) {
	c, err := Load("../../config.example.json", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range c.Settings() {
		if s.Source != FromFile {
			t.Errorf("%s absent de l'exemple", s.Key)
		}
	}
	want := Default()
	want.Path, want.Found, want.sources = c.Path, true, c.sources
	if !reflect.DeepEqual(c, want) {
		t.Errorf("exemple %+v\ndéfauts %+v", c, want)
	}
}
