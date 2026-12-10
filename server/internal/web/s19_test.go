package web

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/displays"
	"github.com/jbwittner/agent_beacon/server/internal/link"
	"github.com/jbwittner/agent_beacon/server/internal/protocol"
	"github.com/jbwittner/agent_beacon/server/internal/usb"
)

// --- S19 : onglet Afficheurs, fiches des écrans --------------------------------

// recLinks : un gestionnaire de liaisons factice qui note ce qu'on lui demande.
type recLinks struct {
	mu     sync.Mutex
	status []link.Status
	calls  []string
}

func (f *recLinks) Status() []link.Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.status)
}

func (f *recLinks) note(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, s)
}

func (f *recLinks) Calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func (f *recLinks) Release(id string) error { f.note("liberer " + id); return nil }
func (f *recLinks) Resume(id string) error  { f.note("reprendre " + id); return nil }
func (f *recLinks) Retry(port string) error { f.note("reessayer " + port); return nil }
func (f *recLinks) Settings(id string)      { f.note("fiche " + id) }

// portInconnu : port que le faux gestionnaire ne connaît pas.
const portInconnu = "/dev/cu.inconnu"

func (f *recLinks) ReleasePort(p string) error {
	if p == portInconnu {
		return fmt.Errorf("%w : %s", link.ErrUnknownPort, p)
	}
	f.note("liberer-port " + p)
	return nil
}

func (f *recLinks) ResumePort(p string) error {
	if p == portInconnu {
		return fmt.Errorf("%w : %s", link.ErrUnknownPort, p)
	}
	f.note("reprendre-port " + p)
	return nil
}

const (
	portA = "/dev/cu.usbmodemA"  // rond relié
	portB = "/dev/cu.usbserialB" // VID:PID inconnu
	portC = "/dev/cu.usbmodemC"  // exclu
	portD = "/dev/cu.usbmodemD"  // CrowPanel sans hello
)

var helloRond = protocol.Hello{
	Type: protocol.TypeHello, Protocol: 1, ID: "rond-1", Model: "round-s3", Firmware: "2.0.0", CanReply: true, Sounds: true,
	Sections: []protocol.Section{protocol.SectionQuotas, protocol.SectionAgents, protocol.SectionNotifications, protocol.SectionRequests, protocol.SectionSessions},
	MaxBytes: 8192,
}

const cardsFile = `{
  "ecrans": {
    "rond-1": {"nom": "Rond du bureau", "modele": "round-s3", "firmware": "2.0.0", "vu": "2026-12-08T09:00:00+01:00",
      "rubriques": {"quotas": true, "agents": true, "notifications": true, "requests": true, "sessions": false, "session_details": true}},
    "crow-2": {"nom": "CrowPanel salon", "modele": "crowpanel-p4", "firmware": "1.0.0", "vu": "2026-11-27T18:30:00+01:00",
      "rubriques": {"quotas": true, "agents": false}}
  },
  "ports_exclus": ["/dev/cu.usbmodemC", "/dev/cu.ailleurs"],
  "usb_en_plus": []
}
`

