package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const editValidCfg = "schema_version = 1\nharnesses = [\"claude\"]\n"

// editEnv is a hermetic config directory with a fake POSIX sh editor.
type editEnv struct {
	root string
	cfg  string
	env  map[string]string
}

func newEditEnv(t *testing.T, cfg string) *editEnv {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake editors are POSIX sh scripts")
	}
	root := t.TempDir()
	e := &editEnv{root: root, cfg: filepath.Join(root, "agents", "config.toml"), env: map[string]string{"HOME": root, "XDG_CONFIG_HOME": root}}
	if cfg != "" {
		if err := os.MkdirAll(filepath.Dir(e.cfg), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(e.cfg, []byte(cfg), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

// editor writes an executable script named name and returns its path. The
// script logs "name file" to editor.log, then runs body ($1 is the file).
func (e *editEnv) editor(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(e.root, name)
	script := "#!/bin/sh\necho \"" + name + " $1\" >> '" + filepath.Join(e.root, "editor.log") + "'\n" + body + "\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func (e *editEnv) log(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(e.root, "editor.log"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(b), e.root, "<tmp>")
}

func (e *editEnv) run(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	d := Deps{
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb, GOOS: "linux",
		Getenv:   func(k string) string { return e.env[k] },
		Hostname: func() (string, error) { return "box", nil },
	}
	code = d.Run(t.Context(), append([]string{"config", "edit"}, args...))
	return code, strings.ReplaceAll(out.String(), e.root, "<tmp>"), strings.ReplaceAll(errb.String(), e.root, "<tmp>")
}

func TestConfigEdit_Valid(t *testing.T) {
	t.Parallel()
	e := newEditEnv(t, editValidCfg)
	e.env["EDITOR"] = e.editor(t, "ed", "printf '%s' 'schema_version = 1\nharnesses = [\"codex\"]\n' > \"$1\"")
	code, out, stderr := e.run(t)
	if code != 0 {
		t.Fatalf("code=%d out=%q stderr=%q", code, out, stderr)
	}
	assertGolden(t, "screen_config_edit", out)
	if got := e.log(t); !strings.HasPrefix(got, "ed <tmp>") || !strings.HasSuffix(got, "agents/config.toml\n") {
		t.Errorf("log = %q", got)
	}
}

func TestConfigEdit_Invalid(t *testing.T) {
	t.Parallel()
	e := newEditEnv(t, editValidCfg)
	e.env["EDITOR"] = e.editor(t, "ed", "printf '%s' 'schema_version = 1\nharnesses = [\"claude\"]\n[models]\ndefault = \"missing\"\n' > \"$1\"")
	code, out, _ := e.run(t)
	if code != 1 || !strings.Contains(out, "Errors") || !strings.Contains(out, "config edit") {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestConfigEdit_FileFlag(t *testing.T) {
	t.Parallel()
	e := newEditEnv(t, "")
	other := filepath.Join(e.root, "other.toml")
	if err := os.WriteFile(other, []byte(editValidCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	e.env["EDITOR"] = e.editor(t, "ed", "true")
	if code, out, stderr := e.run(t, "-file", other); code != 0 {
		t.Fatalf("code=%d out=%q stderr=%q", code, out, stderr)
	}
	if got := e.log(t); got != "ed <tmp>/other.toml\n" {
		t.Errorf("log = %q", got)
	}
}

func TestConfigEdit_NoFile(t *testing.T) {
	t.Parallel()
	e := newEditEnv(t, "")
	e.env["EDITOR"] = e.editor(t, "ed", "true")
	code, out, stderr := e.run(t)
	if code != 1 || out != "" || !strings.Contains(stderr, "agents config init") {
		t.Fatalf("code=%d out=%q stderr=%q", code, out, stderr)
	}
	if got := e.log(t); got != "" {
		t.Errorf("editor ran: %q", got)
	}
}

func TestConfigEdit_NoEditor(t *testing.T) {
	t.Parallel()
	e := newEditEnv(t, editValidCfg)
	code, _, stderr := e.run(t)
	if code != 1 || !strings.Contains(stderr, "$VISUAL") || !strings.Contains(stderr, "$EDITOR") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
}

func TestConfigEdit_VisualWins(t *testing.T) {
	t.Parallel()
	e := newEditEnv(t, editValidCfg)
	e.env["VISUAL"] = e.editor(t, "visual", "true")
	e.env["EDITOR"] = e.editor(t, "plain", "true")
	if code, out, stderr := e.run(t); code != 0 {
		t.Fatalf("code=%d out=%q stderr=%q", code, out, stderr)
	}
	if got := e.log(t); !strings.HasPrefix(got, "visual ") || strings.Contains(got, "plain") {
		t.Errorf("log = %q", got)
	}
}

func TestConfigEdit_EditorFails(t *testing.T) {
	t.Parallel()
	e := newEditEnv(t, editValidCfg)
	e.env["EDITOR"] = e.editor(t, "ed", "exit 3")
	code, out, stderr := e.run(t)
	if code != 1 || out != "" || !strings.Contains(stderr, "run ") || !strings.Contains(stderr, "exit status 3") {
		t.Fatalf("code=%d out=%q stderr=%q", code, out, stderr)
	}
}

func TestConfigEdit_UnloadableStillOpens(t *testing.T) {
	t.Parallel()
	e := newEditEnv(t, "schema_version = [\n")
	e.env["EDITOR"] = e.editor(t, "ed", "true")
	code, out, stderr := e.run(t)
	if got := e.log(t); !strings.HasPrefix(got, "ed ") {
		t.Errorf("editor did not open the file: %q", got)
	}
	if code != 1 || out != "" || !strings.Contains(stderr, "load config") {
		t.Fatalf("code=%d out=%q stderr=%q", code, out, stderr)
	}
}

func TestConfigEdit_ConflictingFiles(t *testing.T) {
	t.Parallel()
	e := newEditEnv(t, editValidCfg)
	if err := os.WriteFile(filepath.Join(e.root, "agents", "config.yaml"), []byte("schema_version: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.env["EDITOR"] = e.editor(t, "ed", "true")
	code, _, stderr := e.run(t)
	if code != 1 || !strings.Contains(stderr, "keep one") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
}
