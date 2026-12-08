package paths

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultDirsNamed(t *testing.T) {
	t.Setenv(HomeEnv, "")
	for name, f := range map[string]func() (string, error){"config": ConfigDir, "cache": CacheDir, "logs": LogDir} {
		dir, err := f()
		if err != nil || !strings.Contains(dir, Name) || !filepath.IsAbs(dir) {
			t.Errorf("%s : %q, %v", name, dir, err)
		}
	}
}

func TestHomeEnvGroupsEverything(t *testing.T) {
	h := t.TempDir()
	t.Setenv(HomeEnv, h)
	for want, f := range map[string]func() (string, error){"config": ConfigDir, "cache": CacheDir, "logs": LogDir} {
		dir, err := f()
		if err != nil || dir != filepath.Join(h, want) {
			t.Errorf("%s : %q, %v", want, dir, err)
		}
	}
}

func TestHomeEnvMustBeAbsolute(t *testing.T) {
	t.Setenv(HomeEnv, "relatif/dossier")
	for _, f := range []func() (string, error){ConfigDir, CacheDir, LogDir} {
		if _, err := f(); err == nil {
			t.Error("chemin relatif accepté")
		}
	}
}