// displaySetup : la page avec des fiches (un rond relié, un CrowPanel non
// relié, un nouvel écran), quatre ports et un gestionnaire factice.
func displaySetup(t *testing.T) (*Server, *displays.Store, *recLinks, string) {
	t.Helper()
	s, _, _ := withActions(t)
	path := filepath.Join(t.TempDir(), displays.FileName)
	if err := os.WriteFile(path, []byte(cardsFile), 0o600); err != nil {
		t.Fatal(err)
	}
	store := displays.Open(path)
	if err := store.Broken(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Hello(protocol.Hello{ID: "proto-9abc", Model: "maquette", Firmware: "0.1", Sections: []protocol.Section{protocol.SectionQuotas}}, t0); err != nil {
		t.Fatal(err)
	}
	links := &recLinks{status: []link.Status{
		{Port: portA, ID: "rond-1", Name: "Rond du bureau", Model: "round-s3", Firmware: "2.0.0", State: link.StateLinked, Since: t0.Add(-time.Hour), LastBytes: 3412, MaxBytes: 8192, Dropped: 2, Hello: helloRond},
		{Port: portB, State: link.StateUnknown, Reason: "1234:5678 ni connu ni dans usb_en_plus"},
		{Port: portC, State: link.StateExcluded, Reason: "dans ports_exclus"},
		{Port: portD, State: link.StateNoHello, Reason: "aucun hello en 15s"},
	}}
	ports := []usb.Port{
		{Path: portA, VID: 0x303A, PID: 0x1001, Product: "USB JTAG/serial debug unit"},
		{Path: portB, VID: 0x1234, PID: 0x5678, Product: "Autre carte"},
		{Path: portC, VID: 0x303A, PID: 0x1001},
		{Path: portD, VID: 0x1A86, PID: 0x7522, Product: "USB Serial"},
	}
	s.USB = &usb.Watcher{List: func() ([]usb.Port, error) { return ports, nil }}
	s.USB.Refresh()
	s.Links, s.Displays = links, store
	return s, store, links, path
}

// displaysPage : l'onglet Afficheurs, entités HTML décodées (les attributs hx-vals,
// encodés par le serveur puis échappés, se lisent tels que le navigateur les
// envoie).
func displaysPage(t *testing.T, s *Server) string {
	t.Helper()
	return html.UnescapeString(get(t, s, "GET", "127.0.0.1:7342", "/afficheurs").Body.String())
}

// card : le morceau HTML de la fiche id.
func card(t *testing.T, body, id string) string {
	t.Helper()
	start := strings.Index(body, `<article class="fiche" id="fiche-`+id+`"`)
	if start < 0 {
		t.Fatalf("fiche %s absente", id)
	}
	end := strings.Index(body[start:], "</article>")
	return body[start : start+end]
}

// portRow : la ligne du tableau des ports pour path.
func portRow(t *testing.T, body, path string) string {
	t.Helper()
	start := strings.Index(body, `<tr data-port="`+path+`"`)
	if start < 0 {
		t.Fatalf("port %s absent", path)
	}
	end := strings.Index(body[start:], "</tr>")
	return body[start : start+end]
}

func wantIn(t *testing.T, what, body string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(body, w) {
			t.Errorf("%s sans %q :\n%s", what, w, body)
		}
	}
}

func wantNotIn(t *testing.T, what, body string, nots ...string) {
	t.Helper()
	for _, w := range nots {
		if strings.Contains(body, w) {
			t.Errorf("%s avec %q :\n%s", what, w, body)
		}
	}
}

func TestDisplayCards(t *testing.T) {
	s, store, _, _ := displaySetup(t)
	_, version := store.Snapshot()
	body := displaysPage(t, s) // entités décodées : hx-vals lisible
	wantIn(t, "onglet", body, `id="afficheurs-version" value="`+version+`"`, `class="branche"`)

	// Relié : état, port, taille du dernier instantané et retraits, rubriques
	// non proposées grisées, Libérer, aperçu avec ses réglages.
	rond := card(t, body, "rond-1")
	wantIn(t, "fiche reliée", rond,
		`value="Rond du bureau"`, "relié par <code>/dev/cu.usbmodemA</code> depuis", "round-s3", "<code>rond-1</code>", "firmware 2.0.0",
		"Dernier instantané : 3 412 octets sur 8 192 au plus", "2 éléments retirés",
		`name="rubrique" value="quotas" checked`, `name="rubrique" value="sessions">`, `name="proposee" value="sessions"`,
		`name="son" value="1" checked>`, `name="son_propose" value="1"`,
		`"op":"liberer","ecran":"rond-1"`, `"op":"oublier","ecran":"rond-1"`,
		"Aperçu de l'instantané", "8 192 octets au plus", `"type": "snapshot"`)
	wantNotIn(t, "fiche reliée", rond, "Nouvel écran", `"op":"reprendre"`)

	// Non relié : dernière vue, rubriques hors fiche grisées. La page montre
	// l'heure locale : « vu » (18:30 à Paris) dépend du fuseau du poste (UTC
	// en CI).
	crow := card(t, body, "crow-2")
	seen := time.Date(2026, 11, 27, 18, 30, 0, 0, time.FixedZone("", 3600)).Local()
	wantIn(t, "fiche non reliée", crow, `value="CrowPanel salon"`, "non relié", "vu ", seen.Format("2")+" nov. "+seen.Format("15:04"),
		`name="rubrique" value="quotas" checked`, `name="rubrique" value="agents">`,
		`name="rubrique" value="requests" disabled>`, `name="proposee" value="agents"`)
	wantNotIn(t, "fiche non reliée", crow, `name="proposee" value="requests"`, `"op":"liberer"`, "Dernier instantané")

	// Nouvel écran : créé par un hello depuis le démarrage.
	wantIn(t, "nouvel écran", card(t, body, "proto-9abc"), "Nouvel écran", `value="maquette 9abc"`)

	// Ports : sort et boutons.
	wantIn(t, "port relié", portRow(t, body, portA), "relié", "Rond du bureau", `"op":"exclure","port":"/dev/cu.usbmodemA"`)
	rowB := portRow(t, body, portB)
	wantIn(t, "port inconnu", rowB, "inconnu (pas un afficheur connu)", "1234:5678 ni connu", `"op":"essayer","usb":"1234:5678"`, "Essayer ce port")
	wantNotIn(t, "port inconnu", rowB, `"op":"exclure"`, `"op":"reessayer"`)
	rowC := portRow(t, body, portC)
	wantIn(t, "port exclu", rowC, "exclu", `"op":"autoriser","port":"/dev/cu.usbmodemC"`, "Autoriser")
	wantNotIn(t, "port exclu", rowC, `"op":"exclure"`)
	rowD := portRow(t, body, portD)
	wantIn(t, "port sans hello", rowD, "aucun afficheur (pas de hello)", `"op":"reessayer","port":"/dev/cu.usbmodemD"`, `"op":"exclure","port":"/dev/cu.usbmodemD"`, "Ne jamais ouvrir")
	// Exclu mais pas branché : toujours autorisable.
	wantIn(t, "exclus absents", body, "/dev/cu.ailleurs", `"op":"autoriser","port":"/dev/cu.ailleurs"`)
	// Fiche fictive toujours là.
	wantIn(t, "aperçu", body, "Fiche fictive")

	// Le morceau poussé par le flux ne porte pas le jeton, mais bien la
	// version et les boutons.
	etat := get(t, s, "GET", "127.0.0.1:7342", "/etat").Body.String()
	wantNotIn(t, "/etat", etat, pageToken)
	wantIn(t, "/etat", etat, `id="afficheurs-version"`, `class="fiche"`)
}

