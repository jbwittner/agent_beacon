// Package config lit les réglages de beacon-host : valeurs par défaut,
// fichier config.json, puis options de la ligne de commande, qui priment.
// Le fichier est lu au démarrage seulement : une modification demande de
// relancer beacon-host (./dev.sh restart pour le service).
//
// Le fichier est facultatif et peut ne donner que quelques clés :
//
//	{
//	  "interval": "15m",
//	  "providers": { "copilot": false },
//	  "notifications": { "done": false }
//	}
//
// Une clé inconnue ou une valeur invalide est refusée : un réglage mal écrit
// ne doit pas être ignoré sans le dire.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/api"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/copilot"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/link"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/poll"
)

// FileName : nom du fichier, dans DefaultDir.
const FileName = "config.json"

// DefaultUIAddr : adresse du tableau de bord, locale uniquement (l'API de
// test est sur 7341).
const DefaultUIAddr = "127.0.0.1:7342"

// MinInterval : l'endpoint des quotas Claude renvoie des 429 persistants
// quand on l'interroge trop souvent ; en dessous d'une minute, c'est assuré.
const MinInterval = time.Minute

// Config : réglages effectifs de beacon-host.
type Config struct {
	Port            string        // port série ; vide : détecté ; "-" : sortie standard
	UIAddr          string        // tableau de bord ; vide : fermé
	TestAPIAddr     string        // API de test (ouverte par -test-api seulement)
	Interval        time.Duration // mesures Claude
	CopilotInterval time.Duration // mesures Copilot
	MaxAge          time.Duration // au-delà, une mesure n'est plus envoyée
	Heartbeat       time.Duration // intervalle maximal entre deux émissions
	Verbose         bool

	Providers     Providers
	Notifications Notifications
	Agents        Agents

	// Path : fichier lu ; Found : s'il existait.
	Path  string
	Found bool

	sources map[string]Source
}

// Providers : fournisseurs mesurés. Désactivé : aucune requête chez lui, et
// le Beacon le retire de la rotation (statut "disabled").
type Providers struct {
	Claude  bool
	Copilot bool
}

// Notifications : sortes de notifications transmises au Beacon.
type Notifications struct {
	Permission bool
	Question   bool
	Failed     bool
	Done       bool
}

// Agents : outils suivis pour les agents en cours et leurs notifications.
type Agents struct {
	ClaudeCode bool
	OpenCode   bool
}

// Source : d'où vient la valeur d'un réglage.
type Source string

const (
	FromDefault Source = "défaut"
	FromFile    Source = "config.json"
	FromFlag    Source = "option"
)

// Default : les réglages sans fichier ni option.
func Default() Config {
	return Config{
		UIAddr:          DefaultUIAddr,
		TestAPIAddr:     api.DefaultAddr,
		Interval:        poll.DefaultInterval,
		CopilotInterval: copilot.DefaultInterval,
		MaxAge:          24 * time.Hour,
		Heartbeat:       link.Defaults.Heartbeat,
		Providers:       Providers{Claude: true, Copilot: true},
		Notifications:   Notifications{Permission: true, Question: true, Failed: true, Done: true},
		Agents:          Agents{ClaudeCode: true, OpenCode: true},
	}
}

// DefaultPath : config.json dans le dossier de configuration de
// l'utilisateur (macOS : ~/Library/Application Support/agent-beacon, celui
// du service).
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("dossier de configuration introuvable : %w", err)
	}
	return filepath.Join(dir, "agent-beacon", FileName), nil
}

// Load part des valeurs par défaut et applique le fichier `path`. Absent, il
// ne change rien, sauf si `required` (chemin donné explicitement).
func Load(path string, required bool) (Config, error) {
	c := Default()
	c.Path = path
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist) && !required:
		return c, nil
	case err != nil:
		return c, fmt.Errorf("configuration : %w", err)
	}
	c.Found = true
	if err := c.apply(data); err != nil {
		return c, fmt.Errorf("configuration %s : %w", path, err)
	}
	return c, nil
}

