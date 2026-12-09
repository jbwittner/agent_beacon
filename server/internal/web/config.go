package web

import (
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"

	"github.com/jbwittner/agent_beacon/server/internal/config"
)

// Onglet Réglages (S16) : la configuration montrée en formulaire, validée
// par le serveur, écrite d'un coup dans config.json et appliquée à chaud
// quand c'est possible. Le formulaire n'est pas dans le flux SSE : il ne
// bouge pas pendant la saisie.

// ActionConfig : enregistrer les réglages (une valeur par clé, nom du champ =
// clé ; « version » : empreinte du fichier à l'ouverture de la page).
const ActionConfig = "/action/config"

// ConfigEditor : la configuration vue et modifiée par l'onglet Réglages.
type ConfigEditor interface {
	// Form : les réglages effectifs, le fichier et son empreinte.
	Form() ConfigForm
	// Save valide values, écrit le fichier et applique ce qui peut l'être.
	// ErrConfigChanged : le fichier a changé depuis version (rien écrit).
	Save(values url.Values, version string) (SaveResult, error)
}

// ConfigForm : ce que montre l'onglet Réglages.
type ConfigForm struct {
	Path    string // fichier de configuration
	Found   bool   // faux : absent, valeurs par défaut
	Version string // empreinte du fichier (config.Version)
	Fields  []config.Field
}

// SaveResult : ce qu'un enregistrement a changé.
type SaveResult struct {
	Changed []string // clés modifiées ; vide : rien à écrire
	Restart []string // parmi elles, prises en compte au prochain démarrage
	Notes   []string // ce que l'utilisateur doit encore faire (réinstaller les hooks…)
	Version string   // nouvelle empreinte du fichier
}

// ErrConfigChanged : config.json a été modifié à la main depuis l'ouverture
// de la page.
var ErrConfigChanged = errors.New("config.json a changé depuis l'ouverture de la page : recharger la page avant d'enregistrer")

// configSection : une section du formulaire.
type configSection struct {
	Name   string // « logs »
	Title  string // « Journal »
	Fields []config.Field
}

// configView : l'onglet Réglages.
type configView struct {
	ConfigForm
	Sections []configSection
}

func (s *Server) configView() *configView {
	if s.Config == nil {
		return nil
	}
	f := s.Config.Form()
	v := &configView{ConfigForm: f}
	for _, x := range f.Fields {
		if n := len(v.Sections); n == 0 || v.Sections[n-1].Name != x.Section {
			v.Sections = append(v.Sections, configSection{Name: x.Section, Title: config.SectionNames[x.Section]})
		}
		last := &v.Sections[len(v.Sections)-1]
		last.Fields = append(last.Fields, x)
	}
	return v
}

var configReply = template.Must(template.New("reglages").Parse(`<div class="retour {{if .OK}}ok{{else}}erreur{{end}}"><p>{{.Text}}</p>{{range .More}}<p class="desc">{{.}}</p>{{end}}</div>` +
	`{{if .Version}}<input type="hidden" name="version" id="config-version" value="{{.Version}}" hx-swap-oob="true">{{end}}`))

func (s *Server) actionConfig(w http.ResponseWriter, r *http.Request) {
	if s.Config == nil {
		reply(w, http.StatusNotFound, false, "Réglages : modification indisponible.")
		return
	}
	res, err := s.Config.Save(r.PostForm, r.PostFormValue("version"))
	out := struct {
		OK      bool
		Text    string
		More    []string
		Version string
	}{}
	code := http.StatusOK
	switch {
	case errors.Is(err, ErrConfigChanged):
		code, out.Text = http.StatusConflict, "Rien enregistré : "+err.Error()+"."
	case err != nil:
		code, out.Text = http.StatusBadRequest, "Rien enregistré : "+err.Error()+"."
	case len(res.Changed) == 0:
		out.OK, out.Text = true, "Aucun changement : rien à enregistrer."
	default:
		out.OK, out.Version = true, res.Version
		out.Text = "Enregistré : " + strings.Join(res.Changed, ", ") + "."
		live := len(res.Changed) - len(res.Restart)
		switch {
		case len(res.Restart) == 0:
			out.More = append(out.More, "Appliqué tout de suite.")
		case live == 0:
			out.More = append(out.More, "Pris en compte au prochain démarrage du serveur (./dev.sh restart) : "+strings.Join(res.Restart, ", ")+".")
		default:
			out.More = append(out.More, "Le reste est appliqué tout de suite ; au prochain démarrage seulement (./dev.sh restart) : "+strings.Join(res.Restart, ", ")+".")
		}
		out.More = append(out.More, res.Notes...)
		s.logf("réglages modifiés depuis la page : %s", strings.Join(res.Changed, ", "))
		s.notifyPage()
	}
	if err != nil {
		s.logf("réglages depuis la page refusés : %v", err)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	configReply.Execute(w, out)
}
