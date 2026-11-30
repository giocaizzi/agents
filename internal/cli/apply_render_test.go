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

	"github.com/giocaizzi/agents/internal/apply"
	"github.com/giocaizzi/agents/internal/term"
)

const sampleDiff = `--- /home/acme/.claude/settings.json
+++ /home/acme/.claude/settings.json
@@ -1,3 +1,4 @@
 {
-  "model": "old",
+  "model": "new",
+  "theme": "dark"
 }
`

func sampleResults() []apply.Result {
	target := func(owner, path string, f apply.Format, managed any) apply.Target {
		return apply.Target{Owner: owner, Path: path, Format: f, Managed: managed}
	}
	return []apply.Result{
		{Target: target("claude", "/home/acme/.claude/settings.json", apply.JSON, map[string]any{"model": "new", "theme": "dark", "env": 1}), Status: apply.StatusUpdate, Diff: sampleDiff},
		{Target: target("codex", "/home/acme/.codex/config.toml", apply.TOML, map[string]any{"model": "x"}), Status: apply.StatusCreate, Diff: "+++ /home/acme/.codex/config.toml\n+model = 'x'\n"},
		{Target: target("gemini", "/home/acme/.gemini/settings.json", apply.JSON, map[string]any{"a": 1, "b": 2}), Status: apply.StatusUnchanged},
		{Target: target("pi", "/home/acme/.pi/AGENTS.md", apply.Text, "text"), Status: apply.StatusRefused, Err: errors.New("target is a symlink")},
	}
}

func sampleInstall() []installRow {
	return []installRow{
		{Harness: "claude", Action: "install", Status: installDone, Kind: term.OK, Text: "installed claude npm 2.1.0"},
		{Harness: "codex", Action: "remove", Status: installError, Kind: term.Err, Text: "error remove codex", Err: "exit status 1"},
	}
}

func screen(v applyView) string {
	var b bytes.Buffer
	writeApplyScreen(&b, term.Style{}, v)
	return b.String()
}

func TestApplyScreens(t *testing.T) {
	t.Parallel()
	assertGolden(t, "screen_apply", screen(applyView{Cmd: "apply", Install: sampleInstall(), Results: sampleResults()}))
	assertGolden(t, "screen_apply_dry", screen(applyView{Cmd: "apply", Dry: true, Install: []installRow{
		{Harness: "claude", Action: "install", Status: installPlanned, Kind: term.Info, Text: "would install claude npm", Commands: []string{"npm install -g example-cli"}},
	}, Results: sampleResults()}))
	assertGolden(t, "screen_apply_empty", screen(applyView{Cmd: "apply"}))
	assertGolden(t, "screen_mcp_sync", screen(applyView{Cmd: "mcp sync", Results: sampleResults()[1:3]}))

	var add bytes.Buffer
	writeAddedServer(&add, term.Style{}, "docs")
	add.WriteString("\n")
	writeApplyScreen(&add, term.Style{}, applyView{Cmd: "mcp sync", Results: sampleResults()[1:2]})
	assertGolden(t, "screen_mcp_add", add.String())
}

func TestApplyScreenColoursTheDiffOnlyWhenStyled(t *testing.T) {
	t.Parallel()
	v := applyView{Cmd: "apply", Dry: true, Results: sampleResults()[:1]}

	var plain bytes.Buffer
	writeApplyScreen(&plain, term.Style{}, v)
	if !strings.Contains(plain.String(), sampleDiff) {
		t.Errorf("uncoloured diff is not byte-raw:\n%s", plain.String())
	}

	on := term.Style{B: "<b>", G: "<g>", R: "<r>", Y: "<y>", D: "<d>", O: "<o>"}
	var styled bytes.Buffer
	writeApplyScreen(&styled, on, v)
	got := styled.String()
	for _, want := range []string{"      <g>+  \"theme\": \"dark\"<o>\n", "      <r>-  \"model\": \"old\",<o>\n", "      --- /home/acme/.claude/settings.json\n", "      @@ -1,3 +1,4 @@\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("styled diff lacks %q:\n%s", want, got)
		}
	}
}

