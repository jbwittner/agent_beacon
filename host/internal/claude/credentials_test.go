package claude

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// Secret factice : il ne doit apparaître dans aucune erreur ni aucun texte.
const fakeToken = "sk-ant-oat01-FAUX-SECRET-DE-TEST"

func credentialsJSON(token string, expiresAt any) string {
	return fmt.Sprintf(`{"claudeAiOauth":{"accessToken":%q,"refreshToken":"sk-ant-ort01-FAUX-REFRESH","expiresAt":%v,"scopes":["user:inference"]}}`, token, expiresAt)
}

func TestParseCredentialsMilliseconds(t *testing.T) {
	creds, err := parseCredentials([]byte(credentialsJSON(fakeToken, 1791460800000)))
	if err != nil {
		t.Fatal(err)
	}
	if creds.AccessToken != fakeToken {
		t.Errorf("jeton mal lu")
	}
	if want := time.UnixMilli(1791460800000); !creds.ExpiresAt.Equal(want) {
		t.Errorf("expiration %v, attendu %v", creds.ExpiresAt, want)
	}
}

func TestParseCredentialsSeconds(t *testing.T) {
	creds, err := parseCredentials([]byte(credentialsJSON(fakeToken, 1791460800)))
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Unix(1791460800, 0); !creds.ExpiresAt.Equal(want) {
		t.Errorf("expiration %v, attendu %v", creds.ExpiresAt, want)
	}
}

func TestParseCredentialsUnknownExpiry(t *testing.T) {
	for name, expiresAt := range map[string]any{"absente": "null", "texte": `"demain"`, "zéro": 0} {
		t.Run(name, func(t *testing.T) {
			creds, err := parseCredentials([]byte(credentialsJSON(fakeToken, expiresAt)))
			if err != nil {
				t.Fatal(err)
			}
			if !creds.ExpiresAt.IsZero() {
				t.Errorf("expiration inventée : %v", creds.ExpiresAt)
			}
		})
	}
}

func TestParseCredentialsCorrupt(t *testing.T) {
	for name, data := range map[string]string{
		"JSON tronqué":       `{"claudeAiOauth":{"accessToken":"` + fakeToken,
		"pas un objet":       `"` + fakeToken + `"`,
		"sans claudeAiOauth": `{"autre":{"accessToken":"` + fakeToken + `"}}`,
		"sans accessToken":   `{"claudeAiOauth":{"refreshToken":"` + fakeToken + `"}}`,
		"accessToken vide":   `{"claudeAiOauth":{"accessToken":""}}`,
		"accessToken nombre": `{"claudeAiOauth":{"accessToken":12}}`,
		"vide":               ``,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parseCredentials([]byte(data))
			if !errors.Is(err, ErrCredentialsCorrupt) {
				t.Fatalf("ErrCredentialsCorrupt attendu : %v", err)
			}
			if strings.Contains(err.Error(), "FAUX") {
				t.Errorf("l'erreur cite le secret : %v", err)
			}
		})
	}
}

func TestCredentialsNeverFormatTheToken(t *testing.T) {
	creds := Credentials{AccessToken: fakeToken}
	for _, text := range []string{fmt.Sprint(creds), fmt.Sprintf("%+v", creds), fmt.Sprintf("%#v", creds), fmt.Sprint(&creds)} {
		if strings.Contains(text, "FAUX") {
			t.Errorf("jeton formaté : %s", text)
		}
	}
}

func TestKeychainReadsOnly(t *testing.T) {
	var calls [][]string
	k := &Keychain{Service: KeychainService, run: func(_ context.Context, args ...string) ([]byte, int, error) {
		calls = append(calls, args)
		return []byte(credentialsJSON(fakeToken, 1791460800000) + "\n"), 0, nil
	}}
	creds, _, err := k.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if creds.AccessToken != fakeToken {
		t.Errorf("jeton mal lu")
	}
	want := []string{"find-generic-password", "-s", "Claude Code-credentials", "-w"}
	if len(calls) != 1 || !slices.Equal(calls[0], want) {
		t.Errorf("security appelé avec %v, attendu une lecture %v", calls, want)
	}
}

func TestKeychainErrors(t *testing.T) {
	cases := []struct {
		name string
		code int
		want error
	}{
		{"élément absent", securityItemNotFound, ErrNoCredentials},
		{"accès refusé", 51, ErrCredentialsDenied},
		{"annulé", 128, ErrCredentialsDenied},
		{"security introuvable", -1, ErrCredentialsDenied},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			k := &Keychain{Service: KeychainService, run: func(context.Context, ...string) ([]byte, int, error) {
				// Même si une sortie existe, elle ne doit jamais remonter.
				return []byte(fakeToken), c.code, errors.New("security: " + fakeToken)
			}}
			_, _, err := k.Read(context.Background())
			if !errors.Is(err, c.want) {
				t.Fatalf("%v attendu : %v", c.want, err)
			}
			if strings.Contains(err.Error(), "FAUX") {
				t.Errorf("l'erreur cite le secret : %v", err)
			}
		})
	}
}

