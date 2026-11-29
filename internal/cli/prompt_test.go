package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// promptEnv is a hermetic home, instructions dir and config file.
type promptEnv struct {
	dir, cfg string
	env      map[string]string
	ran      [][]string
	runErr   error
}

func newPromptEnv(t *testing.T, extra string, files map[string]string) *promptEnv {
	t.Helper()
	root := t.TempDir()
	e := &promptEnv{dir: filepath.Join(root, "instr"), cfg: filepath.Join(root, "agents.toml"), env: map[string]string{"HOME": root}}
	if err := os.MkdirAll(e.dir, 0o750); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(e.dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := "profile = \"work\"\n[instructions]\ndir = " + quote(e.dir) + "\n" + extra
	if err := os.WriteFile(e.cfg, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return e
}

func quote(s string) string { return "'" + s + "'" }

const promptLayers = `
[instructions.vars]
who = "me"
[instructions.layers.core]
[instructions.layers.work]
[instructions.layers.home]
[profiles.work]
instructions = ["core", "work"]
[profiles.home]
instructions = ["core", "home"]
[harness.codex]
instructions = ["core"]
`

func (e *promptEnv) run(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	d := Deps{
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb, GOOS: "linux",
		Getenv:   func(k string) string { return e.env[k] },
		Hostname: func() (string, error) { return "box", nil },
		RunCommand: func(_ context.Context, argv []string, _ io.Reader, _, _ io.Writer) error {
			e.ran = append(e.ran, argv)
			return e.runErr
		},
	}
	args = append(args[:2:2], append([]string{"-file", e.cfg, "-harnesses", "claude,codex"}, args[2:]...)...)
	code = d.Run(t.Context(), args)
	return code, out.String(), errb.String()
}

// runTTY runs the command as if stdout were a terminal and returns stdout.
func (e *promptEnv) runTTY(t *testing.T, args ...string) string {
	t.Helper()
	var out, errb bytes.Buffer
	d := Deps{
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb, GOOS: "linux",
		Getenv:   func(k string) string { return e.env[k] },
		Hostname: func() (string, error) { return "box", nil },
		IsTTY:    func(io.Writer) bool { return true },
	}
	args = append(args[:2:2], append([]string{"-file", e.cfg, "-harnesses", "claude,codex"}, args[2:]...)...)
	if code := d.Run(t.Context(), args); code != 0 {
		t.Fatalf("code=%d stderr=%q", code, errb.String())
	}
	return out.String()
}

var allLayerFiles = map[string]string{
	"core.md": "core {{.vars.who}} {{.harness}} {{.profile}} {{.os}} {{.hostname}}\n",
	"work.md": "work\n",
	"home.md": "home\n",
}

func TestPromptGroup(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		args []string
		code int
	}{{nil, 0}, {[]string{"-h"}, 0}, {[]string{"bogus"}, 2}} {
		var out, errb bytes.Buffer
		d := Deps{Stdout: &out, Stderr: &errb, Getenv: hermeticGetenv(t, nil)}
		if code := d.Run(t.Context(), append([]string{"prompt"}, tt.args...)); code != tt.code {
			t.Errorf("prompt %v: code=%d, want %d", tt.args, code, tt.code)
		}
		if !strings.Contains(out.String()+errb.String(), "COMMANDS") {
			t.Errorf("prompt %v: no group help", tt.args)
		}
	}
}

func requireContainsAll(t *testing.T, got string, subs ...string) {
	t.Helper()
	for _, sub := range subs {
		if !strings.Contains(got, sub) {
			t.Errorf("%q missing %q", got, sub)
		}
	}
}

func expandDir(want []string, dir string) [][]string {
	if want == nil {
		return nil
	}
	argv := make([]string, len(want))
	for i, a := range want {
		argv[i] = strings.ReplaceAll(strings.ReplaceAll(a, "DIR/", dir+string(filepath.Separator)), "DIR", dir)
	}
	return [][]string{argv}
}

func TestPromptEdit(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		extra  string
		editor string
		visual string
		args   []string
		code   int
		want   []string
	}{
		{name: "edit_command", extra: "", args: []string{"core"}, code: 0, want: []string{"ed", "--name", "core", "DIR/core.md"}},
		{name: "editor fallback", editor: "vim -u NONE", args: []string{"work"}, code: 0, want: []string{"vim", "-u", "NONE", "DIR/work.md"}},
		{name: "visual wins", editor: "vim", visual: "code -w", args: []string{"work"}, code: 0, want: []string{"code", "-w", "DIR/work.md"}},
		{name: "edit_command beats visual", visual: "code -w", editor: "vim", args: []string{"core"}, code: 0, want: []string{"ed", "--name", "core", "DIR/core.md"}},
		{name: "undeclared layer", editor: "vim", args: []string{"nope"}, code: 1},
		{name: "no editor", args: []string{"core"}, code: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			layers := promptLayers
			if strings.HasPrefix(tt.name, "edit_command") {
				layers = strings.Replace(layers, "[instructions.vars]", "edit_command = [\"ed\", \"--name\", \"{name}\", \"{file}\"]\n[instructions.vars]", 1)
			}
			e := newPromptEnv(t, layers, allLayerFiles)
			e.env["EDITOR"] = tt.editor
			e.env["VISUAL"] = tt.visual
			code, _, stderr := e.run(t, append([]string{"prompt", "edit"}, tt.args...)...)
			if code != tt.code {
				t.Fatalf("code=%d stderr=%q", code, stderr)
			}
			if tt.name == "no editor" {
				requireContainsAll(t, stderr, "$VISUAL", "$EDITOR")
			}
			want := expandDir(tt.want, e.dir)
			if diff := cmp.Diff(want, e.ran); diff != "" {
				t.Errorf("ran (-want +got):\n%s", diff)
			}
		})
	}
	t.Run("command error", func(t *testing.T) {
		t.Parallel()
		e := newPromptEnv(t, promptLayers, allLayerFiles)
		e.env["EDITOR"] = "vim"
		e.runErr = errors.New("boom")
		if code, _, stderr := e.run(t, "prompt", "edit", "core"); code != 1 || !strings.Contains(stderr, "boom") {
			t.Errorf("code=%d stderr=%q", code, stderr)
		}
	})
}

