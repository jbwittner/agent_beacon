// Package agents compte les agents qui travaillent sur le PC, par outil :
// sessions Claude Code et sessions OpenCode en train de répondre. Le Beacon
// l'affiche sur l'écran du fournisseur correspondant : Claude Code sur
// l'écran Claude, OpenCode sur l'écran du fournisseur de son modèle (GitHub
// Copilot → Copilot ; les autres ne sont pas comptés).
//
// Il suit aussi leurs notifications : autorisation demandée, question posée,
// tour terminé ou en échec (voir tracker).
//
// Rien ne sort de la machine :
//
//   - Claude Code écrit ~/.claude/sessions/<pid>.json (format non documenté) :
//     `status` vaut "busy" pendant qu'il travaille, "waiting" quand il attend
//     l'utilisateur (raison dans `waitingFor`), "idle" au repos. Un fichier
//     dont le processus n'existe plus (plantage) est ignoré ;
//   - OpenCode 2.x : son service local liste les sessions actives, leur
//     modèle et ce qu'elles attendent (voir OpenCode).
package agents

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/claude"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/protocol"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

// DefaultEvery : intervalle entre deux relevés. Quelques fichiers de moins
// d'un Ko et une requête locale : relever souvent ne coûte rien, et le Beacon
// suit un agent qui démarre ou s'arrête en deux secondes au plus.
const DefaultEvery = 2 * time.Second

// Counter relève les agents en cours et garde le dernier compte.
type Counter struct {
	ClaudeDir string             // sessions de Claude Code ; vide : non comptées
	OpenCode  *OpenCode          // nil : non comptées
	Every     time.Duration      // zéro : DefaultEvery
	Alive     func(pid int) bool // nil : processAlive
	Log       *log.Logger        // erreurs de relevé, une fois chacune ; nil : aucun log
	// Muted : sortes de notifications non transmises au Beacon (ni
	// apparition ni levée), ni journalisées.
	Muted map[Kind]bool

	scanned bool
	last    time.Time
	counts  Counts
	lastErr string
	tracker tracker
	outbox  map[string]*outbox // par fournisseur : événements pas encore envoyés

	mu       sync.Mutex // sessions : lues par le tableau de bord, autre goroutine
	sessions []Session
}

// Counts : agents en cours, par écran du Beacon. Claude : sessions Claude
// Code ; Copilot : sessions OpenCode sur un modèle GitHub Copilot.
type Counts struct {
	Claude  int
	Copilot int
}

func (c Counts) String() string {
	return fmt.Sprintf("Claude %d, Copilot %d", c.Claude, c.Copilot)
}

// Default prépare le comptage aux emplacements habituels :
// $CLAUDE_CONFIG_DIR/sessions (sinon ~/.claude/sessions) et le service
// OpenCode de l'utilisateur.
func Default(logger *log.Logger) (*Counter, error) {
	claudeDir, err := claude.ConfigDir()
	if err != nil {
		return nil, err
	}
	serviceFile, err := OpenCodeServiceFile()
	if err != nil {
		return nil, err
	}
	return &Counter{
		ClaudeDir: filepath.Join(claudeDir, "sessions"),
		OpenCode:  &OpenCode{ServiceFile: serviceFile},
		Log:       logger,
	}, nil
}

