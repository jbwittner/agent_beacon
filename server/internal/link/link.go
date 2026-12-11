// Package link relie le serveur aux afficheurs branchés en USB série : une
// liaison par port (poignée de main, instantanés, gestes de l'écran, battement,
// délais, carte figée) et un gestionnaire des ports (Manager) qui décide
// quels ports ouvrir d'après le relevé USB et les fiches (afficheurs.json).
//
// Règles tenues ici :
//
//   - rien n'est écrit sur un port avant un hello valide : jusque-là, la
//     liaison lit seulement ;
//   - ce que la carte écrit hors protocole (son journal « # … », démarrage,
//     plantage) va dans le journal du serveur, nettoyé et borné (journal.go) ;
//   - un port exclu, d'un VID:PID inconnu, autre qu'un /dev/cu.* ou que le
//     pty d'un simulateur vivant (internal/sims), ou quand afficheurs.json
//     est invalide ou displays.enabled faux, n'est jamais ouvert ;
//   - une decision n'est transmise au cœur que si l'écran a annoncé
//     can_reply, reçoit la rubrique requests, et que la demande figurait
//     avec cette réponse dans le dernier instantané qu'il a reçu ; rien
//     d'autre (liaison perdue, carte figée, message illisible) ne décide ;
//   - une carte figée ne bloque que sa propre liaison : écriture abandonnée
//     après 2 s plus le temps de passer la ligne, fermeture bornée, nouvel
//     essai après 30 s.
//
// Voir docs/serveur.md et protocol/README.md.
package link

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/displays"
	"github.com/jbwittner/agent_beacon/server/internal/protocol"
	"github.com/jbwittner/agent_beacon/server/internal/serial"
)

// Délais de la liaison (battement et perte : protocol.Heartbeat et
// protocol.LinkTimeout).
const (
	// HelloTimeout : sans hello valide dans ce délai après l'ouverture, le
	// port est fermé et n'est plus rouvert avant rebranchement ou Retry.
	// Plus long que protocol.HelloResume + quelques hello : un firmware qui
	// croit encore la liaison vivante (redémarrage du serveur, Libérer puis
	// Reprendre…) ne recommence ses hello qu'après 12 s sans message.
	HelloTimeout = 45 * time.Second
	// WriteTimeout : part fixe du délai d'écriture ; une ligne de n octets
	// a serial.WriteTimeoutFor(n) pour passer, sinon carte figée.
	WriteTimeout = serial.WriteTimeout
	// RetryDelay : carte figée ou ouverture impossible : nouvel essai après
	// ce délai.
	RetryDelay = 30 * time.Second
	// Tick : rythme auquel le gestionnaire vérifie les délais.
	Tick = time.Second
	// FocusEvery : le détail de la session ouverte par un écran est recalculé
	// à ce rythme, et un instantané dû à son changement ne part pas plus
	// souvent (D82).
	FocusEvery = 2 * time.Second
	// FocusTimeout : attente maximale du détail d'une source.
	FocusTimeout = time.Second
)

// Textes des refus envoyés à l'écran.
const (
	TextCannotReply = "Cet écran ne peut pas répondre à cette demande"
	TextNoNotice    = "Cette notification n'est pas sur cet écran"
	TextDuplicate   = "Identifiant déjà relié par un autre port : %s"
)

// end : comment une liaison s'est terminée, et ce qu'il advient du port.
type end struct {
	block  string // état bloquant du port (pas rouvert avant Retry, Resume ou rebranchement) ; vide : aucun
	retry  string // état d'attente avant un nouvel essai après RetryDelay (StateFrozen, StateOpenFailed) ; vide : aucun
	reason string
}

// result : issue d'une décision exécutée par le cœur.
type result struct {
	id  string
	err error
}

