package main

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/access"
)

const tok = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// server : un faux serveur qui note la requête et répond reply.
func server(t *testing.T, code int, reply string) (path string, got *http.Request, body *bytes.Buffer) {
	t.Helper()
	got = &http.Request{}
	body = &bytes.Buffer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*got = *r.Clone(r.Context())
		io.Copy(body, r.Body)
		w.WriteHeader(code)
		io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	path = filepath.Join(t.TempDir(), access.FileName)
	if err := access.Write(path, access.Access{URL: srv.URL + "/", Token: tok}); err != nil {
		t.Fatal(err)
	}
	return path, got, body
}

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

const permission = `{"hook_event_name":"PermissionRequest","session_id":"s1","tool_name":"Bash"}`

func TestRelaysEventAndCopiesReply(t *testing.T) {
	reply := `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`
	path, got, body := server(t, 200, reply)
	var out bytes.Buffer
	run(strings.NewReader(permission), &out, env(map[string]string{"CLAUDE_CODE_ENTRYPOINT": "claude-desktop"}), path, http.DefaultClient)
	if out.String() != reply {
		t.Errorf("sortie : %q", out.String())
	}
	if got.URL.Path != "/hook/claude" || got.Method != "POST" || body.String() != permission {
		t.Errorf("requête : %s %s %q", got.Method, got.URL.Path, body)
	}
	if got.Header.Get("Authorization") != "Bearer "+tok || got.Header.Get("Content-Type") != "application/json" ||
		got.Header.Get("X-Beacon-Entrypoint") != "claude-desktop" {
		t.Errorf("en-têtes : %v", got.Header)
	}
}

func TestSilentCases(t *testing.T) {
	for name, c := range map[string]struct {
		code  int
		reply string
	}{
		"réponse vide":   {200, ""},
		"erreur serveur": {500, `{"x":1}`},
		"jeton refusé":   {401, "jeton refusé"},
		"pas du JSON":    {200, "allow"},
		"espaces seuls":  {200, "  \n"},
	} {
		path, _, _ := server(t, c.code, c.reply)
		var out bytes.Buffer
		run(strings.NewReader(permission), &out, env(nil), path, http.DefaultClient)
		if out.Len() != 0 {
			t.Errorf("%s : sortie %q", name, out.String())
		}
	}
}

func TestNoServer(t *testing.T) {
	var out bytes.Buffer
	// Fichier d'accès absent.
	run(strings.NewReader(permission), &out, env(nil), filepath.Join(t.TempDir(), access.FileName), http.DefaultClient)
	// Pas de dossier de cache.
	run(strings.NewReader(permission), &out, env(nil), "", http.DefaultClient)
	// Serveur arrêté : port fermé.
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	url := "http://" + ln.Addr().String() + "/"
	ln.Close()
	path := filepath.Join(t.TempDir(), access.FileName)
	access.Write(path, access.Access{URL: url, Token: tok})
	run(strings.NewReader(permission), &out, env(nil), path, http.DefaultClient)
	if out.Len() != 0 {
		t.Errorf("sortie sans serveur : %q", out.String())
	}
}

func TestEntrypointOmittedWhenAbsent(t *testing.T) {
	path, got, _ := server(t, 200, "")
	run(strings.NewReader(`{"hook_event_name":"Stop","session_id":"s1"}`), io.Discard, env(nil), path, http.DefaultClient)
	if _, ok := got.Header["X-Beacon-Entrypoint"]; ok {
		t.Error("en-tête d'origine envoyé vide")
	}
}

// Seule une décision de PermissionRequest est recopiée : un autre programme
// qui répondrait à la place du serveur ne pilote pas Claude.
func TestOnlyPermissionDecisionsCopied(t *testing.T) {
	allow := `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`
	for name, c := range map[string]struct {
		event, reply string
		copied       bool
	}{
		"autorisation":                    {permission, allow, true},
		"refus":                           {permission, `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"non"}}}`, true},
		"décision sur un autre événement": {`{"hook_event_name":"PreToolUse","session_id":"s1"}`, allow, false},
		"sortie d'un autre hook":          {permission, `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"allow"}}`, false},
		"comportement inconnu":            {permission, `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"ask"}}}`, false},
		"contexte ajouté":                 {`{"hook_event_name":"UserPromptSubmit","session_id":"s1"}`, `{"hookSpecificOutput":{"hookEventName":"UserPromptSubmit","additionalContext":"x"}}`, false},
	} {
		path, _, _ := server(t, 200, c.reply)
		var out bytes.Buffer
		run(strings.NewReader(c.event), &out, env(nil), path, http.DefaultClient)
		if got := out.Len() > 0; got != c.copied {
			t.Errorf("%s : recopié %v, attendu %v (%q)", name, got, c.copied, out.String())
		}
	}
}

// Serveur lent : un événement d'état rend la main au bout de eventTimeout,
// une permission attend au-delà.
func TestTimeouts(t *testing.T) {
	old := eventTimeout
	eventTimeout = 100 * time.Millisecond
	defer func() { eventTimeout = old }()
	allow := `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(400 * time.Millisecond)
		io.WriteString(w, allow)
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), access.FileName)
	access.Write(path, access.Access{URL: srv.URL + "/", Token: tok})

	start := time.Now()
	run(strings.NewReader(`{"hook_event_name":"Stop","session_id":"s1"}`), io.Discard, env(nil), path, http.DefaultClient)
	if d := time.Since(start); d > 300*time.Millisecond {
		t.Errorf("événement d'état : %v, attendu ~100 ms", d)
	}
	var out bytes.Buffer
	run(strings.NewReader(permission), &out, env(nil), path, http.DefaultClient)
	if out.String() != allow {
		t.Errorf("permission coupée au délai des événements : %q", out.String())
	}
}

func TestLimits(t *testing.T) {
	path, got, _ := server(t, 200, "")
	// Entrée trop grosse : rien n'est envoyé.
	huge := `{"hook_event_name":"Stop","session_id":"s1","x":"` + strings.Repeat("a", 16<<20) + `"}`
	run(strings.NewReader(huge), io.Discard, env(nil), path, http.DefaultClient)
	if got.Method != "" {
		t.Error("entrée trop grosse envoyée")
	}
	// Origine trop longue : en-tête omis.
	run(strings.NewReader(permission), io.Discard, env(map[string]string{"CLAUDE_CODE_ENTRYPOINT": strings.Repeat("x", 65)}), path, http.DefaultClient)
	if _, ok := got.Header["X-Beacon-Entrypoint"]; ok {
		t.Error("origine de plus de 64 caractères envoyée")
	}
	// Réponse trop grosse : rien.
	big := `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow","message":"` + strings.Repeat("a", 1<<20) + `"}}}`
	path2, _, _ := server(t, 200, big)
	var out bytes.Buffer
	run(strings.NewReader(permission), &out, env(nil), path2, http.DefaultClient)
	if out.Len() != 0 {
		t.Error("réponse de plus de 1 Mio recopiée")
	}
}