// Refresh relève les agents si l'intervalle est écoulé. Vrai quand le
// compte a changé ou qu'un événement de notification attend : le Beacon
// doit le recevoir sans attendre le battement.
func (c *Counter) Refresh(now time.Time) bool {
	every := c.Every
	if every <= 0 {
		every = DefaultEvery
	}
	if c.scanned && now.Sub(c.last) < every && now.After(c.last) {
		return c.pending() // reste d'une ligne pleine : part au prochain envoi
	}
	c.scanned, c.last = true, now
	busy, observed, others := c.claudeCode()
	counts := Counts{Claude: busy}
	c.push(c.tracker.update(claudePrefix, observed, now))
	seen := slices.Concat(observed, others)
	if c.OpenCode != nil {
		// En erreur, zéro : l'écran n'affiche rien plutôt qu'un faux compte.
		// Les sessions suivies et leurs notifications sont gardées, sans
		// événement : au retour, pas de fausse fin.
		scan, err := c.OpenCode.scan(c.tracker.keys(openCodePrefix))
		c.report(err)
		if err == nil {
			counts.Claude += scan.counts[quota.Claude]
			counts.Copilot += scan.counts[quota.Copilot]
			c.push(c.tracker.update(openCodePrefix, scan.observed, now))
			seen = append(seen, scan.observed...)
		}
	}
	c.list(seen, now)
	changed := counts != c.counts
	c.counts = counts
	return changed || c.pending()
}

// outbox : événements de notification d'un fournisseur pas encore envoyés.
// Chacun part une seule fois : perdu en route, il est perdu.
type outbox struct {
	added   []protocol.Notice
	cleared []uint32
}

// Événements gardés au plus par fournisseur, Beacon débranché : au-delà, les
// plus anciens sont oubliés.
const (
	maxPendingAdded   = 16
	maxPendingCleared = 32
)

// push met les événements dans la file de leur fournisseur et les journalise.
// Une notification levée avant d'être partie ne part pas du tout.
func (c *Counter) push(changes []change) {
	for _, ch := range changes {
		if c.Muted[ch.notice.kind] {
			continue
		}
		c.logChange(ch)
		if c.outbox == nil {
			c.outbox = map[string]*outbox{}
		}
		box := c.outbox[ch.obs.provider]
		if box == nil {
			box = &outbox{}
			c.outbox[ch.obs.provider] = box
		}
		if ch.added {
			box.added = append(box.added, protocol.Notice{
				Kind:    ch.notice.kind.wire(),
				Project: ch.obs.project,
				Session: ch.obs.session,
				Since:   ch.notice.since,
				Seq:     ch.notice.seq,
			})
			box.added = box.added[max(len(box.added)-maxPendingAdded, 0):]
			continue
		}
		if i := slices.IndexFunc(box.added, func(n protocol.Notice) bool { return n.Seq == ch.notice.seq }); i >= 0 {
			box.added = slices.Delete(box.added, i, i+1)
			continue
		}
		box.cleared = append(box.cleared, ch.notice.seq)
		box.cleared = box.cleared[max(len(box.cleared)-maxPendingCleared, 0):]
	}
}

func (c *Counter) pending() bool {
	for _, box := range c.outbox {
		if len(box.added) > 0 || len(box.cleared) > 0 {
			return true
		}
	}
	return false
}

// TakeNotices rend les événements de `provider` à mettre sur sa prochaine
// ligne (protocol.MaxNotices apparues et protocol.MaxNoticeClears levées au
// plus) et les oublie : chacun n'est envoyé qu'une fois. Le reste attend la
// ligne suivante (Refresh le signale).
func (c *Counter) TakeNotices(provider string) (added []protocol.Notice, cleared []uint32) {
	box := c.outbox[provider]
	if box == nil {
		return nil, nil
	}
	n := min(len(box.added), protocol.MaxNotices)
	added, box.added = slices.Clone(box.added[:n]), box.added[n:]
	n = min(len(box.cleared), protocol.MaxNoticeClears)
	cleared, box.cleared = slices.Clone(box.cleared[:n]), box.cleared[n:]
	return added, cleared
}

// logChange : une ligne par notification qui apparaît ou est levée.
func (c *Counter) logChange(ch change) {
	if c.Log == nil {
		return
	}
	if ch.added {
		c.Log.Printf("notification %s : %s, %s", providerName(ch.obs.provider), ch.notice.kind, describeSession(ch.obs))
	} else {
		c.Log.Printf("notification %s levée : %s", providerName(ch.obs.provider), describeSession(ch.obs))
	}
}

func providerName(provider string) string {
	if provider == quota.Copilot {
		return "Copilot"
	}
	return "Claude"
}

