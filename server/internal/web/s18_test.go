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

// Sessions actives (travaillent, attendent) et au repos dans deux tableaux ;
// les pastilles d'agents vont avec les actives, plus avec les notifications.
func TestActiveAndIdleSessions(t *testing.T) {
	s, src, _ := setup(t)
	sink := src.Sink()
	sink.Session(core.Session{ID: "a", Project: "proj-travaille", State: core.Running, Provider: "claude"})
	sink.Session(core.Session{ID: "b", Project: "proj-attend", State: core.Waiting, Provider: "copilot", Tool: "opencode", Model: "claude-opus-5.5"})
	sink.Session(core.Session{ID: "c", Project: "proj-fini", State: core.Done})
	sink.Session(core.Session{ID: "d", Project: "proj-rate", State: core.Failed})
	body := get(t, s, "GET", "127.0.0.1:7342", "/etat").Body.String()
	active := body[strings.Index(body, `<section class="actives">`):strings.Index(body, `<section class="repos">`)]
	idle := body[strings.Index(body, `<section class="repos">`):]
	idle = idle[:strings.Index(idle, `<p class="maj">`)]
	for _, want := range []string{"proj-travaille", "proj-attend", `data-tableau="sessions"`, `<span class="nb actif">2</span>`, "Agents par abonnement", "via Copilot", "via Claude"} {
		if !strings.Contains(active, want) {
			t.Errorf("sessions en cours sans %q", want)
		}
	}
	for _, want := range []string{"proj-fini", "proj-rate", `data-tableau="repos"`, `id="filtre-repos"`, `<span class="nb">2</span>`} {
		if !strings.Contains(idle, want) {
			t.Errorf("sessions au repos sans %q", want)
		}
	}
	if strings.Contains(active, "proj-fini") || strings.Contains(idle, "proj-travaille") {
		t.Error("session dans le mauvais tableau")
	}
	notices := body[strings.Index(body, "<h2>Notifications"):strings.Index(body, "<h2>Demandes")]
	if strings.Contains(notices, "pastille") {
		t.Error("pastilles d'agents encore avec les notifications")
	}
}

// Abonnements selon l'usage : rien d'office ; ceux des sessions suivies et
// des mesures, y compris un fournisseur autre que Claude et Copilot.
func TestProvidersByUsage(t *testing.T) {
	s, src, _ := setup(t)
	body := get(t, s, "GET", "127.0.0.1:7342", "/").Body.String()
	if strings.Contains(body, "Agents par abonnement") || strings.Contains(body, "<h3>Copilot") || !strings.Contains(body, "Aucun abonnement utilisé ni mesuré") {
		t.Error("abonnements montrés sans usage")
	}
	sink := src.Sink()
	sink.Session(core.Session{ID: "a", Tool: "opencode", Provider: "openai", Model: "gpt-6", State: core.Running})
	sink.Session(core.Session{ID: "b", Tool: "claude-code", Provider: "claude", State: core.Done})
	body = get(t, s, "GET", "127.0.0.1:7342", "/").Body.String()
	for _, want := range []string{"Agents par abonnement : Claude", "OpenAI <span class=\"pastille\">1</span>", "via OpenAI", "En attente de données"} {
		if !strings.Contains(body, want) {
			t.Errorf("page sans %q", want)
		}
	}
	if strings.Contains(body, "<h3>Copilot") || strings.Contains(body, "Copilot <span class=\"pastille") {
		t.Error("Copilot montré sans session ni mesure")
	}
	// OpenAI n'a pas de mesure de quota prévue : pas de carte.
	quotas := body[strings.Index(body, `<h2><a href="/quotas">Quotas</a></h2>`):strings.Index(body, `<section class="actives">`)]
	if strings.Contains(quotas, "OpenAI") || !strings.Contains(quotas, "Claude") {
		t.Errorf("cartes de quota : %s", quotas)
	}
}