// Libéré : Reprendre à la place de Libérer.
func TestDisplayCardReleased(t *testing.T) {
	s, _, links, _ := displaySetup(t)
	links.status[0].State = link.StateReleased
	body := displaysPage(t, s) // entités décodées : hx-vals lisible
	rond := card(t, body, "rond-1")
	wantIn(t, "fiche libérée", rond, "libéré", `"op":"reprendre","ecran":"rond-1"`)
	wantNotIn(t, "fiche libérée", rond, `"op":"liberer"`)
}

// F45 : un écran qui tourne un autre firmware que celui compilé sur ce poste
// a un avertissement sur sa carte, avec la commande pour reflasher.
func TestDisplayCardExpectedFirmware(t *testing.T) {
	s, _, links, _ := displaySetup(t)
	rond := card(t, displaysPage(t, s), "rond-1")
	wantNotIn(t, "firmware à jour", rond, "celui compilé sur ce poste")
	links.status[0].Expected = "2.1.0"
	rond = card(t, displaysPage(t, s), "rond-1")
	wantIn(t, "firmware ancien", rond, `class="attention"`, "Firmware 2.0.0 : celui compilé sur ce poste est 2.1.0", "<code>./dev.sh flash round-s3</code>")
}

// Sans jeton de page : fiches en lecture seule.
func TestDisplayCardsReadOnly(t *testing.T) {
	s, _, _, _ := displaySetup(t)
	s.PageToken = ""
	body := displaysPage(t, s) // entités décodées : hx-vals lisible
	wantNotIn(t, "lecture seule", body, "/action/afficheur", `"op":`)
	wantIn(t, "lecture seule", body, "Rond du bureau")
}

