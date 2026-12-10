// Package fake est une source factice pour les tests : pilotée par le test,
// elle publie ce qu'on lui dit et note les décisions et les retours de main
// que le cœur lui confie. Elle n'est branchée sur aucun outil.
package fake

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// Call : une décision reçue du cœur.
type Call struct {
	RequestID string
	Answer    core.Answer
	Message   string
}

// Source : la source factice. Créée par New.
type Source struct {
	name string
	caps core.Capabilities

	mu        sync.Mutex
	sink      core.Sink
	runs      int
	started   chan struct{} // fermé au lancement en cours
	stop      chan error    // fait revenir Run avec cette erreur
	decided   []Call
	released  []string
	decideErr error
	gate      chan struct{} // non nil : Decide attend sa fermeture
	inDecide  chan struct{} // reçoit un signal à l'entrée de Decide

	details     map[string]core.SessionDetail // détail réglé par session
	detailCalls int
	onDetail    func() // appelée pendant Detail, hors verrou
}

// New prépare une source factice.
func New(name string, caps core.Capabilities) *Source {
	return &Source{name: name, caps: caps, started: make(chan struct{}), inDecide: make(chan struct{}, 16)}
}

// Name : nom donné à New.
func (s *Source) Name() string { return s.name }

// Capabilities : capacités données à New.
func (s *Source) Capabilities() core.Capabilities { return s.caps }

// Run garde le Sink pour le test, puis attend l'annulation ou Crash.
func (s *Source) Run(ctx context.Context, sink core.Sink) error {
	stop := make(chan error, 1)
	s.mu.Lock()
	s.sink, s.stop = sink, stop
	s.runs++
	close(s.started)
	s.mu.Unlock()
	select {
	case <-ctx.Done():
		s.mu.Lock()
		s.stop, s.started = nil, make(chan struct{}) // relancée après une désactivation
		s.mu.Unlock()
		return nil
	case err := <-stop:
		return err
	}
}

// Crash fait revenir le lancement en cours avec err, comme une source qui
// s'arrête d'elle-même. WaitStarted attend ensuite la relance.
func (s *Source) Crash(err error) {
	s.mu.Lock()
	stop := s.stop
	s.stop = nil
	s.started = make(chan struct{})
	s.mu.Unlock()
	if stop != nil {
		stop <- err
	}
}

// WaitStarted attend un lancement en cours ; faux après d.
func (s *Source) WaitStarted(d time.Duration) bool {
	s.mu.Lock()
	ch := s.started
	s.mu.Unlock()
	select {
	case <-ch:
		return true
	case <-time.After(d):
		return false
	}
}

// Sink : celui du dernier lancement (nil avant le premier).
func (s *Source) Sink() core.Sink {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sink
}

// Runs : nombre de lancements.
func (s *Source) Runs() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runs
}

// FailDecide : les décisions suivantes échouent avec err (nil : réussissent).
func (s *Source) FailDecide(err error) {
	s.mu.Lock()
	s.decideErr = err
	s.mu.Unlock()
}

// Hold : les décisions suivantes attendent que release soit appelé.
func (s *Source) Hold() (release func()) {
	gate := make(chan struct{})
	s.mu.Lock()
	s.gate = gate
	s.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			s.gate = nil
			s.mu.Unlock()
			close(gate)
		})
	}
}

// Entered : reçoit un signal chaque fois que Decide commence.
func (s *Source) Entered() <-chan struct{} { return s.inDecide }

// Decide note la décision ; attend si Hold, échoue si FailDecide.
func (s *Source) Decide(ctx context.Context, id string, a core.Answer, msg string) error {
	s.mu.Lock()
	gate, err := s.gate, s.decideErr
	s.mu.Unlock()
	select {
	case s.inDecide <- struct{}{}:
	default:
	}
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.decided = append(s.decided, Call{RequestID: id, Answer: a, Message: msg})
	s.mu.Unlock()
	return nil
}

// Release note la demande rendue sans décision.
func (s *Source) Release(id string) {
	s.mu.Lock()
	s.released = append(s.released, id)
	s.mu.Unlock()
}

// Decided : décisions exécutées avec succès, dans l'ordre.
func (s *Source) Decided() []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Call(nil), s.decided...)
}

// Released : demandes rendues sans décision, dans l'ordre.
func (s *Source) Released() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.released...)
}

// ErrBoom : erreur commode pour les tests.
var ErrBoom = errors.New("panne simulée")

// SetDetail règle le détail rendu pour la session id (identifiant de la
// source).
func (s *Source) SetDetail(id string, d core.SessionDetail) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.details == nil {
		s.details = map[string]core.SessionDetail{}
	}
	s.details[id] = d
}

// OnDetail : f est appelée à chaque Detail, hors du verrou de la source.
func (s *Source) OnDetail(f func()) {
	s.mu.Lock()
	s.onDetail = f
	s.mu.Unlock()
}

// DetailCalls : nombre d'appels à Detail.
func (s *Source) DetailCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.detailCalls
}

// Detail rend le détail réglé par SetDetail ; ErrUnknownSession sinon.
func (s *Source) Detail(ctx context.Context, id string) (core.SessionDetail, error) {
	s.mu.Lock()
	s.detailCalls++
	d, ok := s.details[id]
	f := s.onDetail
	s.mu.Unlock()
	if f != nil {
		f()
	}
	if !ok {
		return core.SessionDetail{}, core.ErrUnknownSession
	}
	return d, nil
}
