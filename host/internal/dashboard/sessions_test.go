package dashboard

import (
	"encoding/json"
	"testing"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/agents"
	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

func TestSessions(t *testing.T) {
	view := buildSessions([]agents.Session{
		{Tool: "Claude Code", Provider: quota.Claude, Project: "agent_beacon", Name: "revue", State: agents.SessionPermission, Since: t0.Add(-2 * time.Minute)},
		{Tool: "OpenCode", Provider: quota.Copilot, Project: "site-vitrine", State: agents.SessionDone, Since: t0.Add(-75 * time.Minute)},
	}, true, t0)
	want := []SessionView{
		{"Claude Code", "Claude", "agent_beacon", "revue", agents.SessionPermission, "autorisation demandée", "depuis 2 min"},
		{"OpenCode", "Copilot", "site-vitrine", "sans nom", agents.SessionDone, "terminé", "il y a 1 h 15"},
	}
	if view.Note != "" || len(view.List) != len(want) {
		t.Fatalf("vue : %+v", view)
	}
	for i := range want {
		if view.List[i] != want[i] {
			t.Errorf("%d : %+v\nattendu %+v", i, view.List[i], want[i])
		}
	}
	if v := buildSessions(nil, true, t0); v.Note != "aucune session ouverte" || v.List == nil {
		t.Errorf("sans session : %+v", v)
	}
	if v := buildSessions(nil, false, t0); v.Note != "non suivies (config.json)" {
		t.Errorf("non suivies : %+v", v)
	}
}

func TestStateCarriesSessions(t *testing.T) {
	s := newServer()
	s.Sessions = func() []agents.Session {
		return []agents.Session{{Tool: "Claude Code", Provider: quota.Claude, State: agents.SessionBusy, Since: t0}}
	}
	var page Page
	if err := json.Unmarshal(get(s, "http://127.0.0.1:7342/v1/state").Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Sessions.List) != 1 || page.Sessions.List[0].Label != "travaille" {
		t.Errorf("sessions : %+v", page.Sessions)
	}
}