// afficheurs.json invalide : la page le dit, aucune action n'écrit.
func TestDisplayCardsBroken(t *testing.T) {
	s, store, links, path := displaySetup(t)
	_, version := store.Snapshot()
	bad := []byte(`{"ecrans": {}, "ports_exclu": []}`)
	if err := os.WriteFile(path, bad, 0o600); err != nil {
		t.Fatal(err)
	}
	store.Reload()
	body := get(t, s, "GET", "127.0.0.1:7342", "/afficheurs").Body.String()
	wantIn(t, "fichier cassé", body, "afficheurs.json est à corriger", "Rond du bureau")
	wantNotIn(t, "fichier cassé", body, `hx-post="/action/afficheur"`)
	for _, form := range []url.Values{
		{"op": {"fiche"}, "ecran": {"rond-1"}, "nom": {"X"}, "version": {version}},
		{"op": {"oublier"}, "ecran": {"rond-1"}, "version": {version}},
		{"op": {"exclure"}, "port": {portD}, "version": {version}},
		{"op": {"liberer"}, "ecran": {"rond-1"}, "version": {version}},
	} {
		w := action(t, s, ActionDisplay, form, nil)
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "afficheurs.json est à corriger") {
			t.Errorf("%s : %d %s", form.Get("op"), w.Code, w.Body)
		}
	}
	if got, _ := os.ReadFile(path); string(got) != string(bad) {
		t.Errorf("fichier cassé réécrit : %s", got)
	}
	if calls := links.Calls(); len(calls) != 0 {
		t.Errorf("liaisons touchées : %v", calls)
	}
}

