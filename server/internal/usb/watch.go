package usb

import (
	"context"
	"slices"
	"sync"
	"time"
)

// DefaultEvery : pas de relecture du registre par Watcher.
const DefaultEvery = 10 * time.Second

// Watcher relit la liste des ports série USB à intervalle régulier, sans
// jamais ouvrir un port, pour que la page de suivi montre ce qui est
// branché sans lancer ioreg à chaque rendu. Sûr entre goroutines.
type Watcher struct {
	Every    time.Duration          // zéro : DefaultEvery
	List     func() ([]Port, error) // nil : List (ioreg)
	OnChange func()                 // appelée quand la liste ou l'erreur change ; nil : rien

	mu    sync.Mutex
	ports []Port
	err   error
	at    time.Time // dernier relevé ; zéro : aucun encore
}

// Run relit la liste tout de suite puis à chaque pas, jusqu'à l'annulation
// de ctx.
func (w *Watcher) Run(ctx context.Context) {
	every := w.Every
	if every <= 0 {
		every = DefaultEvery
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		w.Refresh()
		select {
		case <-t.C:
		case <-ctx.Done():
			return
		}
	}
}

// Refresh relit la liste une fois.
func (w *Watcher) Refresh() {
	list := w.List
	if list == nil {
		list = List
	}
	ports, err := list()
	w.mu.Lock()
	changed := w.at.IsZero() || !slices.Equal(ports, w.ports) || errText(err) != errText(w.err)
	w.ports, w.err, w.at = ports, err, time.Now()
	w.mu.Unlock()
	if changed && w.OnChange != nil {
		w.OnChange()
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// Ports : dernière liste relevée, son erreur, et son heure (zéro : pas
// encore de relevé).
func (w *Watcher) Ports() ([]Port, error, time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.ports), w.err, w.at
}
