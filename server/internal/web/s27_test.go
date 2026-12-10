package web

import (
	"bufio"
	"strings"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/quotas"
	"github.com/jbwittner/agent_beacon/server/internal/sources/fake"
)

// fakeDetails : détail des planificateurs et historique, fixés par le test.
type fakeDetails struct {
	details []quotas.Details
	points  map[string][]quotas.Point
}

func (f *fakeDetails) Details() []quotas.Details { return f.details }

func (f *fakeDetails) Since(provider string, from time.Time) []quotas.Point {
	var out []quotas.Point
	for _, p := range f.points[provider] {
		if !p.At.Before(from) {
			out = append(out, p)
		}
	}
	return out
}

// quotaSetup : la page avec un détail des planificateurs (Claude : 10 min,
// trousseau, dernier incident 429 ; Copilot : 2 min) et quelques mesures.
func quotaSetup(t *testing.T) (*Server, *fakeDetails, *core.Core) {
	t.Helper()
	s, f, c, _ := quotaSetupSource(t)
	return s, f, c
}

// quotaSetupSource : quotaSetup, et la source factice (sessions).
func quotaSetupSource(t *testing.T) (*Server, *fakeDetails, *core.Core, *fake.Source) {
	t.Helper()
	s, src, c := setup(t)
	s.Info.Started = t0.Add(-time.Hour) // bloc Serveur de l'onglet Statut (ligne Pause)
	f := &fakeDetails{
		details: []quotas.Details{
			{Provider: quotas.Claude, Origin: "trousseau macOS (« Claude Code-credentials »)", Interval: 10 * time.Minute, Enabled: true,
				NextAt:   t0.Add(8 * time.Minute),
				Incident: &quotas.Incident{At: t0.Add(-time.Hour), Text: "trop de requêtes (429), réessai dans 20 min", RetryAt: t0.Add(-40 * time.Minute), RateLimited: true}},
			{Provider: quotas.Copilot, Origin: "fichier ~/.local/share/opencode/auth.json", Interval: 2 * time.Minute, Enabled: true, NextAt: t0.Add(time.Minute)},
		},
		points: map[string][]quotas.Point{
			quotas.Claude: {
				{At: t0.Add(-2 * time.Hour), Provider: quotas.Claude, Windows: map[string]quotas.Value{core.WindowFiveHour: {Used: 0.2}, core.WindowSevenDay: {Used: 0.4}}},
				{At: t0.Add(-time.Hour), Provider: quotas.Claude, Windows: map[string]quotas.Value{core.WindowFiveHour: {Used: 0.3}, core.WindowSevenDay: {Used: 0.41}}},
			},
			quotas.Copilot: {
				{At: t0.Add(-time.Hour), Provider: quotas.Copilot, Windows: map[string]quotas.Value{core.WindowMonth: {Used: 0.1, Count: 600, Limit: 6000}}},
			},
		},
	}
	s.Quotas = f
	c.SetQuota(core.Quota{Provider: "claude", Status: core.QuotaOK, MeasuredAt: t0.Add(-2 * time.Minute), NextAt: t0.Add(8 * time.Minute),
		Windows: []core.QuotaWindow{
			{Name: core.WindowFiveHour, Known: true, Used: 0.3, ResetAt: t0.Add(90 * time.Minute)},
			{Name: core.WindowSevenDay, Known: true, Used: 0.41, ResetAt: t0.Add(3 * 24 * time.Hour)},
		}})
	c.SetQuota(core.Quota{Provider: "copilot", Status: core.QuotaOK, MeasuredAt: t0.Add(-time.Minute), NextAt: t0.Add(time.Minute),
		Windows: []core.QuotaWindow{{Name: core.WindowMonth, Known: true, Used: 0.1, Count: 600, Limit: 6000, ResetAt: t0.Add(12 * 24 * time.Hour)}}})
	return s, f, c, src
}

