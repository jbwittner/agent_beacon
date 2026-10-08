package agents

import (
	"os"
	"testing"
	"time"

	"forgejo.wittner.tech/jbwittner/agent_beacon/host/internal/quota"
)

func TestSessionsListedMostUrgentFirst(t *testing.T) {
	c, dir := newCounter(t)
	oc := &fakeOpenCode{
		active:   `{"data":{"ses_a":{"type":"running"}}}`,
		sessions: map[string]string{"ses_a": openCodeSessionJSON("github-copilot", "", "Refonte", "", t0)},
	}
	c.OpenCode = &OpenCode{ServiceFile: serviceFile(t, oc.serve(t).URL, os.Getpid())}
	write(t, dir, "10.json", claudeSession(10, "busy", "", t0.Add(-5*time.Minute)))
	write(t, dir, "11.json", claudeSession(11, "waiting", "permission prompt", t0.Add(-time.Minute)))
	write(t, dir, "12.json", claudeSession(12, "idle", "", t0.Add(-time.Hour)))
	write(t, dir, "13.json", `{"pid":13,"kind":"sdk-cli","cwd":"/tmp/lot","status":"busy"}`)
	refresh(c, t0)

	got := c.Sessions()
	want := []Session{
		{Tool: "Claude Code", Provider: quota.Claude, Project: "agent_beacon", Name: "agent-beacon-11", State: SessionPermission, Since: t0.Add(-time.Minute)},
		{Tool: "Claude Code", Provider: quota.Claude, Project: "agent_beacon", Name: "agent-beacon-10", State: SessionBusy, Since: t0.Add(-5 * time.Minute)},
		{Tool: "Claude Code", Provider: quota.Claude, Project: "lot", State: SessionBusy, Since: t0}, // non interactive : sans date, vue maintenant
		{Tool: "OpenCode", Provider: quota.Copilot, Project: "site-vitrine", Name: "Refonte", State: SessionBusy, Since: t0},
		{Tool: "Claude Code", Provider: quota.Claude, Project: "agent_beacon", Name: "agent-beacon-12", State: SessionIdle, Since: t0.Add(-time.Hour)},
	}
	if len(got) != len(want) {
		t.Fatalf("%d sessions : %+v", len(got), got)
	}
	for i := range want {
		g, w := got[i], want[i]
		g.key, g.Since, w.Since = "", time.Time{}, time.Time{}
		if g != w || !got[i].Since.Equal(want[i].Since) {
			t.Errorf("%d : %+v\nattendu %+v", i, got[i], want[i])
		}
	}

	// Relevé suivant : une session sans date garde son début ; la session
	// OpenCode finie montre sa fin, puis disparaît une fois oubliée.
	oc.active = `{"data":{}}`
	ended := step(1).Add(-time.Second)
	oc.sessions["ses_a"] = openCodeSessionJSON("github-copilot", "", "Refonte", "succeeded", ended)
	refresh(c, step(1))
	byName := map[string]Session{}
	for _, s := range c.Sessions() {
		byName[s.Project+"/"+s.Name] = s
	}
	if s := byName["lot/"]; !s.Since.Equal(t0) {
		t.Errorf("début non gardé : %+v", s)
	}
	if s := byName["site-vitrine/Refonte"]; s.State != SessionDone || !s.Since.Equal(ended) {
		t.Errorf("fin OpenCode : %+v", s)
	}
	delete(oc.sessions, "ses_a")
	refresh(c, step(2))
	for _, s := range c.Sessions() {
		if s.Tool == "OpenCode" {
			t.Errorf("session supprimée encore listée : %+v", s)
		}
	}
}