// file : forme du fichier ; une clé absente reste nil.
type file struct {
	Port            *string   `json:"port"`
	UIAddr          *string   `json:"ui_addr"`
	TestAPIAddr     *string   `json:"test_api_addr"`
	Interval        *duration `json:"interval"`
	CopilotInterval *duration `json:"copilot_interval"`
	MaxAge          *duration `json:"max_age"`
	Heartbeat       *duration `json:"heartbeat"`
	Verbose         *bool     `json:"verbose"`
	Providers       *struct {
		Claude  *bool `json:"claude"`
		Copilot *bool `json:"copilot"`
	} `json:"providers"`
	Notifications *struct {
		Permission *bool `json:"permission"`
		Question   *bool `json:"question"`
		Failed     *bool `json:"failed"`
		Done       *bool `json:"done"`
	} `json:"notifications"`
	Agents *struct {
		ClaudeCode *bool `json:"claude_code"`
		OpenCode   *bool `json:"opencode"`
	} `json:"agents"`
}

// duration : durée écrite comme une option, « 10m », « 1h30m ».
type duration time.Duration

func (d *duration) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return fmt.Errorf("durée attendue entre guillemets, comme \"10m\" : %s", data)
	}
	value, err := time.ParseDuration(text)
	if err != nil {
		return fmt.Errorf("durée %q invalide (exemples : \"90s\", \"10m\", \"24h\")", text)
	}
	*d = duration(value)
	return nil
}

func (c *Config) apply(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var f file
	if err := decoder.Decode(&f); err != nil {
		return err
	}
	if decoder.More() {
		return errors.New("contenu après l'objet JSON")
	}
	setString(c, "port", &c.Port, f.Port)
	setString(c, "ui_addr", &c.UIAddr, f.UIAddr)
	setString(c, "test_api_addr", &c.TestAPIAddr, f.TestAPIAddr)
	setDuration(c, "interval", &c.Interval, f.Interval)
	setDuration(c, "copilot_interval", &c.CopilotInterval, f.CopilotInterval)
	setDuration(c, "max_age", &c.MaxAge, f.MaxAge)
	setDuration(c, "heartbeat", &c.Heartbeat, f.Heartbeat)
	setBool(c, "verbose", &c.Verbose, f.Verbose)
	if p := f.Providers; p != nil {
		setBool(c, "providers.claude", &c.Providers.Claude, p.Claude)
		setBool(c, "providers.copilot", &c.Providers.Copilot, p.Copilot)
	}
	if n := f.Notifications; n != nil {
		setBool(c, "notifications.permission", &c.Notifications.Permission, n.Permission)
		setBool(c, "notifications.question", &c.Notifications.Question, n.Question)
		setBool(c, "notifications.failed", &c.Notifications.Failed, n.Failed)
		setBool(c, "notifications.done", &c.Notifications.Done, n.Done)
	}
	if a := f.Agents; a != nil {
		setBool(c, "agents.claude_code", &c.Agents.ClaudeCode, a.ClaudeCode)
		setBool(c, "agents.opencode", &c.Agents.OpenCode, a.OpenCode)
	}
	return nil
}

func setString(c *Config, key string, dst *string, v *string) {
	if v != nil {
		*dst = *v
		c.setSource(key, FromFile)
	}
}

func setDuration(c *Config, key string, dst *time.Duration, v *duration) {
	if v != nil {
		*dst = time.Duration(*v)
		c.setSource(key, FromFile)
	}
}

func setBool(c *Config, key string, dst *bool, v *bool) {
	if v != nil {
		*dst = *v
		c.setSource(key, FromFile)
	}
}

func (c *Config) setSource(key string, source Source) {
	if c.sources == nil {
		c.sources = map[string]Source{}
	}
	c.sources[key] = source
}

// FromFlag note qu'une option de la ligne de commande a donné `key` (nom de
// l'option sans tiret, « max-age » pour max_age).
func (c *Config) FromFlag(option string) {
	c.setSource(keyOfFlag(option), FromFlag)
}

// keyOfFlag : clé du fichier qui correspond à une option.
func keyOfFlag(option string) string {
	if option == "v" {
		return "verbose"
	}
	key := []byte(option)
	for i, b := range key {
		if b == '-' {
			key[i] = '_'
		}
	}
	return string(key)
}

// Source : d'où vient la valeur de `key`.
func (c Config) Source(key string) Source {
	if s, ok := c.sources[key]; ok {
		return s
	}
	return FromDefault
}

