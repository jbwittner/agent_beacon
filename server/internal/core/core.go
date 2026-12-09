// Package core est le cœur du serveur : il tient les sessions d'agents et
// les demandes qui attendent l'utilisateur, publiées par les sources
// (Source), et route les décisions des afficheurs vers la source concernée.
//
// Il ne connaît aucun outil. Règles du cycle des demandes :
//
//   - seule une permission dont la source sait répondre est décidable, avec
//     AllowOnce ou Deny (message seulement avec Deny) ;
//   - la première décision gagne : pendant qu'elle s'exécute, les suivantes
//     sont refusées (ErrDeciding) ; réussie, la demande disparaît ; en
//     erreur ou au-delà de DecideTimeout, la demande reste ouverte ;
//   - au-delà du délai (Options.Timeout), la demande disparaît et la source
//     rend la main sans décision (Source.Release) ;
//   - en pause, aucune décision n'est acceptée (ErrPaused) ; la surveillance
//     continue et les délais courent ;
//   - aucun chemin ne produit d'autorisation sans une Decision AllowOnce
//     explicite : délai, pause, erreur, source arrêtée ou relancée ne valent
//     jamais autorisation.
//
// Voir docs/serveur.md.
package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Erreurs de Decide et des Sink.
var (
	ErrPaused         = errors.New("en pause : aucune décision acceptée")
	ErrUnknownRequest = errors.New("demande inconnue ou déjà retirée")
	ErrDeciding       = errors.New("une décision est déjà en cours pour cette demande")
	ErrNotDecidable   = errors.New("demande non décidable depuis un afficheur")
	ErrBadAnswer      = errors.New("décision invalide")
	ErrUnknownSession = errors.New("session inconnue")
	ErrInvalid        = errors.New("publication invalide")
	ErrUnknownNotice  = errors.New("notification inconnue ou déjà levée")
)

// Valeurs par défaut des Options.
const (
	DefaultTimeout         = 5 * time.Minute
	DefaultRestartDelay    = time.Second
	DefaultMaxRestartDelay = time.Minute
	// DecideTimeout : temps laissé à une source pour exécuter une décision ;
	// au-delà, son contexte est annulé et la décision est en échec (la
	// demande reste ouverte, son délai reprend).
	DecideTimeout = 30 * time.Second
	tickEvery     = time.Second
	// EndKeep : une notification de fin (échec, terminé) que personne ne lève
	// est oubliée au bout de ce délai.
	EndKeep = 12 * time.Hour
)

// Options : réglages du cœur ; la valeur zéro de chaque champ prend le défaut.
type Options struct {
	Timeout         time.Duration    // délai d'une demande ; DefaultTimeout
	RestartDelay    time.Duration    // première attente avant de relancer une source ; DefaultRestartDelay
	MaxRestartDelay time.Duration    // attente maximale (doublée à chaque échec) ; DefaultMaxRestartDelay
	Log             *log.Logger      // nil : rien
	Now             func() time.Time // nil : time.Now (les tests le remplacent)
	// Disabled : sortes de notifications à ne pas produire (config
	// notifications.*) ; les demandes restent ouvertes et décidables.
	Disabled map[NoticeKind]bool
}

// Core : le cœur. Créé par New, sources ajoutées par Add avant Run.
type Core struct {
	opts Options
	log  *log.Logger

	mu       sync.Mutex
	running  bool
	sources  []*entry
	byName   map[string]*entry
	sessions map[string]*session
	requests map[string]*request
	paused   bool
	subs     map[chan struct{}]struct{}
	ends     map[string]*Notification // fins (échec, terminé), par session
	seq      uint64                   // dernier numéro de notification
	quotas   map[string]Quota         // par fournisseur
}

type entry struct {
	src    Source
	name   string
	caps   Capabilities
	health Health
	gen    uint64 // lancement en cours ; un Sink d'un lancement passé est ignoré
	// enabled : la source doit tourner ; offReason : pourquoi elle ne tourne
	// pas (montré comme raison de son état « arrêtée »). wake : prévenu à
	// chaque changement de enabled. cancel : arrête le lancement en cours ;
	// nil hors lancement.
	enabled   bool
	offReason string
	wake      chan struct{}
	cancel    context.CancelFunc
}

type session struct {
	Session
	entry  *entry
	native string
}

type request struct {
	Request
	entry     *entry
	native    string
	seq       uint64 // numéro de sa notification
	dismissed bool   // notification acquittée
}

