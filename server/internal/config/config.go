// Package config lit les réglages du serveur : valeurs par défaut, puis le
// fichier config.json du dossier de configuration (paths.ConfigDir), qui ne
// donne que les clés à changer :
//
//	{
//	  "logs": { "max_size_mb": 10 }
//	}
//
// Une clé inconnue ou une valeur invalide est refusée : un réglage mal écrit
// ne doit pas être ignoré sans le dire. Le fichier est lu au démarrage ;
// l'onglet Réglages de la page le modifie (edit.go : description des clés,
// lecture du formulaire, écriture d'un coup) et le serveur applique à chaud ce
// qui peut l'être. Toutes les clés sont décrites dans docs/configuration.md, et
// config.example.json (racine de server/) les donne toutes à leur valeur par
// défaut ; un test vérifie les deux.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

// FileName : nom du fichier, dans le dossier de configuration.
const FileName = "config.json"

// Config : réglages effectifs du serveur.
type Config struct {
	Logs     Logs     `json:"logs"`
	Requests Requests `json:"requests"`
	Web      Web      `json:"web"`
	Menubar  Menubar  `json:"menubar"`
	// Notifications : sortes de notifications produites (F20).
	Notifications Notifications `json:"notifications"`
	// Opencode : source opencode (service local d'opencode).
	Opencode Opencode `json:"opencode"`
	// Displays : liaisons USB avec les afficheurs.
	Displays Displays `json:"displays"`
	// Quotas : mesure des quotas Claude et Copilot.
	Quotas Quotas `json:"quotas"`
	// Context : taille de la fenêtre de contexte des modèles (contexte en %).
	Context Context `json:"context"`
}

// Logs : taille du journal du serveur. Au-delà de MaxSizeMB, le fichier
// courant devient agent-beacon.log.1 (les plus anciens décalés), et seuls
// Keep anciens fichiers sont gardés : le journal occupe au plus
// (Keep + 1) × MaxSizeMB Mo.
type Logs struct {
	MaxSizeMB int `json:"max_size_mb"`
	Keep      int `json:"keep"`
}

// Requests : cycle des demandes (permissions, questions). Au-delà de
// TimeoutS secondes sans décision, la demande est retirée et l'outil garde
// son dialogue normal : jamais d'autorisation. Le hook de Claude Code sera
// installé avec un délai plus long (étape 2), pour que ce soit toujours le
// serveur qui rende la main ; la borne haute garde cette marge sous les 600 s
// par défaut des hooks de Claude Code.
type Requests struct {
	TimeoutS int `json:"timeout_s"`
}

// Web : page de suivi, servie sur 127.0.0.1 seulement. Port 0 : page
// fermée. 7342 est le port de l'ancien tableau de bord (mêmes favoris).
type Web struct {
	Port int `json:"port"`
}

// Menubar : icône de barre des menus (macOS), programme beacon-menubar
// installé à côté du serveur et lancé par lui. Elle lit l'état sur la page
// de suivi : sans page (web.port = 0), pas d'icône.
type Menubar struct {
	Enabled bool `json:"enabled"`
}

// Notifications : sortes de notifications produites par le serveur pour
// les afficheurs. Une sorte désactivée n'apparaît plus dans la file (ni
// écran, ni son) ; les demandes restent ouvertes et décidables.
type Notifications struct {
	Permission bool `json:"permission"`
	Question   bool `json:"question"`
	Failed     bool `json:"failed"`
	Done       bool `json:"done"`
}

// Opencode : suivre le service local d'opencode (sessions CLI et Desktop,
// réponses aux permissions). Désactivée : la source n'est pas lancée, rien
// n'est lu (pas même service.json).
type Opencode struct {
	Enabled bool `json:"enabled"`
}

// Displays : liaisons USB avec les afficheurs. Désactivées : aucun port
// n'est ouvert, les liaisons sont fermées. Les fiches des écrans sont dans
// afficheurs.json (voir docs/serveur.md).
type Displays struct {
	Enabled bool `json:"enabled"`
}

// Quotas : mesure des quotas par fournisseur (intervalle entre deux mesures,
// désactivation) et âge au-delà duquel une mesure est montrée périmée.
// Un fournisseur désactivé ne fait aucune requête et ne lit aucun identifiant.
type Quotas struct {
	Claude   QuotaProvider `json:"claude"`
	Copilot  QuotaProvider `json:"copilot"`
	StaleMin int           `json:"stale_min"`
}

// QuotaProvider : réglages de mesure d'un fournisseur.
type QuotaProvider struct {
	Enabled     bool `json:"enabled"`
	IntervalMin int  `json:"interval_min"`
}

// Bornes des réglages.
const (
	MinLogSizeMB = 1
	MaxLogSizeMB = 100
	MinLogKeep   = 1
	MaxLogKeep   = 20
	MinTimeoutS  = 10
	MaxTimeoutS  = 540
	MinWebPort   = 1024
	MaxWebPort   = 65535

	// Quotas : au-delà de 15 min, une mesure saine risquerait de passer pour
	// périmée ; la borne basse de stale_min (20) reste au-dessus de 15 × 1,1.
	MinClaudeIntervalMin  = 5
	MaxIntervalMin        = 15
	MinCopilotIntervalMin = 1
	MinStaleMin           = 20
	MaxStaleMin           = 120
)

