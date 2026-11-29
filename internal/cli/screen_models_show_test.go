package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/term"
)

func showResolved() *config.Resolved {
	cfg := config.Config{}
	cfg.Models.Default = "main"
	cfg.Models.DefaultEffortLevel = "medium"
	cfg.Models.Tiers = map[string]config.Tier{
		"main": {Claude: "opus", Codex: "gpt-big", OMP: "acme/big", Effort: "high"},
	}
	cfg.Harness.Codex.Model = "gpt-typed"
	return &config.Resolved{
		Config:    cfg,
		Harnesses: []config.Harness{config.Claude, config.Codex, config.OpenCode, config.OMP},
		Origin: map[string]string{
			"models.default":              "user",
			"models.default_effort_level": "user",
			"models.tiers.main.claude":    "user",
			"models.tiers.main.codex":     "user",
			"models.tiers.main.omp":       "user",
			"models.tiers.main.effort":    "user",
		},
	}
}

func TestScreenModelsShow(t *testing.T) {
	t.Parallel()
	v, err := buildModelsShowView(showResolved())
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	renderModelsShow(&b, term.Style{}, v)
	assertGolden(t, "screen_models_show", b.String())
}

func TestModelsShowSessionSources(t *testing.T) {
	t.Parallel()
	v, err := buildModelsShowView(showResolved())
	if err != nil {
		t.Fatal(err)
	}
	want := []sessionRow{
		{Harness: "claude", Model: "opus", Effort: "high", Source: sourceTier},
		{Harness: "codex", Model: "gpt-typed", Effort: "high", Source: sourceTyped},
		{Harness: "opencode", Model: "", Effort: "", Source: sourceHarnessDefault},
		{Harness: "omp", Model: "acme/big", Effort: "high", Source: sourceTier},
	}
	if diff := cmp.Diff(want, v.Session); diff != "" {
		t.Errorf("session (-want +got):\n%s", diff)
	}
	if got := v.OMPRoles[0]; got.Role != "default" || got.Value != "acme/big" {
		t.Errorf("default role = %+v", got)
	}
}

func showDeps(t *testing.T, harnesses string) (d Deps, out, errOut *bytes.Buffer, file string) {
	t.Helper()
	root := t.TempDir()
	file = filepath.Join(root, "config.toml")
	body := "harnesses = [" + harnesses + "]\n[models]\ndefault = \"main\"\n[models.tiers.main]\nclaude = \"opus\"\n"
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"HOME": root, "XDG_DATA_HOME": filepath.Join(root, "data"), "XDG_CONFIG_HOME": filepath.Join(root, "config")}
	out, errOut = &bytes.Buffer{}, &bytes.Buffer{}
	d = Deps{Stdout: out, Stderr: errOut, Stdin: strings.NewReader(""), GOOS: "linux", Getenv: func(k string) string { return env[k] }}
	return d, out, errOut, file
}

func TestModelsShowJSON(t *testing.T) {
	t.Parallel()
	d, out, errOut, file := showDeps(t, `"claude"`)
	if code := d.Run(context.Background(), []string{"models", "show", "-file", file, "-json"}); code != exitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !json.Valid(out.Bytes()) || errOut.Len() != 0 {
		t.Fatalf("stdout %q stderr %q", out, errOut)
	}
	var v modelsShowView
	if err := json.Unmarshal(out.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	if v.Config.Section != "models" || len(v.Config.Keys) == 0 {
		t.Errorf("config = %+v", v.Config)
	}
	if len(v.Session) != 1 || v.Session[0].Model != "opus" {
		t.Errorf("session = %+v", v.Session)
	}
	if !strings.Contains(out.String(), `"omp_roles": []`) {
		t.Errorf("omp_roles not []:\n%s", out)
	}
}

func TestModelsShowJSONOMP(t *testing.T) {
	t.Parallel()
	d, out, errOut, file := showDeps(t, `"omp"`)
	if code := d.Run(context.Background(), []string{"models", "show", "-file", file, "-json"}); code != exitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	var v modelsShowView
	if err := json.Unmarshal(out.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	if len(v.OMPRoles) != 1+len(ompRoleTable()) || v.OMPRoles[0].Role != "default" {
		t.Errorf("omp_roles = %+v", v.OMPRoles)
	}
}

func TestModelsListIsBareModels(t *testing.T) {
	t.Parallel()
	run := func(args ...string) string {
		d, stdout, stderr := testDeps()
		if code := d.Run(t.Context(), append(args, fileArgs(t, "models.json")...)); code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, stderr)
		}
		return stdout.String()
	}
	if a, b := run("models"), run("models", "list"); a != b {
		t.Errorf("models list differs from models:\n%s\nvs\n%s", a, b)
	}
}

func TestScreenModelsList(t *testing.T) {
	t.Parallel()
	d, stdout, stderr := testDeps()
	args := append([]string{"models", "list"}, fileArgs(t, "models.json")...)
	if code := d.Run(t.Context(), args); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	assertGolden(t, "screen_models_list", stdout.String())
}