func TestDisplayActions(t *testing.T) {
	s, store, links, path := displaySetup(t)
	ver := func() string { _, v := store.Snapshot(); return v }
	do := func(form url.Values) (int, string) {
		t.Helper()
		w := action(t, s, ActionDisplay, form, nil)
		return w.Code, w.Body.String()
	}

	// Renommer et cocher / décocher : seules les rubriques proposées
	// changent ; la liaison relit la fiche ; nouvelle version renvoyée.
	code, body := do(url.Values{"op": {"fiche"}, "version": {ver()}, "ecran": {"rond-1"}, "nom": {"  Rond de l'entrée  "},
		"rubrique": {"quotas", "sessions"}, "proposee": {"quotas", "agents", "notifications", "requests", "sessions", "session_details", "inconnue"}})
	f, v := store.Snapshot()
	c := f.Cards["rond-1"]
	if code != http.StatusOK || c.Name != "Rond de l'entrée" {
		t.Fatalf("fiche : %d %s %+v", code, body, c)
	}
	want := map[protocol.Section]bool{"quotas": true, "agents": false, "notifications": false, "requests": false, "sessions": true, "session_details": false}
	for sec, on := range want {
		if c.Sections[sec] != on {
			t.Errorf("%s = %v", sec, c.Sections[sec])
		}
	}
	if _, ok := c.Sections["inconnue"]; ok {
		t.Error("rubrique inconnue enregistrée")
	}
	wantIn(t, "retour fiche", body, `class="retour ok"`, "Rond de l&#39;entrée", `id="afficheurs-version" value="`+v+`" hx-swap-oob="true"`)
	if !slices.Contains(links.Calls(), "fiche rond-1") {
		t.Errorf("liaison non prévenue : %v", links.Calls())
	}
	// Son : coupé quand la case modifiable est décochée, rendu quand elle est
	// cochée ; sans « son_propose » (case grisée), la fiche garde son réglage.
	sonForm := func(extra url.Values) url.Values {
		form := url.Values{"op": {"fiche"}, "version": {ver()}, "ecran": {"rond-1"}, "nom": {"Rond de l'entrée"}, "proposee": {"quotas"}, "rubrique": {"quotas"}}
		for k, v := range extra {
			form[k] = v
		}
		return form
	}
	muted := func() bool { f, _ := store.Snapshot(); return f.Cards["rond-1"].Muted }
	if code, body := do(sonForm(url.Values{"son_propose": {"1"}})); code != http.StatusOK || !muted() || !strings.Contains(body, "son coupé") {
		t.Fatalf("couper : %d %s", code, body)
	}
	if code, body := do(sonForm(nil)); code != http.StatusOK || !muted() {
		t.Fatalf("case grisée : son rendu %d %s", code, body)
	}
	if page := card(t, displaysPage(t, s), "rond-1"); !strings.Contains(page, `name="son" value="1">`) {
		t.Errorf("case Son cochée malgré la coupure :\n%s", page)
	}
	if code, body := do(sonForm(url.Values{"son_propose": {"1"}, "son": {"1"}})); code != http.StatusOK || muted() || strings.Contains(body, "son coupé") {
		t.Fatalf("rendre : %d %s", code, body)
	}
	// Le nouvel écran enregistré n'est plus « nouveau ».
	if code, body := do(url.Values{"op": {"fiche"}, "version": {ver()}, "ecran": {"proto-9abc"}, "nom": {"Maquette"}, "proposee": {"quotas"}}); code != http.StatusOK {
		t.Fatalf("nouvel écran : %d %s", code, body)
	}
	if store.New("proto-9abc") {
		t.Error("toujours nouveau après enregistrement")
	}

	// Refus : nom vide ou trop long, écran inconnu, opération inconnue.
	for _, x := range []struct {
		form url.Values
		code int
	}{
		{url.Values{"op": {"fiche"}, "version": {ver()}, "ecran": {"rond-1"}, "nom": {"   "}}, http.StatusBadRequest},
		{url.Values{"op": {"fiche"}, "version": {ver()}, "ecran": {"rond-1"}, "nom": {strings.Repeat("é", 65)}}, http.StatusBadRequest},
		{url.Values{"op": {"fiche"}, "version": {ver()}, "ecran": {"absent"}, "nom": {"X"}}, http.StatusNotFound},
		{url.Values{"op": {"oublier"}, "version": {ver()}, "ecran": {"absent"}}, http.StatusNotFound},
		{url.Values{"op": {"exclure"}, "version": {ver()}, "port": {"COM3"}}, http.StatusBadRequest},
		{url.Values{"op": {"essayer"}, "version": {ver()}, "usb": {"zz"}}, http.StatusBadRequest},
		{url.Values{"op": {"supprimer-tout"}, "version": {ver()}}, http.StatusBadRequest},
	} {
		if code, body := do(x.form); code != x.code || !strings.Contains(body, `class="retour erreur"`) {
			t.Errorf("%v : %d %s", x.form, code, body)
		}
	}

	// Ports : exclure, autoriser, essayer.
	if code, body := do(url.Values{"op": {"exclure"}, "version": {ver()}, "port": {portD}}); code != http.StatusOK || !strings.Contains(body, "ne sera jamais ouvert") {
		t.Errorf("exclure : %d %s", code, body)
	}
	if code, body := do(url.Values{"op": {"autoriser"}, "version": {ver()}, "port": {portC}}); code != http.StatusOK {
		t.Errorf("autoriser : %d %s", code, body)
	}
	if code, body := do(url.Values{"op": {"essayer"}, "version": {ver()}, "usb": {"1234:5678"}}); code != http.StatusOK || !strings.Contains(body, "usb_en_plus") {
		t.Errorf("essayer : %d %s", code, body)
	}
	f, _ = store.Snapshot()
	if !slices.Equal(f.Excluded, []string{"/dev/cu.ailleurs", portD}) || !slices.Equal(f.ExtraUSB, []string{"1234:5678"}) {
		t.Errorf("fichier : exclus %v, en plus %v", f.Excluded, f.ExtraUSB)
	}

	// Liaisons : libérer, reprendre, réessayer (sans version : rien n'est
	// écrit dans le fichier).
	for _, form := range []url.Values{
		{"op": {"liberer"}, "ecran": {"rond-1"}},
		{"op": {"reprendre"}, "ecran": {"rond-1"}},
		{"op": {"reessayer"}, "port": {portD}},
	} {
		if code, body := do(form); code != http.StatusOK || !strings.Contains(body, `class="retour ok"`) {
			t.Errorf("%s : %d %s", form.Get("op"), code, body)
		}
	}
	calls := links.Calls()
	for _, want := range []string{"liberer rond-1", "reprendre rond-1", "reessayer " + portD} {
		if !slices.Contains(calls, want) {
			t.Errorf("%q non demandé : %v", want, calls)
		}
	}

	// Oublier.
	if code, body := do(url.Values{"op": {"oublier"}, "version": {ver()}, "ecran": {"crow-2"}}); code != http.StatusOK || !strings.Contains(body, "recréée au prochain hello") {
		t.Errorf("oublier : %d %s", code, body)
	}
	if f, _ := store.Snapshot(); len(f.Cards) != 2 {
		t.Errorf("fiches après oubli : %v", f.Cards)
	}

	// Version périmée (fichier modifié à la main) : 409, rien écrit, pas de
	// nouvelle version.
	old := ver()
	edited, _ := os.ReadFile(path)
	edited = []byte(strings.Replace(string(edited), "Rond de l'entrée", "Rond renommé à la main", 1))
	if err := os.WriteFile(path, edited, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, form := range []url.Values{
		{"op": {"fiche"}, "version": {old}, "ecran": {"rond-1"}, "nom": {"Écrasé"}},
		{"op": {"oublier"}, "version": {old}, "ecran": {"rond-1"}},
		{"op": {"exclure"}, "version": {old}, "port": {portA}},
		{"op": {"essayer"}, "version": {old}, "usb": {"10C4:EA60"}},
	} {
		code, body := do(form)
		if code != http.StatusConflict || !strings.Contains(body, "(édition à la main ou nouvel écran) : recharge la page") || strings.Contains(body, "hx-swap-oob") {
			t.Errorf("%s périmé : %d %s", form.Get("op"), code, body)
		}
	}
	if got, _ := os.ReadFile(path); string(got) != string(edited) {
		t.Errorf("fichier écrasé : %s", got)
	}
}

// Mêmes protections que les autres actions de la page.
func TestDisplayActionRefusedFromElsewhere(t *testing.T) {
	s, store, links, path := displaySetup(t)
	before, _ := os.ReadFile(path)
	_, version := store.Snapshot()
	forms := []url.Values{
		{"op": {"oublier"}, "version": {version}, "ecran": {"rond-1"}},
		{"op": {"liberer"}, "ecran": {"rond-1"}},
	}
	cases := map[string]struct {
		mod  func(*http.Request)
		code int
	}{
		"autre origine": {func(r *http.Request) { r.Header.Set("Origin", "https://site-tiers.example") }, http.StatusForbidden},
		"sans origine":  {func(r *http.Request) { r.Header.Del("Origin") }, http.StatusForbidden},
		"inter-sites":   {func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }, http.StatusForbidden},
		"sans jeton":    {func(r *http.Request) { r.Header.Del(PageTokenHeader) }, http.StatusForbidden},
		"faux jeton":    {func(r *http.Request) { r.Header.Set(PageTokenHeader, "devine") }, http.StatusForbidden},
		"JSON":          {func(r *http.Request) { r.Header.Set("Content-Type", "application/json") }, http.StatusUnsupportedMediaType},
		"texte brut":    {func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, http.StatusUnsupportedMediaType},
		"autre Host":    {func(r *http.Request) { r.Host = "attaquant.example:7342" }, http.StatusMisdirectedRequest},
	}
	for name, x := range cases {
		for _, form := range forms {
			if w := action(t, s, ActionDisplay, form, x.mod); w.Code != x.code {
				t.Errorf("%s / %s : %d, attendu %d", name, form.Get("op"), w.Code, x.code)
			}
		}
	}
	for _, m := range []string{"GET", "PUT", "OPTIONS"} {
		if w := get(t, s, m, "127.0.0.1:7342", ActionDisplay); w.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s : %d", m, w.Code)
		}
	}
	// Corps trop gros : refusé.
	big := url.Values{"op": {"fiche"}, "version": {version}, "ecran": {"rond-1"}, "nom": {strings.Repeat("x", maxForm)}}
	if w := action(t, s, ActionDisplay, big, nil); w.Code != http.StatusBadRequest {
		t.Errorf("corps trop gros : %d", w.Code)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Errorf("fichier modifié : %s", after)
	}
	if calls := links.Calls(); len(calls) != 0 {
		t.Errorf("liaisons touchées : %v", calls)
	}
}

