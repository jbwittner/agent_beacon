package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
)

// Modification depuis la page (S16) : chaque clé est décrite (Field) pour
// construire le formulaire, les valeurs reçues sont relues et validées comme
// le fichier (FromForm), et le fichier est réécrit d'un coup avec seulement
// les clés qui diffèrent des valeurs par défaut (Encode, Save).

// Kind : type d'une clé.
type Kind string

// Types de clé.
const (
	KindBool Kind = "bool"
	KindInt  Kind = "int"
	// KindTable : table préfixe → nombre (context.windows), éditée comme un
	// texte d'une entrée « préfixe = nombre » par ligne.
	KindTable Kind = "table"
)

// Field : une clé, sa valeur effective et ce qu'il faut pour la modifier.
type Field struct {
	Key     string // notation pointée, « logs.max_size_mb »
	Section string // première partie de la clé, « logs »
	Kind    Kind
	Value   string // valeur effective, comme dans le fichier
	Default string // valeur par défaut
	Bool    bool   // KindBool
	Int     int    // KindInt
	Min     int    // KindInt : bornes
	Max     int
	Unit    string // KindInt : « Mo », « s »… ; vide : sans unité
	Table   string // KindTable : une entrée « préfixe = nombre » par ligne
	Help    string // ce que fait la clé, une phrase
	// Restart : prise en compte au prochain démarrage seulement ; sinon
	// appliquée à chaud par le serveur.
	Restart bool
}

// fieldInfo : ce que le type Go ne dit pas d'une clé.
type fieldInfo struct {
	Help     string
	Min, Max int
	Unit     string
	Restart  bool
}

// infos : une entrée par clé (un test vérifie qu'aucune ne manque).
var infos = map[string]fieldInfo{
	"logs.max_size_mb":            {Help: "Taille d'un fichier du journal avant rotation.", Min: MinLogSizeMB, Max: MaxLogSizeMB, Unit: "Mo"},
	"logs.keep":                   {Help: "Anciens fichiers du journal gardés après rotation.", Min: MinLogKeep, Max: MaxLogKeep},
	"requests.timeout_s":          {Help: "Délai d'une demande sans décision : au-delà, l'outil garde son dialogue, jamais d'autorisation. Les hooks de Claude Code sont à réinstaller ensuite (onglet Statut).", Min: MinTimeoutS, Max: MaxTimeoutS, Unit: "s"},
	"web.port":                    {Help: "Port de la page de suivi et des hooks sur 127.0.0.1 ; 0 : page fermée (et plus de hooks ni d'icône).", Min: 0, Max: MaxWebPort, Restart: true},
	"menubar.enabled":             {Help: "Icône dans la barre des menus (macOS)."},
	"notifications.permission":    {Help: "Notification pour une permission en attente."},
	"notifications.question":      {Help: "Notification pour une question de l'agent."},
	"notifications.failed":        {Help: "Notification quand un tour se termine en échec."},
	"notifications.done":          {Help: "Notification quand un tour se termine."},
	"opencode.enabled":            {Help: "Suivre le service local d'opencode (sessions et permissions)."},
	"displays.enabled":            {Help: "Ouvrir les liaisons USB avec les afficheurs ; désactivé : aucun port ouvert, liaisons fermées. Les fiches sont dans afficheurs.json."},
	"quotas.claude.enabled":       {Help: "Mesurer les quotas Claude ; désactivé : aucune requête, aucun identifiant lu."},
	"quotas.claude.interval_min":  {Help: "Minutes entre deux mesures des quotas Claude ; plus court risque des refus (429) d'Anthropic.", Min: MinClaudeIntervalMin, Max: MaxIntervalMin, Unit: "min"},
	"quotas.copilot.enabled":      {Help: "Mesurer les quotas Copilot ; désactivé : aucune requête, aucun identifiant lu."},
	"quotas.copilot.interval_min": {Help: "Minutes entre deux mesures des quotas Copilot.", Min: MinCopilotIntervalMin, Max: MaxIntervalMin, Unit: "min"},
	"quotas.stale_min":            {Help: "Âge au-delà duquel une mesure de quota est montrée périmée et ne compte plus dans l'alerte.", Min: MinStaleMin, Max: MaxStaleMin, Unit: "min"},
	"context.windows":             {Help: "Tokens de contexte par préfixe de nom de modèle, une ligne « préfixe = tokens » ; le plus long préfixe l'emporte, la taille donnée par opencode passe avant. Sert au contexte en % ; vide : pas de pourcentage."},
}

// SectionNames : titre de chaque section dans le formulaire.
var SectionNames = map[string]string{
	"logs":          "Journal",
	"requests":      "Demandes",
	"web":           "Page de suivi",
	"menubar":       "Icône de barre des menus",
	"notifications": "Notifications",
	"opencode":      "opencode",
	"displays":      "Afficheurs",
	"quotas":        "Quotas",
	"context":       "Contexte des modèles",
}

