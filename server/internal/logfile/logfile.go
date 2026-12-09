// Package logfile écrit le journal du serveur dans un fichier plafonné : au
// moment où une écriture ferait dépasser la taille maximale, le fichier
// courant devient <nom>.1, l'ancien .1 devient .2, et ainsi de suite ; au-delà
// de `keep` anciens fichiers, le plus vieux est supprimé. Le journal occupe
// donc au plus (keep + 1) × taille maximale.
//
// Le serveur écrit lui-même son journal : la sortie d'erreur que launchd
// redirige ne reçoit plus que ce qui échappe au journal (un plantage).
package logfile

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Writer : fichier de journal plafonné, sûr entre goroutines.
type Writer struct {
	mu   sync.Mutex
	path string
	max  int64
	keep int
	f    *os.File
	size int64
}

// Open ouvre (en ajout) ou crée `path` et son dossier. `maxBytes` : taille
// au-delà de laquelle le fichier tourne ; `keep` : anciens fichiers gardés.
func Open(path string, maxBytes int64, keep int) (*Writer, error) {
	if maxBytes <= 0 || keep < 1 {
		return nil, fmt.Errorf("journal %s : taille %d ou nombre de fichiers %d invalide", path, maxBytes, keep)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("journal %s : %w", path, err)
	}
	w := &Writer{path: path, max: maxBytes, keep: keep}
	if err := w.open(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *Writer) open() error {
	f, err := os.OpenFile(w.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("journal %s : %w", w.path, err)
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return fmt.Errorf("journal %s : %w", w.path, err)
	}
	w.f, w.size = f, info.Size()
	return nil
}

// Write ajoute `p`, après rotation si `p` ferait dépasser la taille maximale
// d'un fichier non vide (une écriture plus grande que le plafond n'est pas
// coupée : elle occupe seule un fichier).
func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return 0, os.ErrClosed
	}
	if w.size > 0 && w.size+int64(len(p)) > w.max {
		if err := w.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := w.f.Write(p)
	w.size += int64(n)
	return n, err
}

// rotate : .keep supprimé, .i → .i+1, courant → .1, nouveau fichier vide.
func (w *Writer) rotate() error {
	w.f.Close()
	w.f = nil
	os.Remove(w.name(w.keep))
	for i := w.keep - 1; i >= 1; i-- {
		os.Rename(w.name(i), w.name(i+1)) // absent : rien à décaler
	}
	if err := os.Rename(w.path, w.name(1)); err != nil {
		return fmt.Errorf("journal %s : rotation : %w", w.path, err)
	}
	return w.open()
}

func (w *Writer) name(i int) string { return fmt.Sprintf("%s.%d", w.path, i) }

// SetLimits change le plafond et le nombre d'anciens fichiers en marche
// (configuration modifiée depuis la page). Le fichier courant tourne à la
// prochaine écriture s'il dépasse déjà le nouveau plafond ; quand keep
// baisse, les anciens fichiers en trop sont supprimés tout de suite.
func (w *Writer) SetLimits(maxBytes int64, keep int) error {
	if maxBytes <= 0 || keep < 1 {
		return fmt.Errorf("journal %s : taille %d ou nombre de fichiers %d invalide", w.path, maxBytes, keep)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for i := keep + 1; i <= max(w.keep, keep); i++ {
		os.Remove(w.name(i))
	}
	w.max, w.keep = maxBytes, keep
	return nil
}

// Close ferme le fichier ; les écritures suivantes échouent.
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}