// cardOf : la carte d'un fournisseur dans l'onglet Quotas.
func cardOf(t *testing.T, body, name string) string {
	t.Helper()
	i := strings.Index(body, `<section class="quota-detail" id="quota-`+name+`"`)
	if i < 0 {
		t.Fatalf("carte %s absente : %s", name, body)
	}
	card := body[i:]
	if j := strings.Index(card, "</section>"); j >= 0 {
		card = card[:j]
	}
	return card
}

func TestQuotasTab(t *testing.T) {
	s, _, _ := quotaSetup(t)
	w := get(t, s, "GET", "127.0.0.1:7342", "/quotas")
	if w.Code != 200 {
		t.Fatalf("GET /quotas : %d", w.Code)
	}
	body := w.Body.String()
	for _, want := range []string{"Agent Beacon · Quotas", `data-page="quotas-detail"`, `<main id="quotas-detail" sse-swap="quotas-detail">`, `class="onglet quotas-detail"`} {
		if !strings.Contains(body, want) {
			t.Errorf("page sans %q", want)
		}
	}
	claude := cardOf(t, body, "claude")
	for _, want := range []string{
		"Claude", `badge ok">À jour`, "<svg", "serie-five_hour", "serie-seven_day", "7 derniers jours",
		"trousseau macOS", "toutes les 10 min", "Prochaine mesure", ">10:08:00</time>", "dans 8 min",
		">09:58:00</time>", "il y a 2 min", // heure et âge de la mesure
		"Session 5 h", "30 %", `value="30"`, "reset dans 1 h 30", ">11:30:00</time>", // fenêtre avec sa réinitialisation en durée et en date
		"Dernier incident", "429", ">09:00:00</time>",
	} {
		if !strings.Contains(claude, want) {
			t.Errorf("carte Claude sans %q", want)
		}
	}
	copilot := cardOf(t, body, "copilot")
	for _, want := range []string{"Copilot", "<svg", "serie-month", "7 derniers jours", "toutes les 2 min", "600 / 6 000", "auth.json"} {
		if !strings.Contains(copilot, want) {
			t.Errorf("carte Copilot sans %q", want)
		}
	}
	if strings.Contains(copilot, "Dernier incident") {
		t.Error("incident Copilot inventé")
	}
	if strings.Contains(body, " style=") {
		t.Error("attribut style : interdit par la CSP")
	}
	// Une autre route, en lecture seule.
	if w := get(t, s, "POST", "127.0.0.1:7342", "/quotas"); w.Code != 405 {
		t.Errorf("POST /quotas : %d", w.Code)
	}
	if w := get(t, s, "GET", "evil.example:7342", "/quotas"); w.Code != 421 {
		t.Errorf("Host étranger : %d", w.Code)
	}

	// Sans détail des planificateurs : les cartes du cœur, sans graphe.
	s.Quotas = nil
	body = get(t, s, "GET", "127.0.0.1:7342", "/quotas").Body.String()
	if c := cardOf(t, body, "claude"); strings.Contains(c, "<svg") || !strings.Contains(c, "Session 5 h") || strings.Contains(c, "Intervalle") {
		t.Errorf("carte sans détail : %s", c)
	}
}

func TestQuotasTabBackoff(t *testing.T) {
	s, f, _ := quotaSetup(t)
	f.details[0].Backoff = 20 * time.Minute
	f.details[0].NextAt = t0.Add(15 * time.Minute)
	body := get(t, s, "GET", "127.0.0.1:7342", "/quotas").Body.String()
	for _, want := range []string{"en attente après 429", "jusqu'à", ">10:15:00</time>"} {
		if !strings.Contains(cardOf(t, body, "claude"), want) {
			t.Errorf("carte Claude sans %q", want)
		}
	}
	if strings.Contains(cardOf(t, body, "copilot"), "en attente après 429") {
		t.Error("attente inventée pour Copilot")
	}
}

