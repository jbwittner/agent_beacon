package main

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/quotas"
)

// logReprise : rien dans le journal sans ancien beacon-host ; une ligne avec
// les décomptes à la reprise ; rien à la seconde fois (témoin).
func TestLogReprise(t *testing.T) {
	cache := t.TempDir()
	quotaDir := filepath.Join(cache, "quotas")
	var buf bytes.Buffer
	logger := log.New(&buf, "", 0)
	h, err := quotas.OpenHistory(filepath.Join(quotaDir, quotas.HistoryFile), time.Now(), logger)
	if err != nil {
		t.Fatal(err)
	}

	logReprise(cache, quotaDir, h, logger)
	if buf.Len() != 0 {
		t.Fatalf("journal sans beacon-host : %q", buf.String())
	}

	old := `{"at":"` + time.Now().Add(-time.Hour).UTC().Format(time.RFC3339) + `","provider":"claude"}` + "\n"
	if err := os.WriteFile(filepath.Join(cache, "history.jsonl"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	logReprise(cache, quotaDir, h, logger)
	out := buf.String()
	if !strings.Contains(out, "reprise de beacon-host : historique 1 ligne(s) lue(s)") || !strings.Contains(out, "état claude : absent") {
		t.Fatalf("journal de reprise : %q", out)
	}
	buf.Reset()
	logReprise(cache, quotaDir, h, logger)
	if buf.Len() != 0 {
		t.Errorf("seconde reprise journalisée : %q", buf.String())
	}
}
