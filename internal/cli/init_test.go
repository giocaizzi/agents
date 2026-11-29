package cli_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/pelletier/go-toml/v2"

	"github.com/giocaizzi/agents/internal/cli"
	"github.com/giocaizzi/agents/internal/config"
)

// stdEnv is a hermetic machine: a temp home, no XDG variables, no tools.
type stdEnv struct {
	deps   cli.Deps
	out    *bytes.Buffer
	errOut *bytes.Buffer
	home   string
}

func newStdEnv(t *testing.T, stdin string) *stdEnv {
	t.Helper()
	home := t.TempDir()
	env := map[string]string{"HOME": home}
	e := &stdEnv{out: &bytes.Buffer{}, errOut: &bytes.Buffer{}, home: home}
	e.deps = cli.Deps{
		Stdin:     strings.NewReader(stdin),
		Stdout:    e.out,
		Stderr:    e.errOut,
		Getenv:    func(k string) string { return env[k] },
		GOOS:      "linux",
		LookPath:  func(string) (string, error) { return "", errors.New("not found") },
		Hostname:  func() (string, error) { return "testhost", nil },
		Installer: &fakeInstaller{},
	}
	return e
}

func (e *stdEnv) run(args ...string) int {
	e.out.Reset()
	e.errOut.Reset()
	return e.deps.Run(context.Background(), args)
}

// writeConfig writes a config file under the home and returns its path.
func (e *stdEnv) writeConfig(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(e.home, "cfg.toml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func (e *stdEnv) userConfig() string {
	return filepath.Join(e.home, ".config", "agents", "config.toml")
}

func TestInit_CreatesTheStarterAndDetectsHarnesses(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	if err := os.Mkdir(filepath.Join(e.home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if code := e.run("config", "init"); code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, e.errOut)
	}
	data, err := os.ReadFile(e.userConfig())
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if first, _, _ := strings.Cut(text, "\n"); first != "#:schema "+config.SchemaID {
		t.Errorf("first line = %q", first)
	}
	if !strings.Contains(text, "schema_version = 1") || !strings.Contains(text, `harnesses = ["claude"]`) {
		t.Errorf("starter lacks schema_version or detected harnesses:\n%s", text)
	}
	if runtime.GOOS != "windows" {
		assertMode(t, e.userConfig(), 0o600)
		assertMode(t, filepath.Dir(e.userConfig()), 0o700)
	}
	var cfg config.Config
	if err := toml.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	if fs := config.Validate(cfg); len(fs) > 0 {
		t.Errorf("starter does not validate: %v", fs)
	}
}

func TestInit_IsIdempotentAndForceOverwrites(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	if code := e.run("config", "init"); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if err := os.WriteFile(e.userConfig(), []byte("schema_version = 1\n# mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := e.run("config", "init"); code != 0 || !strings.Contains(e.out.String(), "already exists") {
		t.Fatalf("second init: exit = %d, out = %q", code, e.out)
	}
	if got, _ := os.ReadFile(e.userConfig()); !strings.Contains(string(got), "# mine") {
		t.Errorf("existing file was changed:\n%s", got)
	}
	if code := e.run("config", "init", "-force"); code != 0 {
		t.Fatalf("init -force exit = %d, stderr = %s", code, e.errOut)
	}
	if got, _ := os.ReadFile(e.userConfig()); strings.Contains(string(got), "# mine") {
		t.Errorf("-force did not overwrite:\n%s", got)
	}
}

func TestInit_PrintTouchesNothing(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	if code := e.run("config", "init", "-print"); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if !strings.HasPrefix(e.out.String(), "#:schema "+config.SchemaID+"\n") {
		t.Errorf("stdout = %q", e.out)
	}
	if _, err := os.Stat(e.userConfig()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("-print wrote the file: %v", err)
	}
}

func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != want {
		t.Errorf("%s mode = %o, want %o", path, got, want)
	}
}

func TestInit_YAMLStarterMatchesTOML(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	if err := os.Mkdir(filepath.Join(e.home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	want := loadPrintedStarter(t, e, "toml")
	got := loadPrintedStarter(t, e, "yaml")
	text := e.out.String()
	if !strings.HasPrefix(text, "# yaml-language-server: $schema="+config.SchemaID+"\n") {
		t.Errorf("YAML schema header missing:\n%s", text)
	}
	if !strings.Contains(text, "schema_version: 1\nharnesses: [\"claude\"]") {
		t.Errorf("YAML starter lacks schema_version or detected harnesses:\n%s", text)
	}
	if diff := cmp.Diff(want.Config, got.Config); diff != "" {
		t.Errorf("starter config (-toml +yaml):\n%s", diff)
	}
	if diff := cmp.Diff(want.Harnesses, got.Harnesses); diff != "" {
		t.Errorf("starter harnesses (-toml +yaml):\n%s", diff)
	}
}

func loadPrintedStarter(t *testing.T, e *stdEnv, format string) *config.Resolved {
	t.Helper()
	if code := e.run("config", "init", "-print", "-format", format); code != 0 {
		t.Fatalf("%s init exit = %d, stderr = %s", format, code, e.errOut)
	}
	path := filepath.Join(t.TempDir(), "config."+format)
	if err := os.WriteFile(path, e.out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := config.Load(config.Options{ConfigPath: path, Home: e.home, GOOS: "linux", Getenv: e.deps.Getenv})
	if err != nil {
		t.Fatalf("load %s starter: %v", format, err)
	}
	if findings := config.Validate(got.Config); len(findings) > 0 {
		t.Errorf("%s starter findings = %v", format, findings)
	}
	return got
}

func TestInit_YAMLTarget(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		env  bool
		file string
	}{
		{name: "format", args: []string{"-format", "yaml"}, file: "config.yaml"},
		{name: "file yaml", file: "custom.yaml"},
		{name: "file yml", file: "custom.yml"},
		{name: "file uppercase", file: "custom.YAML"},
		{name: "env yaml", env: true, file: "custom.yaml"},
		{name: "env yml", env: true, file: "custom.yml"},
		{name: "extension overrides format", args: []string{"-format", "toml"}, file: "custom.yaml"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newStdEnv(t, "")
			target := filepath.Join(filepath.Dir(e.userConfig()), tt.file)
			args := append([]string{"config", "init"}, tt.args...)
			if tt.env {
				getenv := e.deps.Getenv
				e.deps.Getenv = func(key string) string {
					if key == "AGENTS_CONFIG" {
						return target
					}
					return getenv(key)
				}
			} else if tt.file != "config.yaml" {
				args = append(args, "-file", target)
			}
			if code := e.run(args...); code != 0 {
				t.Fatalf("init exit = %d, stderr = %s", code, e.errOut)
			}
			assertYAMLStarter(t, target)
		})
	}
}

func assertYAMLStarter(t *testing.T, target string) {
	t.Helper()
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(data), "# yaml-language-server: $schema="+config.SchemaID+"\n") {
		t.Errorf("starter is not YAML:\n%s", data)
	}
	if runtime.GOOS != "windows" {
		assertMode(t, target, 0o600)
	}
}

func TestInit_RefusesConflictingDefaults(t *testing.T) {
	t.Parallel()
	tests := []struct {
		existing string
		format   string
	}{
		{existing: "config.toml", format: "yaml"},
		{existing: "config.yaml", format: "toml"},
		{existing: "config.yml", format: "toml"},
		{existing: "config.yml", format: "yaml"},
	}
	for _, tt := range tests {
		for _, force := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%s/force=%t", tt.existing, tt.format, force), func(t *testing.T) {
				t.Parallel()
				assertInitConflict(t, tt.existing, tt.format, force)
			})
		}
	}
}

