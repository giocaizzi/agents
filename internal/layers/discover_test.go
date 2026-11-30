package layers

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// put writes a file (creating its directories) and returns its path.
func put(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// mkdir creates a directory tree and returns it.
func mkdir(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func testEnv(home, cwd string) Env {
	return Env{Home: home, Cwd: cwd, GOOS: "linux", Getenv: func(string) string { return "" }}
}

// brief is the part of a layer a test compares.
type brief struct {
	Path   string
	Rank   int
	Status Status
}

func briefs(ls []Layer) []brief {
	out := make([]brief, len(ls))
	for i, l := range ls {
		out[i] = brief{l.Path, l.Rank, l.Status}
	}
	return out
}

func findLayer(t *testing.T, ls []Layer, path string, under ...string) Layer {
	t.Helper()
	for _, l := range ls {
		if l.Path == path && slices.Equal(l.Under, under) {
			return l
		}
	}
	t.Fatalf("no layer at %s under %v in %v", path, under, briefs(ls))
	return Layer{}
}

func TestProjectRoot(t *testing.T) {
	t.Parallel()
	t.Run("git directory", func(t *testing.T) {
		t.Parallel()
		root := mkdir(t, t.TempDir())
		mkdir(t, filepath.Join(root, ".git"))
		cwd := mkdir(t, filepath.Join(root, "a", "b"))
		if got := ProjectRoot(cwd); got != root {
			t.Errorf("ProjectRoot = %q, want %q", got, root)
		}
	})
	t.Run("git file", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		put(t, filepath.Join(root, ".git"), "gitdir: elsewhere\n")
		cwd := mkdir(t, filepath.Join(root, "sub"))
		if got := ProjectRoot(cwd); got != root {
			t.Errorf("ProjectRoot = %q, want %q", got, root)
		}
	})
	t.Run("nearest wins", func(t *testing.T) {
		t.Parallel()
		outer := t.TempDir()
		mkdir(t, filepath.Join(outer, ".git"))
		inner := mkdir(t, filepath.Join(outer, "inner"))
		mkdir(t, filepath.Join(inner, ".git"))
		if got := ProjectRoot(inner); got != inner {
			t.Errorf("ProjectRoot = %q, want %q", got, inner)
		}
	})
	t.Run("none", func(t *testing.T) {
		t.Parallel()
		cwd := mkdir(t, filepath.Join(t.TempDir(), "a"))
		if got := ProjectRoot(cwd); got != cwd {
			t.Errorf("ProjectRoot = %q, want the working directory %q", got, cwd)
		}
	})
}

func TestDiscoverWalkRanksAndListing(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	root := t.TempDir()
	mkdir(t, filepath.Join(root, ".git"))
	cwd := mkdir(t, filepath.Join(root, "a", "b"))
	put(t, filepath.Join(root, ".codex", "config.toml"), "model = \"x\"\n")
	put(t, filepath.Join(cwd, ".codex", "config.toml"), "model = \"y\"\n")

	got := briefs(Discover(testEnv(home, cwd), []string{"codex"}))
	want := []brief{
		{filepath.Join(home, ".codex", "config.toml"), 10, StatusMissing},
		{filepath.Join(root, ".codex", "config.toml"), 20, StatusFound},
		{filepath.Join(cwd, ".codex", "config.toml"), 40, StatusFound},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("layers (-want +got):\n%s", diff)
	}
}

func TestDiscoverWalkListsCwdCandidateWhenNoneExists(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	root := t.TempDir()
	mkdir(t, filepath.Join(root, ".git"))
	cwd := mkdir(t, filepath.Join(root, "a"))

	got := briefs(Discover(testEnv(home, cwd), []string{"codex"}))
	want := []brief{
		{filepath.Join(home, ".codex", "config.toml"), 10, StatusMissing},
		{filepath.Join(cwd, ".codex", "config.toml"), 30, StatusMissing},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("layers (-want +got):\n%s", diff)
	}
}

func TestDiscoverWalkNeverClimbsAboveRoot(t *testing.T) {
	t.Parallel()
	outer := t.TempDir()
	put(t, filepath.Join(outer, ".codex", "config.toml"), "model = \"x\"\n")
	root := mkdir(t, filepath.Join(outer, "repo"))
	mkdir(t, filepath.Join(root, ".git"))
	for _, l := range Discover(testEnv(t.TempDir(), root), []string{"codex"}) {
		if strings.HasPrefix(l.Path, filepath.Join(outer, ".codex")) {
			t.Errorf("walk reached %s above the project root", l.Path)
		}
	}
}

func TestDiscoverDedupesCwdEqualToHome(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	mkdir(t, filepath.Join(home, ".git"))
	put(t, filepath.Join(home, ".codex", "config.toml"), "model = \"x\"\n")
	put(t, filepath.Join(home, ".claude", "settings.json"), `{"model":"x"}`)

	codex := Discover(testEnv(home, home), []string{"codex"})
	n := 0
	for _, l := range codex {
		if l.Path == filepath.Join(home, ".codex", "config.toml") {
			n++
			if l.Scope != User || l.Rank != 10 {
				t.Errorf("listed as %s rank %d, want the user layer", l.Scope, l.Rank)
			}
		}
	}
	if n != 1 {
		t.Errorf("home codex file listed %d times, want once: %v", n, briefs(codex))
	}

	claude := Discover(testEnv(home, home), []string{"claude"})
	n = 0
	for _, l := range claude {
		if l.Path == filepath.Join(home, ".claude", "settings.json") {
			n++
			if l.Scope != User {
				t.Errorf("listed as %s, want the user layer", l.Scope)
			}
		}
	}
	if n != 1 {
		t.Errorf("home claude settings listed %d times, want once", n)
	}
}

func TestDiscoverOrderAndHarnessOrder(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	cwd := mkdir(t, t.TempDir())
	ls := Discover(testEnv(home, cwd), []string{"pi", "claude"})
	var harnesses []string
	last := map[string]int{}
	for _, l := range ls {
		if len(harnesses) == 0 || harnesses[len(harnesses)-1] != l.Harness {
			harnesses = append(harnesses, l.Harness)
		}
		if l.Rank < last[l.Harness] {
			t.Errorf("%s: rank %d after %d", l.Harness, l.Rank, last[l.Harness])
		}
		last[l.Harness] = l.Rank
	}
	if diff := cmp.Diff([]string{"pi", "claude"}, harnesses); diff != "" {
		t.Errorf("harness order (-want +got):\n%s", diff)
	}
	if got := Discover(testEnv(home, cwd), []string{"nope"}); len(got) != 0 {
		t.Errorf("unknown harness gave layers: %v", briefs(got))
	}
}

func TestDiscoverSystemAndVSCodeUserPaths(t *testing.T) {
	t.Parallel()
	home := filepath.Join(t.TempDir(), "h")
	cwd := mkdir(t, t.TempDir())
	sys := t.TempDir()
	env := testEnv(home, cwd)

	// Without a system directory the managed specs are skipped.
	for _, l := range Discover(env, []string{"claude"}) {
		if l.Scope == Managed {
			t.Errorf("managed layer without a system dir: %s", l.Path)
		}
	}
	env.SystemDirs = map[string]string{"claude": sys}
	put(t, filepath.Join(sys, "managed-settings.json"), `{"model":"m"}`)
	l := findLayer(t, Discover(env, []string{"claude"}), filepath.Join(sys, "managed-settings.json"))
	if l.Status != StatusFound || l.Scope != Managed || l.Rank != 90 || l.Base != sys {
		t.Errorf("managed layer = %+v", l)
	}

	for _, tc := range []struct {
		goos, appdata string
		want          string
	}{
		{"darwin", "", filepath.Join(home, "Library", "Application Support", "Code", "User", "settings.json")},
		{"linux", "", filepath.Join(home, ".config", "Code", "User", "settings.json")},
		{"freebsd", "", filepath.Join(home, ".config", "Code", "User", "settings.json")},
		{"windows", "", filepath.Join(home, "AppData", "Roaming", "Code", "User", "settings.json")},
		{"windows", filepath.Join(home, "roam"), filepath.Join(home, "roam", "Code", "User", "settings.json")},
	} {
		e := testEnv(home, cwd)
		e.GOOS = tc.goos
		e.Getenv = func(k string) string {
			if k == "APPDATA" {
				return tc.appdata
			}
			return ""
		}
		findLayer(t, Discover(e, []string{"vscode"}), tc.want)
	}
}

func TestDiscoverReadsWithoutFollowingOrWriting(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	cwd := mkdir(t, t.TempDir())
	target := put(t, filepath.Join(t.TempDir(), "real.json"), `{"mcpServers":{"x":{"command":"c"}}}`)
	link := filepath.Join(cwd, ".mcp.json")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	l := findLayer(t, Discover(testEnv(home, cwd), []string{"claude"}), link)
	if l.Status != StatusSymlink || len(l.Servers) != 0 || len(l.Keys) != 0 {
		t.Errorf("symlink layer = %+v, want status %q and nothing read", l, StatusSymlink)
	}
}

func TestDiscoverStatuses(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		setup  func(t *testing.T, project string) string // returns the file path to inspect
		status Status
	}{
		{"directory is not a file", func(t *testing.T, project string) string {
			t.Helper()
			return mkdir(t, filepath.Join(project, ".mcp.json"))
		}, StatusIrregular},
		{"too large", func(t *testing.T, project string) string {
			t.Helper()
			return put(t, filepath.Join(project, ".mcp.json"), strings.Repeat(" ", MaxFileSize+1))
		}, StatusTooLarge},
		{"exactly the limit", func(t *testing.T, project string) string {
			t.Helper()
			return put(t, filepath.Join(project, ".mcp.json"), strings.Repeat(" ", MaxFileSize))
		}, StatusFound},
		{"invalid", func(t *testing.T, project string) string {
			t.Helper()
			return put(t, filepath.Join(project, ".mcp.json"), `{"token": "s3cretvalue" oops}`)
		}, StatusInvalid},
		{"file where a directory is expected", func(t *testing.T, project string) string {
			t.Helper()
			put(t, filepath.Join(project, ".claude"), "not a directory")
			return filepath.Join(project, ".claude", "settings.json")
		}, StatusMissing},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			cwd := mkdir(t, t.TempDir())
			path := tc.setup(t, cwd)
			l := findLayer(t, Discover(testEnv(home, cwd), []string{"claude"}), path)
			if l.Status != tc.status {
				t.Fatalf("status = %q, want %q", l.Status, tc.status)
			}
			if tc.status != StatusInvalid {
				return
			}
			if l.Err == "" || strings.Contains(l.Err, "s3cretvalue") || strings.Contains(l.Err, "\n") {
				t.Errorf("cause %q must be set, one line and free of file content", l.Err)
			}
		})
	}
}