func TestQuotasTabStatusText(t *testing.T) {
	s, f, c := quotaSetup(t)
	c.SetQuota(core.Quota{Provider: "claude", Status: core.QuotaTokenExpired, MeasuredAt: t0.Add(-time.Hour)})
	c.SetQuota(core.Quota{Provider: "copilot", Status: core.QuotaAuthRefused})
	body := get(t, s, "GET", "127.0.0.1:7342", "/quotas").Body.String()
	claude := cardOf(t, body, "claude")
	for _, want := range []string{"Jeton expiré : lance claude dans un terminal", "<svg", "serie-five_hour"} {
		if !strings.Contains(claude, want) {
			t.Errorf("jeton expiré : carte sans %q", want)
		}
	}
	if !strings.Contains(cardOf(t, body, "copilot"), "Accès refusé : reconnecte Copilot dans opencode") {
		t.Error("accès refusé : texte absent")
	}

	// Jeton expiré avec une dernière mesure : gardée sur En cours, avec
	// l'avertissement ; l'onglet Quotas le dit.
	c.SetQuota(core.Quota{Provider: "claude", Status: core.QuotaTokenExpired, MeasuredAt: t0.Add(-5 * time.Minute),
		Windows: []core.QuotaWindow{{Name: core.WindowFiveHour, Known: true, Used: 0.29}}})
	home := get(t, s, "GET", "127.0.0.1:7342", "/").Body.String()
	for _, want := range []string{"29 %", `<p class="desc avertissement">Jeton expiré · lance claude</p>`, "il y a 5 min"} {
		if !strings.Contains(home, want) {
			t.Errorf("jeton expiré, mesure gardée : En cours sans %q", want)
		}
	}
	if !strings.Contains(cardOf(t, get(t, s, "GET", "127.0.0.1:7342", "/quotas").Body.String(), "claude"), "dernière mesure gardée") {
		t.Error("jeton expiré, mesure gardée : onglet Quotas muet")
	}

	// Désactivé : la clé, ni intervalle ni prochaine mesure, l'historique gardé.
	f.details[0].Enabled, f.details[0].Stopped, f.details[0].NextAt = false, quotas.StoppedText(quotas.Claude), time.Time{}
	c.SetQuota(core.Quota{Provider: "claude", Status: core.QuotaDisabled})
	claude = cardOf(t, get(t, s, "GET", "127.0.0.1:7342", "/quotas").Body.String(), "claude")
	for _, want := range []string{"Désactivé dans les réglages", "quotas.claude.enabled", "<svg"} {
		if !strings.Contains(claude, want) {
			t.Errorf("désactivé : carte sans %q", want)
		}
	}
	for _, unwanted := range []string{"Prochaine mesure", "toutes les 10 min"} {
		if strings.Contains(claude, unwanted) {
			t.Errorf("désactivé : carte avec %q", unwanted)
		}
	}

	// Mesure ancienne : « Périmé », les valeurs gardées.
	c.SetQuota(core.Quota{Provider: "copilot", Status: core.QuotaOK, MeasuredAt: t0.Add(-time.Hour),
		Windows: []core.QuotaWindow{{Name: core.WindowMonth, Known: true, Used: 0.1, Count: 600, Limit: 6000}}})
	if copilot := cardOf(t, get(t, s, "GET", "127.0.0.1:7342", "/quotas").Body.String(), "copilot"); !strings.Contains(copilot, "Périmé") || !strings.Contains(copilot, "il y a 1 h 00") {
		t.Errorf("mesure ancienne : %s", copilot)
	}

	// Aucune mesure encore.
	c.ClearQuota("copilot")
	if copilot := cardOf(t, get(t, s, "GET", "127.0.0.1:7342", "/quotas").Body.String(), "copilot"); !strings.Contains(copilot, "En attente de données") {
		t.Errorf("sans mesure : %s", copilot)
	}
}

