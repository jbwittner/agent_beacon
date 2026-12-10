package core_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

var withDetail = core.Capabilities{Detail: true}

// publish publie la session s1 de la source factice.
func (r *rig) publish(t *testing.T) {
	t.Helper()
	if err := r.src.Sink().Session(core.Session{ID: "s1", Tool: "outil", Project: "projet", State: core.Running}); err != nil {
		t.Fatal(err)
	}
}

func TestDetailRoute(t *testing.T) {
	r := start(t, withDetail)
	r.publish(t)
	r.src.SetDetail("s1", core.SessionDetail{Prompt: "p"})
	d, err := r.core.Detail(context.Background(), "essai/s1")
	if err != nil {
		t.Fatal(err)
	}
	if d.Prompt != "p" {
		t.Errorf("prompt %q", d.Prompt)
	}
	if n := r.src.DetailCalls(); n != 1 {
		t.Errorf("%d appels à la source, attendu 1", n)
	}
}

func TestDetailErrors(t *testing.T) {
	cases := []struct {
		name string
		caps core.Capabilities
		id   string
		stop bool
		want error
	}{
		{"session inconnue", withDetail, "essai/inconnue", false, core.ErrUnknownSession},
		{"source sans détail", core.Capabilities{}, "essai/s1", false, core.ErrNoDetail},
		{"source arrêtée", withDetail, "essai/s1", true, core.ErrUnknownSession},
		{"source inconnue", withDetail, "autre/s1", false, core.ErrUnknownSession},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := start(t, tc.caps)
			r.publish(t)
			r.src.SetDetail("s1", core.SessionDetail{Prompt: "p"})
			if tc.stop {
				if err := r.core.SetEnabled("essai", false, "test"); err != nil {
					t.Fatal(err)
				}
				eventually(t, "sessions oubliées", func() bool { return len(r.core.Snapshot().Sessions) == 0 })
			}
			_, err := r.core.Detail(context.Background(), tc.id)
			if !errors.Is(err, tc.want) {
				t.Errorf("erreur %v, attendu %v", err, tc.want)
			}
			if n := r.src.DetailCalls(); n != 0 {
				t.Errorf("%d appels à la source, attendu 0", n)
			}
		})
	}
}

// Le cœur appelle la source hors de son verrou : une source qui relit
// l'état du cœur pendant Detail ne le bloque pas.
func TestDetailOutsideLock(t *testing.T) {
	r := start(t, withDetail)
	r.publish(t)
	r.src.SetDetail("s1", core.SessionDetail{Prompt: "p"})
	r.src.OnDetail(func() { r.core.Snapshot() })
	done := make(chan error, 1)
	go func() {
		_, err := r.core.Detail(context.Background(), "essai/s1")
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("Detail bloqué : appel sous le verrou du cœur")
	}
}
