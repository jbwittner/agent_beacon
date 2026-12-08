package claude

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Installation des hooks dans settings.json (en général
// ~/.claude/settings.json) : les entrées de beacon-hook sont ajoutées,
// remplacées ou retirées, sans toucher au reste du fichier (autres réglages,
// hooks des autres outils comme rtk, ordre des clés). Une entrée est à nous
// si sa commande lance un programme nommé beacon-hook, quel que soit son
// dossier : installer deux fois, ou depuis un autre dossier, ne crée aucun
// doublon.

// HookName : nom du programme des hooks ; c'est ce nom qui désigne nos
// entrées dans settings.json.
const HookName = "beacon-hook"

// BackupDirName : dossier des sauvegardes de settings.json, dans le cache
// du serveur.
const BackupDirName = "sauvegardes-settings-claude"

// KeepBackups : nombre de sauvegardes de settings.json gardées.
const KeepBackups = 10

// HooksState : nos hooks dans settings.json.
type HooksState string

// États possibles.
const (
	HooksAbsent    HooksState = "absent"    // aucune entrée à nous
	HooksInstalled HooksState = "installed" // toutes, à jour, vers ce beacon-hook
	HooksOutdated  HooksState = "outdated"  // présentes mais incomplètes, autre chemin ou autres délais
)

// HooksStatus : ce que settings.json contient de nos hooks.
type HooksStatus struct {
	State HooksState
	// Commands : les commandes de nos entrées trouvées, sans doublon.
	Commands []string
}

// Text : l'état en une ligne, en français.
func (st HooksStatus) Text() string {
	switch st.State {
	case HooksInstalled:
		return "installés"
	case HooksOutdated:
		return "à mettre à jour (" + strings.Join(st.Commands, ", ") + ")"
	}
	return "absents"
}

// Hooks : l'installation des hooks dans un settings.json.
type Hooks struct {
	Settings  string        // chemin de settings.json
	Hook      string        // chemin absolu de beacon-hook
	Timeout   time.Duration // délai des demandes du serveur
	BackupDir string        // sauvegardes avant écriture ; vide : à côté du fichier
	Now       func() time.Time
}

// member : une clé d'objet JSON et sa valeur, telle quelle.
type member struct {
	Key   string
	Value json.RawMessage
}

// object : objet JSON qui garde l'ordre de ses clés.
type object []member

func (o object) get(key string) (json.RawMessage, bool) {
	for _, m := range o {
		if m.Key == key {
			return m.Value, true
		}
	}
	return nil, false
}

func (o *object) set(key string, v json.RawMessage) {
	for i, m := range *o {
		if m.Key == key {
			(*o)[i].Value = v
			return
		}
	}
	*o = append(*o, member{key, v})
}

func (o *object) del(key string) {
	*o = slices.DeleteFunc(*o, func(m member) bool { return m.Key == key })
}

func (o *object) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return errors.New("objet JSON attendu")
	}
	*o = nil
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		key, _ := tok.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return err
		}
		*o = append(*o, member{key, v})
	}
	_, err = dec.Token() // '}'
	return err
}