// link : une liaison avec le port path. Les champs sous « goroutine » ne
// sont touchés que par la goroutine de la liaison (le Stream n'est pas sûr
// en concurrence et Last partage ses tranches).
type link struct {
	m       *Manager
	path    string
	simFile string // pty d'un simulateur : son fichier de déclaration (internal/sims) ; vide : port USB

	stop     chan struct{} // fermé par le gestionnaire : fermer la liaison
	stopOnce sync.Once
	req      *end          // fin demandée par le gestionnaire (sous m.mu) ; prime
	wake     chan struct{} // tick : vérifier les délais
	reapply  chan struct{} // fiche modifiée : rubriques et nom relus
	done     chan struct{} // fermé quand la goroutine a fini (port fermé)

	// goroutine
	port      serial.Port
	quit      chan struct{} // fermé quand la boucle s'arrête (lecteur, décisions en cours)
	results   chan result
	changes   <-chan struct{}
	unsub     func()
	hello     protocol.Hello
	helloed   bool
	name      string
	settings  protocol.Settings
	stream    *protocol.Stream
	opened    time.Time
	lastValid time.Time
	lastSent  time.Time
	pending   int  // décisions en cours d'exécution
	dirty     bool // changement du cœur pendant une décision : instantané après le result

	// Focus (S35) : session ouverte par l'écran (vide : aucune), dernier
	// détail connu, génération (un résultat d'un focus passé est jeté), un
	// calcul à la fois hors de la boucle, résultat par detailCh.
	focusID        string
	focusIn        *protocol.FocusInput
	focusGen       uint64
	fetching       bool
	lastFetch      time.Time
	lastDetailSend time.Time
	detailDirty    bool // détail changé, pas encore envoyé (FocusEvery)
	detailCh       chan focusResult

	// Journal de la carte (journal.go) : lignes écrites dans la fenêtre en
	// cours, lignes sautées faute de place.
	journalFrom    time.Time
	journalLines   int
	journalSkipped int
}

func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// run : toute la vie de la liaison, de l'ouverture du port à sa fermeture.
func (l *link) run(ctx context.Context) {
	e := l.serve(ctx)
	l.m.closing(l, e)
	if l.unsub != nil {
		l.unsub()
	}
	if l.port != nil {
		if err := l.port.Close(); err != nil {
			l.m.logf("afficheur %s : %v", l.path, err)
		}
	}
	l.m.ended(l, e)
	close(l.done)
}

func (l *link) serve(ctx context.Context) end {
	// Fermeture demandée, ou serveur arrêté, avant même l'ouverture : le
	// port n'est pas ouvert du tout.
	select {
	case <-ctx.Done():
		return end{}
	case <-l.stop:
		return end{}
	default:
	}
	port, err := l.m.open(l.path, l.simFile)
	if err != nil {
		return end{retry: StateOpenFailed, reason: err.Error()}
	}
	l.port = port
	l.opened = l.m.now()
	l.m.opened(l)
	l.m.logf("afficheur %s : port ouvert, attente du hello (rien n'est écrit avant)", l.path)
	if u, ok := port.(interface{ LinesUnset() bool }); ok && u.LinesUnset() {
		l.m.logf("afficheur %s : lignes de contrôle non réglées (DTR et RTS refusés par le pilote)", l.path)
	}

	l.quit = make(chan struct{})
	defer close(l.quit)
	l.results = make(chan result)
	l.detailCh = make(chan focusResult, 1)
	lines := make(chan []byte)
	readErr := make(chan error, 1)
	go readLines(port, lines, readErr, l.quit)
	go cutOnStop(port, l.stop, l.quit)

	for {
		var e *end
		select {
		case <-ctx.Done():
			return end{}
		case <-l.stop:
			return end{}
		case err := <-readErr:
			return end{block: StateLost, reason: "lecture : " + err.Error()}
		case line := <-lines:
			e = l.handle(ctx, line)
		case <-l.changes:
			l.fetch()
			if l.pending > 0 {
				l.dirty = true
			} else {
				e = l.send()
			}
		case fr := <-l.detailCh:
			e = l.onDetail(fr)
		case r := <-l.results:
			l.pending--
			e = l.writeMsg(protocol.Result{Type: protocol.TypeResult, For: protocol.TypeDecision, ID: r.id, OK: r.err == nil, Text: protocol.ResultText(r.err)})
			if e == nil && l.pending == 0 && l.dirty {
				l.dirty = false
				e = l.send()
			}
		case <-l.wake:
			e = l.check()
		case <-l.reapply:
			if l.helloed {
				l.apply()
				e = l.send()
			}
		}
		if e != nil {
			return *e
		}
	}
}