// New prépare un cœur sans source.
func New(opts Options) *Core {
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultTimeout
	}
	if opts.RestartDelay <= 0 {
		opts.RestartDelay = DefaultRestartDelay
	}
	if opts.MaxRestartDelay <= 0 {
		opts.MaxRestartDelay = DefaultMaxRestartDelay
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	logger := opts.Log
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	return &Core{
		opts:     opts,
		log:      logger,
		byName:   map[string]*entry{},
		sessions: map[string]*session{},
		requests: map[string]*request{},
		ends:     map[string]*Notification{},
		subs:     map[chan struct{}]struct{}{},
		quotas:   map[string]Quota{},
	}
}

var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// Add ajoute une source, avant Run. Nom invalide ou déjà pris : erreur.
func (c *Core) Add(src Source) error {
	name := src.Name()
	if !validName.MatchString(name) {
		return fmt.Errorf("source %q : nom invalide (minuscules, chiffres, tirets)", name)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.running {
		return fmt.Errorf("source %s : ajoutée après le démarrage", name)
	}
	if _, ok := c.byName[name]; ok {
		return fmt.Errorf("source %s : déjà ajoutée", name)
	}
	e := &entry{src: src, name: name, caps: src.Capabilities(), health: Health{State: Stopped, Since: c.opts.Now()},
		enabled: true, wake: make(chan struct{}, 1)}
	c.sources = append(c.sources, e)
	c.byName[name] = e
	return nil
}

// SetEnabled active ou désactive une source, avant ou pendant Run
// (configuration modifiée depuis la page). Désactivée, son lancement en
// cours est arrêté (ses sessions et demandes oubliées, sans décision) et
// elle n'est plus relancée ; son état est « arrêtée » avec reason pour
// raison. Réactivée, elle est relancée tout de suite.
func (c *Core) SetEnabled(name string, on bool, reason string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.byName[name]
	if !ok {
		return fmt.Errorf("source %s : inconnue", name)
	}
	if e.enabled == on && (on || e.offReason == reason) {
		return nil
	}
	e.enabled, e.offReason = on, reason
	if on {
		c.log.Printf("source %s : activée", name)
	} else {
		c.log.Printf("source %s : désactivée (%s)", name, reason)
		if e.cancel != nil {
			e.cancel() // end() posera l'état « arrêtée »
		} else {
			e.health = Health{State: Stopped, Reason: reason, Since: c.opts.Now()}
		}
	}
	select {
	case e.wake <- struct{}{}:
	default:
	}
	c.notify()
	return nil
}

// SetTimeout change le délai des demandes ouvertes à partir de maintenant ;
// celles déjà ouvertes gardent le leur.
func (c *Core) SetTimeout(d time.Duration) {
	if d <= 0 {
		d = DefaultTimeout
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.opts.Timeout = d
}

// SetDisabledNotices change les sortes de notifications à ne pas produire
// (config notifications.*), effet immédiat sur la file.
func (c *Core) SetDisabledNotices(off map[NoticeKind]bool) {
	cp := map[NoticeKind]bool{}
	for k, v := range off {
		cp[k] = v
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.opts.Disabled = cp
	c.notify()
}

// SetQuota remplace les quotas d'un fournisseur (mesure, ou données de
// test). Fournisseur vide : erreur.
func (c *Core) SetQuota(q Quota) error {
	if q.Provider == "" {
		return fmt.Errorf("%w : quota sans fournisseur", ErrInvalid)
	}
	q.Windows = slices.Clone(q.Windows)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.quotas[q.Provider] = q
	c.notify()
	return nil
}

// ClearQuota oublie les quotas d'un fournisseur.
func (c *Core) ClearQuota(provider string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.quotas[provider]; ok {
		delete(c.quotas, provider)
		c.notify()
	}
}

// Run lance les sources et retire les demandes en retard, jusqu'à
// l'annulation de ctx ; revient une fois toutes les sources arrêtées.
func (c *Core) Run(ctx context.Context) error {
	c.mu.Lock()
	if c.running {
		c.mu.Unlock()
		return errors.New("cœur déjà lancé")
	}
	c.running = true
	sources := slices.Clone(c.sources)
	c.mu.Unlock()

	var wg sync.WaitGroup
	for _, e := range sources {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.runSource(ctx, e)
		}()
	}
	tick := time.NewTicker(tickEvery)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			c.ExpireDue()
		case <-ctx.Done():
			wg.Wait()
			return nil
		}
	}
}