func TestApplyDocShape(t *testing.T) {
	t.Parallel()
	doc := buildApplyDoc(applyView{Cmd: "apply", Dry: true, Install: sampleInstall(), Results: sampleResults()})
	var buf bytes.Buffer
	if err := writeJSON(&buf, doc); err != nil {
		t.Fatal(err)
	}
	var got struct {
		SchemaVersion int  `json:"schema_version"`
		DryRun        bool `json:"dry_run"`
		Targets       []struct {
			Path   string   `json:"path"`
			Owner  string   `json:"owner"`
			Status string   `json:"status"`
			Diff   string   `json:"diff"`
			Error  string   `json:"error"`
			Keys   []string `json:"keys"`
		} `json:"targets"`
		Install []struct {
			Harness string `json:"harness"`
			Action  string `json:"action"`
			Status  string `json:"status"`
			Error   string `json:"error"`
		} `json:"install"`
		Summary map[string]int `json:"summary"`
	}
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.SchemaVersion != 1 || !got.DryRun || len(got.Targets) != 4 || len(got.Install) != 2 {
		t.Fatalf("doc = %+v", got)
	}
	if first := got.Targets[0]; first.Status != "update" || strings.Join(first.Keys, ",") != "env,model,theme" || first.Diff != sampleDiff || first.Owner != "claude" {
		t.Errorf("first target = %+v", first)
	}
	if last := got.Targets[3]; last.Status != "refused" || last.Error == "" || len(last.Keys) != 0 {
		t.Errorf("refused target = %+v", last)
	}
	if got.Summary["changed"] != 2 || got.Summary["unchanged"] != 1 || got.Summary["refused"] != 1 {
		t.Errorf("summary = %v", got.Summary)
	}

	buf.Reset()
	if err := writeJSON(&buf, buildApplyDoc(applyView{Cmd: "apply"})); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"targets": []`, `"install": []`} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("empty doc lacks %s:\n%s", want, buf.String())
		}
	}
}

// renderDeps is a Deps whose home is a fixed fake directory, so the render
// output holds deterministic paths; render writes nothing.
func renderDeps(t *testing.T, tty bool) (Deps, *bytes.Buffer, string) {
	t.Helper()
	cfg := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfg, []byte("schema_version = 1\nharnesses = [\"claude\", \"omp\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := &bytes.Buffer{}
	env := map[string]string{"HOME": "/home/acme", "XDG_CONFIG_HOME": "/home/acme/.config"}
	return Deps{
		Stdout: out, Stderr: &bytes.Buffer{},
		Getenv: func(k string) string { return env[k] },
		GOOS:   "linux",
		IsTTY:  func(io.Writer) bool { return tty },
	}, out, cfg
}

func TestRenderScreenOnATerminal(t *testing.T) {
	t.Parallel()
	d, out, cfg := renderDeps(t, true)
	if code := d.Run(context.Background(), []string{"render", "-file", cfg}); code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, d.Stderr)
	}
	assertGolden(t, "screen_render", out.String())

	out.Reset()
	if code := d.Run(context.Background(), []string{"render", "-full", "-harness", "omp", "-file", cfg}); code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, d.Stderr)
	}
	assertGolden(t, "screen_render_full", out.String())
}

// TestRenderOutsideATerminalIsUndecorated pins the pre-decoration output
// byte for byte: a one-line header, the dim summary, the raw body.
func TestRenderOutsideATerminalIsUndecorated(t *testing.T) {
	t.Parallel()
	d, out, cfg := renderDeps(t, false)
	if code := d.Run(context.Background(), []string{"render", "-harness", "omp", "-file", cfg}); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	header := "# " + filepath.FromSlash("/home/acme/.omp/agent/config.yml") + " (omp, yaml)\n"
	if diff := cmp.Diff(header+"  no managed keys\n", out.String()); diff != "" {
		t.Errorf("summary mode (-want +got):\n%s", diff)
	}
	out.Reset()
	if code := d.Run(context.Background(), []string{"render", "-full", "-harness", "omp", "-file", cfg}); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if !strings.HasPrefix(out.String(), header) || strings.Contains(out.String(), "──") {
		t.Errorf("full mode:\n%s", out.String())
	}
}
