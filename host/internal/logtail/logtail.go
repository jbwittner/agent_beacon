// Package logtail garde les dernières lignes du journal de beacon-host en
// mémoire, pour le tableau de bord. Les logs ne portent aucun secret (jetons
// et mot de passe d'OpenCode ne sont jamais journalisés).
package logtail

import (
	"bytes"
	"sync"
)

// DefaultSize : lignes gardées par défaut.
const DefaultSize = 200

// Tail : io.Writer qui garde les `Size` dernières lignes écrites.
type Tail struct {
	Size int // zéro : DefaultSize

	mu      sync.Mutex
	lines   []string
	partial []byte // ligne pas encore terminée
}

// Write découpe en lignes ; log.Logger écrit une entrée par appel.
func (t *Tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	data := append(t.partial, p...)
	for {
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			break
		}
		t.lines = append(t.lines, string(data[:i]))
		data = data[i+1:]
	}
	t.partial = append([]byte(nil), data...)
	size := t.Size
	if size <= 0 {
		size = DefaultSize
	}
	if extra := len(t.lines) - size; extra > 0 {
		t.lines = append(t.lines[:0:0], t.lines[extra:]...)
	}
	return len(p), nil
}

// Lines rend une copie des lignes gardées, de la plus ancienne à la plus
// récente.
func (t *Tail) Lines() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]string{}, t.lines...)
}