// runSource lance la source, et la relance tant que ctx n'est pas annulé ;
// désactivée (SetEnabled), elle attend d'être réactivée.
func (c *Core) runSource(ctx context.Context, e *entry) {
	delay := c.opts.RestartDelay
	for {
		if !c.waitEnabled(ctx, e) {
			return
		}
		runCtx, cancel := context.WithCancel(ctx)
		gen, ok := c.begin(e, cancel)
		if !ok {
			cancel()
			continue // désactivée entre-temps
		}
		start := c.opts.Now()
		err := c.protect(runCtx, e, gen)
		cancel()
		off := c.end(e, gen, err, ctx.Err() != nil)
		if ctx.Err() != nil {
			return
		}
		if off {
			delay = c.opts.RestartDelay
			continue
		}
		if c.opts.Now().Sub(start) > c.opts.MaxRestartDelay {
			delay = c.opts.RestartDelay // a tourné longtemps : repart du début
		}
		c.log.Printf("source %s : relance dans %v", e.name, delay)
		select {
		case <-time.After(delay):
		case <-e.wake: // désactivée ou réactivée pendant l'attente
		case <-ctx.Done():
			return
		}
		delay = min(2*delay, c.opts.MaxRestartDelay)
	}
}

// waitEnabled attend que la source soit active ; faux : ctx annulé.
func (c *Core) waitEnabled(ctx context.Context, e *entry) bool {
	for {
		c.mu.Lock()
		on := e.enabled
		c.mu.Unlock()
		if on {
			return true
		}
		select {
		case <-e.wake:
		case <-ctx.Done():
			return false
		}
	}
}

// protect lance Run ; une panique de la source devient une erreur.
func (c *Core) protect(ctx context.Context, e *entry, gen uint64) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panique : %v", p)
		}
	}()
	err = e.src.Run(ctx, &sink{c: c, e: e, gen: gen})
	if err == nil && ctx.Err() == nil {
		err = errors.New("arrêtée sans erreur")
	}
	return err
}

// begin ouvre un lancement ; faux : la source a été désactivée entre-temps.
func (c *Core) begin(e *entry, cancel context.CancelFunc) (uint64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !e.enabled {
		return 0, false
	}
	e.gen++
	e.cancel = cancel
	e.health = Health{State: Starting, Since: c.opts.Now()}
	c.notify()
	c.log.Printf("source %s : démarrage", e.name)
	return e.gen, true
}

// end oublie les sessions et demandes du lancement terminé ; vrai : il
// s'est terminé parce que la source a été désactivée.
func (c *Core) end(e *entry, gen uint64, err error, shutdown bool) (off bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e.gen != gen {
		return false
	}
	e.gen++ // le Sink de ce lancement devient sans effet
	e.cancel = nil
	for id, r := range c.requests {
		if r.entry == e {
			delete(c.requests, id)
		}
	}
	for id, s := range c.sessions {
		if s.entry == e {
			delete(c.sessions, id)
			delete(c.ends, id)
		}
	}
	switch {
	case shutdown:
		e.health = Health{State: Stopped, Since: c.opts.Now()}
		c.log.Printf("source %s : arrêtée", e.name)
	case !e.enabled:
		off = true
		e.health = Health{State: Stopped, Reason: e.offReason, Since: c.opts.Now()}
		c.log.Printf("source %s : arrêtée (%s)", e.name, e.offReason)
	default:
		e.health = Health{State: Error, Reason: "arrêtée : " + err.Error(), Since: c.opts.Now()}
		c.log.Printf("source %s : arrêtée : %v", e.name, err)
	}
	c.notify()
	return off
}

// Decide exécute une décision d'afficheur. Les erreurs sont celles du
// paquet (ErrPaused, ErrUnknownRequest…) ou celle de la source ; dans tous
// les cas d'erreur, rien n'a été décidé par le cœur et la demande, si elle
// existe encore, reste ouverte.
func (c *Core) Decide(ctx context.Context, d Decision) error {
	if err := d.validate(); err != nil {
		return err
	}
	c.mu.Lock()
	r, err := c.claim(d)
	if err != nil {
		c.mu.Unlock()
		return err
	}
	e, native := r.entry, r.native
	c.notify()
	c.mu.Unlock()

	dctx, dcancel := context.WithTimeout(ctx, DecideTimeout)
	err = e.src.Decide(dctx, native, d.Answer, d.Message)
	dcancel()

	c.mu.Lock()
	defer c.mu.Unlock()
	cur, ok := c.requests[d.RequestID]
	if !ok || cur != r {
		return err // retirée pendant l'exécution (répondue ailleurs, source arrêtée)
	}
	if err != nil {
		r.Deciding = false
		c.notify()
		c.log.Printf("demande %s : décision %s de %s en échec : %v", d.RequestID, d.Answer, d.From, err)
		return err
	}
	delete(c.requests, d.RequestID)
	c.notify()
	c.log.Printf("demande %s : %s par %s", d.RequestID, d.Answer, d.From)
	return nil
}

