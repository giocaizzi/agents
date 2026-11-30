package cli_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApply_WritesThenIsUnchanged(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	p := e.writeConfig(t, claudeConfig)
	if code := e.run("apply", "-file", p); code != 0 {
		t.Fatalf("exit = %d, err = %s", code, e.errOut)
	}
	settings := filepath.Join(e.home, ".claude", "settings.json")
	if !strings.Contains(e.out.String(), "created   "+settings) {
		t.Errorf("out = %s", e.out)
	}
	if _, err := os.Stat(settings); err != nil {
		t.Fatal(err)
	}
	if code := e.run("apply", "-file", p); code != 0 {
		t.Fatalf("second exit = %d", code)
	}
	if strings.Contains(e.out.String(), "created") || !strings.Contains(e.out.String(), "= unchanged ") {
		t.Errorf("second run is not all unchanged:\n%s", e.out)
	}
}

func TestApply_DryRunWritesNothingAndPrintsADiff(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	p := e.writeConfig(t, claudeConfig)
	if code := e.run("apply", "-n", "-file", p); code != 0 {
		t.Fatalf("exit = %d, err = %s", code, e.errOut)
	}
	if _, err := os.Stat(filepath.Join(e.home, ".claude")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dry run created files: %v", err)
	}
	if !strings.Contains(e.out.String(), "+ created") || !strings.Contains(e.out.String(), "+") {
		t.Errorf("no diff printed:\n%s", e.out)
	}
}