func TestDiscoverClaudeLocalScope(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	root := t.TempDir()
	mkdir(t, filepath.Join(root, ".git"))
	cwd := mkdir(t, filepath.Join(root, "pkg"))
	doc := map[string]any{
		"mcpServers": map[string]any{"usr": map[string]any{"command": "u"}},
		"projects": map[string]any{
			cwd:  map[string]any{"mcpServers": map[string]any{"here": map[string]any{"command": "h"}}},
			root: map[string]any{"mcpServers": map[string]any{"top": map[string]any{"url": "https://example.com/mcp"}}},
		},
	}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	cfg := put(t, filepath.Join(home, ".claude.json"), string(data))

	ls := Discover(testEnv(home, cwd), []string{"claude"})
	user := findLayer(t, ls, cfg)
	atCwd := findLayer(t, ls, cfg, "projects", cwd)
	atRoot := findLayer(t, ls, cfg, "projects", root)
	if user.Rank != 10 || atCwd.Rank != 30 || atRoot.Rank != 29 {
		t.Errorf("ranks user %d, cwd %d, root %d; want 10, 30, 29", user.Rank, atCwd.Rank, atRoot.Rank)
	}
	for _, c := range []struct {
		l    Layer
		name string
		path []string
	}{
		{user, "usr", []string{"mcpServers", "usr"}},
		{atCwd, "here", []string{"projects", cwd, "mcpServers", "here"}},
		{atRoot, "top", []string{"projects", root, "mcpServers", "top"}},
	} {
		if len(c.l.Servers) != 1 || c.l.Servers[0].Name != c.name {
			t.Errorf("layer under %v servers = %+v, want %q", c.l.Under, c.l.Servers, c.name)
			continue
		}
		if diff := cmp.Diff(c.path, c.l.Servers[0].KeyPath); diff != "" {
			t.Errorf("%s KeyPath (-want +got):\n%s", c.name, diff)
		}
	}

	// At the root the two project directories coincide: one local layer.
	ls = Discover(testEnv(home, root), []string{"claude"})
	n := 0
	for _, l := range ls {
		if l.Path == cfg && l.Under != nil {
			n++
			if l.Rank != 30 {
				t.Errorf("local layer rank %d, want 30", l.Rank)
			}
		}
	}
	if n != 1 {
		t.Errorf("%d local layers at the root, want 1", n)
	}
}