// Fields : toutes les clés, dans l'ordre du fichier.
func (c Config) Fields() []Field {
	def := map[string]string{}
	for _, s := range Default().Settings() {
		def[s.Key] = s.Value
	}
	var out []Field
	walk(reflect.ValueOf(c), "", func(key string, v reflect.Value) {
		info := infos[key]
		f := Field{Key: key, Section: strings.SplitN(key, ".", 2)[0], Value: fmt.Sprint(v.Interface()), Default: def[key],
			Min: info.Min, Max: info.Max, Unit: info.Unit, Help: info.Help, Restart: info.Restart}
		switch v.Kind() {
		case reflect.Bool:
			f.Kind, f.Bool = KindBool, v.Bool()
		case reflect.Int:
			f.Kind, f.Int = KindInt, int(v.Int())
		case reflect.Map:
			f.Kind, f.Table = KindTable, v.Interface().(ContextWindows).Lines()
		}
		out = append(out, f)
	})
	return out
}

// walk appelle fn pour chaque clé (champ final) de v, dans l'ordre.
func walk(v reflect.Value, prefix string, fn func(key string, v reflect.Value)) {
	t := v.Type()
	for i := range t.NumField() {
		name := prefix + strings.Split(t.Field(i).Tag.Get("json"), ",")[0]
		if f := v.Field(i); f.Kind() == reflect.Struct {
			walk(f, name+".", fn)
		} else {
			fn(name, f)
		}
	}
}

// FromForm part de base et lit chaque clé dans get (nom du champ = clé).
// Une case à cocher absente vaut false ; un nombre absent garde la valeur de
// base. Le résultat est validé comme le fichier.
func FromForm(base Config, get func(key string) (string, bool)) (Config, error) {
	c := base
	var err error
	walk(reflect.ValueOf(&c).Elem(), "", func(key string, v reflect.Value) {
		if err != nil {
			return
		}
		raw, ok := get(key)
		switch v.Kind() {
		case reflect.Bool:
			v.SetBool(ok && (raw == "on" || raw == "true"))
		case reflect.Int:
			if !ok {
				return
			}
			n, e := strconv.Atoi(strings.TrimSpace(raw))
			if e != nil {
				err = fmt.Errorf("%s : nombre entier attendu, pas %q", key, raw)
				return
			}
			v.SetInt(int64(n))
		case reflect.Map:
			if !ok {
				return
			}
			w, e := ParseContextWindows(raw)
			if e != nil {
				err = fmt.Errorf("%s : %w", key, e)
				return
			}
			v.Set(reflect.ValueOf(w))
		}
	})
	if err != nil {
		return base, err
	}
	return c, c.Validate()
}

// Changed : les clés dont la valeur diffère entre a et b, dans l'ordre.
func Changed(a, b Config) []string {
	va := map[string]string{}
	for _, s := range a.Settings() {
		va[s.Key] = s.Value
	}
	var out []string
	for _, s := range b.Settings() {
		if va[s.Key] != s.Value {
			out = append(out, s.Key)
		}
	}
	return out
}

// Encode : le fichier pour c, avec seulement les clés qui diffèrent des
// valeurs par défaut, dans l'ordre (« {} » si aucune).
func Encode(c Config) []byte {
	def := map[string]string{}
	for _, s := range Default().Settings() {
		def[s.Key] = s.Value
	}
	type kv struct{ key, value string }
	var sections []string
	keys := map[string][]kv{}
	walk(reflect.ValueOf(c), "", func(key string, v reflect.Value) {
		if fmt.Sprint(v.Interface()) == def[key] {
			return
		}
		sec, name, _ := strings.Cut(key, ".")
		if keys[sec] == nil {
			sections = append(sections, sec)
		}
		val, _ := json.Marshal(v.Interface())
		keys[sec] = append(keys[sec], kv{name, string(val)})
	})
	if len(sections) == 0 {
		return []byte("{}\n")
	}
	var b bytes.Buffer
	b.WriteString("{\n")
	for i, sec := range sections {
		fmt.Fprintf(&b, "  %q: {\n", sec)
		for j, x := range keys[sec] {
			fmt.Fprintf(&b, "    %q: %s", x.key, x.value)
			if j < len(keys[sec])-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString("  }")
		if i < len(sections)-1 {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
	}
	b.WriteString("}\n")
	return b.Bytes()
}

// Version : empreinte d'un contenu de fichier (vide : fichier absent), pour
// refuser d'écraser un fichier modifié à la main depuis l'ouverture de la
// page.
func Version(data []byte) string {
	if data == nil {
		return "absent"
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

// ReadVersion : l'empreinte du fichier path tel qu'il est maintenant.
func ReadVersion(path string) (string, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return Version(nil), nil
	}
	if err != nil {
		return "", err
	}
	return Version(data), nil
}

// Save écrit data dans path d'un coup : fichier temporaire dans le même
// dossier, synchronisé, puis renommé. Un lien symbolique est suivi (le
// fichier pointé est remplacé, le lien gardé) ; les droits d'un fichier
// existant sont gardés, 0600 sinon.
func Save(path string, data []byte) error {
	target := path
	if real, err := filepath.EvalSymlinks(path); err == nil {
		target = real
	}
	mode := os.FileMode(0o600)
	if st, err := os.Stat(target); err == nil {
		mode = st.Mode().Perm()
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".config-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), target)
}