func TestPromptShow(t *testing.T) {
	t.Parallel()
	e := newPromptEnv(t, promptLayers, allLayerFiles)
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"defaults", nil, "core me claude work linux box\n\nwork\n"},
		{"harness and profile", []string{"-profile", "home", "-harness", "codex"}, "core me codex home linux box\n\nhome\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			code, stdout, stderr := e.run(t, append([]string{"prompt", "show"}, tt.args...)...)
			if code != 0 || stdout != tt.want {
				t.Errorf("code=%d stdout=%q want %q stderr=%q", code, stdout, tt.want, stderr)
			}
		})
	}
}

func TestPromptMatrix(t *testing.T) {
	t.Parallel()
	e := newPromptEnv(t, promptLayers, allLayerFiles)
	code, stdout, stderr := e.run(t, "prompt", "matrix")
	want := strings.Join([]string{
		"agents prompt matrix",
		"",
		"  PROFILE  HARNESS  LAYERS",
		"  home     claude   core, home",
		"  home     codex    core, home",
		"  work     claude   core, work",
		"  work     codex    core, work",
		"",
	}, "\n")
	if code != 0 || stdout != want {
		t.Errorf("code=%d stdout=%q want %q stderr=%q", code, stdout, want, stderr)
	}
	assertGolden(t, "screen_prompt_matrix", stdout)
}

