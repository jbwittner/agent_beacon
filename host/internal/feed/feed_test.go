package feed

import (
	"bytes"
	"errors"
	"log"
	"strings"
	"testing"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

var t0 = time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)

// fakeSource rend ce que le test lui donne, une fois.
type fakeSource struct {
	snap    *quota.Snapshot
	changed bool
	err     error
}

func (s *fakeSource) Refresh(time.Time) (bool, []string, error) {
	changed := s.changed
	s.changed = false
	return changed, nil, s.err
}

func (s *fakeSource) Current() *quota.Snapshot { return s.snap }

func newFeed(src *fakeSource) (*Feed, *bytes.Buffer) {
	var logs bytes.Buffer
	return New(src, "API de test", 5*time.Minute, log.New(&logs, "", 0)), &logs
}

func TestNoDataThenSnapshot(t *testing.T) {
	src := &fakeSource{}
	f, logs := newFeed(src)
	f.Refresh(t0)
	if line := f.Line(t0); line != "{}" {
		t.Errorf("sans donnée : %s", line)
	}
	if !strings.Contains(logs.String(), "aucune mesure valide") {
		t.Errorf("état initial non journalisé : %q", logs.String())
	}

	src.snap = &quota.Snapshot{Provider: "claude", AcquiredAt: t0, FiveHour: &quota.Window{Used: 0.5}}
	src.changed = true
	if !f.Refresh(t0) {
		t.Error("un nouvel instantané doit partir tout de suite")
	}
	if line := f.Line(t0); !strings.Contains(line, `"used":0.5`) {
		t.Errorf("instantané non transmis : %s", line)
	}
}

func TestBecomingStaleIsSentImmediately(t *testing.T) {
	src := &fakeSource{snap: &quota.Snapshot{Provider: "claude", AcquiredAt: t0,
		FiveHour: &quota.Window{Used: 0.5}}}
	f, logs := newFeed(src)
	f.Refresh(t0)
	if f.Refresh(t0.Add(time.Minute)) {
		t.Error("rien n'a changé : pas d'émission anticipée")
	}
	if !f.Refresh(t0.Add(6 * time.Minute)) {
		t.Error("le passage à périmé doit partir sans attendre le battement")
	}
	if line := f.Line(t0.Add(6 * time.Minute)); !strings.Contains(line, `"five_hour":null`) {
		t.Errorf("mesure périmée envoyée comme actuelle : %s", line)
	}
	if !strings.Contains(logs.String(), "mesure périmée (6m0s, limite 5m0s)") {
		t.Errorf("passage à périmé non journalisé : %q", logs.String())
	}
	if f.Refresh(t0.Add(7 * time.Minute)) {
		t.Error("déjà périmé : pas de nouvelle émission anticipée")
	}
}

func TestSameErrorLoggedOnce(t *testing.T) {
	src := &fakeSource{err: errors.New("fichier introuvable")}
	f, logs := newFeed(src)
	for range 5 {
		f.Refresh(t0)
	}
	if n := strings.Count(logs.String(), "fichier introuvable"); n != 1 {
		t.Errorf("erreur journalisée %d fois, attendu 1 : %q", n, logs.String())
	}
}

func TestDescribe(t *testing.T) {
	if got := Describe(nil); got != "aucun" {
		t.Errorf("Describe(nil) = %q", got)
	}
	got := Describe(&quota.Snapshot{Test: true, AcquiredAt: t0, FiveHour: &quota.Window{Used: 0.62}})
	for _, part := range []string{"données de test", "5 h used=0.62", "7 jours absente"} {
		if !strings.Contains(got, part) {
			t.Errorf("%q ne contient pas %q", got, part)
		}
	}
}