func TestDiscoverManagedProvenance(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	cwd := mkdir(t, t.TempDir())
	settings := put(t, filepath.Join(home, ".claude", "settings.json"), `{"model":"m","permissions":{"allow":[]},"theme":"t"}`)
	cfg := put(t, filepath.Join(home, ".claude.json"), `{"mcpServers":{"ours":{"command":"a","env":{"K":"v"}},"theirs":{"command":"b"}}}`)
	project := put(t, filepath.Join(cwd, ".mcp.json"), `{"mcpServers":{"p":{"command":"c"}}}`)

	calls := map[string]string{}
	env := testEnv(home, cwd)
	env.Managed = func(path, base string) [][]string {
		calls[path] = base
		switch path {
		case settings:
			return [][]string{{"model"}, {"permissions", "allow"}, {"gone"}}
		case cfg:
			return [][]string{{"mcpServers", "ours", "env", "K"}}
		}
		return nil
	}
	ls := Discover(env, []string{"claude"})

	s := findLayer(t, ls, settings)
	if diff := cmp.Diff([]string{"model", "permissions", "theme"}, s.Keys); diff != "" {
		t.Errorf("Keys (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"model", "permissions"}, s.ManagedKeys); diff != "" {
		t.Errorf("ManagedKeys (-want +got):\n%s", diff)
	}
	u := findLayer(t, ls, cfg)
	if got := []bool{u.Servers[0].Managed, u.Servers[1].Managed}; !slices.Equal(got, []bool{true, false}) {
		t.Errorf("server Managed = %v for %q, %q; want true, false", got, u.Servers[0].Name, u.Servers[1].Name)
	}
	if calls[project] != cwd {
		t.Errorf("Managed base for the project file = %q, want %q", calls[project], cwd)
	}
	if calls[settings] != filepath.Dir(settings) {
		t.Errorf("Managed base for a user file = %q, want its directory", calls[settings])
	}
}