// Validate refuse les réglages incohérents. `testAPI` : quotas d'essai, sans
// mesure réelle (les intervalles n'y comptent pas face à max_age).
func (c Config) Validate(testAPI bool) error {
	if c.Heartbeat <= 0 || c.Heartbeat >= 30*time.Second {
		return fmt.Errorf("%s %s : doit être entre 0 et 30 s (délai de perte du Beacon)", c.name("heartbeat"), c.Heartbeat)
	}
	if c.MaxAge <= 0 {
		return fmt.Errorf("%s %s : doit être positif", c.name("max_age"), c.MaxAge)
	}
	if !c.Providers.Claude && !c.Providers.Copilot {
		return errors.New("providers : au moins un fournisseur doit rester actif (Claude ou Copilot)")
	}
	intervals := []struct {
		key     string
		value   time.Duration
		enabled bool
	}{
		{"interval", c.Interval, c.Providers.Claude},
		{"copilot_interval", c.CopilotInterval, c.Providers.Copilot},
	}
	for _, i := range intervals {
		if i.value < MinInterval {
			return fmt.Errorf("%s %s : au moins %s", c.name(i.key), i.value, MinInterval)
		}
		if i.enabled && !testAPI && c.MaxAge <= i.value {
			return fmt.Errorf("%s %s : doit dépasser %s %s, sinon chaque mesure serait envoyée comme périmée",
				c.name("max_age"), c.MaxAge, c.name(i.key), i.value)
		}
	}
	if testAPI {
		if err := checkLoopback(c.name("test_api_addr"), c.TestAPIAddr); err != nil {
			return err
		}
	}
	if c.UIAddr != "" {
		if err := checkLoopback(c.name("ui_addr"), c.UIAddr); err != nil {
			return err
		}
	}
	return nil
}

// name : le réglage tel que l'utilisateur l'a écrit, pour les erreurs.
func (c Config) name(key string) string {
	switch c.Source(key) {
	case FromFlag:
		if key == "verbose" {
			return "-v"
		}
		option := []byte(key)
		for i, b := range option {
			if b == '_' {
				option[i] = '-'
			}
		}
		return "-" + string(option)
	case FromFile:
		return key + " (" + FileName + ")"
	}
	return key
}

// checkLoopback refuse une adresse d'écoute hors de la boucle locale.
func checkLoopback(name, address string) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("%s %q : %w", name, address, err)
	}
	if !api.IsLoopback(host) {
		return fmt.Errorf("%s %q : boucle locale uniquement (127.0.0.1, ::1, localhost)", name, address)
	}
	return nil
}

// Setting : un réglage effectif, pour l'afficher.
type Setting struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Source Source `json:"source"`
}

// Settings : tous les réglages, dans l'ordre du fichier.
func (c Config) Settings() []Setting {
	text := func(s, empty string) string {
		if s == "" {
			return empty
		}
		return s
	}
	values := []struct{ key, value string }{
		{"port", text(c.Port, "détecté")},
		{"ui_addr", text(c.UIAddr, "fermé")},
		{"test_api_addr", c.TestAPIAddr},
		{"interval", formatDuration(c.Interval)},
		{"copilot_interval", formatDuration(c.CopilotInterval)},
		{"max_age", formatDuration(c.MaxAge)},
		{"heartbeat", formatDuration(c.Heartbeat)},
		{"verbose", onOff(c.Verbose)},
		{"providers.claude", onOff(c.Providers.Claude)},
		{"providers.copilot", onOff(c.Providers.Copilot)},
		{"notifications.permission", onOff(c.Notifications.Permission)},
		{"notifications.question", onOff(c.Notifications.Question)},
		{"notifications.failed", onOff(c.Notifications.Failed)},
		{"notifications.done", onOff(c.Notifications.Done)},
		{"agents.claude_code", onOff(c.Agents.ClaudeCode)},
		{"agents.opencode", onOff(c.Agents.OpenCode)},
	}
	settings := make([]Setting, len(values))
	for i, v := range values {
		settings[i] = Setting{Key: v.key, Value: v.value, Source: c.Source(v.key)}
	}
	return settings
}

func onOff(b bool) string {
	return strconv.FormatBool(b)
}

// formatDuration : « 10m », « 24h », « 1h30m » plutôt que « 10m0s ».
func formatDuration(d time.Duration) string {
	text := d.String()
	for _, suffix := range []string{"m0s", "h0m"} {
		if len(text) > len(suffix) && text[len(text)-len(suffix):] == suffix {
			text = text[:len(text)-len(suffix)+1]
		}
	}
	return text
}
