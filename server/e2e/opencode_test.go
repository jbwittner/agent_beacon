//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jbwittner/agent_beacon/server/internal/core"
	"github.com/jbwittner/agent_beacon/server/internal/sources/opencode"
)

// opencodeModel : modèle des sessions d'essai, le moins cher disponible
// chez le fournisseur Copilot (surchargeable : BEACON_E2E_OPENCODE_MODEL,
// « fournisseur/modèle »).
const opencodeModel = "github-copilot/claude-haiku-5.5"

// TestOpencode : le serveur de test suit le vrai service local d'opencode
// (celui d'opencode Desktop et de la TUI) ; une session d'essai, créée par
// l'API du service comme le fait un client, demande une commande shell :
// refusée avec un message, puis autorisée une fois, depuis le serveur.
// Sauté si le service n'est pas lancé, sauf avec BEACON_E2E_OPENCODE=required
// (./dev.sh e2e opencode) : en échec. Rien n'est laissé : les sessions
// d'essai sont archivées à la fin.
func TestOpencode(t *testing.T) {
	path, err := opencode.ServiceFile()
	if err != nil {
		unavailable(t, "%v", err)
	}
	var svc struct {
		URL      string `json:"url"`
		Password string `json:"password"`
	}
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &svc) != nil || svc.URL == "" {
		unavailable(t, "service opencode non lancé (service.json absent ou illisible)")
	}
	oc := &ocClient{url: svc.URL, password: svc.Password}
	if code := oc.call(t, "GET", "/api/session/active", nil, nil); code != http.StatusOK {
		unavailable(t, "service opencode injoignable : HTTP %d", code)
	}

	build := os.Getenv("BEACON_E2E_BUILD")
	if build == "" || !filepath.IsAbs(build) {
		t.Fatal("BEACON_E2E_BUILD (chemin absolu de .build) absent : lancer par ./dev.sh e2e")
	}
	e := &env{build: build}
	e.logs = filepath.Join(build, "e2e", time.Now().Format("20060102-150405")+"-opencode")
	e.home = filepath.Join(e.logs, "home")
	e.files = filepath.Join(os.TempDir(), "beacon-e2e-opencode-"+time.Now().Format("150405"))
	for _, d := range []string{e.home + "/config", e.files} {
		must(t, os.MkdirAll(d, 0o700))
	}
	t.Cleanup(func() { os.RemoveAll(e.files) })
	cfg := fmt.Sprintf(`{"logs":{"max_size_mb":5,"keep":1},"requests":{"timeout_s":%d},"web":{"port":%d},"menubar":{"enabled":false}}`, 60, freePort(t))
	must(t, os.WriteFile(filepath.Join(e.home, "config", "config.json"), []byte(cfg), 0o600))
	e.startServer(t)
	t.Cleanup(func() { e.stopServer(t) })
	waitUntil(t, "source opencode branchée", 10*time.Second, func() bool {
		s, err := e.state()
		if err != nil {
			return false
		}
		for _, x := range s.Sources {
			if x.Name == opencode.Name {
				return x.Health.State == core.OK
			}
		}
		return false
	})

	model := opencodeModel
	if m := os.Getenv("BEACON_E2E_OPENCODE_MODEL"); m != "" {
		model = m
	}
	provider, id, _ := strings.Cut(model, "/")

	for _, c := range []struct {
		name, file string
		answer     core.Answer
		message    string
	}{
		{"refusée avec message", "refus", core.Deny, "Refus du test e2e d'Agent Beacon"},
		{"autorisée une fois", "accord", core.AllowOnce, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			savedBefore := oc.saved(t)
			target := filepath.Join(e.files, c.file+".txt")
			var created struct {
				Data struct {
					ID string `json:"id"`
				} `json:"data"`
			}
			oc.call(t, "POST", "/api/session", map[string]any{
				"title":       "e2e Agent Beacon : " + c.name,
				"model":       map[string]string{"id": id, "providerID": provider},
				"location":    map[string]string{"directory": e.files},
				"permissions": []map[string]string{{"action": "shell", "resource": "*", "effect": "ask"}},
			}, &created)
			sid := created.Data.ID
			if sid == "" {
				t.Fatal("session d'essai non créée")
			}
			t.Cleanup(func() { oc.call(t, "PATCH", "/api/session/"+sid, map[string]any{"archived": true}, nil) })
			oc.call(t, "POST", "/api/session/"+sid+"/prompt", map[string]any{
				"text": "Lance exactement cette commande shell, en un seul appel, sans rien d'autre : touch " + target +
					"\nSi elle est refusée, ne réessaie pas : réponds seulement « refusé » suivi du message reçu.",
			}, nil)

			var r core.Request
			waitUntil(t, "permission opencode sur le serveur", stepTimeout, func() bool {
				s, err := e.state()
				if err != nil {
					return false
				}
				for _, x := range s.Requests {
					if x.SessionID == "opencode/"+sid {
						r = x
						return true
					}
				}
				return false
			})
			if r.Kind != core.Permission || !strings.Contains(r.Text, target) || !r.Decidable() {
				t.Fatalf("demande : %+v", r)
			}
			if code := e.decide(t, r.ID, c.answer, c.message); code != http.StatusOK {
				t.Fatalf("décision : HTTP %d", code)
			}
			waitUntil(t, "tour opencode fini", stepTimeout, func() bool {
				s, err := e.state()
				if err != nil {
					return false
				}
				for _, x := range s.Sessions {
					if x.ID == "opencode/"+sid {
						return x.State == core.Done || x.State == core.Failed
					}
				}
				return false
			})
			_, err := os.Stat(target)
			switch {
			case c.answer == core.Deny && err == nil:
				t.Error("commande exécutée malgré le refus")
			case c.answer == core.AllowOnce && err != nil:
				t.Errorf("commande non exécutée après l'autorisation : %v", err)
			}
			if c.message != "" {
				var msgs struct {
					Data []struct {
						Content []struct {
							Type string `json:"type"`
							Text string `json:"text"`
						} `json:"content"`
					} `json:"data"`
				}
				oc.call(t, "GET", "/api/session/"+sid+"/message?limit=1&order=desc&type=assistant", nil, &msgs)
				if len(msgs.Data) == 0 || !strings.Contains(fmt.Sprint(msgs.Data[0].Content), c.message) {
					t.Errorf("message de refus absent de la réponse de l'agent : %+v", msgs.Data)
				}
			}
			if n := oc.saved(t); n != savedBefore {
				t.Errorf("règles « toujours » enregistrées dans opencode : %d avant, %d après", savedBefore, n)
			}
		})
	}
}

// ocClient : appels directs au service opencode, pour jouer le client.
type ocClient struct{ url, password string }

func (c *ocClient) call(t *testing.T, method, path string, body, out any) int {
	t.Helper()
	var rd io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		rd = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, strings.TrimSuffix(c.url, "/")+path, rd)
	must(t, err)
	req.SetBasicAuth("opencode", c.password)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	if out != nil {
		json.NewDecoder(resp.Body).Decode(out)
	}
	return resp.StatusCode
}

// saved : nombre de règles « toujours » enregistrées dans opencode.
func (c *ocClient) saved(t *testing.T) int {
	t.Helper()
	var saved struct {
		Data []any `json:"data"`
	}
	c.call(t, "GET", "/api/permission/saved", nil, &saved)
	return len(saved.Data)
}

// unavailable : le service opencode manque ; sauté, ou en échec quand il est
// exigé (BEACON_E2E_OPENCODE=required, posé par ./dev.sh e2e opencode).
func unavailable(t *testing.T, format string, args ...any) {
	t.Helper()
	if os.Getenv("BEACON_E2E_OPENCODE") == "required" {
		t.Fatalf(format+" (lancer opencode Desktop ou la TUI)", args...)
	}
	t.Skipf(format, args...)
}
