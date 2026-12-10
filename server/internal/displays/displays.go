// Package displays : les fiches des afficheurs, dans afficheurs.json (à côté
// de config.json). Une fiche par identifiant d'écran, créée à son premier
// hello et réglée depuis la page ; le fichier porte aussi les ports jamais
// ouverts et les VID:PID à essayer en plus des deux connus.
//
// Le fichier est géré par le serveur mais peut être édité à la main : une
// édition valide est adoptée (Reload), une édition invalide met le magasin
// en état « cassé » (Broken) sans jamais réécrire le fichier de l'utilisateur.
//
// Une rubrique nouvellement proposée par un écran déjà connu (mise à jour du
// firmware) reste décochée jusqu'à ce qu'on la coche dans la page.
package displays

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jbwittner/agent_beacon/server/internal/config"
	"github.com/jbwittner/agent_beacon/server/internal/protocol"
)

// FileName : nom du fichier dans le dossier de configuration.
const FileName = "afficheurs.json"

var (
	// ErrBroken : le fichier est invalide ; aucune écriture n'est faite.
	ErrBroken = errors.New("afficheurs.json est à corriger")
	// ErrChanged : le fichier a changé depuis la version que la page affichait.
	ErrChanged = errors.New("afficheurs.json a changé depuis l'affichage de la page")
	// ErrUnknown : aucune fiche pour cet identifiant.
	ErrUnknown = errors.New("écran inconnu")
)

// Card : la fiche d'un écran.
type Card struct {
	Name     string                    `json:"nom"`
	Model    string                    `json:"modele"`
	Firmware string                    `json:"firmware"`
	Sections map[protocol.Section]bool `json:"rubriques"`
	// Muted : son coupé depuis la page ; l'écran ne reçoit plus de `sound`
	// (absent = faux : un écran qui sonne sonne tant qu'on ne le coupe pas).
	Muted bool      `json:"muet,omitempty"`
	Seen  time.Time `json:"vu"`
}

// File : le contenu d'afficheurs.json.
type File struct {
	Cards    map[string]Card `json:"ecrans"`
	Excluded []string        `json:"ports_exclus"`
	ExtraUSB []string        `json:"usb_en_plus"`
}

var vidpid = regexp.MustCompile(`^[0-9A-Fa-f]{4}:[0-9A-Fa-f]{4}$`)

// Store : le fichier, lu et écrit sous verrou. Sûr pour plusieurs
// goroutines (liaisons, page).
type Store struct {
	path string

	mu      sync.Mutex
	file    File   // dernier contenu valide lu
	disk    string // empreinte des octets du fichier tel que lu en dernier
	version string // version rendue à la page : contenu éditable à la main (voir pageVersion)
	loaded  bool
	broken  error           // nil ou ErrBroken enveloppée
	fresh   map[string]bool // fiches créées par un hello depuis le démarrage, pas encore enregistrées depuis la page (New)
}

// Open lit path : absent = vide ; invalide = Broken().
func Open(path string) *Store {
	s := &Store{path: path}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	return s
}

// MaxName : longueur maximale du nom d'un écran, en caractères.
const MaxName = 64

// ValidName : nom d'écran d'au plus MaxName caractères, sans caractère de
// contrôle (vide accepté : la page refuse un nom vide, pas le fichier).
func ValidName(name string) bool {
	return utf8.ValidString(name) && utf8.RuneCountInString(name) <= MaxName && !strings.ContainsFunc(name, unicode.IsControl)
}

// cleanName : un nom valide tiré de s (caractères de contrôle retirés, coupé
// à MaxName caractères).
func cleanName(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > MaxName {
		s = string(r[:MaxName])
	}
	return strings.TrimSpace(s)
}

// parse décode et valide un contenu ; les clés inconnues sont refusées (une
// faute de frappe dans ports_exclus ne doit pas lever une exclusion). Un
// contenu vide ou blanc est invalide (fichier tronqué) : seul un fichier
// absent vaut « aucune fiche ».
func parse(data []byte) (File, error) {
	var f File
	if len(bytes.TrimSpace(data)) == 0 {
		return File{}, errors.New("fichier vide")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return File{}, err
	}
	if dec.More() {
		return File{}, errors.New("contenu après l'objet JSON")
	}
	for id, c := range f.Cards {
		if !protocol.ValidID(id) {
			return File{}, fmt.Errorf("identifiant d'écran invalide : %q", id)
		}
		if !ValidName(c.Name) {
			return File{}, fmt.Errorf("nom de %s invalide (au plus %d caractères, sans caractère de contrôle)", id, MaxName)
		}
		for sec := range c.Sections {
			if !slices.Contains(protocol.Catalog, sec) {
				return File{}, fmt.Errorf("rubrique inconnue pour %s : %q", id, sec)
			}
		}
	}
	for _, p := range f.Excluded {
		if p == "" {
			return File{}, errors.New("ports_exclus : chemin vide")
		}
	}
	for _, v := range f.ExtraUSB {
		if !vidpid.MatchString(v) {
			return File{}, fmt.Errorf("usb_en_plus : %q n'est pas un VID:PID (ex. 10C4:EA60)", v)
		}
	}
	return normalize(f), nil
}