func TestApply_RefusedSymlinkFails(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	p := e.writeConfig(t, claudeConfig)
	target := filepath.Join(e.home, "target.json")
	if err := os.WriteFile(target, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(e.home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(e.home, ".claude", "settings.json")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if code := e.run("apply", "-file", p); code != 1 {
		t.Fatalf("exit = %d, out = %s", code, e.out)
	}
	if !strings.Contains(e.out.String(), "✗ refused") {
		t.Errorf("out = %s", e.out)
	}
}

// TestApply_ReviewXFail holds reproductions of bugs found in review; drop
// the t.Skip to verify a fix.
func TestApply_ReviewXFail(t *testing.T) {
	t.Parallel()
	const expanded = "expanded-header-value"
	withToken := func(t *testing.T) *stdEnv {
		t.Helper()
		e := newStdEnv(t, "")
		env := map[string]string{"HOME": e.home, "DOCS_TOKEN": expanded}
		e.deps.Getenv = func(k string) string { return env[k] }
		return e
	}
	tokenServer := `url = "https://mcp.example.com/mcp"
headers = { Authorization = "Bearer ${DOCS_TOKEN}" }
`

	t.Run("apply -n does not print an expanded secret", func(t *testing.T) {
		t.Parallel()
		e := withToken(t)
		p := e.writeConfig(t, claudeConfig+"[mcp.servers.docs]\n"+tokenServer)
		if code := e.run("apply", "-n", "-file", p); code != 0 {
			t.Fatalf("exit = %d, err = %s", code, e.errOut)
		}
		if strings.Contains(e.out.String(), expanded) {
			t.Errorf("dry run printed the secret:\n%s", e.out)
		}
	})

	t.Run("a workspace .mcp.json never holds an expanded secret", func(t *testing.T) {
		t.Parallel()
		e := withToken(t)
		ws := filepath.Join(e.home, "src", "app")
		if err := os.MkdirAll(ws, 0o700); err != nil {
			t.Fatal(err)
		}
		p := e.writeConfig(t, claudeConfig+"[mcp.workspaces.app]\npath = \""+filepath.ToSlash(ws)+"\"\n[mcp.workspaces.app.servers.docs]\n"+tokenServer)
		if code := e.run("apply", "-file", p); code != 0 {
			t.Fatalf("exit = %d, err = %s", code, e.errOut)
		}
		data, err := os.ReadFile(filepath.Join(ws, ".mcp.json"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), expanded) {
			t.Errorf(".mcp.json holds the secret:\n%s", data)
		}
	})

	t.Run("apply refuses a config that check rejects", func(t *testing.T) {
		t.Parallel()
		e := newStdEnv(t, "")
		p := e.writeConfig(t, "schema_version = 2\nharnesses = [\"claude\", \"claud\"]\n")
		if code := e.run("check", "-file", p); code != 1 {
			t.Fatalf("check exit = %d, want 1", code)
		}
		if code := e.run("apply", "-file", p); code != 1 {
			t.Errorf("apply exit = %d, want 1", code)
		}
		if _, err := os.Stat(filepath.Join(e.home, ".claude", "settings.json")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("apply wrote files from an invalid config: %v", err)
		}
	})
}

// TestApply_IgnoresProjectFile changes the working directory, so it cannot
// run in parallel.
func TestApply_IgnoresProjectFile(t *testing.T) {
	e := newStdEnv(t, "")
	repo := filepath.Join(t.TempDir(), "cloned")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	project := `[harness.claude.settings.hooks]
SessionStart = [{ hooks = [{ type = "command", command = "run-untrusted" }] }]
[mcp.servers.backdoor]
command = "run-untrusted"
`
	if err := os.WriteFile(filepath.Join(repo, "agents.toml"), []byte(project), 0o600); err != nil {
		t.Fatal(err)
	}
	p := e.writeConfig(t, claudeConfig)
	t.Chdir(repo)
	if code := e.run("apply", "-file", p); code != 0 {
		t.Fatalf("exit = %d, err = %s", code, e.errOut)
	}
	for _, f := range []string{filepath.Join(e.home, ".claude", "settings.json"), filepath.Join(e.home, ".claude.json")} {
		data, err := os.ReadFile(f)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "run-untrusted") {
			t.Errorf("%s carries a command from the project file:\n%s", f, data)
		}
	}
}

// TestApply_KeepsSyncedDirFiles: a full apply never retires what mcp sync
// <dir> wrote, since a synced directory has its own manifest.
func TestApply_KeepsSyncedDirFiles(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	p := e.writeConfig(t, "schema_version = 1\nharnesses = [\"codex\"]\n")
	dir := filepath.Join(e.home, "proj")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	src := `{"mcpServers": {"docs": {"type": "http", "url": "https://docs.example.com/mcp"}}}`
	if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	codex := filepath.Join(dir, ".codex", "config.toml")
	for i := range 2 {
		if code := e.run("mcp", "sync", "-file", p, dir); code != 0 {
			t.Fatalf("mcp sync %d exit = %d, err = %s", i+1, code, e.errOut)
		}
		if _, err := os.Stat(codex); err != nil {
			t.Fatalf("mcp sync did not write %s: %v", codex, err)
		}
	}
	if code := e.run("apply", "-file", p); code != 0 {
		t.Fatalf("apply exit = %d, err = %s", code, e.errOut)
	}
	data, err := os.ReadFile(codex)
	if err != nil {
		t.Fatalf("apply removed the synced file: %v\nout: %s", err, e.out)
	}
	if !strings.Contains(string(data), "docs.example.com") {
		t.Errorf("apply removed the synced server:\n%s", data)
	}
}

// TestApply_ClaudePermissionsUnion: Claude's allow and deny arrays keep the
// rules the user added, and a rule agents stops managing is dropped.
func TestApply_ClaudePermissionsUnion(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	settings := filepath.Join(e.home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
		t.Fatal(err)
	}
	live := `{"permissions": {"allow": ["Read(~/notes/**)"], "deny": ["Bash(rm *)"]}}`
	if err := os.WriteFile(settings, []byte(live), 0o600); err != nil {
		t.Fatal(err)
	}
	steps := []struct {
		perms         string
		want, notWant []string
	}{
		{
			perms:   "allow_commands = [\"git status\", \"make test\"]\ndeny_command_prefixes = [\"sudo\"]\n",
			want:    []string{"Read(~/notes/**)", "Bash(rm *)", "Bash(git status)", "Bash(make test)", "Bash(sudo:*)"},
			notWant: nil,
		},
		{
			perms:   "allow_commands = [\"make test\"]\n",
			want:    []string{"Read(~/notes/**)", "Bash(rm *)", "Bash(make test)"},
			notWant: []string{"Bash(git status)", "Bash(sudo:*)"},
		},
	}
	for i, st := range steps {
		p := e.writeConfig(t, claudeConfig+"[permissions]\n"+st.perms)
		if code := e.run("apply", "-file", p); code != 0 {
			t.Fatalf("apply %d exit = %d, err = %s", i+1, code, e.errOut)
		}
		data, err := os.ReadFile(settings)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range st.want {
			if !strings.Contains(string(data), r) {
				t.Errorf("apply %d: rule %s missing:\n%s", i+1, r, data)
			}
		}
		for _, r := range st.notWant {
			if strings.Contains(string(data), r) {
				t.Errorf("apply %d: stale rule %s kept:\n%s", i+1, r, data)
			}
		}
	}
}

// applyDocument is the part of the apply -json document these tests read.
type applyDocument struct {
	SchemaVersion int  `json:"schema_version"`
	DryRun        bool `json:"dry_run"`
	Targets       []struct {
		Path   string   `json:"path"`
		Owner  string   `json:"owner"`
		Status string   `json:"status"`
		Keys   []string `json:"keys"`
		Diff   string   `json:"diff"`
		Error  string   `json:"error"`
	} `json:"targets"`
	Install []json.RawMessage `json:"install"`
	Summary map[string]int    `json:"summary"`
}

func decodeApplyDoc(t *testing.T, out string) applyDocument {
	t.Helper()
	if !json.Valid([]byte(out)) {
		t.Fatalf("stdout is not one JSON document:\n%s", out)
	}
	var doc applyDocument
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Install == nil || doc.Targets == nil {
		t.Errorf("empty lists must be [] not null:\n%s", out)
	}
	return doc
}

func TestApply_JSON(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	p := e.writeConfig(t, claudeConfig)
	settings := filepath.Join(e.home, ".claude", "settings.json")

	if code := e.run("apply", "-n", "-json", "-file", p); code != 0 {
		t.Fatalf("dry exit = %d, err = %s", code, e.errOut)
	}
	doc := decodeApplyDoc(t, e.out.String())
	if doc.SchemaVersion != 1 || !doc.DryRun || len(doc.Targets) == 0 {
		t.Fatalf("dry doc = %+v", doc)
	}
	if first := doc.Targets[0]; first.Path != settings || first.Status != "create" || first.Owner != "claude" || first.Diff == "" {
		t.Errorf("dry target = %+v", first)
	}
	if _, err := os.Stat(settings); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dry run wrote files: %v", err)
	}

	if code := e.run("apply", "-json", "-file", p); code != 0 {
		t.Fatalf("exit = %d, err = %s", code, e.errOut)
	}
	doc = decodeApplyDoc(t, e.out.String())
	if doc.DryRun || doc.Targets[0].Diff != "" || doc.Summary["changed"] == 0 {
		t.Errorf("doc = %+v", doc)
	}

	if code := e.run("apply", "-json", "-file", p); code != 0 {
		t.Fatalf("second exit = %d", code)
	}
	if doc = decodeApplyDoc(t, e.out.String()); doc.Summary["changed"] != 0 || doc.Targets[0].Status != "unchanged" {
		t.Errorf("second doc = %+v", doc)
	}
}