func TestDisplaysStatusLine(t *testing.T) {
	s, _, links, _ := displaySetup(t)
	s.Info.Started = t0
	status := get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String()
	wantIn(t, "Statut", status, "<th>Afficheurs</th>", "1 relié (Rond du bureau)")

	links.status = append(links.status, link.Status{Port: "/dev/cu.usbmodemE", ID: "crow-2", Name: "CrowPanel salon", State: link.StateLinked})
	status = get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String()
	wantIn(t, "Statut", status, "2 reliés (CrowPanel salon, Rond du bureau)")

	// Aucun : la raison, port par port.
	links.status = links.status[1:4]
	status = get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String()
	wantIn(t, "Statut", status, "aucun relié", "/dev/cu.usbmodemD : aucun afficheur (pas de hello)")
	wantNotIn(t, "Statut", status, "/dev/cu.usbserialB :")
	nav := get(t, s, "GET", "127.0.0.1:7342", "/afficheurs").Body.String()
	wantNotIn(t, "onglets", nav, `class="branche"`)
}

func TestSnapshotByScreen(t *testing.T) {
	s, _, _, _ := displaySetup(t)
	type snap struct {
		Type     string `json:"type"`
		Sessions []any  `json:"sessions"`
		Quotas   []any  `json:"quotas"`
	}
	read := func(path string) (int, snap) {
		w := get(t, s, "GET", "127.0.0.1:7342", path)
		var x snap
		if w.Code == http.StatusOK {
			if err := json.Unmarshal(w.Body.Bytes(), &x); err != nil {
				t.Fatalf("%s : %v %s", path, err, w.Body)
			}
		}
		return w.Code, x
	}
	// Sans paramètre : fiche fictive (tout coché).
	if code, x := read("/api/instantane"); code != http.StatusOK || x.Type != "snapshot" {
		t.Errorf("fictive : %d %+v", code, x)
	}
	// Relié : rubriques de la fiche et du hello (sessions décochée).
	for _, id := range []string{"rond-1", "crow-2"} {
		if code, x := read("/api/instantane?ecran=" + id); code != http.StatusOK || x.Type != "snapshot" {
			t.Errorf("%s : %d %+v", id, code, x)
		}
	}
	if code, _ := read("/api/instantane?ecran=absent"); code != http.StatusNotFound {
		t.Errorf("inconnu : %d", code)
	}
	if code, _ := read("/api/instantane?ecran=" + url.QueryEscape("../x")); code != http.StatusNotFound {
		t.Errorf("identifiant invalide : %d", code)
	}
}

