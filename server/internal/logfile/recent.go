package logfile

import (
	"bytes"
	"sync"
)

// DefaultRecent : lignes gardées par Recent sans autre précision.
const DefaultRecent = 300

// Recent garde en mémoire les dernières lignes écrites dans le journal, pour
// l'onglet Journal de la page de suivi. Il se place à côté du fichier dans un
// io.MultiWriter : il ne relit jamais le fichier. Une ligne plus longue que
// MaxLine est coupée. Sûr entre goroutines.
type Recent struct {
	mu    sync.Mutex
	max   int
	lines []string // la plus ancienne d'abord
	start int      // début du tampon circulaire, une fois plein
	part  []byte   // ligne commencée, pas encore terminée par \n
	seq   uint64   // nombre de lignes reçues
	subs  map[chan struct{}]struct{}
}

// MaxLine : longueur gardée d'une ligne, en octets.
const MaxLine = 2000

// NewRecent garde les n dernières lignes (n ≤ 0 : DefaultRecent).
func NewRecent(n int) *Recent {
	if n <= 0 {
		n = DefaultRecent
	}
	return &Recent{max: n, subs: map[chan struct{}]struct{}{}}
}

// Write découpe p en lignes ; ne renvoie jamais d'erreur.
func (r *Recent) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	data := p
	added := false
	for len(data) > 0 {
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			r.part = append(r.part, data...)
			if len(r.part) > MaxLine {
				r.part = r.part[:MaxLine]
			}
			break
		}
		line := append(r.part, data[:i]...)
		r.part = nil
		r.add(string(bytes.TrimRight(clip(line), "\r")))
		added = true
		data = data[i+1:]
	}
	if added {
		for ch := range r.subs {
			select {
			case ch <- struct{}{}:
			default:
			}
		}
	}
	return len(p), nil
}

func clip(b []byte) []byte {
	if len(b) > MaxLine {
		return b[:MaxLine]
	}
	return b
}

// add : verrou pris.
func (r *Recent) add(line string) {
	r.seq++
	if len(r.lines) < r.max {
		r.lines = append(r.lines, line)
		return
	}
	r.lines[r.start] = line
	r.start = (r.start + 1) % r.max
}

// Lines : les lignes gardées, la plus ancienne d'abord.
func (r *Recent) Lines() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.lines))
	out = append(out, r.lines[r.start:]...)
	return append(out, r.lines[:r.start]...)
}

// Count : nombre total de lignes reçues depuis le début (gardées ou non).
func (r *Recent) Count() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.seq
}

// Subscribe : le canal reçoit un signal après chaque écriture qui termine au
// moins une ligne (plusieurs écritures rapprochées peuvent n'en faire
// qu'un). cancel arrête l'abonnement.
func (r *Recent) Subscribe() (changes <-chan struct{}, cancel func()) {
	ch := make(chan struct{}, 1)
	r.mu.Lock()
	r.subs[ch] = struct{}{}
	r.mu.Unlock()
	return ch, func() {
		r.mu.Lock()
		delete(r.subs, ch)
		r.mu.Unlock()
	}
}
