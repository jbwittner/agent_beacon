package displays

// Firmware attendu (F45, décision D54 de docs/decisions.md, reprise de
// v1.4.0) : ./dev.sh firmware <écran> note dans le cache la version qu'il
// vient de compiler pour ce modèle (agent-beacon afficheur attendu) ; un
// écran qui en annonce une autre dans son hello tourne un ancien firmware
// (ou celui d'un autre poste).
// Le serveur le signale (journal, carte de l'écran), sans jamais rien
// bloquer. Le fichier est relu à chaque fois : pas besoin de réinstaller le
// service après un flash.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unicode"

	"github.com/jbwittner/agent_beacon/server/internal/protocol"
)

// ExpectedFile : nom du fichier des firmwares compilés, dans le cache.
const ExpectedFile = "firmwares-compiles.json"

// maxVersion : longueur maximale d'une version (git describe en fait ~30).
const maxVersion = 64

// ReadExpected : les versions compilées sur ce poste, par modèle d'écran.
// Fichier absent, illisible ou invalide : aucune (pas de comparaison).
func ReadExpected(path string) map[string]string {
	data, err := os.ReadFile(path)
	if err != nil {
		return map[string]string{}
	}
	var m map[string]string
	if json.Unmarshal(data, &m) != nil || m == nil {
		return map[string]string{}
	}
	for model, v := range m {
		if checkExpected(model, v) != nil {
			delete(m, model)
		}
	}
	return m
}

// RecordExpected : note version comme firmware compilé pour model, en gardant
// les autres modèles ; écriture atomique, fichier 0600.
func RecordExpected(path, model, version string) error {
	if err := checkExpected(model, version); err != nil {
		return err
	}
	m := ReadExpected(path)
	m[model] = version
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+ExpectedFile+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// checkExpected : un modèle au format des identifiants d'écran, une version
// de 1 à maxVersion caractères imprimables.
func checkExpected(model, version string) error {
	if !protocol.ValidID(model) {
		return fmt.Errorf("modèle %q invalide (1 à %d caractères parmi A-Z a-z 0-9 . _ -)", model, protocol.MaxID)
	}
	if version == "" || len(version) > maxVersion {
		return fmt.Errorf("version %q : 1 à %d caractères", version, maxVersion)
	}
	for _, r := range version {
		if !unicode.IsPrint(r) {
			return errors.New("version : caractère non imprimable")
		}
	}
	return nil
}
