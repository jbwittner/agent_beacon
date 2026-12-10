package config

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestEveryKeyDescribed(t *testing.T) {
	for _, f := range Default().Fields() {
		if f.Help == "" {
			t.Errorf("%s : pas d'aide (infos dans edit.go)", f.Key)
		}
		if f.Kind != KindBool && f.Kind != KindInt && f.Kind != KindTable {
			t.Errorf("%s : type %q non géré par le formulaire", f.Key, f.Kind)
		}
		if f.Kind == KindInt && f.Max <= f.Min {
			t.Errorf("%s : bornes %d à %d", f.Key, f.Min, f.Max)
		}
		if SectionNames[f.Section] == "" {
			t.Errorf("section %s sans titre", f.Section)
		}
		if f.Value != f.Default {
			t.Errorf("%s : %s au lieu de la valeur par défaut %s", f.Key, f.Value, f.Default)
		}
	}
	if n := len(infos); n != len(Default().Fields()) {
		t.Errorf("%d descriptions pour %d clés", n, len(Default().Fields()))
	}
}

func form(v url.Values) func(string) (string, bool) {
	return func(k string) (string, bool) {
		x, ok := v[k]
		if !ok || len(x) == 0 {
			return "", false
		}
		return x[0], true
	}
}

// formOf : le formulaire tel que la page l'envoie pour c (cases cochées
// seulement).
func formOf(c Config) url.Values {
	v := url.Values{}
	for _, f := range c.Fields() {
		switch {
		case f.Kind == KindInt:
			v.Set(f.Key, f.Value)
		case f.Kind == KindTable:
			v.Set(f.Key, f.Table)
		case f.Bool:
			v.Set(f.Key, "on")
		}
	}
	return v
}

func TestFromForm(t *testing.T) {
	base := Default()
	v := formOf(base)
	if c, err := FromForm(base, form(v)); err != nil || !reflect.DeepEqual(c, base) {
		t.Fatalf("formulaire inchangé : %+v, %v", c, err)
	}
	v.Set("logs.keep", " 7 ")
	v.Del("opencode.enabled") // case décochée
	c, err := FromForm(base, form(v))
	if err != nil {
		t.Fatal(err)
	}
	if c.Logs.Keep != 7 || c.Opencode.Enabled {
		t.Fatalf("lu : %+v", c)
	}
	if got := Changed(base, c); !slices.Equal(got, []string{"logs.keep", "opencode.enabled"}) {
		t.Fatalf("Changed = %v", got)
	}
	for key, val := range map[string]string{"logs.keep": "sept", "requests.timeout_s": "5", "web.port": "80"} {
		bad := formOf(base)
		bad.Set(key, val)
		if _, err := FromForm(base, form(bad)); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s = %q : erreur %v, attendu une erreur qui nomme la clé", key, val, err)
		}
	}
}

func TestEncodeOnlyChangedKeys(t *testing.T) {
	if got := string(Encode(Default())); got != "{}\n" {
		t.Fatalf("Encode(Default()) = %q", got)
	}
	c := Default()
	c.Logs.Keep = 7
	c.Web.Port = 0
	c.Opencode.Enabled = false
	want := "{\n  \"logs\": {\n    \"keep\": 7\n  },\n  \"web\": {\n    \"port\": 0\n  },\n  \"opencode\": {\n    \"enabled\": false\n  }\n}\n"
	if got := string(Encode(c)); got != want {
		t.Fatalf("Encode =\n%s\nattendu\n%s", got, want)
	}
	back, err := Parse(Encode(c))
	if err != nil || !reflect.DeepEqual(back, c) {
		t.Fatalf("relu : %+v, %v", back, err)
	}
}

func TestSaveAtomicKeepsModeAndLink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "depot", FileName)
	os.MkdirAll(filepath.Dir(real), 0o700)
	os.WriteFile(real, []byte("{}\n"), 0o640)
	link := filepath.Join(dir, FileName)
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	v1, _ := ReadVersion(link)
	if err := Save(link, []byte("{\"logs\": {\"keep\": 2}}\n")); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("lien remplacé par un fichier")
	}
	if fi, _ := os.Stat(real); fi.Mode().Perm() != 0o640 {
		t.Fatalf("droits %v, attendu 0640", fi.Mode().Perm())
	}
	if v2, _ := ReadVersion(link); v2 == v1 {
		t.Fatal("version inchangée après écriture")
	}
	entries, _ := os.ReadDir(filepath.Dir(real))
	if len(entries) != 1 {
		t.Fatalf("fichier temporaire laissé : %v", entries)
	}
	fresh := filepath.Join(dir, "neuf", FileName)
	if v, _ := ReadVersion(fresh); v != "absent" {
		t.Fatalf("version d'un fichier absent : %q", v)
	}
	if err := Save(fresh, []byte("{}\n")); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(fresh); fi.Mode().Perm() != 0o600 {
		t.Fatalf("nouveau fichier en %v, attendu 0600", fi.Mode().Perm())
	}
}

