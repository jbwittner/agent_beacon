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