// Dans l'instantané d'un écran, une rubrique décochée reste vide.
func TestSnapshotByScreenSections(t *testing.T) {
	s, src, _ := withActions(t)
	src.Sink().Session(core.Session{ID: "s1", Tool: "claude-code", Project: "beacon", State: core.Running})
	path := filepath.Join(t.TempDir(), displays.FileName)
	os.WriteFile(path, []byte(cardsFile), 0o600)
	store := displays.Open(path)
	s.Displays = store
	s.Links = &recLinks{status: []link.Status{{Port: portA, ID: "rond-1", Name: "Rond du bureau", State: link.StateLinked, Hello: helloRond}}}
	w := get(t, s, "GET", "127.0.0.1:7342", "/api/instantane?ecran=rond-1")
	if !strings.Contains(w.Body.String(), `"sessions":[]`) {
		t.Errorf("rond-1 (sessions décochée) : %s", w.Body)
	}
	_, v := store.Snapshot()
	if err := store.Update(v, "rond-1", func(c *displays.Card) { c.Sections[protocol.SectionSessions] = true }); err != nil {
		t.Fatal(err)
	}
	w = get(t, s, "GET", "127.0.0.1:7342", "/api/instantane?ecran=rond-1")
	if strings.Contains(w.Body.String(), `"sessions":[]`) {
		t.Errorf("rond-1 (sessions cochée) : %s", w.Body)
	}
}

// hx-vals est encodé par le serveur : un chemin de port avec " ou < ne peut
// pas ajouter de clé ni de balise.
func TestDisplayValsEscaped(t *testing.T) {
	s, _, links, path := displaySetup(t)
	weird := `/dev/cu.x"y<z`
	links.status = append(links.status, link.Status{Port: weird, State: link.StateNoHello})
	ports := []usb.Port{{Path: weird, VID: 0x303A, PID: 0x1001}}
	s.USB = &usb.Watcher{List: func() ([]usb.Port, error) { return ports, nil }}
	s.USB.Refresh()
	data, _ := os.ReadFile(path)
	data = []byte(strings.Replace(string(data), `"/dev/cu.ailleurs"`, `"/dev/cu.a\"b<c"`, 1))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	s.Displays.(*displays.Store).Reload()
	raw := get(t, s, "GET", "127.0.0.1:7342", "/afficheurs").Body.String()
	wantNotIn(t, "page brute", raw, `x"y<z`, `y<z`, `a"b<c`, `b<c`, `"port":"`)
	decoded := html.UnescapeString(raw)
	lt := `\u00` + `3c` // < tel que json.Marshal l'échappe
	wantIn(t, "page décodée", decoded,
		`hx-vals="{"op":"exclure","port":"/dev/cu.x\"y`+lt+`z"}"`,
		`hx-vals="{"op":"reessayer","port":"/dev/cu.x\"y`+lt+`z"}"`,
		`hx-vals="{"op":"autoriser","port":"/dev/cu.a\"b`+lt+`c"}"`)
	// Ce que le navigateur envoie se relit bien en un seul port.
	start := strings.Index(decoded, `{"op":"exclure","port":"/dev/cu.x`)
	end := strings.Index(decoded[start:], `}"`)
	var vals map[string]string
	if err := json.Unmarshal([]byte(decoded[start:start+end+1]), &vals); err != nil || len(vals) != 2 || vals["port"] != weird {
		t.Errorf("hx-vals relu : %v %v", vals, err)
	}
}