// cutOnStop : la fermeture demandée coupe une écriture en cours (carte
// figée) au lieu d'attendre son délai ; l'arrêt du serveur n'attend ainsi
// que la fermeture bornée du port.
func cutOnStop(port serial.Port, stop, quit <-chan struct{}) {
	select {
	case <-stop:
		port.SetWriteDeadline(time.Now())
	case <-quit:
	}
}

// readLines lit des lignes d'au plus protocol.MaxInLine octets ; une ligne
// plus longue est sautée en entier (journal de démarrage, message trop
// long), sans couper la liaison.
func readLines(r io.Reader, lines chan<- []byte, errc chan<- error, quit <-chan struct{}) {
	br := bufio.NewReaderSize(r, protocol.MaxInLine)
	skipping := false
	for {
		chunk, err := br.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			skipping = true
			continue
		}
		if err != nil {
			errc <- err
			return
		}
		if skipping {
			skipping = false
			continue
		}
		select {
		case lines <- bytes.Clone(chunk):
		case <-quit:
			return
		}
	}
}

// check : délais, à chaque tick du gestionnaire.
func (l *link) check() *end {
	now := l.m.now()
	if !l.helloed {
		if now.Sub(l.opened) >= HelloTimeout {
			return &end{block: StateNoHello, reason: fmt.Sprintf("aucun hello en %s", HelloTimeout)}
		}
		return nil
	}
	if now.Sub(l.lastValid) >= protocol.LinkTimeout {
		return &end{block: StateLost, reason: fmt.Sprintf("aucun message valide depuis %s", protocol.LinkTimeout)}
	}
	if l.focusID != "" {
		if !l.fetching && now.Sub(l.lastFetch) >= FocusEvery {
			l.fetch()
		}
		if l.detailDirty && l.pending == 0 && now.Sub(l.lastDetailSend) >= FocusEvery {
			l.detailDirty, l.lastDetailSend = false, now
			return l.send()
		}
	}
	if now.Sub(l.lastSent) >= protocol.Heartbeat {
		return l.send()
	}
	return nil
}

// handle : une ligne reçue. Avant le hello, tout le reste est ignoré.
func (l *link) handle(ctx context.Context, line []byte) *end {
	msg, err := protocol.Decode(line)
	if err != nil {
		// Type inconnu (écran plus récent) : ignoré ; le reste (journal de
		// la carte, démarrage, plantage, illisible) va au journal.
		if !errors.Is(err, protocol.ErrUnknownType) {
			l.journal(line)
		}
		return nil
	}
	if h, ok := msg.(protocol.Hello); ok {
		l.lastValid = l.m.now()
		return l.onHello(h)
	}
	if !l.helloed {
		return nil
	}
	l.lastValid = l.m.now()
	switch msg := msg.(type) {
	case protocol.Decision:
		return l.onDecision(ctx, msg)
	case protocol.Dismiss:
		return l.onDismiss(msg)
	case protocol.FocusRequest:
		return l.onFocus(msg)
	}
	return nil // ping
}

func (l *link) onHello(h protocol.Hello) *end {
	if text := protocol.HelloError(h); text != "" {
		l.writeMsg(protocol.Error{Type: protocol.TypeError, Text: text})
		return &end{block: StateProtocol, reason: text}
	}
	if err := l.m.claim(h.ID, l); errors.Is(err, errClosing) {
		return &end{}
	} else if errors.Is(err, errOtherClosing) {
		return nil
	} else if err != nil {
		l.writeMsg(protocol.Error{Type: protocol.TypeError, Text: fmt.Sprintf(TextDuplicate, h.ID)})
		return &end{block: StateDuplicate, reason: err.Error()}
	}
	card, created, err := l.m.Store.Hello(h, l.m.now())
	if err != nil {
		if errors.Is(err, displays.ErrBroken) {
			return &end{reason: err.Error()} // le gestionnaire marque le port « à corriger »
		}
		l.m.logf("afficheur %s : fiche de %s non enregistrée : %v", l.path, h.ID, err)
		card.Name = h.ID
	}
	l.hello, l.helloed, l.name, l.dirty = h, true, card.Name, false
	l.focusID, l.focusIn, l.detailDirty = "", nil, false // l'écran renvoie son focus après le hello
	l.focusGen++
	l.settings = l.m.Store.Settings(h.ID, h)
	l.stream = protocol.NewStream(l.settings)
	if l.changes == nil {
		l.changes, l.unsub = l.m.Core.Subscribe()
	}
	l.m.update(l, func(s *Status) {
		s.ID, s.Name, s.Model, s.Firmware = h.ID, l.name, h.Model, h.Firmware
		s.Hello = h
		s.MaxBytes = l.settings.MaxBytes
		s.set(StateLinked, "", l.m.now())
	})
	what := "relié"
	if created {
		what = "relié, nouvel écran"
	}
	l.m.logf("afficheur %s : %s : %s (%s, %s, firmware %s)", l.path, what, l.name, h.ID, h.Model, h.Firmware)
	if l.simFile == "" {
		if exp := l.m.mismatch(h.Model, h.Firmware); exp != "" {
			l.m.logf("afficheur %s : attention : %s tourne le firmware %s, celui compilé sur ce poste est %s (./dev.sh flash %s)", l.path, l.name, h.Firmware, exp, h.Model)
		}
	}
	return l.send()
}

