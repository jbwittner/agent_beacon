package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Lignes inspirées de vrais transcripts (Claude Code 2.1.33x), raccourcies.
const (
	lineUser      = `{"parentUuid":null,"isSidechain":false,"type":"user","message":{"role":"user","content":"lance s9"},"uuid":"u1","timestamp":"2026-12-08T21:20:00.000Z","entrypoint":"claude-desktop","cwd":"/Users/x/projet","sessionId":"s1","version":"2.1.335","gitBranch":"main"}`
	lineAssistant = `{"isSidechain":false,"type":"assistant","message":{"model":"claude-opus-5-5","role":"assistant","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":2,"cache_creation_input_tokens":949,"cache_read_input_tokens":118277,"output_tokens":402}},"timestamp":"2026-12-08T21:27:31.732Z","entrypoint":"claude-desktop","gitBranch":"main","sessionId":"s1"}`
	lineTitle     = `{"type":"custom-title","customTitle":"Lance S9","sessionId":"s1"}`
	lineAgentName = `{"type":"agent-name","agentName":"Nom d'agent","sessionId":"s1"}`
	lineSidechain = `{"isSidechain":true,"type":"assistant","message":{"model":"claude-haiku-5-5","usage":{"input_tokens":5,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}},"timestamp":"2026-12-08T21:28:00Z","gitBranch":"main"}`
	lineSynthetic = `{"isSidechain":false,"type":"assistant","message":{"model":"<synthetic>","usage":{"input_tokens":0}},"timestamp":"2026-12-08T21:29:00Z"}`
)

func writeTranscript(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s1.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func appendTo(t *testing.T, path, s string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

func TestTranscriptRead(t *testing.T) {
	path := writeTranscript(t, lineUser, `{"type":"queue-operation"}`, "pas du json", lineAssistant, lineAgentName, lineTitle, lineSidechain, lineSynthetic)
	tr := &transcript{path: path}
	changed, _, err := tr.read()
	if err != nil || !changed {
		t.Fatalf("read : %v %v", changed, err)
	}
	want := transcriptInfo{
		CustomTitle: "Lance S9",
		AgentName:   "Nom d'agent",
		Model:       "claude-opus-5-5",
		Branch:      "main",
		Entrypoint:  "claude-desktop",
		Context:     2 + 949 + 118277,
		Started:     time.Date(2026, 12, 8, 21, 20, 0, 0, time.UTC),
		Last:        time.Date(2026, 12, 8, 21, 29, 0, 0, time.UTC), // la plus récente, sous-agent et synthétique compris
	}
	if !tr.info.Started.Equal(want.Started) || !tr.info.Last.Equal(want.Last) {
		t.Errorf("début %v, fin %v, attendu %v, %v", tr.info.Started, tr.info.Last, want.Started, want.Last)
	}
	tr.info.Started, tr.info.Last = want.Started, want.Last
	if tr.info != want {
		t.Errorf("info %+v\nattendu %+v", tr.info, want)
	}
	if changed, _, _ := tr.read(); changed {
		t.Error("relecture sans ajout : changement annoncé")
	}
}

func TestTranscriptIncremental(t *testing.T) {
	path := writeTranscript(t, lineUser)
	tr := &transcript{path: path}
	tr.read()
	if tr.info.Model != "" || tr.info.Branch != "main" {
		t.Fatalf("info %+v", tr.info)
	}
	// Ligne en cours d'écriture : pas lue tant qu'elle n'est pas finie.
	half := len(lineAssistant) / 2
	appendTo(t, path, lineAssistant[:half])
	if changed, _, _ := tr.read(); changed || tr.info.Model != "" {
		t.Fatalf("ligne incomplète lue : %+v", tr.info)
	}
	appendTo(t, path, lineAssistant[half:]+"\n")
	if changed, _, _ := tr.read(); !changed || tr.info.Model != "claude-opus-5-5" {
		t.Fatalf("suite non lue : %+v", tr.info)
	}
	appendTo(t, path, `{"type":"assistant","message":{"model":"claude-sonnet-5-5","usage":{"input_tokens":10,"cache_read_input_tokens":20,"cache_creation_input_tokens":30}},"gitBranch":"s9"}`+"\n")
	tr.read()
	if tr.info.Model != "claude-sonnet-5-5" || tr.info.Context != 60 || tr.info.Branch != "s9" {
		t.Errorf("dernière réponse : %+v", tr.info)
	}
}

func TestTranscriptRewritten(t *testing.T) {
	path := writeTranscript(t, lineUser, lineAssistant, lineTitle)
	tr := &transcript{path: path}
	tr.read()
	if err := os.WriteFile(path, []byte(lineAgentName+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tr.read()
	if tr.info.AgentName != "Nom d'agent" || tr.info.CustomTitle != "" || tr.info.Model != "" {
		t.Errorf("transcript réécrit : %+v", tr.info)
	}
}

func TestTranscriptLongLine(t *testing.T) {
	big := `{"type":"user","message":{"content":"` + strings.Repeat("x", MaxLine) + `"}}`
	path := writeTranscript(t, lineUser, big, lineAssistant)
	tr := &transcript{path: path}
	if _, _, err := tr.read(); err != nil {
		t.Fatal(err)
	}
	if tr.info.Model != "claude-opus-5-5" {
		t.Errorf("ligne après une ligne géante non lue : %+v", tr.info)
	}
}

func TestTranscriptMissing(t *testing.T) {
	tr := &transcript{path: filepath.Join(t.TempDir(), "absent.jsonl")}
	if _, _, err := tr.read(); err == nil {
		t.Error("transcript absent : pas d'erreur")
	}
}

func TestTranscriptSummaryFallback(t *testing.T) {
	path := writeTranscript(t, `{"type":"summary","summary":"Résumé ancien format","leafUuid":"x"}`)
	tr := &transcript{path: path}
	tr.read()
	if tr.info.Summary != "Résumé ancien format" {
		t.Errorf("résumé %q", tr.info.Summary)
	}
}