func TestQuotasTabTest(t *testing.T) {
	s, _, c := quotaSetup(t)
	c.SetQuota(core.Quota{Provider: "claude", Status: core.QuotaOK, Test: true, MeasuredAt: t0,
		Windows: []core.QuotaWindow{{Name: core.WindowSevenDay, Known: true, Used: 0.5}}})
	if claude := cardOf(t, get(t, s, "GET", "127.0.0.1:7342", "/quotas").Body.String(), "claude"); !strings.Contains(claude, "données de test") {
		t.Errorf("données de test non dites : %s", claude)
	}
	if copilot := cardOf(t, get(t, s, "GET", "127.0.0.1:7342", "/quotas").Body.String(), "copilot"); strings.Contains(copilot, "données de test") {
		t.Error("vraie mesure marquée « données de test »")
	}
}

// readBatch lit les événements jusqu'à `until` compris et rend leurs noms.
func readBatch(t *testing.T, r *bufio.Reader, until string) []string {
	t.Helper()
	var names []string
	event := ""
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("flux coupé : %v", err)
		}
		line = strings.TrimSuffix(line, "\n")
		switch {
		case strings.HasPrefix(line, "event: "):
			event = strings.TrimPrefix(line, "event: ")
		case line == "" && event != "":
			names = append(names, event)
			if event == until {
				return names
			}
			event = ""
		}
	}
}

func TestQuotasTabSSE(t *testing.T) {
	s, _, c := quotaSetup(t)
	r, stop := openEvents(t, s)
	defer stop()
	first := readBatch(t, r, tabJournal)
	found := false
	for _, n := range first {
		found = found || n == tabQuotas
	}
	if !found {
		t.Fatalf("pas d'événement %s : %v", tabQuotas, first)
	}

	// Un changement qui ne touche pas les quotas (barre et onglet Statut,
	// envoyés avant et après le détail) : le détail n'est pas renvoyé.
	c.SetPaused(true)
	if names := readBatch(t, r, tabStatus); strings.Contains(strings.Join(names, " "), tabQuotas) {
		t.Errorf("détail renvoyé sans changement : %v", names)
	}
	// Un quota qui change : le détail repart.
	c.SetQuota(core.Quota{Provider: "copilot", Status: core.QuotaOK, MeasuredAt: t0, NextAt: t0.Add(2 * time.Minute),
		Windows: []core.QuotaWindow{{Name: core.WindowMonth, Known: true, Used: 0.2, Count: 1200, Limit: 6000}}})
	if data := readEvent(t, r, tabQuotas); !strings.Contains(data, "1 200 / 6 000") {
		t.Errorf("détail après changement : %s", data)
	}
}

func TestStatusQuotaLines(t *testing.T) {
	s, f, _ := quotaSetup(t)
	f.details[0].Backoff = 20 * time.Minute
	f.details[0].NextAt = t0.Add(15 * time.Minute)
	f.details[0].Incident = &quotas.Incident{At: t0.Add(-5 * time.Minute), Text: "trop de requêtes (429)", RetryAt: t0.Add(15 * time.Minute), RateLimited: true}
	f.details[1].Enabled, f.details[1].Stopped, f.details[1].NextAt = false, quotas.StoppedText(quotas.Copilot), time.Time{}
	body := get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String()
	for _, want := range []string{
		"<h2>Quotas",
		"mesure toutes les 10 min",
		"en attente après 429 jusqu'à <time", ">10:15:00</time>",
		"arrêtée : désactivée (quotas.copilot.enabled = false)",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("onglet Statut sans %q", want)
		}
	}
	// Sans détail : pas de section.
	s.Quotas = nil
	if body := get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String(); strings.Contains(body, "mesure toutes les") {
		t.Error("lignes de planificateur sans détail")
	}
}

func TestActivityQuotasLink(t *testing.T) {
	s, _, _ := quotaSetup(t)
	body := get(t, s, "GET", "127.0.0.1:7342", "/").Body.String()
	if !strings.Contains(body, `<h2><a href="/quotas">Quotas</a></h2>`) {
		t.Error("titre Quotas d'En cours sans lien vers l'onglet")
	}
	if strings.Contains(body, "étape 7") {
		t.Error("texte « étape 7 » resté")
	}
}

