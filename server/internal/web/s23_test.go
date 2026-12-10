package web

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/jbwittner/agent_beacon/server/internal/link"
)

// POST /api/afficheur : libérer et reprendre un port avec le jeton
// d'acces.json (./dev.sh flash, agent-beacon afficheur). Les refus communs
// aux routes à jeton (sans jeton, Origin, pas du JSON) sont dans
// TestActionsNeedToken.
func TestAPIDisplayPort(t *testing.T) {
	s, _, links, _ := displaySetup(t)
	s.Token = testToken
	cases := []struct {
		body string
		code int
		want string
	}{
		{`pas du json`, http.StatusBadRequest, "illisible"},
		{`{"op":"casser","port":"` + portD + `"}`, http.StatusBadRequest, "casser"},
		{`{"op":"liberer"}`, http.StatusBadRequest, "port"},
		{`{"op":"liberer","port":"` + portInconnu + `"}`, http.StatusNotFound, portInconnu},
		{`{"op":"liberer","port":"` + portD + `"}`, http.StatusOK, `"ok":true`},
		{`{"op":"reprendre","port":"` + portD + `"}`, http.StatusOK, `"ok":true`},
	}
	for _, c := range cases {
		w := post(t, s, DisplayPath, c.body, bearer)
		if w.Code != c.code || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("%s : %d %s", c.body, w.Code, w.Body.String())
		}
	}
	calls := links.Calls()
	for _, want := range []string{"liberer-port " + portD, "reprendre-port " + portD} {
		if !slices.Contains(calls, want) {
			t.Errorf("%q non demandé : %v", want, calls)
		}
	}

	s.Links = nil
	if w := post(t, s, DisplayPath, `{"op":"liberer","port":"`+portD+`"}`, bearer); w.Code != http.StatusServiceUnavailable {
		t.Errorf("sans gestionnaire : %d %s", w.Code, w.Body.String())
	}
}

// Un port libéré pour flasher, même sans écran reconnu (firmware d'essai,
// carte qui démarre), a son bouton Reprendre dans la table des ports.
func TestDisplayReleasedPortRow(t *testing.T) {
	s, _, links, _ := displaySetup(t)
	links.mu.Lock()
	links.status[3] = link.Status{Port: portD, State: link.StateReleased, Reason: link.ReasonFlash}
	links.mu.Unlock()
	row := portRow(t, displaysPage(t, s), portD)
	wantIn(t, "port libéré", row, "libéré", link.ReasonFlash, `"op":"reprendre-port","port":"/dev/cu.usbmodemD"`, "Reprendre")
	wantNotIn(t, "port libéré", row, `"op":"reessayer"`)

	if w := action(t, s, ActionDisplay, url.Values{"op": {"reprendre-port"}, "port": {portD}}, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "repris") {
		t.Errorf("reprendre-port : %d %s", w.Code, w.Body.String())
	}
	if !slices.Contains(links.Calls(), "reprendre-port "+portD) {
		t.Errorf("non demandé : %v", links.Calls())
	}
}

// Ouverture bloquée dans le pilote : badge d'erreur et consigne de
// rebrancher ; ouverture en cours : badge d'attente.
func TestDisplayOpenStuckRow(t *testing.T) {
	s, _, links, _ := displaySetup(t)
	links.mu.Lock()
	links.status[3] = link.Status{Port: portD, State: link.StateOpenStuck, Reason: link.ReasonOpenStuck}
	links.mu.Unlock()
	wantIn(t, "ouverture bloquée", portRow(t, displaysPage(t, s), portD), `badge error">ouverture bloquée`, "débrancher et rebrancher")
	links.mu.Lock()
	links.status[3] = link.Status{Port: portD, State: link.StateOpening}
	links.mu.Unlock()
	wantIn(t, "ouverture", portRow(t, displaysPage(t, s), portD), `badge starting">ouverture du port`)
}
