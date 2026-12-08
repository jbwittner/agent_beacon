package access

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func token(t *testing.T) string {
	t.Helper()
	tok, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestTokensDiffer(t *testing.T) {
	a, b := token(t), token(t)
	if a == b || len(a) != 64 {
		t.Errorf("jetons %q %q", a, b)
	}
}

func TestWriteRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sous", FileName)
	a := Access{URL: "http://127.0.0.1:7342/", Token: token(t)}
	if err := Write(path, a); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("droits : %v %v", info.Mode(), err)
	}
	dir, _ := os.Stat(filepath.Dir(path))
	if dir.Mode().Perm() != 0o700 {
		t.Errorf("droits du dossier : %v", dir.Mode())
	}
	got, err := Read(path)
	if err != nil || got != a {
		t.Fatalf("Read = %+v, %v", got, err)
	}
	if got.Endpoint("/hook/claude") != "http://127.0.0.1:7342/hook/claude" {
		t.Errorf("Endpoint = %q", got.Endpoint("/hook/claude"))
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), FileName+".*"))
	if len(left) != 0 {
		t.Errorf("fichiers temporaires restés : %v", left)
	}
}

func TestReadRefusesOpenPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if err := Write(path, Access{URL: "http://127.0.0.1:7342/", Token: token(t)}); err != nil {
		t.Fatal(err)
	}
	os.Chmod(path, 0o644)
	if _, err := Read(path); err == nil || !strings.Contains(err.Error(), "trop ouverts") {
		t.Errorf("droits 0644 acceptés : %v", err)
	}
}

func TestInvalidRefused(t *testing.T) {
	dir := t.TempDir()
	for _, a := range []Access{
		{URL: "http://example.com:7342/", Token: token(t)},
		{URL: "https://127.0.0.1:7342/", Token: token(t)},
		{URL: "http://127.0.0.1/", Token: token(t)},
		{URL: "http://127.0.0.1:7342/", Token: "court"},
		{URL: "http://127.0.0.1:7342/", Token: strings.Repeat("Z", 64)},
	} {
		if err := Write(filepath.Join(dir, FileName), a); err == nil {
			t.Errorf("Write(%+v) accepté", a)
		}
	}
	path := filepath.Join(dir, "brut.json")
	os.WriteFile(path, []byte(`{"url":"http://10.0.0.1:1/","token":"`+token(t)+`"}`), 0o600)
	if _, err := Read(path); err == nil {
		t.Error("adresse hors boucle locale acceptée à la lecture")
	}
}

func TestRemoveOnlyOwnToken(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	mine := Access{URL: "http://127.0.0.1:7342/", Token: token(t)}
	Write(path, mine)
	if err := Remove(path, token(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("fichier d'un autre jeton retiré")
	}
	if err := Remove(path, mine.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("fichier gardé")
	}
	if err := Remove(path, mine.Token); err != nil {
		t.Errorf("absent : %v", err)
	}
}

func TestValid(t *testing.T) {
	tok := token(t)
	r := httptest.NewRequest("POST", "/", nil)
	if Valid(r, tok) {
		t.Error("sans en-tête")
	}
	Access{Token: tok}.Set(r)
	if !Valid(r, tok) {
		t.Error("bon jeton refusé")
	}
	if Valid(r, token(t)) || Valid(r, "") {
		t.Error("mauvais jeton accepté")
	}
	r.Header.Set(Header, tok)
	if Valid(r, tok) {
		t.Error("sans « Bearer » accepté")
	}
}

func TestReadRefusesSymlink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "vrai.json")
	if err := Write(real, Access{URL: "http://127.0.0.1:7342/", Token: token(t)}); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, FileName)
	os.Symlink(real, link)
	if _, err := Read(link); err == nil {
		t.Error("lien symbolique accepté")
	}
}

func TestWriteTightensExistingDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cache")
	os.Mkdir(dir, 0o755)
	if err := Write(filepath.Join(dir, FileName), Access{URL: "http://127.0.0.1:7342/", Token: token(t)}); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(dir)
	if info.Mode().Perm() != 0o700 {
		t.Errorf("dossier existant : %v, attendu 0700", info.Mode().Perm())
	}
}
