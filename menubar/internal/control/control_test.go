package control

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const token = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func write(t *testing.T, a Access, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "acces.json")
	data, _ := json.Marshal(a)
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(err)
	}
	os.Chmod(path, mode)
	return path
}

func TestSetPausedSendsToken(t *testing.T) {
	var got struct {
		Paused bool   `json:"paused"`
		From   string `json:"from"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != PausePath || r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("Origin") != "" {
			http.Error(w, `{"error":"refusé"}`, http.StatusUnauthorized)
			return
		}
		json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{"ok":true,"paused":true}`))
	}))
	defer srv.Close()
	path := write(t, Access{URL: srv.URL + "/", Token: token}, 0o600)
	if err := SetPaused(context.Background(), path, true); err != nil {
		t.Fatal(err)
	}
	if !got.Paused || got.From != "icône" {
		t.Fatalf("reçu %+v", got)
	}
}

func TestReadRefusals(t *testing.T) {
	cases := map[string]string{
		"droits":  write(t, Access{URL: "http://127.0.0.1:7342/", Token: token}, 0o644),
		"adresse": write(t, Access{URL: "http://exemple.fr:7342/", Token: token}, 0o600),
		"jeton":   write(t, Access{URL: "http://127.0.0.1:7342/", Token: "court"}, 0o600),
	}
	for name, path := range cases {
		if _, err := Read(path); err == nil {
			t.Errorf("%s : accepté", name)
		}
	}
	link := filepath.Join(t.TempDir(), "lien.json")
	os.Symlink(write(t, Access{URL: "http://127.0.0.1:7342/", Token: token}, 0o600), link)
	if _, err := Read(link); err == nil {
		t.Error("lien symbolique accepté")
	}
	if err := SetPaused(context.Background(), filepath.Join(t.TempDir(), "absent.json"), true); err == nil || !strings.Contains(err.Error(), "serveur arrêté") {
		t.Errorf("fichier absent : %v", err)
	}
}