func TestStatusQuotaLinesDemo(t *testing.T) {
	s, f, _ := quotaSetup(t)
	f.details[0].Origin = quotas.DemoOrigin
	f.details[0].NextAt = time.Time{}
	body := get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String()
	if !strings.Contains(body, "données de test, aucune mesure") {
		t.Error("ligne de démo absente")
	}
	if strings.Contains(body, "Claude</th><td>mesure toutes") {
		t.Error("démo : « mesure toutes les » alors qu'aucune mesure ne tourne")
	}
}

// periodLinks : la rangée des périodes (six liens habillés en boutons).
func periodLinks(t *testing.T, body string) string {
	t.Helper()
	i := strings.Index(body, `<nav class="periodes"`)
	if i < 0 {
		t.Fatalf("rangée des périodes absente : %s", body)
	}
	nav := body[i:]
	return nav[:strings.Index(nav, "</nav>")]
}

// checkPeriod : les deux graphes titrés title, le lien de value marqué.
func checkPeriod(t *testing.T, body, value, title string) {
	t.Helper()
	for _, p := range []string{"claude", "copilot"} {
		if c := cardOf(t, body, p); !strings.Contains(c, `aria-label="`+title+`"`) || !strings.Contains(c, ">"+title+"</text>") {
			t.Errorf("graphe %s non titré %q", p, title)
		}
	}
	nav := periodLinks(t, body)
	if n := strings.Count(nav, `href="/quotas?periode=`); n != 6 {
		t.Errorf("%d liens de période, attendu 6 : %s", n, nav)
	}
	for _, v := range []string{"35j", "7j", "48h", "24h", "3h", "1h"} {
		if !strings.Contains(nav, `href="/quotas?periode=`+v+`"`) {
			t.Errorf("lien %s absent : %s", v, nav)
		}
	}
	if n := strings.Count(nav, `aria-current="page"`); n != 1 {
		t.Errorf("%d liens marqués, attendu 1 : %s", n, nav)
	}
	if !strings.Contains(nav, `href="/quotas?periode=`+value+`" class="periode" aria-current="page"`) {
		t.Errorf("lien %s non marqué : %s", value, nav)
	}
	if strings.Contains(nav, "<button") || strings.Contains(nav, "<form") {
		t.Error("liens attendus, pas de bouton ni de formulaire")
	}
}

func TestQuotasPeriodDefault(t *testing.T) {
	s, _, _ := quotaSetup(t)
	body := get(t, s, "GET", "127.0.0.1:7342", "/quotas").Body.String()
	checkPeriod(t, body, "7j", "7 derniers jours")
	if !strings.Contains(body, `sse-connect="/events?periode=7j"`) {
		t.Error("flux de l'onglet Quotas sans la période")
	}
	// Le lien de la barre ouvre la période par défaut.
	if !strings.Contains(body, `<a href="/quotas" class="onglet quotas-detail">`) {
		t.Error("lien Quotas de la barre changé")
	}
	if strings.Contains(body, " style=") {
		t.Error("attribut style : interdit par la CSP")
	}
}

func TestQuotasPeriodParam(t *testing.T) {
	s, _, _ := quotaSetup(t)
	for value, title := range map[string]string{"35j": "35 derniers jours", "48h": "48 dernières heures", "24h": "24 dernières heures", "3h": "3 dernières heures", "1h": "Dernière heure"} {
		w := get(t, s, "GET", "127.0.0.1:7342", "/quotas?periode="+value)
		if w.Code != 200 {
			t.Fatalf("%s : %d", value, w.Code)
		}
		body := w.Body.String()
		checkPeriod(t, body, value, title)
		if !strings.Contains(body, `sse-connect="/events?periode=`+value+`"`) {
			t.Errorf("%s : flux sans la période", value)
		}
	}
	// Les autres onglets gardent le flux sans période.
	for _, path := range []string{"/", "/statut?periode=3h"} {
		if body := get(t, s, "GET", "127.0.0.1:7342", path).Body.String(); !strings.Contains(body, `sse-connect="/events"`) {
			t.Errorf("%s : flux changé", path)
		}
	}
}