// claim vérifie que la décision peut partir et réserve la demande.
func (c *Core) claim(d Decision) (*request, error) {
	if c.paused {
		return nil, ErrPaused
	}
	r, ok := c.requests[d.RequestID]
	switch {
	case !ok:
		return nil, ErrUnknownRequest
	case r.Deciding:
		return nil, ErrDeciding
	case !r.Decidable():
		return nil, ErrNotDecidable
	}
	r.Deciding = true
	return r, nil
}

// ExpireDue retire les demandes dont le délai est dépassé (sauf celles dont
// une décision s'exécute) et demande à leur source de rendre la main sans
// décision. Il oublie aussi les notifications de fin plus vieilles que
// EndKeep. Run l'appelle chaque seconde.
func (c *Core) ExpireDue() {
	now := c.opts.Now()
	type due struct {
		e      *entry
		native string
	}
	var expired []due
	c.mu.Lock()
	for id, r := range c.requests {
		if r.Deciding || now.Before(r.Deadline) {
			continue
		}
		delete(c.requests, id)
		expired = append(expired, due{r.entry, r.native})
		c.log.Printf("demande %s : délai dépassé, sans décision", id)
	}
	if len(expired) > 0 {
		c.notify()
	}
	changed := false
	for sid, n := range c.ends {
		if now.Sub(n.Since) >= EndKeep {
			delete(c.ends, sid)
			changed = true
			c.log.Printf("notification %s : oubliée après %v", n.ID, EndKeep)
		}
	}
	if changed && len(expired) == 0 {
		c.notify()
	}
	c.mu.Unlock()
	for _, x := range expired {
		x.e.src.Release(x.native)
	}
}

// SetPaused met en pause (aucune décision acceptée) ou en reprend.
func (c *Core) SetPaused(p bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.paused == p {
		return
	}
	c.paused = p
	if p {
		c.log.Print("pause : décisions refusées")
	} else {
		c.log.Print("fin de la pause")
	}
	c.notify()
}

// Paused : en pause.
func (c *Core) Paused() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.paused
}

// Snapshot copie l'état courant.
func (c *Core) Snapshot() Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := Snapshot{Paused: c.paused, Sources: []SourceInfo{}, Sessions: []Session{}, Requests: []Request{}, Notifications: []Notification{}}
	for _, e := range c.sources {
		s.Sources = append(s.Sources, SourceInfo{Name: e.name, Capabilities: e.caps, Health: e.health})
	}
	for _, x := range c.sessions {
		s.Sessions = append(s.Sessions, x.Session)
	}
	for _, x := range c.requests {
		r := x.Request
		r.Answers = slices.Clone(r.Answers)
		s.Requests = append(s.Requests, r)
	}
	s.Notifications = c.notifications()
	s.Quotas = []Quota{}
	for _, q := range c.quotas {
		q.Windows = slices.Clone(q.Windows)
		s.Quotas = append(s.Quotas, q)
	}
	slices.SortFunc(s.Quotas, func(a, b Quota) int {
		if n := providerRank(a.Provider) - providerRank(b.Provider); n != 0 {
			return n
		}
		return strings.Compare(a.Provider, b.Provider)
	})
	slices.SortFunc(s.Sessions, func(a, b Session) int {
		if n := a.Started.Compare(b.Started); n != 0 {
			return n
		}
		return strings.Compare(a.ID, b.ID)
	})
	slices.SortFunc(s.Requests, func(a, b Request) int {
		if n := a.Created.Compare(b.Created); n != 0 {
			return n
		}
		return strings.Compare(a.ID, b.ID)
	})
	return s
}

// providerRank : Claude, Copilot, puis les autres.
func providerRank(p string) int {
	switch p {
	case "claude":
		return 0
	case "copilot":
		return 1
	}
	return 2
}

// Subscribe : le canal reçoit un signal après chaque changement (plusieurs
// changements rapprochés peuvent n'en faire qu'un) ; relire Snapshot.
// cancel arrête l'abonnement.
func (c *Core) Subscribe() (changes <-chan struct{}, cancel func()) {
	ch := make(chan struct{}, 1)
	c.mu.Lock()
	c.subs[ch] = struct{}{}
	c.mu.Unlock()
	return ch, func() {
		c.mu.Lock()
		delete(c.subs, ch)
		c.mu.Unlock()
	}
}