// apply : fiche modifiée (page ou à la main) : nom et rubriques relus, la
// liaison continue (seq non remis à 1).
func (l *link) apply() {
	f, _ := l.m.Store.Snapshot()
	if c, ok := f.Cards[l.hello.ID]; ok && c.Name != "" {
		l.name = c.Name
	}
	l.settings = l.m.Store.Settings(l.hello.ID, l.hello)
	l.stream.SetSettings(l.settings)
	if !l.settings.Sections[protocol.SectionSessionFocus] {
		l.clearFocus() // rubrique décochée : plus aucun détail demandé
	}
	l.m.update(l, func(s *Status) { s.Name, s.MaxBytes = l.name, l.settings.MaxBytes })
}

// onDecision : contrôlée sur ce que l'écran a reçu, puis confiée au cœur
// dans une goroutine (une décision peut durer : la liaison continue de
// lire et de battre) ; le result part à son retour.
func (l *link) onDecision(ctx context.Context, d protocol.Decision) *end {
	if !l.canDecide(d) {
		return l.writeMsg(protocol.Result{Type: protocol.TypeResult, For: protocol.TypeDecision, ID: d.RequestID, Text: TextCannotReply})
	}
	l.pending++
	dec := core.Decision{RequestID: d.RequestID, Answer: d.Answer, From: "afficheur " + l.name}
	quit, results := l.quit, l.results
	go func() {
		err := l.m.Core.Decide(ctx, dec)
		select {
		case results <- result{d.RequestID, err}:
		case <-quit:
		}
	}()
	return nil
}

// canDecide : can_reply annoncé, rubrique requests envoyée, demande dans le
// dernier instantané envoyé avec cette réponse.
func (l *link) canDecide(d protocol.Decision) bool {
	if !l.hello.CanReply || !l.settings.CanReply || !l.settings.Sections[protocol.SectionRequests] {
		return false
	}
	for _, r := range l.stream.Last().Requests {
		if r.ID == d.RequestID {
			return slices.Contains(r.Answers, d.Answer)
		}
	}
	return false
}

func (l *link) onDismiss(d protocol.Dismiss) *end {
	res := protocol.Result{Type: protocol.TypeResult, For: protocol.TypeDismiss, ID: d.NotificationID, Text: TextNoNotice}
	if slices.ContainsFunc(l.stream.Last().Notifications, func(n protocol.Notice) bool { return n.ID == d.NotificationID }) {
		err := l.m.Core.Dismiss(d.NotificationID)
		res.OK, res.Text = err == nil, protocol.ResultText(err)
	}
	return l.writeMsg(res)
}

// send : l'instantané suivant.
func (l *link) send() *end {
	in := l.m.input()
	if l.focusIn != nil {
		f := *l.focusIn
		in.Focus = &f
	}
	l.detailDirty = false // cet instantané porte le dernier détail connu
	snap := l.stream.Next(in)
	data, err := protocol.Encode(snap)
	if err != nil {
		l.m.logf("afficheur %s : instantané non encodé : %v", l.path, err)
		return nil
	}
	// Noté avant l'écriture : le battement compte depuis le début de l'envoi.
	l.lastSent = l.m.now()
	l.m.update(l, func(s *Status) {
		s.LastBytes = len(data)
		s.Dropped = snap.SessionsMore + snap.RequestsMore + snap.NotificationsMore
	})
	return l.write(data)
}