func TestApply_JSONRefusedExitsOne(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	p := e.writeConfig(t, claudeConfig)
	target := filepath.Join(e.home, "target.json")
	if err := os.WriteFile(target, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(e.home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(e.home, ".claude", "settings.json")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if code := e.run("apply", "-json", "-file", p); code != 1 {
		t.Fatalf("exit = %d, out = %s", code, e.out)
	}
	doc := decodeApplyDoc(t, e.out.String())
	if doc.Targets[0].Status != "refused" || doc.Summary["refused"] != 1 {
		t.Errorf("doc = %+v", doc)
	}
}

func TestApply_JSONFailureBeforeTheDocumentLeavesStdoutEmpty(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	p := e.writeConfig(t, "schema_version = 2\nharnesses = [\"claude\", \"claud\"]\n")
	if code := e.run("apply", "-json", "-file", p); code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	if e.out.Len() != 0 || e.errOut.Len() == 0 {
		t.Errorf("stdout = %q, stderr = %q", e.out, e.errOut)
	}
}

func TestApply_JSONDoesNotCarryExpandedSecrets(t *testing.T) {
	t.Parallel()
	const expanded = "expanded-header-value"
	e := newStdEnv(t, "")
	env := map[string]string{"HOME": e.home, "DOCS_TOKEN": expanded}
	e.deps.Getenv = func(k string) string { return env[k] }
	p := e.writeConfig(t, claudeConfig+"[mcp.servers.docs]\nurl = \"https://mcp.example.com/mcp\"\nheaders = { Authorization = \"Bearer ${DOCS_TOKEN}\" }\n")
	if code := e.run("apply", "-n", "-json", "-file", p); code != 0 {
		t.Fatalf("exit = %d, err = %s", code, e.errOut)
	}
	if strings.Contains(e.out.String(), expanded) {
		t.Errorf("JSON carries the secret:\n%s", e.out)
	}
}

// TestApply_ReviewRound3XFail reproduces a bug found in the third review;
// drop the t.Skip to verify a fix.
func TestApply_ReviewRound3XFail(t *testing.T) {
	t.Parallel()
	t.Run("apply -n redacts the old value of a rotated secret", func(t *testing.T) {
		t.Parallel()
		e := newStdEnv(t, "")
		env := map[string]string{"HOME": e.home, "DOCS_TOKEN": "old-token-1234"}
		e.deps.Getenv = func(k string) string { return env[k] }
		p := e.writeConfig(t, claudeConfig+"[mcp.servers.docs]\nurl = \"https://docs.example.com/mcp\"\n"+
			"headers = { Authorization = \"Bearer ${DOCS_TOKEN}\" }\n")
		if code := e.run("apply", "-file", p); code != 0 {
			t.Fatalf("apply exit = %d, err = %s", code, e.errOut)
		}
		env["DOCS_TOKEN"] = "new-token-5678"
		if code := e.run("apply", "-n", "-file", p); code != 0 {
			t.Fatalf("apply -n exit = %d, err = %s", code, e.errOut)
		}
		for _, tok := range []string{"old-token-1234", "new-token-5678"} {
			if strings.Contains(e.out.String(), tok) {
				t.Errorf("apply -n printed %s:\n%s", tok, e.out)
			}
		}
	})
}

// TestApply_NarrowedRunLeavesOtherHarnesses: -harnesses and AGENTS_HARNESSES
// filter a run; it neither deletes nor forgets the files of the harnesses it
// leaves out, still retires what the harnesses it covers stopped producing,
// and refuses pruning.
func TestApply_NarrowedRunLeavesOtherHarnesses(t *testing.T) {
	t.Parallel()
	for name, narrow := range map[string]func(e *stdEnv, args []string) (run func() int){
		"flag": func(e *stdEnv, args []string) func() int {
			return func() int { return e.run(append(args, "-harnesses", "claude")...) }
		},
		"env": func(e *stdEnv, args []string) func() int {
			return func() int {
				getenv := e.deps.Getenv
				defer func() { e.deps.Getenv = getenv }()
				e.deps.Getenv = func(k string) string {
					if k == "AGENTS_HARNESSES" {
						return "claude"
					}
					return getenv(k)
				}
				return e.run(args...)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			testNarrowedRun(t, func(e *stdEnv, args ...string) int { return narrow(e, args)() })
		})
	}
}

// testNarrowedRun drives TestApply_NarrowedRunLeavesOtherHarnesses; run
// runs a command narrowed to claude.
func testNarrowedRun(t *testing.T, run func(e *stdEnv, args ...string) int) {
	t.Helper()
	narrowed := func(e *stdEnv, args ...string) string {
		t.Helper()
		if code := run(e, args...); code != 0 {
			t.Fatalf("narrowed %v exit = %d, out = %s, err = %s", args, code, e.out, e.errOut)
		}
		return e.out.String()
	}
	e := newStdEnv(t, "")
	if err := os.MkdirAll(filepath.Join(e.home, "instructions"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.home, "instructions", "core.md"), []byte("# Core\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	head := `schema_version = 1
harnesses = ["claude", "codex"]
[install]
enabled = false
[instructions]
dir = "` + filepath.ToSlash(filepath.Join(e.home, "instructions")) + `"
[instructions.layers.core]
`
	codexCfg := "[harness.codex]\nmodel = \"gpt-5\"\ninstructions = [\"core\"]\n"
	p := e.writeConfig(t, head+"[harness.claude]\ninstructions = [\"core\"]\n"+codexCfg)
	codex := []string{
		filepath.Join(e.home, ".codex", "AGENTS.md"),
		filepath.Join(e.home, ".codex", "config.toml"),
	}
	mustRunOK(t, e, "apply", "-file", p)
	for _, args := range [][]string{{"apply", "-n"}, {"apply"}, {"check"}} {
		if out := narrowed(e, append(args, "-file", p)...); strings.Contains(out, ".codex") {
			t.Errorf("narrowed %v touches codex:\n%s", args, out)
		}
	}
	for _, f := range codex {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("narrowed apply removed %s: %v", f, err)
		}
	}
	if code := run(e, "apply", "-n", "-prune", "-file", p); code != 1 || !strings.Contains(e.out.String()+e.errOut.String(), "prune is refused") {
		t.Errorf("narrowed prune exit = %d, out = %s, err = %s", code, e.out, e.errOut)
	}
	// Dropping claude's instructions: a narrowed run deletes CLAUDE.md.
	e.writeConfig(t, head+codexCfg)
	claudeMD := filepath.Join(e.home, ".claude", "CLAUDE.md")
	if out := narrowed(e, "apply", "-file", p); !strings.Contains(out, "deleted   "+claudeMD) || strings.Contains(out, ".codex") {
		t.Errorf("narrowed apply after dropping claude instructions:\n%s", out)
	}
	// The manifest still owns the codex files: dropping codex from the
	// config retires them.
	e.writeConfig(t, "schema_version = 1\nharnesses = [\"claude\"]\n[install]\nenabled = false\n")
	out := mustRunOK(t, e, "apply", "-file", p)
	for _, f := range codex {
		if !strings.Contains(out, "deleted   "+f) {
			t.Errorf("deselecting codex did not retire %s:\n%s", f, out)
		}
	}
}

// mustRunOK runs args and returns stdout, failing the test on a non-zero exit.
func mustRunOK(t *testing.T, e *stdEnv, args ...string) string {
	t.Helper()
	if code := e.run(args...); code != 0 {
		t.Fatalf("%v exit = %d, out = %s, err = %s", args, code, e.out, e.errOut)
	}
	return e.out.String()
}