// Default : les réglages sans fichier.
func Default() Config {
	return Config{
		Logs:          Logs{MaxSizeMB: 5, Keep: 3},
		Requests:      Requests{TimeoutS: 300},
		Web:           Web{Port: 7342},
		Menubar:       Menubar{Enabled: true},
		Notifications: Notifications{Permission: true, Question: true, Failed: true, Done: true},
		Opencode:      Opencode{Enabled: true},
		Displays:      Displays{Enabled: true},
		Quotas:        Quotas{Claude: QuotaProvider{Enabled: true, IntervalMin: 10}, Copilot: QuotaProvider{Enabled: true, IntervalMin: 2}, StaleMin: 20},
		Context:       Context{Windows: ContextWindows{"claude-": 200000}},
	}
}

// Path : config.json dans `dir`.
func Path(dir string) string { return filepath.Join(dir, FileName) }

// Loaded : réglages lus, avec le fichier d'origine.
type Loaded struct {
	Config
	Path  string // fichier lu
	Found bool   // false : absent, valeurs par défaut
}

// Load part des valeurs par défaut et applique le fichier `path`. Absent, il
// ne change rien, sauf si `required` (chemin donné explicitement).
func Load(path string, required bool) (Loaded, error) {
	l := Loaded{Config: Default(), Path: path}
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist) && !required:
		return l, nil
	case err != nil:
		return l, fmt.Errorf("configuration : %w", err)
	}
	l.Found = true
	c, err := Parse(data)
	if err != nil {
		return l, fmt.Errorf("configuration %s : %w", path, err)
	}
	l.Config = c
	return l, nil
}

// Parse applique `data` (JSON) aux valeurs par défaut et valide le résultat.
func Parse(data []byte) (Config, error) {
	c := Default()
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return c, fmt.Errorf("JSON invalide : %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return c, errors.New("JSON invalide : contenu après l'objet")
	}
	return c, c.Validate()
}

// Validate vérifie chaque valeur.
func (c Config) Validate() error {
	if c.Logs.MaxSizeMB < MinLogSizeMB || c.Logs.MaxSizeMB > MaxLogSizeMB {
		return fmt.Errorf("logs.max_size_mb : %d hors de %d à %d", c.Logs.MaxSizeMB, MinLogSizeMB, MaxLogSizeMB)
	}
	if c.Logs.Keep < MinLogKeep || c.Logs.Keep > MaxLogKeep {
		return fmt.Errorf("logs.keep : %d hors de %d à %d", c.Logs.Keep, MinLogKeep, MaxLogKeep)
	}
	if c.Requests.TimeoutS < MinTimeoutS || c.Requests.TimeoutS > MaxTimeoutS {
		return fmt.Errorf("requests.timeout_s : %d hors de %d à %d", c.Requests.TimeoutS, MinTimeoutS, MaxTimeoutS)
	}
	if p := c.Web.Port; p != 0 && (p < MinWebPort || p > MaxWebPort) {
		return fmt.Errorf("web.port : %d hors de %d à %d (0 : page fermée)", p, MinWebPort, MaxWebPort)
	}
	if m := c.Quotas.Claude.IntervalMin; m < MinClaudeIntervalMin || m > MaxIntervalMin {
		return fmt.Errorf("quotas.claude.interval_min : %d hors de %d à %d", m, MinClaudeIntervalMin, MaxIntervalMin)
	}
	if m := c.Quotas.Copilot.IntervalMin; m < MinCopilotIntervalMin || m > MaxIntervalMin {
		return fmt.Errorf("quotas.copilot.interval_min : %d hors de %d à %d", m, MinCopilotIntervalMin, MaxIntervalMin)
	}
	if m := c.Quotas.StaleMin; m < MinStaleMin || m > MaxStaleMin {
		return fmt.Errorf("quotas.stale_min : %d hors de %d à %d", m, MinStaleMin, MaxStaleMin)
	}
	if err := c.Context.Windows.validate(); err != nil {
		return fmt.Errorf("context.windows : %w", err)
	}
	return nil
}

// Setting : une clé et sa valeur effective, en notation pointée.
type Setting struct {
	Key   string
	Value string
}

// Settings : toutes les clés et leur valeur effective, dans l'ordre du
// fichier. Toute clé ajoutée y apparaît seule (check, page de suivi).
func (c Config) Settings() []Setting {
	return settings(reflect.ValueOf(c), "")
}

func settings(v reflect.Value, prefix string) []Setting {
	var out []Setting
	t := v.Type()
	for i := range t.NumField() {
		name := prefix + strings.Split(t.Field(i).Tag.Get("json"), ",")[0]
		if f := v.Field(i); f.Kind() == reflect.Struct {
			out = append(out, settings(f, name+".")...)
		} else {
			out = append(out, Setting{Key: name, Value: fmt.Sprint(f.Interface())})
		}
	}
	return out
}