func TestKeychainCorrupt(t *testing.T) {
	k := &Keychain{Service: KeychainService, run: func(context.Context, ...string) ([]byte, int, error) {
		return []byte("pas du json " + fakeToken), 0, nil
	}}
	if _, _, err := k.Read(context.Background()); !errors.Is(err, ErrCredentialsCorrupt) || strings.Contains(err.Error(), "FAUX") {
		t.Errorf("ErrCredentialsCorrupt sans secret attendu : %v", err)
	}
}

func writeCredentials(t *testing.T, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".credentials.json")
	if err := os.WriteFile(path, []byte(credentialsJSON(fakeToken, 1791460800000)), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil { // l'umask a pu restreindre
		t.Fatal(err)
	}
	return path
}

func TestFileReadsWithoutModifying(t *testing.T) {
	path := writeCredentials(t, 0o600)
	before, _ := os.Stat(path)
	content, _ := os.ReadFile(path)

	creds, warnings, err := (&File{Path: path}).Read(context.Background())
	if err != nil || creds.AccessToken != fakeToken || len(warnings) != 0 {
		t.Fatalf("lecture : %v, avertissements %v", err, warnings)
	}
	after, _ := os.Stat(path)
	again, _ := os.ReadFile(path)
	if !after.ModTime().Equal(before.ModTime()) || after.Mode() != before.Mode() || string(again) != string(content) {
		t.Error("le fichier de Claude Code a été modifié")
	}
}

func TestFileTooOpenIsReported(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ACL sous Windows")
	}
	path := writeCredentials(t, 0o644)
	_, warnings, err := (&File{Path: path}).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "0644") {
		t.Errorf("permissions trop larges non signalées : %v", warnings)
	}
}

func TestFileErrors(t *testing.T) {
	_, _, err := (&File{Path: filepath.Join(t.TempDir(), "absent.json")}).Read(context.Background())
	if !errors.Is(err, ErrNoCredentials) {
		t.Errorf("fichier absent : %v", err)
	}

	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		path := writeCredentials(t, 0o000)
		if _, _, err := (&File{Path: path}).Read(context.Background()); !errors.Is(err, ErrCredentialsDenied) {
			t.Errorf("fichier illisible : %v", err)
		}
	}

	path := filepath.Join(t.TempDir(), ".credentials.json")
	os.WriteFile(path, []byte("{"+fakeToken), 0o600)
	if _, _, err := (&File{Path: path}).Read(context.Background()); !errors.Is(err, ErrCredentialsCorrupt) || strings.Contains(err.Error(), "FAUX") {
		t.Errorf("fichier corrompu : %v", err)
	}
}

func TestCredentialsPathFollowsClaudeConfigDir(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join("x", "config"))
	path, err := credentialsPath()
	if err != nil || path != filepath.Join("x", "config", ".credentials.json") {
		t.Errorf("chemin %q (%v)", path, err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	home, _ := os.UserHomeDir()
	if path, _ := credentialsPath(); path != filepath.Join(home, ".claude", ".credentials.json") {
		t.Errorf("chemin par défaut %q", path)
	}
}

func TestExpired(t *testing.T) {
	now := time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)
	if (Credentials{}).Expired(now) {
		t.Error("expiration inconnue : jeton à essayer")
	}
	if !(Credentials{ExpiresAt: now}).Expired(now) {
		t.Error("expiré à l'échéance")
	}
	if (Credentials{ExpiresAt: now.Add(time.Second)}).Expired(now) {
		t.Error("pas encore expiré")
	}
}

func TestKeychainPresentNeverReadsTheSecret(t *testing.T) {
	for name, c := range map[string]struct {
		code    int
		want    bool
		wantErr error
	}{
		"présent":      {0, true, nil},
		"absent":       {securityItemNotFound, false, nil},
		"inaccessible": {51, false, ErrCredentialsDenied},
	} {
		var calls [][]string
		k := &Keychain{Service: KeychainService, run: func(_ context.Context, args ...string) ([]byte, int, error) {
			calls = append(calls, args)
			var err error
			if c.code != 0 {
				err = errors.New("security")
			}
			return nil, c.code, err
		}}
		ok, err := k.Present(context.Background())
		if ok != c.want || !errors.Is(err, c.wantErr) {
			t.Errorf("%s : %v, %v", name, ok, err)
		}
		want := []string{"find-generic-password", "-s", "Claude Code-credentials"}
		if len(calls) != 1 || !slices.Equal(calls[0], want) {
			t.Errorf("%s : security appelé avec %v, attendu %v (sans -w)", name, calls, want)
		}
	}
}

func TestFilePresent(t *testing.T) {
	if ok, err := (&File{Path: writeCredentials(t, 0o600)}).Present(context.Background()); !ok || err != nil {
		t.Errorf("fichier présent : %v, %v", ok, err)
	}
	if ok, err := (&File{Path: filepath.Join(t.TempDir(), ".credentials.json")}).Present(context.Background()); ok || err != nil {
		t.Errorf("fichier absent : %v, %v", ok, err)
	}
}
