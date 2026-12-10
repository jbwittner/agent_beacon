package demo_test

import (
	"context"
	"errors"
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

// Chaque session publiée a un détail ; une session inconnue n'en a pas.
func TestDemoDetail(t *testing.T) {
	src := &demo.Source{Step: 20 * time.Millisecond}
	if !src.Capabilities().Detail {
		t.Fatal("capacité Detail absente")
	}
	c := core.New(core.Options{RestartDelay: time.Hour})
	if err := c.Add(src); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	seen := map[string]bool{}
	deadline := time.Now().Add(3 * time.Second)
	for len(seen) < 3 && time.Now().Before(deadline) {
		for _, x := range c.Snapshot().Sessions {
			d, err := c.Detail(ctx, x.ID)
			if errors.Is(err, core.ErrUnknownSession) {
				continue // fermée entre-temps
			}
			if err != nil || d.Prompt == "" || len(d.Actions) == 0 {
				t.Fatalf("%s : détail %+v, erreur %v", x.ID, d, err)
			}
			seen[x.ID] = true
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(seen) < 3 {
		t.Errorf("détail vu pour %v seulement", seen)
	}
	if _, err := src.Detail(ctx, "inconnue"); !errors.Is(err, core.ErrUnknownSession) {
		t.Errorf("session inconnue : %v", err)
	}
}