func TestQuotasPeriodUnknown(t *testing.T) {
	s, _, _ := quotaSetup(t)
	for _, q := range []string{"x", "7", "%3Cscript%3E", "7j&periode=1h"} {
		w := get(t, s, "GET", "127.0.0.1:7342", "/quotas?periode="+q)
		if w.Code != 200 {
			t.Fatalf("%s : %d", q, w.Code)
		}
		body := w.Body.String()
		if q == "7j&periode=1h" {
			checkPeriod(t, body, "7j", "7 derniers jours") // la première valeur
			continue
		}
		checkPeriod(t, body, "7j", "7 derniers jours")
		if !strings.Contains(body, `sse-connect="/events?periode=7j"`) || strings.Contains(body, "<script>") {
			t.Errorf("%s : valeur inconnue reprise dans la page", q)
		}
	}
}

// firstBatch : le premier envoi du flux, événement par événement.
func firstBatch(t *testing.T, path string) map[string]string {
	t.Helper()
	s, _, _ := quotaSetup(t)
	r, stop := openEventsAt(t, s, path)
	defer stop()
	out := map[string]string{}
	for _, name := range htmlEvents {
		out[name] = readEvent(t, r, name)
	}
	return out
}

func TestQuotasPeriodSSE(t *testing.T) {
	short := firstBatch(t, "/events?periode=1h")
	plain := firstBatch(t, "/events")
	for _, p := range []string{"claude", "copilot"} {
		if c := cardOf(t, short[tabQuotas], p); !strings.Contains(c, ">Dernière heure</text>") {
			t.Errorf("flux 1 h : graphe %s non titré « Dernière heure »", p)
		}
		if c := cardOf(t, plain[tabQuotas], p); !strings.Contains(c, ">7 derniers jours</text>") {
			t.Errorf("flux sans période : graphe %s non titré « 7 derniers jours »", p)
		}
	}
	// Les autres morceaux ne dépendent pas de la période.
	for _, name := range htmlEvents {
		if name != tabQuotas && short[name] != plain[name] {
			t.Errorf("morceau %s changé par la période", name)
		}
	}
}

// Trousseau refusé : la carte et la ligne de Statut disent quoi faire.
func TestQuotasKeychainDenied(t *testing.T) {
	s, f, c := quotaSetup(t)
	advice := "autorise agent-beacon dans la fenêtre de macOS, ou désactive quotas.claude.enabled"
	c.SetQuota(core.Quota{Provider: "claude", Status: core.QuotaKeychainDenied, NextAt: t0.Add(30 * time.Minute)})
	f.details[0].Status, f.details[0].NextAt, f.details[0].Incident = core.QuotaKeychainDenied, t0.Add(30*time.Minute), nil
	claude := cardOf(t, get(t, s, "GET", "127.0.0.1:7342", "/quotas").Body.String(), "claude")
	if !strings.Contains(claude, `badge error">Accès au trousseau refusé : `+advice) {
		t.Errorf("carte : %s", claude)
	}
	status := get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String()
	if !strings.Contains(status, "mesure suspendue : accès au trousseau refusé, "+advice) {
		t.Errorf("onglet Statut sans le conseil : %s", status)
	}
}

// Une mesure toute fraîche est sur la courbe et dans la légende : le bord
// droit du graphe est la minute suivante.
func TestQuotasChartIncludesFreshMeasure(t *testing.T) {
	s, f, _ := quotaSetup(t)
	now := t0.Add(30 * time.Second)
	s.Now = func() time.Time { return now }
	f.points[quotas.Copilot] = append(f.points[quotas.Copilot],
		quotas.Point{At: t0.Add(20 * time.Second), Provider: quotas.Copilot, Windows: map[string]quotas.Value{core.WindowMonth: {Used: 0.55}}})
	copilot := cardOf(t, get(t, s, "GET", "127.0.0.1:7342", "/quotas").Body.String(), "copilot")
	if !strings.Contains(copilot, "crédits du mois · 55 %") {
		t.Errorf("mesure fraîche absente du graphe : %s", copilot)
	}
}

