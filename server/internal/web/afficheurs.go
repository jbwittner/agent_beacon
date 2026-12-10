package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/display"
	"github.com/jbwittner/agent_beacon/server/internal/displays"
	"github.com/jbwittner/agent_beacon/server/internal/link"
	"github.com/jbwittner/agent_beacon/server/internal/protocol"
)

// Onglet Afficheurs (S19) : une carte par fiche d'écran (afficheurs.json),
// reliée ou non, avec son état, son nom et ses rubriques modifiables, la
// taille de son dernier instantané et l'aperçu de ce qu'il reçoit ; puis
// les ports USB vus avec leur sort ; puis l'aperçu d'une fiche fictive.
//
// Le morceau est dans le flux SSE (états, tailles, aperçus changent) : la
// page (page.js) ne le remplace pas tant qu'une fiche est modifiée (valeurs
// différentes de celles rendues), et le dit par un bandeau. La version
// d'afficheurs.json que la page détient est dans un seul champ caché
// (#afficheurs-version), joint à chaque action (hx-include) et remplacé
// après chaque action réussie (hx-swap-oob, comme l'onglet Réglages) ; une action sur une version périmée (fichier modifié à
// la main, ou fiche d'un nouvel écran créée, depuis l'affichage) répond 409
// sans rien écrire.

// ActionDisplay : les actions de l'onglet Afficheurs. Champ op : fiche (ecran,
// nom, rubrique…, proposee…), oublier (ecran), liberer / reprendre (ecran), reprendre-port (port),
// exclure / autoriser (port), essayer (usb : VID:PID), reessayer (port) ;
// version : celle d'afficheurs.json affichée (fiche, oublier, exclure,
// autoriser, essayer).
const ActionDisplay = "/action/afficheur"

// DisplayLinks : ce que la page utilise du gestionnaire des liaisons
// (link.Manager).
type DisplayLinks interface {
	Status() []link.Status
	Release(id string) error
	Resume(id string) error
	Retry(port string) error
	// ReleasePort / ResumePort : libérer un port pour flasher et le rendre
	// (POST /api/afficheur, bouton Reprendre d'un port libéré).
	ReleasePort(path string) error
	ResumePort(path string) error
	// Settings : la fiche id a changé, réappliquée à l'instantané suivant.
	Settings(id string)
}

// DisplayStore : ce que la page utilise des fiches (displays.Store).
type DisplayStore interface {
	Snapshot() (displays.File, string)
	Broken() error
	New(id string) bool
	Update(version, id string, edit func(*displays.Card)) error
	Forget(version, id string) error
	SetExcluded(version, port string, excluded bool) error
	AddExtraUSB(version, id string) error
	Settings(id string, h protocol.Hello) protocol.Settings
}

// sectionLabels : les rubriques en français, dans la page.
var sectionLabels = map[protocol.Section]string{
	protocol.SectionQuotas:         "Quotas",
	protocol.SectionQuotaHistory:   "Courbes 24 h",
	protocol.SectionAgents:         "Agents",
	protocol.SectionTools:          "Outils (onglets)",
	protocol.SectionNotifications:  "Notifications",
	protocol.SectionRequests:       "Demandes",
	protocol.SectionSessions:       "Sessions",
	protocol.SectionSessionDetails: "Détails (projet, titre, branche…)",
}

// cardView : la carte d'un écran.
type cardView struct {
	ID, Name, Model, Firmware string
	Expected                  string // firmware compilé sur ce poste pour ce modèle, quand l'écran en tourne un autre (F45)
	FieldID                   string // « fiche-rond-1 » : id HTML de la carte
	State, StateClass         string // « relié » / ok, « non relié » / stopped…
	New                       bool   // créée par un hello depuis le démarrage, pas encore enregistrée
	NoCard                    bool   // relié sans fiche (oubliée) : recréée au prochain hello
	Linked, Released          bool
	Port, PortState           string // port de la liaison (ou du dernier hello) et son état
	Since                     when   // reliée ou libérée depuis
	Seen                      when   // dernier hello enregistré dans la fiche
	Size                      string // dernier instantané : taille, maximum, retraits
	Sections                  []sectionBox
	Sound, SoundOffered       bool // case « Son » cochée (pas de son coupé sur la fiche) ; grisée si l'écran annonce qu'il ne sonne pas
	Preview                   displayView
}