func describeSession(o observation) string {
	switch {
	case o.project == "" && o.session == "":
		return "session sans nom"
	case o.session == "":
		return o.project
	case o.project == "":
		return o.session
	}
	return o.project + " (" + o.session + ")"
}

// LastError : erreur du dernier relevé d'OpenCode ; vide : réussi.
func (c *Counter) LastError() string { return c.lastErr }

// Counts rend le dernier compte (zéro avant le premier Refresh).
func (c *Counter) Counts() Counts { return c.counts }

// Busy : agents en cours à afficher sur l'écran de `provider`.
func (c *Counter) Busy(provider string) int {
	if provider == quota.Copilot {
		return c.counts.Copilot
	}
	return c.counts.Claude
}

// report journalise une erreur de relevé la première fois, et son retour à
// la normale.
func (c *Counter) report(err error) {
	text := ""
	if err != nil {
		text = err.Error()
	}
	if text == c.lastErr || c.Log == nil {
		c.lastErr = text
		return
	}
	if err != nil {
		c.Log.Printf("agents OpenCode : %v (comptés 0)", err)
	} else {
		c.Log.Printf("agents OpenCode : relevé rétabli")
	}
	c.lastErr = text
}

// Préfixes des sessions suivies, par outil.
const (
	claudePrefix   = "cc:"
	openCodePrefix = "oc:"
)

// waitingForPermission : valeurs de `waitingFor` qui demandent une
// autorisation. Toute autre attente (« input needed », « dialog open »,
// valeur inconnue) est une question.
var waitingForPermission = map[string]bool{
	"permission prompt": true,
	"sandbox request":   true,
	"worker request":    true,
}

// claudeCode compte les sessions Claude Code "busy" dont le processus vit
// encore, et observe les sessions interactives pour leurs notifications ;
// `others` : les autres sessions vivantes (claude -p, SDK…), pour la liste
// du tableau de bord seulement. Dossier absent (Claude Code jamais lancé) ou
// fichier illisible : rien.
func (c *Counter) claudeCode() (busy int, observed, others []observation) {
	if c.ClaudeDir == "" {
		return 0, nil, nil
	}
	paths, _ := filepath.Glob(filepath.Join(c.ClaudeDir, "*.json"))
	alive := c.Alive
	if alive == nil {
		alive = processAlive
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue // supprimé entre-temps
		}
		var session struct {
			PID             int    `json:"pid"`
			Kind            string `json:"kind"`
			Name            string `json:"name"`
			CWD             string `json:"cwd"`
			Status          string `json:"status"`
			WaitingFor      string `json:"waitingFor"`
			StatusUpdatedAt int64  `json:"statusUpdatedAt"`
		}
		if json.Unmarshal(data, &session) != nil || session.PID <= 0 || !alive(session.PID) {
			continue
		}
		if session.Status == "busy" {
			busy++
		}
		o := observation{
			key:      claudePrefix + strconv.Itoa(session.PID),
			provider: quota.Claude,
			project:  projectName(session.CWD),
			session:  session.Name,
			state:    idle,
			end:      Done,
		}
		if session.StatusUpdatedAt > 0 {
			o.since = time.UnixMilli(session.StatusUpdatedAt)
		}
		switch session.Status {
		case "busy":
			o.state = working
		case "waiting":
			o.state, o.wait = waiting, Question
			if waitingForPermission[session.WaitingFor] {
				o.wait = Permission
			}
			o.marker = session.WaitingFor + "@" + strconv.FormatInt(session.StatusUpdatedAt, 10)
		}
		// claude -p, SDK… : personne n'attend devant l'écran.
		if session.Kind != "" && session.Kind != "interactive" {
			others = append(others, o)
			continue
		}
		observed = append(observed, o)
	}
	return busy, observed, others
}

// projectName : nom du dossier de travail, sans son chemin.
func projectName(dir string) string {
	if dir == "" {
		return ""
	}
	return filepath.Base(dir)
}