func (o object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := marshal(m.Key)
		b.Write(k)
		b.WriteByte(':')
		b.Write(m.Value)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// marshal : JSON compact, sans échapper < > & (json.Marshal les réécrit en
// \u003c… jusque dans les valeurs gardées telles quelles : le reste de
// settings.json changerait).
func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

func raw(v any) json.RawMessage {
	data, err := marshal(v)
	if err != nil {
		panic(err)
	}
	return data
}

// entry : notre entrée pour un événement, clés dans l'ordre habituel.
func (h *Hooks) entry(ev string) object {
	cmd := shellQuote(h.Hook)
	o := object{{"type", raw("command")}, {"command", raw(cmd)}}
	if ev == "PermissionRequest" {
		return append(o, member{"timeout", raw(permissionTimeoutS(h.Timeout))})
	}
	return append(o, member{"timeout", raw(asyncTimeoutS)}, member{"async", raw(true)})
}

// ours : la commande d'une entrée de hook lance beacon-hook.
func ours(cmd string) bool {
	cmd = strings.TrimSpace(cmd)
	var prog string
	if strings.HasPrefix(cmd, "'") {
		prog = cmd[1:]
		if i := strings.Index(prog, "'"); i >= 0 {
			prog = prog[:i]
		}
	} else if strings.HasPrefix(cmd, `"`) {
		prog = cmd[1:]
		if i := strings.Index(prog, `"`); i >= 0 {
			prog = prog[:i]
		}
	} else if f := strings.Fields(cmd); len(f) > 0 {
		prog = f[0]
	}
	return filepath.Base(prog) == HookName
}

// edit : settings.json lu, modifié par change (qui reçoit le bloc
// « hooks » sans nos entrées), puis réécrit s'il a changé. Vrai si écrit.
func (h *Hooks) edit(add bool) (bool, error) {
	data, mode, err := h.read()
	if err != nil {
		return false, err
	}
	top, err := parse(data)
	if err != nil {
		return false, err
	}
	before, _ := format(top)

	hooks := object{}
	if v, ok := top.get("hooks"); ok {
		if err := json.Unmarshal(v, &hooks); err != nil {
			return false, fmt.Errorf("%s : « hooks » n'est pas un objet : %v", h.Settings, err)
		}
	}
	if _, err := strip(&hooks); err != nil {
		return false, fmt.Errorf("%s : %v", h.Settings, err)
	}
	if add {
		for _, ev := range Events {
			var groups []json.RawMessage
			if v, ok := hooks.get(ev); ok {
				json.Unmarshal(v, &groups) // vérifié par strip
			}
			groups = append(groups, raw(object{{"hooks", raw([]object{h.entry(ev)})}}))
			hooks.set(ev, raw(groups))
		}
	}
	if len(hooks) == 0 {
		top.del("hooks")
	} else {
		top.set("hooks", raw(hooks))
	}
	after, err := format(top)
	if err != nil {
		return false, err
	}
	if bytes.Equal(before, after) {
		return false, nil
	}
	if data != nil {
		if err := h.backup(data); err != nil {
			return false, fmt.Errorf("sauvegarde de %s : %v (rien n'est modifié)", h.Settings, err)
		}
	}
	return true, h.write(after, mode)
}

// Install ajoute nos entrées (en remplaçant celles d'un autre chemin ou
// d'anciens délais) ; vrai si settings.json a été réécrit.
func (h *Hooks) Install() (bool, error) {
	if !filepath.IsAbs(h.Hook) {
		return false, fmt.Errorf("%s : chemin absolu attendu", h.Hook)
	}
	return h.edit(true)
}

// Uninstall retire nos entrées ; vrai si settings.json a été réécrit.
func (h *Hooks) Uninstall() (bool, error) { return h.edit(false) }

// Status dit si nos entrées sont en place et à jour.
func (h *Hooks) Status() (HooksStatus, error) {
	data, _, err := h.read()
	if err != nil {
		return HooksStatus{}, err
	}
	top, err := parse(data)
	if err != nil {
		return HooksStatus{}, err
	}
	hooks := object{}
	if v, ok := top.get("hooks"); ok {
		if err := json.Unmarshal(v, &hooks); err != nil {
			return HooksStatus{}, fmt.Errorf("%s : « hooks » n'est pas un objet", h.Settings)
		}
	}
	found, err := strip(&hooks)
	if err != nil {
		return HooksStatus{}, fmt.Errorf("%s : %v", h.Settings, err)
	}
	st := HooksStatus{State: HooksAbsent}
	total := 0
	for _, entries := range found {
		for _, e := range entries {
			total++
			var c struct {
				Command string `json:"command"`
			}
			json.Unmarshal(e, &c)
			if !slices.Contains(st.Commands, c.Command) {
				st.Commands = append(st.Commands, c.Command)
			}
		}
	}
	if total == 0 {
		return st, nil
	}
	st.State = HooksInstalled
	if total != len(Events) {
		st.State = HooksOutdated
	}
	for _, ev := range Events {
		want, _ := format(h.entry(ev))
		got := found[ev]
		if len(got) != 1 {
			st.State = HooksOutdated
			continue
		}
		var o object
		json.Unmarshal(got[0], &o)
		if g, _ := format(o); !bytes.Equal(g, want) {
			st.State = HooksOutdated
		}
	}
	return st, nil
}

// strip retire nos entrées du bloc « hooks » : un groupe qui n'avait que
// les nôtres disparaît, puis un événement resté sans groupe. Renvoie nos
// entrées par événement.
func strip(hooks *object) (map[string][]json.RawMessage, error) {
	found := map[string][]json.RawMessage{}
	for i := 0; i < len(*hooks); i++ {
		ev := (*hooks)[i]
		var groups []json.RawMessage
		if err := json.Unmarshal(ev.Value, &groups); err != nil {
			return nil, fmt.Errorf("hooks.%s n'est pas une liste", ev.Key)
		}
		removed := false
		kept := groups[:0:0]
		for _, g := range groups {
			var grp object
			if json.Unmarshal(g, &grp) != nil {
				kept = append(kept, g) // pas un objet : pas à nous, gardé tel quel
				continue
			}
			v, ok := grp.get("hooks")
			var entries []json.RawMessage
			if !ok || json.Unmarshal(v, &entries) != nil {
				kept = append(kept, g)
				continue
			}
			mine := false
			others := entries[:0:0]
			for _, e := range entries {
				var c struct {
					Command string `json:"command"`
				}
				if json.Unmarshal(e, &c) == nil && ours(c.Command) {
					found[ev.Key] = append(found[ev.Key], e)
					mine = true
					continue
				}
				others = append(others, e)
			}
			if !mine {
				kept = append(kept, g)
				continue
			}
			removed = true
			if len(others) > 0 {
				grp.set("hooks", raw(others))
				kept = append(kept, raw(grp))
			}
		}
		if !removed {
			continue
		}
		if len(kept) == 0 {
			hooks.del(ev.Key)
			i--
			continue
		}
		(*hooks)[i].Value = raw(kept)
	}
	return found, nil
}

// parse : le contenu de settings.json ; vide ou absent : objet vide.
func parse(data []byte) (object, error) {
	top := object{}
	if len(bytes.TrimSpace(data)) == 0 {
		return top, nil
	}
	if err := json.Unmarshal(data, &top); err != nil {
		return nil, fmt.Errorf("settings.json illisible, rien n'est modifié : %v", err)
	}
	return top, nil
}

// format : JSON indenté de deux espaces, comme Claude écrit settings.json.
func format(v any) ([]byte, error) {
	data, err := marshal(v)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err := json.Indent(&b, data, "", "  "); err != nil {
		return nil, err
	}
	b.WriteByte('\n')
	return b.Bytes(), nil
}

// target : le fichier réellement écrit (settings.json peut être un lien
// vers un dépôt de configuration : le lien est gardé).
func (h *Hooks) target() string {
	if real, err := filepath.EvalSymlinks(h.Settings); err == nil {
		return real
	}
	return h.Settings
}

// read : contenu et droits de settings.json ; absent : nil, 0644.
func (h *Hooks) read() ([]byte, os.FileMode, error) {
	data, err := os.ReadFile(h.Settings)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0o644, nil
	}
	if err != nil {
		return nil, 0, err
	}
	mode := os.FileMode(0o644)
	if st, err := os.Stat(h.target()); err == nil {
		mode = st.Mode().Perm()
	}
	return data, mode, nil
}

// write remplace settings.json d'un coup (fichier temporaire puis
// renommage dans le même dossier).
func (h *Hooks) write(data []byte, mode os.FileMode) error {
	path := h.target()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".settings-*.json")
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
	return os.Rename(tmp.Name(), path)
}

// backup copie l'ancien settings.json (droits 0600) et ne garde que les
// KeepBackups dernières copies.
func (h *Hooks) backup(data []byte) error {
	dir := h.BackupDir
	if dir == "" {
		dir = filepath.Dir(h.target())
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	now := time.Now
	if h.Now != nil {
		now = h.Now
	}
	name := "settings-" + now().Format("20060102-150405.000") + ".json"
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		return err
	}
	old, _ := filepath.Glob(filepath.Join(dir, "settings-*.json"))
	slices.Sort(old)
	for len(old) > KeepBackups {
		os.Remove(old[0])
		old = old[1:]
	}
	return nil
}
