package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestMissingFileGivesDefaults(t *testing.T) {
	l, err := Load(filepath.Join(t.TempDir(), FileName), false)
	if err != nil {
		t.Fatal(err)
	}
	if l.Found || l.Config != Default() {
		t.Errorf("absent : %+v", l)
	}
}

func TestMissingFileRequired(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), FileName), true); err == nil {
		t.Error("fichier exigé absent accepté")
	}
}

func TestPartialFileKeepsOtherDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	os.WriteFile(path, []byte(`{"logs": {"keep": 7}}`), 0o600)
	l, err := Load(path, false)
	if err != nil {
		t.Fatal(err)
	}
	want := Default()
	want.Logs.Keep = 7
	if !l.Found || l.Config != want {
		t.Errorf("lu %+v, attendu %+v", l.Config, want)
	}
}

func TestRefused(t *testing.T) {
	for _, data := range []string{
		`{"log": {}}`,                      // clé inconnue
		`{"logs": {"max_size": 3}}`,        // clé inconnue imbriquée
		`{"logs": {"max_size_mb": "5"}}`,   // mauvais type
		`{"logs": {"max_size_mb": 0}}`,     // trop petit
		`{"logs": {"max_size_mb": 101}}`,   // trop grand
		`{"logs": {"keep": 0}}`,            // trop petit
		`{"logs": {"keep": 21}}`,           // trop grand
		`{"requests": {"timeout_s": 9}}`,   // trop petit
		`{"requests": {"timeout_s": 541}}`, // trop grand
		`{"requests": {"timeout": 60}}`,    // clé inconnue
		`{"web": {"port": 80}}`,            // port réservé
		`{"web": {"port": 65536}}`,         // trop grand
		`{"web": {"port": -1}}`,            // négatif
		`{"menubar": {"enabled": "oui"}}`,  // mauvais type
		`{"logs": {}} {}`,                  // contenu après l'objet
		`[]`,                               // pas un objet
		``,                                 // vide
	} {
		if _, err := Parse([]byte(data)); err == nil {
			t.Errorf("%q accepté", data)
		}
	}
}

// config.example.json donne toutes les clés, chacune à sa valeur par défaut.
func TestExampleIsDefaults(t *testing.T) {
	data, err := os.ReadFile("../../config.example.json")
	if err != nil {
		t.Fatal(err)
	}
	want, _ := json.MarshalIndent(Default(), "", "  ")
	if string(data) != string(want)+"\n" {
		t.Errorf("config.example.json ne correspond pas aux valeurs par défaut ; attendu :\n%s", want)
	}
}

// Chaque clé est décrite dans docs/configuration.md.
func TestEveryKeyIsDocumented(t *testing.T) {
	doc, err := os.ReadFile("../../../docs/configuration.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range keys(reflect.TypeOf(Config{}), "") {
		if !strings.Contains(string(doc), "`"+key+"`") {
			t.Errorf("clé %s absente de docs/configuration.md", key)
		}
	}
}

// keys : clés feuilles de `t` en notation pointée (logs.keep…).
func keys(t reflect.Type, prefix string) []string {
	var out []string
	for i := range t.NumField() {
		f := t.Field(i)
		name := prefix + strings.Split(f.Tag.Get("json"), ",")[0]
		if f.Type.Kind() == reflect.Struct {
			out = append(out, keys(f.Type, name+".")...)
		} else {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func TestWebPortZeroClosesPage(t *testing.T) {
	c, err := Parse([]byte(`{"web": {"port": 0}}`))
	if err != nil || c.Web.Port != 0 {
		t.Errorf("port 0 : %+v, %v", c.Web, err)
	}
}

// Settings donne toutes les clés, avec leur valeur.
func TestSettingsCoverEveryKey(t *testing.T) {
	var got []string
	values := map[string]string{}
	for _, s := range Default().Settings() {
		got = append(got, s.Key)
		values[s.Key] = s.Value
	}
	sort.Strings(got)
	if want := keys(reflect.TypeOf(Config{}), ""); !reflect.DeepEqual(got, want) {
		t.Errorf("clés %v, attendu %v", got, want)
	}
	if values["requests.timeout_s"] != "300" || values["menubar.enabled"] != "true" {
		t.Errorf("valeurs : %v", values)
	}
}
