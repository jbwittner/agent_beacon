package demo_test

import (
	"context"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/sources/demo"
)

// Deux tours complets du scénario passent sans publication refusée, et la
// démo montre au passage sessions, permission et question.
func TestScenarioPlays(t *testing.T) {
	c := core.New(core.Options{RestartDelay: time.Hour})
	if err := c.Add(&demo.Source{Step: time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	changes, unsub := c.Subscribe()
	defer unsub()
	seen := map[string]bool{}
	deadline := time.After(5 * time.Second)
	for !(seen["permission"] && seen["question"] && seen["sessions"] && seen["vide"] && seen["round2"]) {
		select {
		case <-changes:
		case <-deadline:
			t.Fatalf("scénario incomplet : %v", seen)
		}
		snap := c.Snapshot()
		if h := snap.Sources[0].Health; h.State == core.Error {
			t.Fatalf("scénario refusé par le cœur : %s", h.Reason)
		}
		for _, r := range snap.Requests {
			seen[string(r.Kind)] = true
			if r.ID == "demo/p2" {
				seen["round2"] = true
			}
		}
		if len(snap.Sessions) == 3 {
			seen["sessions"] = true
		}
		if seen["sessions"] && len(snap.Sessions) == 0 {
			seen["vide"] = true
		}
	}
}

func TestDecideExecutesNothing(t *testing.T) {
	s := &demo.Source{}
	if err := s.Decide(context.Background(), "p1", core.AllowOnce, ""); err != nil {
		t.Error(err)
	}
	if !s.Capabilities().ReplyPermission || s.Name() != "demo" {
		t.Error("capacités ou nom")
	}
}
