package web

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
)

// S18 : tableaux triables et filtrables, dates avec le jour, dernière
// activité des sessions.
func TestTablesSortableAndDated(t *testing.T) {
	s, src, _ := setup(t)
	sink := src.Sink()
	started := t0.Add(-26 * time.Hour) // la veille
	sink.Session(core.Session{ID: "s1", Project: "beacon", State: core.Waiting, Started: started, Activity: t0.Add(-3 * time.Minute), ContextTokens: 1234})
	sink.Session(core.Session{ID: "s2", Project: "autre", State: core.Running}) // activité inconnue
	sink.Request(core.Request{ID: "r1", SessionID: "s1", Kind: core.Permission, Text: "ls"})
	body := get(t, s, "GET", "127.0.0.1:7342", "/").Body.String()
	for _, want := range []string{
		`data-tableau="sessions"`, `data-tableau="demandes"`, `data-tableau="notifications"`,
		`<th class="triable">Session</th>`, `id="filtre-sessions"`, `data-filtre="sessions"`, `autocomplete="off"`,
		`data-tri="1234"`, `data-tri="` + strconv.FormatInt(started.UnixMilli(), 10) + `"`,
		"hier " + started.Local().Format("15:04"), // le jour est dit
		`title="` + jours[started.Local().Weekday()],
		"il y a 3 min", // dernière activité
		"(vue)",        // s2 : changement vu par le serveur
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page sans %q", want)
		}
	}
	if strings.Contains(body, "Mise à jour</th>") {
		t.Error("ancienne colonne « Mise à jour »")
	}
	status := get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String()
	if !strings.Contains(status, `data-tableau="sources"`) || !strings.Contains(status, `id="filtre-sources"`) {
		t.Error("tableau des sources sans tri ni filtre")
	}
}
