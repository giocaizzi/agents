package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/giocaizzi/agents/internal/finding"
	"github.com/giocaizzi/agents/internal/term"
)

func TestRenderFindings_ColoursWhere(t *testing.T) {
	t.Parallel()
	st := term.Style{M: "<M>", O: "</O>"}
	var b bytes.Buffer
	renderFindings(&b, st, []finding.Finding{finding.Warn("a.b", "careful")}, "check", "x", "ok", 0)
	if !strings.Contains(b.String(), "<M>a.b</O>  careful") || !strings.Contains(b.String(), "Warnings") {
		t.Errorf("output = %q", b.String())
	}
}

// screenRun runs args against a hermetic home holding cfg as config.toml and
// returns stdout with the temp directory replaced by <tmp>.
func screenRun(t *testing.T, cfg string, args ...string) (code int, stdout string) {
	t.Helper()
	return screenRunTTY(t, false, cfg, args...)
}

// screenRunTTY is screenRun with stdout reported as a terminal when tty.
func screenRunTTY(t *testing.T, tty bool, cfg string, args ...string) (code int, stdout string) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "config.toml")
	if cfg != "" {
		if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var out, errb bytes.Buffer
	d := Deps{
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb, GOOS: "linux", Version: "1.2.3",
		Getenv:   func(k string) string { return map[string]string{"HOME": root, "AGENTS_CONFIG": path}[k] },
		Hostname: func() (string, error) { return "box", nil },
		IsTTY:    func(io.Writer) bool { return tty },
	}
	code = d.Run(t.Context(), args)
	return code, strings.ReplaceAll(out.String(), root, "<tmp>")
}

const screenCfg = "schema_version = 1\nharnesses = [\"claude\"]\n[autonomy]\nsandbox_mode = \"read-only\"\n[models]\ndefault = \"missing\"\n"

func TestScreenCheck(t *testing.T) {
	t.Parallel()
	code, out := screenRun(t, screenCfg, "check")
	if code != 1 {
		t.Fatalf("code = %d, out = %s", code, out)
	}
	assertGolden(t, "screen_check", out)
}

func TestScreenCheck_Clean(t *testing.T) {
	t.Parallel()
	code, out := screenRun(t, "schema_version = 1\nharnesses = [\"claude\"]\n", "check")
	if code != 0 || !strings.Contains(out, "✓ config ok") {
		t.Fatalf("code = %d, out = %s", code, out)
	}
	assertGolden(t, "screen_check_clean", out)
}

func TestScreenCheck_JSONStdoutOnlyDocument(t *testing.T) {
	t.Parallel()
	code, out := screenRun(t, screenCfg, "check", "-json")
	if code != 1 || !json.Valid([]byte(out)) || !strings.HasPrefix(out, "{") {
		t.Fatalf("code = %d, out = %s", code, out)
	}
}

func TestScreenConfigFeatures(t *testing.T) {
	t.Parallel()
	code, out := screenRun(t, "", "config", "features", "-harnesses", "claude,codex")
	if code != 0 {
		t.Fatalf("code = %d", code)
	}
	assertGolden(t, "screen_config_features", out)
}

func TestScreenConfigInit(t *testing.T) {
	t.Parallel()
	code, out := screenRun(t, "", "config", "init")
	if code != 0 {
		t.Fatalf("code = %d, out = %s", code, out)
	}
	assertGolden(t, "screen_config_init", out)
}

func TestScreenVersion(t *testing.T) {
	t.Parallel()
	code, out := screenRun(t, "", "version")
	if code != 0 {
		t.Fatalf("code = %d", code)
	}
	assertGolden(t, "screen_version", out)
}

func TestVersionJSON(t *testing.T) {
	t.Parallel()
	code, out := screenRun(t, "", "version", "-json")
	var got struct {
		Version string `json:"version"`
		Commit  string `json:"commit"`
		Go      string `json:"go"`
		OS      string `json:"os"`
		Arch    string `json:"arch"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &got) != nil {
		t.Fatalf("code = %d, out = %s", code, out)
	}
	if got.Version != "1.2.3" || got.Go == "" || got.OS != "linux" || got.Arch == "" {
		t.Errorf("version json = %+v", got)
	}
	for _, key := range []string{`"version"`, `"commit"`, `"go"`, `"os"`, `"arch"`} {
		if !strings.Contains(out, key) {
			t.Errorf("missing key %s in %s", key, out)
		}
	}
}

const showCfg = "schema_version = 1\nharnesses = [\"claude\", \"codex\"]\n[models]\ndefault = \"main\"\n[models.tiers.main]\nclaude = \"m1\"\n"

func TestScreenConfigShow(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"config", "show"}, {"config"}} {
		code, out := screenRunTTY(t, true, showCfg, args...)
		if code != 0 {
			t.Fatalf("code = %d, out = %s", code, out)
		}
		name := "screen_config_show"
		if len(args) == 1 {
			name = "screen_config"
		}
		assertGolden(t, name, out)
	}
}

func TestConfigShow_NonTTYIsRawAndStable(t *testing.T) {
	t.Parallel()
	_, out := screenRunTTY(t, false, showCfg, "config", "show")
	want := "# files: " + filepath.FromSlash("<tmp>/config.toml") + "\n# profile: none\n# harnesses (configured): claude, codex\n\n" +
		"schema_version = 1\nharnesses = ['claude', 'codex']\n\n[models]\ndefault = 'main'\n\n[models.tiers]\n[models.tiers.main]\nclaude = 'm1'\n\n" +
		"[instructions]\ndir = '" + filepath.FromSlash("<tmp>/.config/agents/instructions") + "'\n\n[install]\nenabled = true\n"
	if out != want {
		t.Errorf("non-TTY output changed:\n%q\nwant\n%q", out, want)
	}
}