func assertInitConflict(t *testing.T, existing, format string, force bool) {
	t.Helper()
	e := newStdEnv(t, "")
	dir := filepath.Dir(e.userConfig())
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, existing)
	const original = "# keep this file\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"config", "init", "-format", format}
	if force {
		args = append(args, "-force")
	}
	if code := e.run(args...); code != 1 {
		t.Fatalf("init exit = %d, stderr = %s", code, e.errOut)
	}
	target := filepath.Join(dir, "config."+format)
	for _, want := range []string{target, path, "keep one"} {
		if !strings.Contains(e.errOut.String(), want) {
			t.Errorf("stderr = %q, want %q", e.errOut, want)
		}
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("conflicting target exists: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != original {
		t.Errorf("existing file = %q, err = %v", data, err)
	}
}

func TestInit_YAMLPrintIgnoresExistingConfig(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	if code := e.run("config", "init"); code != 0 {
		t.Fatalf("create TOML config exit = %d, stderr = %s", code, e.errOut)
	}
	if err := os.WriteFile(e.userConfig(), []byte("invalid config"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := e.run("config", "init", "-print", "-format", "yaml"); code != 0 {
		t.Fatalf("print exit = %d, stderr = %s", code, e.errOut)
	}
	if !strings.Contains(e.out.String(), "harnesses: []") {
		t.Errorf("stdout = %s", e.out)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(e.userConfig()), "config.yaml")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("-print wrote YAML file: %v", err)
	}
}

func TestInit_YAMLForceOverwritesOnlySameFile(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	target := filepath.Join(filepath.Dir(e.userConfig()), "config.yaml")
	if code := e.run("config", "init", "-format", "yaml"); code != 0 {
		t.Fatalf("init exit = %d, stderr = %s", code, e.errOut)
	}
	if err := os.WriteFile(target, []byte("# mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := e.run("config", "init", "-format", "yaml"); code != 0 || !strings.Contains(e.out.String(), "already exists") {
		t.Fatalf("second init exit = %d, stdout = %s, stderr = %s", code, e.out, e.errOut)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "# mine\n" {
		t.Errorf("existing YAML = %q, err = %v", data, err)
	}
	if code := e.run("config", "init", "-format", "yaml", "-force"); code != 0 {
		t.Fatalf("force exit = %d, stderr = %s", code, e.errOut)
	}
	if data, err := os.ReadFile(target); err != nil || !strings.Contains(string(data), "schema_version: 1") {
		t.Errorf("forced YAML = %q, err = %v", data, err)
	}
}

func TestInit_UnknownFormat(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	if code := e.run("config", "init", "-format", "json"); code != 2 {
		t.Fatalf("init exit = %d, stderr = %s", code, e.errOut)
	}
	if !strings.Contains(e.errOut.String(), "want toml or yaml") {
		t.Errorf("stderr = %s", e.errOut)
	}
	if _, err := os.Stat(e.userConfig()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("invalid format wrote config: %v", err)
	}
}