// sectionBox : une case de rubrique ; Offered faux : l'écran ne l'annonce
// pas (case grisée).
type sectionBox struct {
	Name             protocol.Section
	Label            string
	Checked, Offered bool
}

// displaysView : cartes, sort des ports, ligne de Statut et aperçus.
func (s *Server) displaysView(v *view, snap core.Snapshot, now time.Time) {
	in := s.protocolInput(snap, now)
	fictive := previewView("Fiche fictive « tout coché, 16 Kio »", in, protocol.AllSettings())
	v.Fictive = &fictive

	var statuses []link.Status
	if s.Links != nil {
		statuses = s.Links.Status()
	}
	var file displays.File
	if s.Displays != nil {
		file, v.CardsVersion = s.Displays.Snapshot()
		if err := s.Displays.Broken(); err != nil {
			v.CardsBroken = err.Error()
		}
	}
	v.CardsEdit = v.Actions && s.Displays != nil && v.CardsBroken == ""
	v.LinkEdit = v.Actions && s.Links != nil && v.CardsBroken == ""
	v.ExtraUSB, v.KnownUSB = file.ExtraUSB, knownIDs()

	// Sort des ports.
	byPort := map[string]link.Status{}
	for _, st := range statuses {
		byPort[st.Port] = st
	}
	plugged := map[string]bool{}
	for i := range v.Ports {
		p := &v.Ports[i]
		plugged[p.Path] = true
		st, ok := byPort[p.Path]
		if ok {
			p.State, p.Reason, p.Screen, p.Since = st.State, st.Reason, st.Name, stamp(st.Since, now)
			p.StateClass = portClass(st.State)
		}
		excluded := slices.Contains(file.Excluded, p.Path)
		known := p.Sim || knownPort(p.ID, file.ExtraUSB)
		cu := p.Sim || strings.HasPrefix(p.Path, "/dev/cu.")
		p.Allow = v.CardsEdit && excluded
		p.Exclude = v.CardsEdit && !excluded && known && cu
		p.Try = v.CardsEdit && !known && cu && p.ID != ""
		p.Retry = v.LinkEdit && ok && blocked(st.State)
		p.Resume = v.LinkEdit && ok && st.State == link.StateReleased
	}
	for _, path := range file.Excluded {
		if !plugged[path] {
			v.Excluded = append(v.Excluded, excludedPort(path))
		}
	}

	// Cartes : les fiches, et les écrans annoncés sur un port sans fiche
	// (oubliée pendant la liaison).
	byID := map[string]link.Status{}
	for _, st := range statuses {
		if st.ID == "" {
			continue
		}
		if old, ok := byID[st.ID]; !ok || old.State != link.StateLinked {
			byID[st.ID] = st
		}
		if st.State == link.StateLinked {
			v.Linked = append(v.Linked, st.Name)
		}
	}
	slices.Sort(v.Linked)
	ids := make([]string, 0, len(file.Cards))
	for id := range file.Cards {
		ids = append(ids, id)
	}
	for id, st := range byID {
		if _, ok := file.Cards[id]; !ok && (st.State == link.StateLinked || st.State == link.StateReleased) {
			ids = append(ids, id)
		}
	}
	for _, id := range ids {
		c, hasCard := file.Cards[id]
		st, hasStatus := byID[id]
		v.Cards = append(v.Cards, s.cardView(id, c, hasCard, st, hasStatus, in, now))
	}
	slices.SortFunc(v.Cards, func(a, b cardView) int {
		if a.Linked != b.Linked {
			if a.Linked {
				return -1
			}
			return 1
		}
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	if s.Links != nil || s.USB != nil {
		v.DisplaysLine = displaysLine(v, statuses)
	}
}

// cardView : la carte de l'écran id, d'après sa fiche (si elle existe) et
// l'état de son port (si un hello y est passé).
func (s *Server) cardView(id string, c displays.Card, hasCard bool, st link.Status, hasStatus bool, in protocol.Input, now time.Time) cardView {
	cv := cardView{ID: id, Name: c.Name, Model: c.Model, Firmware: c.Firmware, FieldID: fieldID("fiche", id), NoCard: !hasCard, Seen: stamp(c.Seen, now)}
	if cv.Name == "" {
		cv.Name = st.Name
	}
	if cv.Name == "" {
		cv.Name = id
	}
	if s.Displays != nil && hasCard {
		cv.New = s.Displays.New(id)
	}
	helloed := hasStatus && st.Hello.ID == id
	if hasStatus {
		cv.Port, cv.PortState = st.Port, st.State
		if cv.Model == "" {
			cv.Model, cv.Firmware = st.Model, st.Firmware
		}
	}
	if helloed {
		cv.Expected = st.Expected
	}
	switch {
	case hasStatus && st.State == link.StateLinked:
		cv.Linked, cv.State, cv.StateClass, cv.Since = true, "relié", "ok", stamp(st.Since, now)
	case hasStatus && st.State == link.StateReleased:
		cv.Released, cv.State, cv.StateClass, cv.Since = true, "libéré", "starting", stamp(st.Since, now)
	default:
		cv.State, cv.StateClass = "non relié", "stopped"
	}
	if (cv.Linked || cv.Released) && st.LastBytes > 0 {
		cv.Size = fmt.Sprintf("Dernier instantané : %s octets sur %s au plus", display.Thousands(st.LastBytes), display.Thousands(st.MaxBytes))
		switch st.Dropped {
		case 0:
			cv.Size += " · rien retiré."
		case 1:
			cv.Size += " · 1 élément retiré (le moins prioritaire, compté dans les « … de plus »)."
		default:
			cv.Size += fmt.Sprintf(" · %d éléments retirés (les moins prioritaires, comptés dans les « … de plus »).", st.Dropped)
		}
	}

	// Rubriques proposées : celles du hello de l'écran ; sans hello depuis
	// le démarrage, celles que la fiche connaît.
	var offered []protocol.Section
	if helloed {
		offered = protocol.Offered(st.Hello)
	} else {
		for _, sec := range protocol.Catalog {
			if _, ok := c.Sections[sec]; ok {
				offered = append(offered, sec)
			}
		}
	}
	for _, sec := range protocol.Catalog {
		cv.Sections = append(cv.Sections, sectionBox{Name: sec, Label: sectionLabels[sec], Checked: c.Sections[sec], Offered: slices.Contains(offered, sec)})
	}
	// Son : modifiable tant que le hello de l'écran ne dit pas qu'il ne sonne
	// pas (sans hello depuis le démarrage, on ne sait pas : modifiable).
	cv.Sound, cv.SoundOffered = !c.Muted, !helloed || st.Hello.Sounds
	settings, title := s.screenSettings(id, c, st, helloed)
	cv.Preview = previewView(title, in, settings)
	return cv
}

// screenSettings : les réglages de l'instantané de l'écran id : ceux de sa
// liaison s'il s'est annoncé (fiche et hello), sinon ceux de sa fiche avec
// les valeurs par défaut d'un hello (16 Kio, réponses, sons).
func (s *Server) screenSettings(id string, c displays.Card, st link.Status, helloed bool) (protocol.Settings, string) {
	if helloed && s.Displays != nil {
		return s.Displays.Settings(id, st.Hello), "Instantané que reçoit cet écran"
	}
	out := protocol.AllSettings()
	out.Sounds = !c.Muted
	for _, sec := range protocol.Catalog {
		out.Sections[sec] = c.Sections[sec]
	}
	return out, "Instantané d'après la fiche (taille, réponses et sons par défaut : son hello les donnera)"
}

// previewView : l'instantané de ces réglages, indenté, et ce qu'il porte.
func previewView(name string, in protocol.Input, settings protocol.Settings) displayView {
	p := protocol.Preview(in, settings)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false) // comme sur la liaison ; html/template échappe à l'affichage
	enc.SetIndent("", "  ")
	if err := enc.Encode(p); err != nil {
		return displayView{Name: name}
	}
	raw, _ := protocol.Encode(p)
	return displayView{
		Name: name, Settings: settingsText(settings), JSON: buf.String(),
		Summary: fmt.Sprintf("Instantané : %d sessions (+%d), %d demandes (+%d), %d notifications (+%d), %s octets sur %s au plus.",
			len(p.Sessions), p.SessionsMore, len(p.Requests), p.RequestsMore, len(p.Notifications), p.NotificationsMore,
			display.Thousands(len(raw)), display.Thousands(settings.MaxBytes)),
	}
}

// knownPort : VID:PID d'un modèle connu ou de usb_en_plus.
func knownPort(id string, extra []string) bool {
	return slices.ContainsFunc(knownIDs(), func(k string) bool { return strings.EqualFold(k, id) }) ||
		slices.ContainsFunc(extra, func(k string) bool { return strings.EqualFold(k, id) })
}

// blocked : un port qui n'est pas rouvert seul (pas de hello, refusé, perdu)
// ou qui attend son nouvel essai : bouton Réessayer.
func blocked(state string) bool {
	switch state {
	case link.StateNoHello, link.StateProtocol, link.StateDuplicate, link.StateLost:
		return true
	}
	return strings.HasPrefix(state, link.StateFrozen) || strings.HasPrefix(state, link.StateOpenFailed)
}

// portClass : la couleur du badge d'un état de port.
func portClass(state string) string {
	switch {
	case state == link.StateLinked:
		return "ok"
	case state == link.StateWaitHello, state == link.StateCandidate, state == link.StateReleased, state == link.StateOpening:
		return "starting"
	case state == link.StateBroken, state == link.StateOpenStuck, blocked(state):
		return "error"
	}
	return "stopped"
}

// displaysLine : la ligne « Afficheurs » de l'onglet Statut : les écrans
// reliés, ou pourquoi aucun.
func displaysLine(v *view, statuses []link.Status) string {
	switch n := len(v.Linked); {
	case n == 1:
		return "1 relié (" + v.Linked[0] + ")"
	case n > 1:
		return fmt.Sprintf("%d reliés (%s)", n, strings.Join(v.Linked, ", "))
	}
	var why []string
	for _, st := range statuses {
		if st.State != link.StateUnknown {
			why = append(why, st.Port+" : "+st.State)
		}
	}
	switch {
	case v.CardsBroken != "":
		return "aucun relié : " + v.CardsBroken
	case len(why) > 0:
		return "aucun relié : " + strings.Join(why, " · ")
	case v.Plugged != "":
		return "aucun relié : " + v.Plugged
	}
	return "aucun relié"
}

// serveSnapshot : GET /api/instantane?ecran=<id>, l'instantané que reçoit
// l'écran id (ou recevrait d'après sa fiche) ; sans paramètre, celui d'une
// fiche fictive « tout coché, 16 Kio ». Écran inconnu : 404.
func (s *Server) serveSnapshot(w http.ResponseWriter, r *http.Request) {
	settings := protocol.AllSettings()
	if id := r.URL.Query().Get("ecran"); id != "" {
		var ok bool
		if settings, ok = s.settingsOf(id); !ok {
			http.Error(w, "écran inconnu", http.StatusNotFound)
			return
		}
	}
	data, err := protocol.Encode(protocol.Preview(s.protocolInput(s.Core.Snapshot(), s.now()), settings))
	if err != nil {
		http.Error(w, "erreur", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(data)
}

// settingsOf : les réglages de l'instantané de l'écran id ; faux s'il n'a ni
// fiche ni liaison.
func (s *Server) settingsOf(id string) (protocol.Settings, bool) {
	if !protocol.ValidID(id) {
		return protocol.Settings{}, false
	}
	var st link.Status
	if s.Links != nil {
		for _, x := range s.Links.Status() {
			if x.Hello.ID == id && (x.State == link.StateLinked || st.Hello.ID == "") {
				st = x
			}
		}
	}
	var c displays.Card
	hasCard := false
	if s.Displays != nil {
		f, _ := s.Displays.Snapshot()
		c, hasCard = f.Cards[id]
	}
	if !hasCard && st.Hello.ID == "" {
		return protocol.Settings{}, false
	}
	settings, _ := s.screenSettings(id, c, st, st.Hello.ID == id)
	return settings, true
}

// maxName : longueur maximale du nom d'un écran (en caractères), la même
// que celle contrôlée au chargement d'afficheurs.json.
const maxName = displays.MaxName

var displayReply = template.Must(template.New("afficheur").Parse(`<p class="retour {{if .OK}}ok{{else}}erreur{{end}}">{{.Text}}</p>` +
	`{{if .Version}}<input type="hidden" name="version" id="afficheurs-version" value="{{.Version}}" hx-swap-oob="true">{{end}}`))

// errBadForm : action mal formée (400).
type errBadForm string

func (e errBadForm) Error() string { return string(e) }

func (s *Server) actionDisplay(w http.ResponseWriter, r *http.Request) {
	op := r.PostFormValue("op")
	text, err := s.displayAction(op, r)
	out := struct {
		OK            bool
		Text, Version string
	}{OK: err == nil, Text: text}
	code := http.StatusOK
	if err != nil {
		var bad errBadForm
		switch {
		case errors.Is(err, displays.ErrChanged):
			code, out.Text = http.StatusConflict, "Rien enregistré : "+err.Error()+" (édition à la main ou nouvel écran) : recharge la page."
		case errors.Is(err, displays.ErrBroken):
			code, out.Text = http.StatusConflict, "Rien fait : "+err.Error()+" (relu toutes les 10 s)."
		case errors.Is(err, displays.ErrUnknown):
			code, out.Text = http.StatusNotFound, "Rien fait : "+err.Error()+"."
		case errors.As(err, &bad):
			code, out.Text = http.StatusBadRequest, "Rien fait : "+err.Error()+"."
		default: // liaison : écran non relié, port non vu…
			code, out.Text = http.StatusConflict, "Rien fait : "+err.Error()+"."
		}
		s.logf("afficheurs depuis la page : %s refusé, %v", op, err)
	} else {
		s.logf("afficheurs depuis la page : %s", text)
		if s.Displays != nil {
			_, out.Version = s.Displays.Snapshot()
		}
		s.notifyPage()
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	displayReply.Execute(w, out)
}

// displayAction exécute une action de l'onglet Afficheurs ; rend le texte du
// retour. Rien n'est fait tant qu'afficheurs.json est à corriger.
func (s *Server) displayAction(op string, r *http.Request) (string, error) {
	version, id, port := r.PostFormValue("version"), r.PostFormValue("ecran"), r.PostFormValue("port")
	if s.Displays == nil || s.Links == nil {
		return "", errBadForm("afficheurs non suivis")
	}
	if err := s.Displays.Broken(); err != nil {
		return "", err
	}
	switch op {
	case "fiche":
		name := strings.TrimSpace(r.PostFormValue("nom"))
		if err := checkName(name); err != nil {
			return "", err
		}
		ticked := r.PostForm["rubrique"]
		var secs []string
		var muted bool
		err := s.Displays.Update(version, id, func(c *displays.Card) {
			c.Name = name
			for _, p := range r.PostForm["proposee"] {
				sec := protocol.Section(p)
				if !slices.Contains(protocol.Catalog, sec) {
					continue
				}
				c.Sections[sec] = slices.Contains(ticked, p)
			}
			// « son_propose » : la case Son était modifiable ; décochée = son coupé.
			if r.PostFormValue("son_propose") != "" {
				c.Muted = r.PostFormValue("son") == ""
			}
			muted = c.Muted
			for _, sec := range protocol.Catalog {
				if c.Sections[sec] {
					secs = append(secs, sectionLabels[sec])
				}
			}
		})
		if err != nil {
			return "", err
		}
		s.Links.Settings(id)
		what := "aucune rubrique"
		if len(secs) > 0 {
			what = "rubriques " + strings.Join(secs, ", ")
		}
		if muted {
			what += ", son coupé"
		}
		return fmt.Sprintf("Fiche « %s » enregistrée : %s ; appliquée au prochain instantané.", name, what), nil
	case "oublier":
		if err := s.Displays.Forget(version, id); err != nil {
			return "", err
		}
		s.Links.Settings(id)
		return "Fiche " + id + " oubliée : recréée au prochain hello de l'écran, avec les valeurs par défaut.", nil
	case "exclure", "autoriser":
		if !strings.HasPrefix(port, "/dev/") || len(port) > 256 {
			return "", errBadForm(fmt.Sprintf("port %q : chemin /dev/… attendu", port))
		}
		if err := s.Displays.SetExcluded(version, port, op == "exclure"); err != nil {
			return "", err
		}
		if op == "exclure" {
			return "Port " + port + " : ne sera jamais ouvert (ajouté à ports_exclus) ; liaison fermée s'il y en avait une.", nil
		}
		return "Port " + port + " : de nouveau ouvrable (retiré de ports_exclus).", nil
	case "essayer":
		vidpid := r.PostFormValue("usb")
		if err := s.Displays.AddExtraUSB(version, vidpid); err != nil {
			if errors.Is(err, displays.ErrChanged) || errors.Is(err, displays.ErrBroken) {
				return "", err
			}
			return "", errBadForm(err.Error())
		}
		return "VID:PID " + strings.ToUpper(vidpid) + " ajouté à usb_en_plus : ses ports sont essayés (rien n'y est écrit avant un hello valide).", nil
	case "liberer":
		if err := s.Links.Release(id); err != nil {
			return "", err
		}
		return "Écran " + id + " libéré : port fermé, pas rouvert avant « Reprendre » ou un rebranchement (pour flasher).", nil
	case "reprendre":
		if err := s.Links.Resume(id); err != nil {
			return "", err
		}
		return "Écran " + id + " repris : son port est rouvert.", nil
	case "reprendre-port":
		if err := s.Links.ResumePort(port); err != nil {
			return "", err
		}
		return "Port " + port + " repris : il est rouvert.", nil
	case "reessayer":
		if err := s.Links.Retry(port); err != nil {
			return "", err
		}
		return "Port " + port + " : nouvel essai.", nil
	}
	return "", errBadForm(fmt.Sprintf("action %q inconnue", op))
}

// checkName : nom d'écran non vide, au plus maxName caractères, sans
// caractère de contrôle.
func checkName(name string) error {
	switch {
	case name == "":
		return errBadForm("nom vide")
	case utf8.RuneCountInString(name) > maxName:
		return errBadForm(fmt.Sprintf("nom de plus de %d caractères", maxName))
	case strings.ContainsFunc(name, unicode.IsControl):
		return errBadForm("nom avec un caractère de contrôle")
	}
	return nil
}

// hxVals : la valeur d'un attribut hx-vals ({"op":…,"<key>":…}), encodée
// par le serveur (json.Marshal : guillemets et < échappés) et non par
// concaténation dans le gabarit : un chemin de port ou un identifiant
// bizarre ne peut pas ajouter de clé. html/template échappe ensuite
// l'attribut.
func hxVals(op, key, value string) string { return vals("op", op, key, value) }

// vals : la valeur d'un attribut hx-vals, l'objet JSON des paires clé,
// valeur dans cet ordre, encodé par json.Marshal (fonction « vals » des
// gabarits : Acquitter, Pause, hooks). Un nombre impair d'arguments perd
// le dernier.
func vals(kv ...string) string {
	var b strings.Builder
	b.WriteByte('{')
	for i := 0; i+1 < len(kv); i += 2 {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(kv[i])
		v, _ := json.Marshal(kv[i+1])
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.String()
}

// Vals : hx-vals d'une action sur ce port.
func (p portView) Vals(op string) string { return hxVals(op, "port", p.Path) }

// USBVals : hx-vals de « Essayer ce port » (son VID:PID).
func (p portView) USBVals() string { return hxVals("essayer", "usb", p.ID) }

// Vals : hx-vals d'une action sur cet écran.
func (c cardView) Vals(op string) string { return hxVals(op, "ecran", c.ID) }

// excludedPort : un port exclu pas branché.
type excludedPort string

// Vals : hx-vals d'une action sur ce port.
func (p excludedPort) Vals(op string) string { return hxVals(op, "port", string(p)) }
