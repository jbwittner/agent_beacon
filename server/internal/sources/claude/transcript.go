package claude

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"time"
)

// MaxLine : longueur maximale d'une ligne du transcript ; au-delà (sortie
// d'outil énorme), elle est sautée sans être lue en mémoire.
const MaxLine = 32 << 20

// transcript lit le transcript d'une session (JSONL écrit par Claude Code,
// format non documenté) par morceaux : chaque lecture reprend où la
// précédente s'est arrêtée, à la dernière ligne complète. Lecture tolérante :
// ligne illisible, type inconnu ou champ manquant sont ignorés.
//
// Un transcript n'est lu que par la boucle de la source : pas de verrou.
type transcript struct {
	path string
	off  int64 // début de la première ligne pas encore lue
	size int64 // taille au dernier passage, pour ne rien relire

	lastErr string // dernière erreur journalisée, pour ne pas la répéter

	info transcriptInfo
	act  activity // détail de la session, à côté de info (qui reste comparable)
}

// openFile : ouverture du transcript (remplacée par les tests qui comptent
// les ouvertures).
var openFile = os.Open

// transcriptInfo : ce que le transcript dit d'une session.
type transcriptInfo struct {
	CustomTitle string    // titre donné par l'utilisateur (/rename, Desktop)
	AgentName   string    // nom d'agent
	Summary     string    // résumé (anciennes versions)
	Model       string    // modèle de la dernière réponse
	Branch      string    // gitBranch le plus récent
	Entrypoint  string    // cli, claude-desktop, sdk-cli…
	Context     int       // tokens de contexte de la dernière réponse
	Started     time.Time // premier horodatage
	Last        time.Time // horodatage le plus récent (dernier message, réponse ou outil)
}

// record : les champs lus d'une ligne du transcript.
type record struct {
	Type        string `json:"type"`
	CustomTitle string `json:"customTitle"`
	AgentName   string `json:"agentName"`
	Summary     string `json:"summary"`
	GitBranch   string `json:"gitBranch"`
	Entrypoint  string `json:"entrypoint"`
	Timestamp   string `json:"timestamp"`
	IsSidechain bool   `json:"isSidechain"`
	// Pour le détail de la session (activity) : dossier de travail, ligne
	// produite par Claude Code (isMeta), dernier prompt, mode de permission,
	// contenu du message (texte ou blocs) et résultat d'outil.
	Cwd            string          `json:"cwd"`
	IsMeta         bool            `json:"isMeta"`
	LastPrompt     string          `json:"lastPrompt"`
	PermissionMode string          `json:"permissionMode"`
	ToolUseResult  json.RawMessage `json:"toolUseResult"`
	// Content : texte d'une ligne queue-operation ; Attachment : pièce
	// jointe (queued_command) ; l'une ou l'autre porte la
	// <task-notification> de fin d'un sous-agent en fond.
	Content    string `json:"content"`
	Attachment struct {
		Type   string `json:"type"`
		Prompt string `json:"prompt"`
	} `json:"attachment"`
	Message        struct {
		Content json.RawMessage `json:"content"`
		Model   string          `json:"model"`
		Usage   *struct {
			Input         int `json:"input_tokens"`
			CacheRead     int `json:"cache_read_input_tokens"`
			CacheCreation int `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

// read lit les lignes ajoutées depuis la lecture précédente ; info : les
// informations de la session ont changé, act : son détail a changé.
// Fichier raccourci (réécrit) : relu depuis le début.
func (t *transcript) read() (info, act bool, err error) {
	f, err := openFile(t.path)
	if err != nil {
		return false, false, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return false, false, err
	}
	if !st.Mode().IsRegular() {
		return false, false, errors.New("pas un fichier ordinaire")
	}
	before := t.info
	if st.Size() < t.off { // réécrit
		*t = transcript{path: t.path}
		t.act.dirty = true // détail vidé, à republier même si rien ne suit
	}
	if st.Size() == t.size {
		return false, t.act.changed(), nil
	}
	t.size = st.Size()
	if _, err := f.Seek(t.off, io.SeekStart); err != nil {
		return false, false, err
	}
	r := bufio.NewReaderSize(f, 64<<10)
	for {
		line, n, complete, err := readLine(r)
		if !complete {
			break // dernière ligne en cours d'écriture : reprise au prochain passage
		}
		t.off += n
		if line != nil {
			t.apply(line)
		}
		if err != nil {
			break
		}
	}
	return t.info != before, t.act.changed(), nil
}

// readLine lit une ligne jusqu'au saut de ligne compris : son contenu (nil
// si elle dépasse MaxLine), le nombre d'octets consommés, et si elle est
// complète (une ligne sans saut de ligne final n'est pas finie d'écrire).
func readLine(r *bufio.Reader) (line []byte, n int64, complete bool, err error) {
	var buf []byte
	skip := false
	for {
		chunk, err := r.ReadSlice('\n')
		n += int64(len(chunk))
		if !skip {
			if len(buf)+len(chunk) > MaxLine {
				skip, buf = true, nil
			} else {
				buf = append(buf, chunk...)
			}
		}
		switch {
		case err == nil:
			if skip {
				return nil, n, true, nil
			}
			return buf, n, true, nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		default:
			return nil, n, false, err
		}
	}
}

// apply tient compte d'une ligne.
func (t *transcript) apply(line []byte) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 || line[0] != '{' {
		return
	}
	var rec record
	if json.Unmarshal(line, &rec) != nil {
		return
	}
	var ts time.Time
	if rec.Timestamp != "" {
		ts, _ = time.Parse(time.RFC3339Nano, rec.Timestamp)
	}
	t.act.apply(&rec, ts)
	if !ts.IsZero() {
		if t.info.Started.IsZero() {
			t.info.Started = ts
		}
		if ts.After(t.info.Last) {
			t.info.Last = ts
		}
	}
	if b := strings.TrimSpace(rec.GitBranch); b != "" {
		t.info.Branch = b
	}
	if e := strings.TrimSpace(rec.Entrypoint); e != "" {
		t.info.Entrypoint = e
	}
	switch rec.Type {
	case "custom-title":
		if v := strings.TrimSpace(rec.CustomTitle); v != "" {
			t.info.CustomTitle = v
		}
	case "agent-name":
		if v := strings.TrimSpace(rec.AgentName); v != "" {
			t.info.AgentName = v
		}
	case "summary":
		if v := strings.TrimSpace(rec.Summary); v != "" {
			t.info.Summary = v
		}
	case "assistant":
		// Réponses des sous-agents (chaîne latérale) et messages produits par
		// Claude Code lui-même (« <synthetic> ») : ni le modèle ni le contexte
		// de la session.
		m := rec.Message.Model
		if rec.IsSidechain || m == "" || strings.HasPrefix(m, "<") {
			break
		}
		t.info.Model = m
		if u := rec.Message.Usage; u != nil {
			t.info.Context = u.Input + u.CacheRead + u.CacheCreation
		}
	}
}

// first : la première valeur non vide.
func first(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
