// Package config lit les réglages du serveur : valeurs par défaut, puis le
// fichier config.json du dossier de configuration (paths.ConfigDir), qui ne
// donne que les clés à changer :
//
//	{
//	  "logs": { "max_size_mb": 10 }
//	}
//
// Une clé inconnue ou une valeur invalide est refusée : un réglage mal écrit
// ne doit pas être ignoré sans le dire. Le fichier est lu au démarrage ; une
// modification demande de relancer le serveur (./dev.sh restart pour le
// service). Toutes les clés sont décrites dans docs/configuration.md, et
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
)

// FileName : nom du fichier, dans le dossier de configuration.
const FileName = "config.json"

// Config : réglages effectifs du serveur.
type Config struct {
	Logs Logs `json:"logs"`
}

// Logs : taille du journal du serveur. Au-delà de MaxSizeMB, le fichier
// courant devient agent-beacon.log.1 (les plus anciens décalés), et seuls
// Keep anciens fichiers sont gardés : le journal occupe au plus
// (Keep + 1) × MaxSizeMB Mo.
type Logs struct {
	MaxSizeMB int `json:"max_size_mb"`
	Keep      int `json:"keep"`
}

// Bornes des réglages.
const (
	MinLogSizeMB = 1
	MaxLogSizeMB = 100
	MinLogKeep   = 1
	MaxLogKeep   = 20
)

// Default : les réglages sans fichier.
func Default() Config {
	return Config{
		Logs: Logs{MaxSizeMB: 5, Keep: 3},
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
	return nil
}
