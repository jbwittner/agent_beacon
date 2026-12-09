package display

import (
	"slices"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// Counts : sessions qui travaillent (running) et qui attendent une réponse
// (waiting) ; les sessions au repos ou en échec n'y comptent pas.
type Counts struct {
	Running int `json:"running"`
	Waiting int `json:"waiting"`
}

// Activity : ce que fait le groupe, le plus urgent l'emporte : « waiting »
// (au moins une attend), « running » (au moins une travaille), « idle ».
// Les écrans animent les mascottes d'après lui.
func (c Counts) Activity() string {
	switch {
	case c.Waiting > 0:
		return "waiting"
	case c.Running > 0:
		return "running"
	}
	return "idle"
}

func (c *Counts) add(s core.Session) {
	switch s.State {
	case core.Running:
		c.Running++
	case core.Waiting:
		c.Waiting++
	}
}

// ProviderCounts : sessions actives par fournisseur (comme Agents, en
// séparant celles qui attendent) ; une session sans fournisseur ne compte
// pour aucun.
func ProviderCounts(sessions []core.Session) map[string]Counts {
	out := map[string]Counts{}
	for _, s := range sessions {
		if s.Provider == "" || (s.State != core.Running && s.State != core.Waiting) {
			continue
		}
		c := out[s.Provider]
		c.add(s)
		out[s.Provider] = c
	}
	return out
}

// ToolView : un outil d'agent suivi, pour les onglets du CrowPanel.
type ToolView struct {
	Tool string `json:"tool"` // « claude-code »
	Name string `json:"name"` // « Claude Code »
	// Providers : fournisseurs dont la page de l'outil montre les quotas :
	// ceux de ses sessions, sinon celui que l'outil utilise par défaut ;
	// Claude, Copilot, puis les autres par nom.
	Providers []string `json:"providers"`
	Counts
}

// knownTools : outils connus, dans l'ordre des onglets, avec leur nom et le
// fournisseur qu'ils utilisent par défaut.
var knownTools = []struct{ tool, name, provider string }{
	{"claude-code", "Claude Code", "claude"},
	{"opencode", "opencode", "copilot"},
}

func knownTool(tool string) (name, provider string, ok bool) {
	for _, k := range knownTools {
		if k.tool == tool {
			return k.name, k.provider, true
		}
	}
	return "", "", false
}

// Tools : les outils à montrer : chaque outil vu dans les sessions, plus
// chaque outil connu dont la source tourne (pas arrêtée : une source en
// erreur réessaie, son onglet reste). Les outils connus d'abord, dans leur
// ordre, puis les autres par nom.
func Tools(snap core.Snapshot) []ToolView {
	seen := map[string]bool{}
	for _, s := range snap.Sessions {
		if s.Tool != "" {
			seen[s.Tool] = true
		}
	}
	for _, src := range snap.Sources {
		if _, _, ok := knownTool(src.Name); ok && src.Health.State != core.Stopped {
			seen[src.Name] = true
		}
	}
	var order []string
	for _, k := range knownTools {
		if seen[k.tool] {
			order = append(order, k.tool)
		}
	}
	var others []string
	for t := range seen {
		if _, _, ok := knownTool(t); !ok {
			others = append(others, t)
		}
	}
	slices.Sort(others)
	order = append(order, others...)

	out := []ToolView{}
	for _, t := range order {
		v := ToolView{Tool: t, Name: t, Providers: []string{}}
		name, def, known := knownTool(t)
		if known {
			v.Name = name
		}
		providers := map[string]bool{}
		for _, s := range snap.Sessions {
			if s.Tool != t {
				continue
			}
			v.Counts.add(s)
			if s.Provider != "" {
				providers[s.Provider] = true
			}
		}
		v.Providers = sortProviders(providers)
		if len(v.Providers) == 0 && def != "" {
			v.Providers = []string{def}
		}
		out = append(out, v)
	}
	return out
}

// sortProviders : Claude, Copilot, puis les autres par nom.
func sortProviders(set map[string]bool) []string {
	out := []string{}
	for _, p := range []string{"claude", "copilot"} {
		if set[p] {
			out = append(out, p)
		}
	}
	var others []string
	for p := range set {
		if p != "claude" && p != "copilot" {
			others = append(others, p)
		}
	}
	slices.Sort(others)
	return append(out, others...)
}

// Via : « via Copilot » quand une session passe par un autre fournisseur
// que celui que son outil évoque ; vide sinon (ou sans fournisseur).
func Via(tool, provider string) string {
	if provider == "" {
		return ""
	}
	if _, def, ok := knownTool(tool); ok && def == provider {
		return ""
	}
	return "via " + ProviderName(provider)
}