func TestContextWindowsDefault(t *testing.T) {
	c := Default()
	if c.Context.Windows["claude-"] != 200000 || len(c.Context.Windows) != 1 {
		t.Fatalf("défaut : %v", c.Context.Windows)
	}
	var f Field
	for _, x := range c.Fields() {
		if x.Key == "context.windows" {
			f = x
		}
	}
	if f.Kind != KindTable || f.Table != "claude- = 200000\n" || f.Value != "claude- = 200000" || f.Restart {
		t.Fatalf("champ : %+v", f)
	}
	// Deux appels ne partagent pas la table.
	Default().Context.Windows["x"] = 1
	if _, ok := Default().Context.Windows["x"]; ok {
		t.Fatal("Default partage sa table")
	}
}

func TestContextWindowsForm(t *testing.T) {
	base := Default()
	v := formOf(base)
	v.Set("context.windows", "\n gpt-5 = 400000 \r\nclaude- = 200000\n\nclaude-opus-5-5=1000000\n")
	c, err := FromForm(base, form(v))
	if err != nil {
		t.Fatal(err)
	}
	want := ContextWindows{"claude-": 200000, "claude-opus-5-5": 1000000, "gpt-5": 400000}
	if !reflect.DeepEqual(c.Context.Windows, want) {
		t.Fatalf("lu : %v", c.Context.Windows)
	}
	if got := Changed(base, c); !slices.Equal(got, []string{"context.windows"}) {
		t.Fatalf("Changed = %v", got)
	}
	if base.Context.Windows["gpt-5"] != 0 {
		t.Fatal("la base a été modifiée")
	}
	// Table vidée : permis (plus de pourcentage).
	v.Set("context.windows", "  \n")
	if c, err := FromForm(base, form(v)); err != nil || len(c.Context.Windows) != 0 {
		t.Fatalf("table vide : %v, %v", c.Context.Windows, err)
	}
	for _, bad := range []string{"claude-", "= 5", "claude- = deux", "claude- = 0", "claude- = 10000001", "a b = 5", "a,b = 5", "x = 1\nx = 2"} {
		v.Set("context.windows", bad)
		if _, err := FromForm(base, form(v)); err == nil || !strings.Contains(err.Error(), "context.windows") {
			t.Errorf("%q : erreur %v, attendu une erreur qui nomme la clé", bad, err)
		}
	}
}

func TestContextWindowsFile(t *testing.T) {
	c, err := Parse([]byte(`{"context": {"windows": {"gpt-": 128000}}}`))
	if err != nil || !reflect.DeepEqual(c.Context.Windows, ContextWindows{"gpt-": 128000}) {
		t.Fatalf("lu : %v, %v", c.Context.Windows, err)
	}
	want := "{\n  \"context\": {\n    \"windows\": {\"gpt-\":128000}\n  }\n}\n"
	if got := string(Encode(c)); got != want {
		t.Fatalf("Encode =\n%s", got)
	}
	big := map[string]int{}
	for i := range MaxContextWindows + 1 {
		big["m"+strconv.Itoa(i)] = 1000
	}
	data, _ := json.Marshal(map[string]any{"context": map[string]any{"windows": big}})
	for _, bad := range []string{
		`{"context": {"windows": {"": 1000}}}`,
		`{"context": {"windows": {"gpt-": 128000, "gpt-": 5}}}`, // préfixe en double
		`{"context": {"windows": {"claude-": -1}}}`,
		`{"context": {"windows": {"claude-": "200000"}}}`,
		`{"context": {"windows": {"a=b": 1000}}}`,
		`{"context": {"windows": {"` + strings.Repeat("x", 65) + `": 1000}}}`,
		string(data),
	} {
		if _, err := Parse([]byte(bad)); err == nil || !strings.Contains(err.Error(), "context.windows") && !strings.Contains(err.Error(), "JSON") {
			t.Errorf("%.60q : accepté ou mal nommé (%v)", bad, err)
		}
	}
}