// notify signale un changement ; appelée verrou pris.
func (c *Core) notify() {
	for ch := range c.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// sink : le Sink d'un lancement de source.
type sink struct {
	c   *Core
	e   *entry
	gen uint64
}

func scoped(e *entry, id string) string { return e.name + "/" + id }

// live : ce lancement est le lancement en cours ; appelée verrou pris.
func (s *sink) live() bool { return s.e.gen == s.gen }

func (s *sink) Session(x Session) error {
	if x.ID == "" {
		return fmt.Errorf("%w : session sans identifiant", ErrInvalid)
	}
	if !x.State.Valid() {
		return fmt.Errorf("%w : session %s : état %q", ErrInvalid, x.ID, x.State)
	}
	c := s.c
	c.mu.Lock()
	defer c.mu.Unlock()
	if !s.live() {
		return nil
	}
	id := scoped(s.e, x.ID)
	now := c.opts.Now()
	old, ok := c.sessions[id]
	if x.Started.IsZero() {
		x.Started = now
		if ok {
			x.Started = old.Started
		}
	}
	native := x.ID
	x.ID, x.Source, x.Updated = id, s.e.name, now
	c.sessions[id] = &session{Session: x, entry: s.e, native: native}
	if ok {
		c.sessionNotice(old.Session, x, now)
	}
	if !ok {
		c.log.Printf("session %s : ouverte (%s)", id, x.State)
	} else if old.State != x.State {
		c.log.Printf("session %s : %s", id, x.State)
	}
	c.notify()
	return nil
}

func (s *sink) SessionClosed(native string) {
	c := s.c
	c.mu.Lock()
	defer c.mu.Unlock()
	if !s.live() {
		return
	}
	id := scoped(s.e, native)
	if _, ok := c.sessions[id]; !ok {
		return
	}
	delete(c.sessions, id)
	for rid, r := range c.requests {
		if r.SessionID == id {
			delete(c.requests, rid)
		}
	}
	delete(c.ends, id)
	c.log.Printf("session %s : fermée", id)
	c.notify()
}

func (s *sink) Request(x Request) error {
	switch {
	case x.ID == "":
		return fmt.Errorf("%w : demande sans identifiant", ErrInvalid)
	case !x.Kind.Valid():
		return fmt.Errorf("%w : demande %s : sorte %q", ErrInvalid, x.ID, x.Kind)
	case x.Text == "":
		return fmt.Errorf("%w : demande %s : texte vide", ErrInvalid, x.ID)
	}
	c := s.c
	c.mu.Lock()
	defer c.mu.Unlock()
	if !s.live() {
		return fmt.Errorf("%w : source %s arrêtée", ErrInvalid, s.e.name)
	}
	id, sid := scoped(s.e, x.ID), scoped(s.e, x.SessionID)
	if _, ok := c.requests[id]; ok {
		return fmt.Errorf("%w : demande %s déjà ouverte", ErrInvalid, id)
	}
	if _, ok := c.sessions[sid]; !ok {
		return fmt.Errorf("%w : %s", ErrUnknownSession, sid)
	}
	native := x.ID
	now := c.opts.Now()
	x.ID, x.SessionID, x.Source = id, sid, s.e.name
	x.Created, x.Deadline, x.Deciding = now, now.Add(c.opts.Timeout), false
	x.Answers = nil
	if x.Kind == Permission && s.e.caps.ReplyPermission {
		x.Answers = []Answer{AllowOnce, Deny}
	}
	c.requests[id] = &request{Request: x, entry: s.e, native: native, seq: c.nextSeq(now)}
	c.log.Printf("demande %s : %s ouverte (session %s)", id, x.Kind, sid)
	c.notify()
	return nil
}

func (s *sink) RequestClosed(native string) {
	c := s.c
	c.mu.Lock()
	defer c.mu.Unlock()
	if !s.live() {
		return
	}
	id := scoped(s.e, native)
	if _, ok := c.requests[id]; !ok {
		return
	}
	delete(c.requests, id)
	c.log.Printf("demande %s : retirée par la source", id)
	c.notify()
}

func (s *sink) Health(h Health) {
	c := s.c
	c.mu.Lock()
	defer c.mu.Unlock()
	if !s.live() {
		return
	}
	if h.State != OK && h.State != Error {
		return // Starting et Stopped appartiennent au cœur
	}
	old := s.e.health
	if old.State == h.State && old.Reason == h.Reason {
		return
	}
	h.Since = c.opts.Now()
	s.e.health = h
	if h.State == Error {
		c.log.Printf("source %s : en erreur : %s", s.e.name, h.Reason)
	} else {
		c.log.Printf("source %s : branchée", s.e.name)
	}
	c.notify()
}
