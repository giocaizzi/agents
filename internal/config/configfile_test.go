package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFile(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	dir := filepath.Join(home, ".config", "agents")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	opts := Options{Getenv: func(k string) string { return env[k] }, GOOS: "linux", Home: home}

	if got, err := File(opts); got != "" || err != nil {
		t.Fatalf("none: got %q, %v", got, err)
	}
	toml := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(toml, []byte("schema_version = [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := File(opts); got != toml || err != nil {
		t.Fatalf("one (unparsable): got %q, %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := File(opts); err == nil || !strings.Contains(err.Error(), "keep one") {
		t.Fatalf("two: err = %v", err)
	}
	env["AGENTS_CONFIG"] = "/x/env.toml"
	if got, err := File(opts); got != "/x/env.toml" || err != nil {
		t.Fatalf("env: got %q, %v", got, err)
	}
	opts.ConfigPath = "/x/flag.toml"
	if got, err := File(opts); got != "/x/flag.toml" || err != nil {
		t.Fatalf("flag: got %q, %v", got, err)
	}
}
