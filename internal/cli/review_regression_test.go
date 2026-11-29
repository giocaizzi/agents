package cli_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewInitExplicitTOMLPathWithYAMLFormat(t *testing.T) {
	t.Parallel()
	for _, filename := range []string{"config.toml", "config.conf", "config"} {
		for _, useEnv := range []bool{false, true} {
			name := filename + "/file"
			if useEnv {
				name = filename + "/env"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				e := newStdEnv(t, "")
				p := filepath.Join(t.TempDir(), filename)
				args := []string{"config", "init", "-format", "yaml"}
				if useEnv {
					getenv := e.deps.Getenv
					e.deps.Getenv = func(key string) string {
						if key == "AGENTS_CONFIG" {
							return p
						}
						return getenv(key)
					}
				} else {
					args = append(args, "-file", p)
				}
				assertInitYAMLPathConflict(t, e, p, args)
			})
		}
	}
}

func assertInitYAMLPathConflict(t *testing.T, e *stdEnv, path string, args []string) {
	t.Helper()
	if code := e.run(args...); code != 2 {
		t.Fatalf("init exit = %d, want 2; stderr = %s", code, e.errOut)
	}
	if !strings.Contains(e.errOut.String(), "-format yaml conflicts with path") {
		t.Errorf("stderr = %s, want format/path conflict", e.errOut)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("conflicting flags created a file: %v", err)
	}
}
