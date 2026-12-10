package main

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/jbwittner/agent_beacon/server/internal/access"
	"github.com/jbwittner/agent_beacon/server/internal/displays"
	"github.com/jbwittner/agent_beacon/server/internal/paths"
	"github.com/jbwittner/agent_beacon/server/internal/web"
)

const jetonEssai = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// homeEssai : AGENT_BEACON_HOME vers un dossier vide ; rend le chemin
// d'acces.json (pas encore écrit).
func homeEssai(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("AGENT_BEACON_HOME", home)
	dir := filepath.Join(home, "cache")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, access.FileName)
}

func TestAfficheurUsage(t *testing.T) {
	homeEssai(t)
	for _, args := range [][]string{nil, {"liberer"}, {"casser", "/dev/cu.x"}, {"liberer", "/dev/cu.x", "de trop"}} {
		err := afficheur(args)
		if err == nil || exitCode(err) != 1 {
			t.Errorf("%v : %v (code %d)", args, err, exitCode(err))
		}
	}
}

// Serveur arrêté (pas d'acces.json) ou planté (acces.json resté, rien
// n'écoute) : code 3, ./dev.sh flash flashe alors directement.
func TestAfficheurUnreachable(t *testing.T) {
	file := homeEssai(t)
	err := afficheur([]string{"liberer", "/dev/cu.x"})
	if !errors.Is(err, errUnreachable) || exitCode(err) != 3 {
		t.Errorf("sans acces.json : %v (code %d)", err, exitCode(err))
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	if err := access.Write(file, access.Access{URL: "http://" + addr + "/", Token: jetonEssai}); err != nil {
		t.Fatal(err)
	}
	err = afficheur([]string{"liberer", "/dev/cu.x"})
	if !errors.Is(err, errUnreachable) || exitCode(err) != 3 {
		t.Errorf("serveur injoignable : %v (code %d)", err, exitCode(err))
	}
}

// Serveur qui répond : corps et jeton envoyés ; refus = code 1 avec le
// message du serveur.
func TestAfficheurServeur(t *testing.T) {
	file := homeEssai(t)
	var got struct{ Op, Port string }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != web.DisplayPath || r.Header.Get("Authorization") != "Bearer "+jetonEssai {
			http.Error(w, "refusé", http.StatusUnauthorized)
			return
		}
		json.NewDecoder(r.Body).Decode(&got)
		if got.Port == "/dev/cu.inconnu" {
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"error":"port inconnu : /dev/cu.inconnu"}`))
			return
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	if err := access.Write(file, access.Access{URL: srv.URL + "/", Token: jetonEssai}); err != nil {
		t.Fatal(err)
	}
	if err := afficheur([]string{"reprendre", "/dev/cu.wchusbserial1"}); err != nil {
		t.Fatal(err)
	}
	if got.Op != "reprendre" || got.Port != "/dev/cu.wchusbserial1" {
		t.Errorf("envoyé : %+v", got)
	}
	err := afficheur([]string{"liberer", "/dev/cu.inconnu"})
	if err == nil || exitCode(err) != 1 || errors.Is(err, errUnreachable) {
		t.Errorf("refus : %v (code %d)", err, exitCode(err))
	}
}

// afficheur attendu : écrit le firmware compilé dans le cache, sans serveur.
func TestAfficheurAttendu(t *testing.T) {
	homeEssai(t)
	if err := afficheur([]string{"attendu", "round-s3", "v1.4.0-106-gd82adcb"}); err != nil {
		t.Fatal(err)
	}
	cache, _ := paths.CacheDir()
	if got := displays.ReadExpected(filepath.Join(cache, displays.ExpectedFile)); got["round-s3"] != "v1.4.0-106-gd82adcb" {
		t.Errorf("fichier : %v", got)
	}
	for _, args := range [][]string{{"attendu", "round-s3"}, {"attendu", "rond s3", "1.0"}, {"attendu", "round-s3", ""}} {
		if err := afficheur(args); err == nil || exitCode(err) != 1 {
			t.Errorf("%v : %v", args, err)
		}
	}
}
