package claude

import (
	"context"
	"path/filepath"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// loop relève sessions/<pid>.json et les transcripts à chaque intervalle,
// et relit au plus tôt les transcripts des sessions qui viennent d'envoyer
// un événement.
func (s *Source) loop(ctx context.Context, wake <-chan struct{}) {
	every := s.Every
	if every <= 0 {
		every = DefaultEvery
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	s.scan(time.Now())
	s.refresh(true)
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			s.scan(now)
			s.refresh(true)
		case <-wake:
			s.refresh(false)
		}
	}
}

func (s *Source) alive(pid int) bool {
	if s.Alive != nil {
		return s.Alive(pid)
	}
	return processAlive(pid)
}

// scan relève sessions/<pid>.json : amorce les sessions vivantes inconnues
// (ouvertes avant le serveur, ou sans hooks), rattache leur processus aux
// sessions connues, et ferme celles dont le processus est mort ou est passé
// à une autre session (/clear) sans SessionEnd.
func (s *Source) scan(now time.Time) {
	s.mu.Lock()
	s.init()
	for id, t := range s.ended {
		if now.Sub(t) > endedKeep {
			delete(s.ended, id)
		}
	}
	s.mu.Unlock()
	if s.ClaudeDir == "" {
		return
	}
	files, unreadable := pidFiles(filepath.Join(s.ClaudeDir, "sessions"))
	alive := map[int]bool{}
	isAlive := func(pid int) bool {
		v, ok := alive[pid]
		if !ok {
			v = s.alive(pid)
			alive[pid] = v
		}
		return v
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for id, x := range s.sessions {
		if x.pid == 0 || unreadable[x.pid] {
			continue
		}
		f, ok := files[x.pid]
		switch {
		case ok && f.SessionID == id && isAlive(x.pid):
			continue
		case !ok && isAlive(x.pid):
			continue // fichier retiré, processus encore là : à la sortie
		case ok && f.SessionID != id:
			s.logf("claude-code : session %s fermée : le processus %d est passé à la session %s", id, x.pid, f.SessionID)
		default:
			s.logf("claude-code : session %s fermée : processus %d terminé sans SessionEnd", id, x.pid)
		}
		s.answered(event{SessionID: id, Name: "fin du processus"}, func(*pending) bool { return true })
		s.close(id)
	}
	for pid, f := range files {
		if !validID.MatchString(f.SessionID) || !isAlive(pid) {
			continue
		}
		if _, ok := s.ended[f.SessionID]; ok {
			continue
		}
		x, known := s.sessions[f.SessionID]
		if !known {
			x = &session{Session: core.Session{ID: f.SessionID, Tool: Tool, Provider: "claude"}}
			// État au moment de l'amorçage ; les hooks le tiennent ensuite.
			switch f.Status {
			case "busy":
				x.base = core.Running
			case "waiting":
				x.base = core.Waiting
			default:
				x.base = core.Done
			}
			if f.Cwd != "" {
				x.Project = filepath.Base(f.Cwd)
			}
			s.sessions[f.SessionID] = x
			s.logf("claude-code : session %s amorcée depuis sessions/%d.json (%s)", f.SessionID, pid, or(f.Status, "état inconnu"))
		}
		before := x.Session
		x.pid, x.pidFile = pid, f
		if x.transcriptPath == "" {
			x.transcriptPath = findTranscript(s.ClaudeDir, f.Cwd, f.SessionID)
		}
		x.derive()
		if !known || x.Session != before || s.state(x) != x.State {
			s.publish(x)
		}
	}
}

// refresh relit les transcripts : tous (relevé), ou seulement ceux des
// sessions qui viennent d'envoyer un événement. Les lectures se font hors
// verrou.
func (s *Source) refresh(all bool) {
	type job struct{ id, path string }
	var jobs []job
	s.mu.Lock()
	s.init()
	for id, x := range s.sessions {
		if x.transcriptPath != "" && (all || s.dirty[id]) {
			jobs = append(jobs, job{id, x.transcriptPath})
		}
	}
	clear(s.dirty)
	if all && s.readers != nil {
		for id := range s.readers {
			if _, ok := s.sessions[id]; !ok {
				delete(s.readers, id) // session fermée
			}
		}
	}
	s.mu.Unlock()

	if s.readers == nil {
		s.readers = map[string]*transcript{}
	}
	for _, j := range jobs {
		r := s.readers[j.id]
		if r == nil || r.path != j.path {
			r = &transcript{path: j.path}
			s.readers[j.id] = r
		}
		info, act, err := r.read()
		if err != nil {
			if msg := err.Error(); msg != r.lastErr {
				r.lastErr = msg
				s.logf("claude-code : transcript de %s illisible : %v", j.id, err)
			}
			continue
		}
		r.lastErr = ""
		// Session neuve sur un lecteur déjà avancé (relancée par SessionStart
		// juste après SessionEnd, avant que le relevé n'oublie le lecteur) :
		// rien de neuf dans le fichier, mais ses informations et son détail
		// sont repris du lecteur.
		s.mu.Lock()
		if x, ok := s.sessions[j.id]; ok && x.transcriptPath == j.path {
			if act || (x.detail.Updated.IsZero() && !r.act.updated.IsZero()) {
				// Le détail n'est lu qu'à la demande (Detail) : son changement
				// ne réveille pas le cœur.
				x.detail = r.act.detail()
			}
			if info || (x.info == transcriptInfo{} && r.info != transcriptInfo{}) {
				x.info = r.info
				x.derive()
				s.publish(x)
			}
		}
		s.mu.Unlock()
	}
}