func normalize(f File) File {
	if f.Cards == nil {
		f.Cards = map[string]Card{}
	}
	if f.Excluded == nil {
		f.Excluded = []string{}
	}
	if f.ExtraUSB == nil {
		f.ExtraUSB = []string{}
	}
	for id, c := range f.Cards {
		if c.Sections == nil {
			c.Sections = map[protocol.Section]bool{}
			f.Cards[id] = c
		}
	}
	return f
}

func (f File) clone() File {
	out := File{
		Cards:    make(map[string]Card, len(f.Cards)),
		Excluded: slices.Clone(f.Excluded),
		ExtraUSB: slices.Clone(f.ExtraUSB),
	}
	for id, c := range f.Cards {
		c.Sections = cloneSections(c.Sections)
		out.Cards[id] = c
	}
	return normalize(out)
}

func cloneSections(m map[protocol.Section]bool) map[protocol.Section]bool {
	out := make(map[protocol.Section]bool, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// refresh relit le fichier (verrou tenu). Rend vrai si l'empreinte a changé.
// Un fichier illisible ou invalide met l'état en « cassé » ; le dernier
// contenu valide reste en mémoire.
func (s *Store) refresh() bool {
	data, err := os.ReadFile(s.path)
	absent := os.IsNotExist(err)
	if absent {
		data, err = nil, nil
	}
	if err != nil {
		s.loaded = false
		changed := s.broken == nil
		s.broken = fmt.Errorf("%w : %v", ErrBroken, err)
		return changed
	}
	v := config.Version(data)
	if s.loaded && v == s.disk {
		return false
	}
	s.loaded = true
	f, perr := normalize(File{}), error(nil) // absent : aucune fiche
	if !absent {
		f, perr = parse(data)
	}
	s.disk = v
	if perr != nil {
		s.version = v
		s.broken = fmt.Errorf("%w : %v", ErrBroken, perr)
		return true
	}
	s.file, s.broken = f, nil
	s.version = pageVersion(f, absent)
	return true
}

// pageVersion : la version que la page détient. Empreinte du contenu éditable
// à la main : modèle, firmware et dernière vue (réécrits par chaque hello)
// n'y comptent pas, pour qu'une reconnexion d'écran ne rende pas périmée la
// page ouverte. « absent » si le fichier n'existe pas.
func pageVersion(f File, absent bool) string {
	if absent {
		return config.Version(nil)
	}
	f = f.clone()
	for id, c := range f.Cards {
		c.Model, c.Firmware, c.Seen = "", "", time.Time{}
		f.Cards[id] = c
	}
	data, _ := json.Marshal(f)
	return config.Version(data)
}

// Reload relit le fichier si son empreinte a changé et adopte un contenu
// valide ; un contenu invalide met le magasin en état cassé. Rend vrai si
// quelque chose a changé.
func (s *Store) Reload() (changed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.refresh()
}

// Broken : nil, ou ErrBroken enveloppée avec la raison.
func (s *Store) Broken() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.broken
}

// Snapshot : une copie du contenu et sa version (empreinte, « absent » si le
// fichier n'existe pas). Cassé : le dernier contenu valide.
func (s *Store) Snapshot() (File, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.file.clone(), s.version
}

// mutate : relit sous verrou, refuse si cassé ou si version (non vide) n'est
// plus la bonne, applique fn sur une copie et écrit d'un coup.
func (s *Store) mutate(version string, fn func(*File) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	if s.broken != nil {
		return s.broken
	}
	if version != "" && version != s.version {
		return ErrChanged
	}
	f := s.file.clone()
	if err := fn(&f); err != nil {
		return err
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := config.Save(s.path, data); err != nil {
		return err
	}
	s.file, s.disk, s.version = f, config.Version(data), pageVersion(f, false)
	return nil
}

// Hello : enregistre le hello d'un écran. Fiche inconnue : créée (nom = modèle
// et 4 derniers caractères de l'id, toutes les rubriques proposées cochées) ;
// connue : modèle, firmware et dernière vue mis à jour, nom et rubriques
// gardés. Rend la fiche et vrai si elle est nouvelle.
func (s *Store) Hello(h protocol.Hello, now time.Time) (Card, bool, error) {
	if !protocol.ValidID(h.ID) {
		return Card{}, false, fmt.Errorf("identifiant d'écran invalide : %q", h.ID)
	}
	var card Card
	var created bool
	err := s.mutate("", func(f *File) error {
		c, ok := f.Cards[h.ID]
		if !ok {
			created = true
			tail := h.ID
			if len(tail) > 4 {
				tail = tail[len(tail)-4:]
			}
			c = Card{Name: cleanName(h.Model + " " + tail), Sections: defaults(h)}
		}
		c.Model, c.Firmware, c.Seen = h.Model, h.Firmware, now
		f.Cards[h.ID] = c
		card = c
		card.Sections = cloneSections(c.Sections)
		return nil
	})
	if err == nil && created {
		s.setFresh(h.ID, true)
	}
	return card, created, err
}

func (s *Store) setFresh(id string, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fresh == nil {
		s.fresh = map[string]bool{}
	}
	if on {
		s.fresh[id] = true
	} else {
		delete(s.fresh, id)
	}
}

// New : la fiche id a été créée par un hello depuis le démarrage du serveur
// et pas encore enregistrée depuis la page (la page la signale « Nouvel
// écran ») ; faux après Update ou Forget, et pour une fiche relue du fichier.
func (s *Store) New(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fresh[id]
}

func defaults(h protocol.Hello) map[protocol.Section]bool {
	m := map[protocol.Section]bool{}
	for _, sec := range protocol.Offered(h) {
		m[sec] = true
	}
	return m
}

// Update : modifie la fiche id (nom, rubriques) d'après la version affichée.
func (s *Store) Update(version, id string, edit func(*Card)) error {
	err := s.mutate(version, func(f *File) error {
		c, ok := f.Cards[id]
		if !ok {
			return ErrUnknown
		}
		edit(&c)
		if c.Sections == nil {
			c.Sections = map[protocol.Section]bool{}
		}
		f.Cards[id] = c
		return nil
	})
	if err == nil {
		s.setFresh(id, false)
	}
	return err
}

// Forget : supprime la fiche id (recréée au prochain hello).
func (s *Store) Forget(version, id string) error {
	err := s.mutate(version, func(f *File) error {
		if _, ok := f.Cards[id]; !ok {
			return ErrUnknown
		}
		delete(f.Cards, id)
		return nil
	})
	if err == nil {
		s.setFresh(id, false)
	}
	return err
}

// SetExcluded : ajoute ou retire port des ports jamais ouverts.
func (s *Store) SetExcluded(version, port string, excluded bool) error {
	if port == "" {
		return errors.New("chemin de port vide")
	}
	return s.mutate(version, func(f *File) error {
		if excluded {
			if !slices.Contains(f.Excluded, port) {
				f.Excluded = append(f.Excluded, port)
			}
		} else {
			f.Excluded = slices.DeleteFunc(f.Excluded, func(p string) bool { return p == port })
		}
		return nil
	})
}

// AddExtraUSB : ajoute un VID:PID (« 10C4:EA60 », casse indifférente) à
// essayer en plus des deux connus.
func (s *Store) AddExtraUSB(version, id string) error {
	if !vidpid.MatchString(id) {
		return fmt.Errorf("%q n'est pas un VID:PID (ex. 10C4:EA60)", id)
	}
	id = strings.ToUpper(id)
	return s.mutate(version, func(f *File) error {
		if !slices.Contains(f.ExtraUSB, id) {
			f.ExtraUSB = append(f.ExtraUSB, id)
		}
		return nil
	})
}

// Settings : ce que la liaison de l'écran h envoie : rubriques de sa fiche
// (ou les défauts d'une nouvelle) annoncées par lui, taille maximale, réponses
// d'après son hello, sons d'après son hello sauf son coupé sur la fiche.
func (s *Store) Settings(id string, h protocol.Hello) protocol.Settings {
	s.mu.Lock()
	card, ok := s.file.Cards[id]
	var ticked map[protocol.Section]bool
	muted := false
	if ok {
		ticked = cloneSections(card.Sections)
		muted = card.Muted
	}
	s.mu.Unlock()
	if !ok {
		ticked = defaults(h)
	}
	out := protocol.Settings{Sections: map[protocol.Section]bool{}, MaxBytes: h.Limit(), CanReply: h.CanReply, Sounds: h.Sounds && !muted}
	for _, sec := range protocol.Offered(h) {
		if ticked[sec] {
			out.Sections[sec] = true
		}
	}
	return out
}