// Un fournisseur désactivé, ou sans identifiants et jamais mesuré, n'a pas
// de carte sur En cours tant qu'aucune session ne l'utilise ; l'onglet
// Quotas garde ses deux cartes, sans badge rouge pour des identifiants
// absents (Copilot est facultatif).
func TestActivityHidesUnusedQuotas(t *testing.T) {
	s, _, c, src := quotaSetupSource(t)
	c.SetQuota(core.Quota{Provider: "claude", Status: core.QuotaDisabled})
	c.SetQuota(core.Quota{Provider: "copilot", Status: core.QuotaNoCredentials, NextAt: t0.Add(time.Minute)})
	body := get(t, s, "GET", "127.0.0.1:7342", "/").Body.String()
	for _, name := range []string{"<h3>Claude", "<h3>Copilot"} {
		if strings.Contains(body, name) {
			t.Errorf("En cours : carte %q affichée", name)
		}
	}
	tab := get(t, s, "GET", "127.0.0.1:7342", "/quotas").Body.String()
	if copilot := cardOf(t, tab, "copilot"); !strings.Contains(copilot, `badge stopped">Identifiants introuvables`) {
		t.Errorf("Quotas : badge des identifiants absents : %s", copilot)
	}
	cardOf(t, tab, "claude")

	// Une session les utilise : les cartes reviennent.
	src.Sink().Session(core.Session{ID: "a", Tool: "claude-code", Provider: "claude", State: core.Running})
	src.Sink().Session(core.Session{ID: "b", Tool: "opencode", Provider: "copilot", State: core.Done})
	body = get(t, s, "GET", "127.0.0.1:7342", "/").Body.String()
	for _, name := range []string{"<h3>Claude", "<h3>Copilot"} {
		if !strings.Contains(body, name) {
			t.Errorf("En cours avec session : carte %q absente", name)
		}
	}
}

// Un incident de plus de 24 h, antérieur à la dernière mesure réussie,
// n'est plus montré ; plus récent, ou sans mesure depuis, il reste.
func TestQuotasOldIncidentHidden(t *testing.T) {
	s, f, _ := quotaSetup(t)
	f.details[0].Incident = &quotas.Incident{At: t0.Add(-25 * time.Hour), Text: "réponse HTTP 500 d'Anthropic", RetryAt: t0.Add(-24 * time.Hour)}
	if claude := cardOf(t, get(t, s, "GET", "127.0.0.1:7342", "/quotas").Body.String(), "claude"); strings.Contains(claude, "Dernier incident") {
		t.Errorf("incident ancien affiché : %s", claude)
	}
	f.details[0].Incident.At = t0.Add(-23 * time.Hour)
	if claude := cardOf(t, get(t, s, "GET", "127.0.0.1:7342", "/quotas").Body.String(), "claude"); !strings.Contains(claude, "Dernier incident") {
		t.Errorf("incident de moins de 24 h caché : %s", claude)
	}
}

// Une mesure ratée depuis plus de 24 h sans réussite depuis : l'incident
// reste (c'est la cause).
func TestQuotasOldIncidentKeptWithoutNewerMeasure(t *testing.T) {
	s, f, c := quotaSetup(t)
	c.SetQuota(core.Quota{Provider: "claude", Status: core.QuotaUnavailable})
	f.details[0].Incident = &quotas.Incident{At: t0.Add(-25 * time.Hour), Text: "réponse HTTP 500 d'Anthropic", RetryAt: t0.Add(time.Minute)}
	if claude := cardOf(t, get(t, s, "GET", "127.0.0.1:7342", "/quotas").Body.String(), "claude"); !strings.Contains(claude, "Dernier incident") {
		t.Errorf("incident sans mesure plus récente caché : %s", claude)
	}
}