func (l *link) writeMsg(m any) *end {
	data, err := protocol.Encode(m)
	if err != nil {
		l.m.logf("afficheur %s : message non encodé : %v", l.path, err)
		return nil
	}
	return l.write(data)
}

// write : une ligne, abandonnée après son délai (WriteTimeout plus le temps
// de la passer à 115 200 bauds : carte figée). Rien n'est écrit une fois la
// fermeture demandée.
func (l *link) write(data []byte) *end {
	select {
	case <-l.stop:
		return &end{}
	default:
	}
	wait := l.m.writeTimeout(len(data))
	if err := l.port.SetWriteDeadline(time.Now().Add(wait)); err != nil {
		return &end{block: StateLost, reason: "délai d'écriture : " + err.Error()}
	}
	// Fermeture demandée entre-temps : cutOnStop a peut-être déjà coupé,
	// avant le délai posé ci-dessus.
	select {
	case <-l.stop:
		return &end{}
	default:
	}
	if _, err := l.port.Write(data); err != nil {
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return &end{retry: StateFrozen, reason: fmt.Sprintf("écriture bloquée plus de %s", wait.Round(100*time.Millisecond))}
		}
		return &end{block: StateLost, reason: "écriture : " + err.Error()}
	}
	return nil
}

// focusResult : le détail calculé pour une génération de focus.
type focusResult struct {
	gen uint64
	in  protocol.FocusInput
}

// onFocus : l'écran ouvre (ou ferme, id vide) le détail d'une session.
// Ignoré sans Manager.Detail ou si la rubrique session_focus n'est pas
// envoyée à cet écran. Un instantané part tout de suite (« chargement… »),
// le détail suit.
func (l *link) onFocus(f protocol.FocusRequest) *end {
	if f.SessionID == "" { // fermer : toujours accepté
		if l.focusID == "" {
			return nil
		}
		l.clearFocus()
		return l.send()
	}
	if l.m.Detail == nil || !l.settings.Sections[protocol.SectionSessionFocus] {
		return nil
	}
	l.clearFocus()
	l.focusID = f.SessionID
	l.focusIn = &protocol.FocusInput{SessionID: f.SessionID, Loading: true}
	l.lastDetailSend = time.Time{} // son premier détail part tout de suite
	l.fetch()
	return l.send()
}

// fetch lance le calcul du détail de la session ouverte, hors de la
// boucle (un seul à la fois, FocusTimeout au plus) ; son résultat revient
// par detailCh. Sans focus, ou calcul déjà en cours : rien.
func (l *link) fetch() {
	if l.focusID == "" || l.fetching {
		return
	}
	l.fetching, l.lastFetch = true, l.m.now()
	gen, id, ch, quit := l.focusGen, l.focusID, l.detailCh, l.quit
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), FocusTimeout)
		d, err := l.m.Detail(ctx, id)
		cancel()
		select {
		case ch <- focusResult{gen: gen, in: protocol.FocusInput{SessionID: id, Detail: d, Err: err}}:
		case <-quit:
		}
	}()
}

// onDetail : un détail calculé. D'un focus passé : jeté, et le calcul du
// focus courant lancé. Inchangé : rien. Changé : envoyé, au plus un
// instantané dû au détail par FocusEvery (sinon au prochain check).
func (l *link) onDetail(fr focusResult) *end {
	l.fetching = false
	if fr.gen != l.focusGen {
		l.fetch()
		return nil
	}
	if l.focusIn != nil && !l.focusIn.Loading && reflect.DeepEqual(*l.focusIn, fr.in) {
		return nil
	}
	l.focusIn = &fr.in
	if l.pending > 0 {
		l.dirty = true // décision en cours : l'instantané suivra son result
		return nil
	}
	now := l.m.now()
	if now.Sub(l.lastDetailSend) < FocusEvery {
		l.detailDirty = true
		return nil
	}
	l.lastDetailSend = now
	return l.send()
}

// clearFocus oublie le focus : un calcul en cours sera jeté (génération).
func (l *link) clearFocus() {
	l.focusID, l.focusIn, l.detailDirty = "", nil, false
	l.focusGen++
}
