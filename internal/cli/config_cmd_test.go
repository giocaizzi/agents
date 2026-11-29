package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"

	"github.com/giocaizzi/agents/internal/config"
)

const showConfig = `schema_version = 1
harnesses = ["claude", "codex"]
[models]
default = "main"
[models.tiers.main]
claude = "m1"
`

func TestConfigShow_Toml(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	p := e.writeConfig(t, showConfig)
	if code := e.run("config", "show", "-file", p); code != 0 {
		t.Fatalf("exit = %d, err = %s", code, e.errOut)
	}
	out := e.out.String()
	for _, want := range []string{"# files: " + p, "# harnesses (configured): claude, codex", "# profile: none"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	var cfg config.Config
	if err := toml.Unmarshal(e.out.Bytes(), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Models.Default != "main" || cfg.Models.Tiers["main"].Claude != "m1" {
		t.Errorf("round trip lost values: %+v", cfg.Models)
	}
}

func TestConfigShow_Json(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	p := e.writeConfig(t, showConfig)
	if code := e.run("config", "show", "-json", "-file", p); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	var cfg config.Config
	if err := json.Unmarshal(e.out.Bytes(), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Models.Default != "main" {
		t.Errorf("models.default = %q", cfg.Models.Default)
	}
}

func TestConfigShow_Origin(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	p := e.writeConfig(t, showConfig)
	if code := e.run("config", "show", "-origin", "-profile", "", "-harnesses", "pi", "-file", p); code != 0 {
		t.Fatalf("exit = %d, err = %s", code, e.errOut)
	}
	lines := strings.Split(strings.TrimSpace(e.out.String()), "\n")
	for _, want := range []string{
		`models.default = "main"  # ` + p,
		`models.tiers.main.claude = "m1"  # ` + p,
		`schema_version = 1  # ` + p,
	} {
		if !slices.Contains(lines, want) {
			t.Errorf("missing line %q in:\n%s", want, e.out)
		}
	}
	if !sortedLines(lines) {
		t.Errorf("lines are not sorted:\n%s", e.out)
	}
}

func TestSchema(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	if code := e.run("config", "schema"); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	want, err := config.Schema()
	if err != nil {
		t.Fatal(err)
	}
	if e.out.String() != string(want) {
		t.Error("schema output differs from config.Schema()")
	}
}

func TestConfig_DefaultsToShowAndRejectsUnknown(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	p := e.writeConfig(t, showConfig)
	if code := e.run("config", "-file", p); code != 0 {
		t.Fatalf("bare config exit = %d, err = %s", code, e.errOut)
	}
	if !strings.Contains(e.out.String(), "# harnesses (configured): claude, codex") {
		t.Errorf("bare config output:\n%s", e.out)
	}
	if code := e.run("config", "bogus"); code != 2 {
		t.Fatalf("unknown subcommand exit = %d, want 2", code)
	}
	if !strings.Contains(e.errOut.String(), `unknown subcommand "bogus"`) {
		t.Errorf("stderr = %q", e.errOut)
	}
}

func sortedLines(lines []string) bool {
	keys := make([]string, len(lines))
	for i, l := range lines {
		keys[i], _, _ = strings.Cut(l, " = ")
	}
	for i := 1; i < len(keys); i++ {
		if keys[i-1] > keys[i] {
			return false
		}
	}
	return true
}

func TestConfigShow_YAMLStillPrintsTOML(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	path := filepath.Join(e.home, "config.yaml")
	if err := os.WriteFile(path, []byte("schema_version: 1\nharnesses: [claude, codex]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := e.run("config", "show", "-file", path); code != 0 {
		t.Fatalf("show exit = %d, stderr = %s", code, e.errOut)
	}
	if !strings.HasPrefix(e.out.String(), "# files: "+path+"\n") {
		t.Errorf("files header = %s", e.out)
	}
	var cfg config.Config
	if err := toml.Unmarshal(e.out.Bytes(), &cfg); err != nil {
		t.Fatalf("show output is not TOML: %v", err)
	}
	if !slices.Equal(cfg.Harnesses, []config.Harness{config.Claude, config.Codex}) {
		t.Errorf("harnesses = %v", cfg.Harnesses)
	}
	if code := e.run("config", "show", "-yaml", "-file", path); code != 2 {
		t.Errorf("unsupported -yaml exit = %d, stderr = %s", code, e.errOut)
	}
}

func TestConfigCheck_YAMLStdin(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "schema_version: 1\nharnesses: [claude]\n")
	if code := e.run("check", "-file", "-", "-format", "yaml"); code != 0 {
		t.Fatalf("check exit = %d, stdout = %s, stderr = %s", code, e.out, e.errOut)
	}
}

func TestConfigShow_FormatOnlyAffectsStdin(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	path := e.writeConfig(t, showConfig)
	if code := e.run("config", "show", "-file", path, "-format", "yaml"); code != 0 {
		t.Fatalf("show exit = %d, stderr = %s", code, e.errOut)
	}
	var cfg config.Config
	if err := toml.Unmarshal(e.out.Bytes(), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Models.Default != "main" {
		t.Errorf("models.default = %q, want main", cfg.Models.Default)
	}
}

func TestConfigShow_YAMLStdin(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "schema_version: 1\nharnesses: []\n")
	if code := e.run("config", "show", "-file", "-", "-format", "yaml"); code != 0 {
		t.Fatalf("show exit = %d, stderr = %s", code, e.errOut)
	}
	if !strings.HasPrefix(e.out.String(), "# files: -\n") || !strings.Contains(e.out.String(), "# harnesses (configured): \n") {
		t.Errorf("stdin header = %s", e.out)
	}
}