// Un hello malveillant (modèle, firmware) est échappé partout, bulle de
// confirmation comprise.
func TestDisplayHelloEscaped(t *testing.T) {
	s, store, _, _ := displaySetup(t)
	if _, _, err := store.Hello(protocol.Hello{ID: "evil-1234", Model: `<script>alert(1)</script>`, Firmware: `"'><b>x`, Sections: []protocol.Section{protocol.SectionQuotas}}, t0); err != nil {
		t.Fatal(err)
	}
	raw := get(t, s, "GET", "127.0.0.1:7342", "/afficheurs").Body.String()
	wantNotIn(t, "page", raw, "<script>alert", `"'><b>`, "<b>x")
	wantIn(t, "page", raw,
		`&lt;script&gt;alert(1)&lt;/script&gt;`,
		`firmware &#34;&#39;&gt;&lt;b&gt;x`,
		`hx-confirm="Oublier la fiche de &lt;script&gt;alert(1)&lt;/script&gt; 1234 ?`,
		`value="&lt;script&gt;alert(1)&lt;/script&gt; 1234"`)
}

// Le bandeau « mise à jour suspendue » n'est que dans la page complète de
// l'onglet Afficheurs, caché (page.js le montre).
func TestDisplaySuspendedBanner(t *testing.T) {
	s, _, _, _ := displaySetup(t)
	body := get(t, s, "GET", "127.0.0.1:7342", "/afficheurs").Body.String()
	wantIn(t, "onglet Afficheurs", body, `<p id="afficheurs-suspendu" class="suspendu" hidden>`)
	for _, p := range []string{"/", "/statut", "/etat"} {
		wantNotIn(t, p, get(t, s, "GET", "127.0.0.1:7342", p).Body.String(), "afficheurs-suspendu")
	}
}

// hxValsAt : l'objet hx-vals du bouton qui suit marker dans la page décodée.
func hxValsAt(t *testing.T, decoded, marker string) map[string]string {
	t.Helper()
	i := strings.Index(decoded, marker)
	if i < 0 {
		t.Fatalf("%s absent", marker)
	}
	rest := decoded[i:]
	j := strings.Index(rest, `hx-vals=`)
	if j < 0 {
		t.Fatalf("hx-vals absent après %s", marker)
	}
	rest = rest[j+len(`hx-vals=`):]
	quote := rest[:1]
	end := strings.Index(rest[1:], quote+" ")
	var vals map[string]string
	if err := json.Unmarshal([]byte(rest[1:1+end]), &vals); err != nil {
		t.Fatalf("hx-vals %q : %v", rest[1:1+end], err)
	}
	return vals
}

// Les autres hx-vals de la page (Acquitter, Pause, hooks) sont aussi encodés
// par le serveur : un identifiant avec " ne peut pas ajouter de clé.
func TestPageValsEscaped(t *testing.T) {
	s, src, _ := withActions(t)
	s.Info.Started = t0 // le bloc Serveur, où vit la ligne des hooks
	s.Hooks = func() Check { return Check{Optional: true, Text: "dans settings.json"} }
	s.HooksAction = func(bool) (string, error) { return "fait", nil }
	sink := src.Sink()
	sink.Session(core.Session{ID: "s1", Project: "beacon", State: core.Waiting})
	weird := `r1","x":"1`
	sink.Request(core.Request{ID: weird, SessionID: "s1", Kind: core.Permission, Text: "ls"})
	page := html.UnescapeString(get(t, s, "GET", "127.0.0.1:7342", "/").Body.String())
	if v := hxValsAt(t, page, `hx-post="/action/dismiss"`); len(v) != 1 || v["id"] != "essai/"+weird {
		t.Errorf("Acquitter : %v", v)
	}
	if v := hxValsAt(t, page, `hx-post="/action/pause"`); len(v) != 1 || v["paused"] != "true" {
		t.Errorf("Pause : %v", v)
	}
	statut := html.UnescapeString(get(t, s, "GET", "127.0.0.1:7342", "/statut").Body.String())
	if v := hxValsAt(t, statut, `hx-post="/action/hooks"`); len(v) != 1 || v["install"] != "true" {
		t.Errorf("hooks : %v", v)
	}
}
