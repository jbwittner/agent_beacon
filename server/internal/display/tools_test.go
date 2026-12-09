package display

import (
	"maps"
	"reflect"
	"testing"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

func TestCountsActivity(t *testing.T) {
	for _, c := range []struct {
		c    Counts
		want string
	}{
		{Counts{}, "idle"},
		{Counts{Running: 2}, "running"},
		{Counts{Running: 1, Waiting: 1}, "waiting"},
	} {
		if got := c.c.Activity(); got != c.want {
			t.Errorf("%+v : %q, attendu %q", c.c, got, c.want)
		}
	}
}

func TestProviderCounts(t *testing.T) {
	got := ProviderCounts([]core.Session{
		{Provider: "claude", State: core.Running},
		{Provider: "claude", State: core.Waiting},
		{Provider: "claude", State: core.Done},
		{Provider: "copilot", State: core.Failed},
		{Provider: "", State: core.Running},
	})
	want := map[string]Counts{"claude": {Running: 1, Waiting: 1}}
	if !maps.Equal(got, want) {
		t.Errorf("%v, attendu %v", got, want)
	}
}

func TestToolsOrdreEtDefauts(t *testing.T) {
	snap := core.Snapshot{
		Sources: []core.SourceInfo{
			{Name: "claude-code", Health: core.Health{State: core.OK}},
			{Name: "opencode", Health: core.Health{State: core.Error}},
			{Name: "demo", Health: core.Health{State: core.OK}},
		},
		Sessions: []core.Session{
			{Tool: "claude-code", Provider: "claude", State: core.Waiting},
			{Tool: "claude-code", Provider: "claude", State: core.Done},
		},
	}
	// claude-code (sessions), opencode (source en erreur mais pas arrêtée :
	// fournisseur par défaut), pas de « demo » (source qui n'est pas un outil).
	want := []ToolView{
		{Tool: "claude-code", Name: "Claude Code", Providers: []string{"claude"}, Counts: Counts{Waiting: 1}},
		{Tool: "opencode", Name: "opencode", Providers: []string{"copilot"}},
	}
	if got := Tools(snap); !reflect.DeepEqual(got, want) {
		t.Errorf("%+v\nattendu %+v", got, want)
	}
}

func TestToolsSourceArreteeSansSession(t *testing.T) {
	snap := core.Snapshot{Sources: []core.SourceInfo{{Name: "opencode", Health: core.Health{State: core.Stopped}}}}
	if got := Tools(snap); len(got) != 0 {
		t.Errorf("%+v, attendu aucun outil", got)
	}
}

func TestToolsFournisseurInconnu(t *testing.T) {
	snap := core.Snapshot{Sessions: []core.Session{
		{Tool: "opencode", Provider: "openai", State: core.Running},
		{Tool: "opencode", Provider: "copilot", State: core.Done},
		{Tool: "aider", Provider: "", State: core.Running},
	}}
	want := []ToolView{
		{Tool: "opencode", Name: "opencode", Providers: []string{"copilot", "openai"}, Counts: Counts{Running: 1}},
		{Tool: "aider", Name: "aider", Providers: []string{}, Counts: Counts{Running: 1}},
	}
	if got := Tools(snap); !reflect.DeepEqual(got, want) {
		t.Errorf("%+v\nattendu %+v", got, want)
	}
}

func TestVia(t *testing.T) {
	for _, c := range []struct{ tool, provider, want string }{
		{"claude-code", "claude", ""},
		{"opencode", "copilot", ""},
		{"opencode", "claude", "via Claude"},
		{"opencode", "", ""},
		{"autre", "copilot", "via Copilot"},
	} {
		if got := Via(c.tool, c.provider); got != c.want {
			t.Errorf("Via(%q, %q) = %q, attendu %q", c.tool, c.provider, got, c.want)
		}
	}
}