func TestPromptMatrix_JSON(t *testing.T) {
	t.Parallel()
	e := newPromptEnv(t, promptLayers, allLayerFiles)
	code, stdout, stderr := e.run(t, "prompt", "matrix", "-json")
	var got struct {
		Cells []matrixCell `json:"cells"`
	}
	if code != 0 || stderr != "" || !json.Valid([]byte(stdout)) || json.Unmarshal([]byte(stdout), &got) != nil {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	want := matrixCell{Profile: "home", Harness: "claude", Layers: []string{"core", "home"}}
	if len(got.Cells) != 4 || !cmp.Equal(got.Cells[0], want) {
		t.Errorf("cells = %+v", got.Cells)
	}
}

func TestPromptShow_TTYHeaderAndRawPipe(t *testing.T) {
	t.Parallel()
	e := newPromptEnv(t, promptLayers, allLayerFiles)
	_, raw, _ := e.run(t, "prompt", "show")
	if want := "core me claude work linux box\n\nwork\n"; raw != want {
		t.Errorf("non-TTY output = %q, want %q", raw, want)
	}
	out := e.runTTY(t, "prompt", "show")
	assertGolden(t, "screen_prompt_show", out)
	if !strings.HasSuffix(out, raw) {
		t.Errorf("TTY output does not end with the raw body: %q", out)
	}
}

func TestPromptCheck(t *testing.T) {
	t.Parallel()
	missingHome := map[string]string{"core.md": allLayerFiles["core.md"], "work.md": "work\n"}
	tests := []struct {
		name      string
		files     map[string]string
		extra     string
		args      []string
		code      int
		stdoutHas []string
	}{
		{name: "clean", files: allLayerFiles, code: 0, stdoutHas: []string{"✓ all layers ok"}},
		{name: "other profile skipped", files: missingHome, code: 0, stdoutHas: []string{"Notes", "home claude home  skipped (not on this machine)", "2 ok · 0 warnings · 0 errors"}},
		{name: "all makes it an error", files: missingHome, args: []string{"-all"}, code: 1, stdoutHas: []string{"Errors", "home"}},
		{name: "active profile missing", files: map[string]string{"core.md": allLayerFiles["core.md"], "home.md": "h"}, code: 1, stdoutHas: []string{"work.md"}},
		{name: "unknown layer", files: allLayerFiles, extra: "\n[profiles.home2]\ninstructions = [\"ghost\"]\n", code: 1, stdoutHas: []string{"ghost"}},
		{name: "template error", files: map[string]string{"core.md": "{{.vars.absent}}", "work.md": "w", "home.md": "h"}, code: 1, stdoutHas: []string{"absent"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newPromptEnv(t, promptLayers+tt.extra, tt.files)
			code, stdout, stderr := e.run(t, append([]string{"prompt", "check"}, tt.args...)...)
			if code != tt.code || stderr != "" {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			for _, s := range tt.stdoutHas {
				if !strings.Contains(stdout, s) {
					t.Errorf("stdout missing %q: %q", s, stdout)
				}
			}
		})
	}
}

func TestPromptCheck_Golden(t *testing.T) {
	t.Parallel()
	e := newPromptEnv(t, promptLayers, map[string]string{"core.md": allLayerFiles["core.md"], "work.md": "work\n"})
	_, stdout, _ := e.run(t, "prompt", "check")
	assertGolden(t, "screen_prompt_check", stdout)
}

func TestPromptCheck_JSON(t *testing.T) {
	t.Parallel()
	e := newPromptEnv(t, promptLayers, map[string]string{"core.md": allLayerFiles["core.md"], "work.md": "work\n"})
	code, stdout, stderr := e.run(t, "prompt", "check", "-json")
	var got struct {
		Cells []promptCell `json:"cells"`
	}
	if code != 0 || stderr != "" || !json.Valid([]byte(stdout)) || json.Unmarshal([]byte(stdout), &got) != nil {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	status := map[string]string{}
	for _, c := range got.Cells {
		status[c.Profile+"/"+c.Harness] = c.Status
	}
	want := map[string]string{"home/claude": "skipped", "home/codex": "skipped", "work/claude": "ok", "work/codex": "ok"}
	if diff := cmp.Diff(want, status); diff != "" {
		t.Errorf("status (-want +got):\n%s", diff)
	}
	e2 := newPromptEnv(t, promptLayers, allLayerFiles)
	if code, out, _ := e2.run(t, "prompt", "check", "-json", "-all"); code != 0 || !strings.Contains(out, `"cells"`) {
		t.Errorf("clean json: code=%d out=%q", code, out)
	}
	e3 := newPromptEnv(t, promptLayers, map[string]string{"core.md": allLayerFiles["core.md"], "work.md": "work\n"})
	if code, out, _ := e3.run(t, "prompt", "check", "-json", "-all"); code != 1 || !strings.Contains(out, `"status": "error"`) {
		t.Errorf("error json: code=%d out=%q", code, out)
	}
}
