package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Context : taille de la fenêtre de contexte des modèles, pour le
// pourcentage de contexte montré par la page et les afficheurs.
type Context struct {
	Windows ContextWindows `json:"windows"`
}

// ContextWindows : tokens de contexte par préfixe de nom de modèle
// (« claude- » : 200 000). Le plus long préfixe qui commence le nom du
// modèle l'emporte ; la taille donnée par l'outil (opencode) passe avant.
// Sans taille connue, pas de pourcentage.
type ContextWindows map[string]int

// Bornes de la table de contexte.
const (
	MaxContextWindows = 32
	MaxContextPrefix  = 64
	MaxContextTokens  = 10_000_000
)

// String : « claude- = 200000, gpt- = 128000 », triée par préfixe (valeur
// d'une clé dans Settings, comparée par Changed et Encode).
func (w ContextWindows) String() string {
	parts := make([]string, 0, len(w))
	for _, p := range slices.Sorted(maps.Keys(w)) {
		parts = append(parts, p+" = "+strconv.Itoa(w[p]))
	}
	return strings.Join(parts, ", ")
}

// Lines : une entrée « préfixe = tokens » par ligne (champ du formulaire).
func (w ContextWindows) Lines() string {
	var b strings.Builder
	for _, p := range slices.Sorted(maps.Keys(w)) {
		fmt.Fprintf(&b, "%s = %d\n", p, w[p])
	}
	return b.String()
}

// ParseContextWindows lit le champ du formulaire : une entrée
// « préfixe = tokens » par ligne, lignes vides ignorées. La table est
// validée.
func ParseContextWindows(text string) (ContextWindows, error) {
	w := ContextWindows{}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		prefix, value, ok := strings.Cut(line, "=")
		prefix, value = strings.TrimSpace(prefix), strings.TrimSpace(value)
		if !ok {
			return nil, fmt.Errorf("ligne %d : « préfixe = tokens » attendu, pas %q", i+1, line)
		}
		n, err := strconv.Atoi(value)
		if err != nil {
			return nil, fmt.Errorf("ligne %d : nombre de tokens attendu, pas %q", i+1, value)
		}
		if _, dup := w[prefix]; dup {
			return nil, fmt.Errorf("ligne %d : préfixe %q en double", i+1, prefix)
		}
		w[prefix] = n
	}
	return w, w.validate()
}

func (w ContextWindows) validate() error {
	if len(w) > MaxContextWindows {
		return fmt.Errorf("%d entrées, au plus %d", len(w), MaxContextWindows)
	}
	for _, p := range slices.Sorted(maps.Keys(w)) {
		if err := validPrefix(p); err != nil {
			return err
		}
		if n := w[p]; n < 1 || n > MaxContextTokens {
			return fmt.Errorf("%q : %d tokens hors de 1 à %d", p, n, MaxContextTokens)
		}
	}
	return nil
}

// validPrefix : non vide, au plus MaxContextPrefix caractères, sans espace,
// caractère de contrôle, « = » ni « , » (séparateurs du formulaire et de
// String).
func validPrefix(p string) error {
	switch {
	case p == "":
		return errors.New("préfixe vide")
	case !utf8.ValidString(p):
		return fmt.Errorf("préfixe %q : UTF-8 invalide", p)
	case utf8.RuneCountInString(p) > MaxContextPrefix:
		return fmt.Errorf("préfixe %.20q… : plus de %d caractères", p, MaxContextPrefix)
	case strings.ContainsAny(p, "=,"):
		return fmt.Errorf("préfixe %q : « = » et « , » interdits", p)
	case strings.ContainsFunc(p, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }):
		return fmt.Errorf("préfixe %q : espace ou caractère de contrôle interdit", p)
	}
	return nil
}

// UnmarshalJSON remplace toute la table (le décodage par défaut ajouterait
// les entrées du fichier à celles des valeurs par défaut) ; null : table
// vide. Un préfixe en double est refusé (encoding/json garderait le
// dernier sans rien dire).
func (w *ContextWindows) UnmarshalJSON(data []byte) error {
	var m map[string]int
	if err := json.Unmarshal(data, &m); err != nil {
		return err
	}
	if m == nil {
		*w = ContextWindows{}
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.Token() // {
	seen := map[string]bool{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		key, _ := tok.(string)
		if seen[key] {
			return fmt.Errorf("context.windows : préfixe %q en double", key)
		}
		seen[key] = true
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return err
		}
	}
	*w = m
	return nil
}
