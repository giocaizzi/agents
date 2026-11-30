package layers

import (
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/giocaizzi/agents/internal/apply"
)

// The cause of an invalid layer holds no value of the file and names the
// format (and the line when the parser gives one).
func TestInvalidCauseHoldsNoValue(t *testing.T) {
	t.Parallel()
	const secret = "sk-secret-value-0001"
	for _, tc := range []struct {
		name, harness, rel, content, format string
	}{
		{"yaml", "omp", ".omp/config.yml", "apiKey: !!bool " + secret + "\n", "YAML"},
		{"json", "claude", ".mcp.json", `{"apiKey": "` + secret + `" "x": 1}`, "JSON"},
		{"toml", "codex", ".codex/config.toml", "apiKey = \"" + secret + "\" junk\n", "TOML"},
		{"jsonc", "opencode", "opencode.json", `{"apiKey": "` + secret + `" // c` + "\n" + `"x": 1}`, "JSONC"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			cwd := mkdir(t, t.TempDir())
			path := put(t, filepath.Join(cwd, filepath.FromSlash(tc.rel)), tc.content)
			l := findLayer(t, Discover(testEnv(home, cwd), []string{tc.harness}), path)
			if l.Status != StatusInvalid {
				t.Fatalf("status = %q, want %q", l.Status, StatusInvalid)
			}
			if strings.Contains(l.Err, secret) {
				t.Errorf("cause %q holds a value of the file", l.Err)
			}
			if !strings.HasPrefix(l.Err, "does not parse as "+tc.format) {
				t.Errorf("cause = %q, want a fixed %s message", l.Err, tc.format)
			}
		})
	}
}

func TestParseCauseLine(t *testing.T) {
	t.Parallel()
	got := parseCause(apply.YAML, parserError("yaml: line 7: found `sk-x`"))
	if strings.Contains(got, "sk-x") || !strings.HasSuffix(got, "(line 7)") {
		t.Errorf("parseCause = %q, want only the class and line 7", got)
	}
}

type parserError string

func (e parserError) Error() string { return string(e) }

const localSettings = ".claude/settings.local.json"

// localLayers are the layers of Claude Code's local settings file.
func localLayers(ls []Layer) []Layer {
	return slices.DeleteFunc(slices.Clone(ls), func(l Layer) bool {
		return l.Scope != Local || !strings.HasSuffix(filepath.ToSlash(l.Path), localSettings)
	})
}

func layerPaths(ls []Layer) []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = l.Path
	}
	return out
}

// Claude Code reads .claude/settings.local.json at the repository root, except
// in a worktree (the main checkout's root) and, among others, on Windows or
// when the repository root is the home directory (the working directory).
// https://code.claude.com/docs/en/settings, "Keep personal settings out of a
// repository".
func TestClaudeLocalSettingsWorktree(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	base := t.TempDir()
	main := mkdir(t, filepath.Join(base, "main"))
	gitdir := mkdir(t, filepath.Join(main, ".git", "worktrees", "wt"))
	put(t, filepath.Join(gitdir, "commondir"), "../..\n")
	root := put(t, filepath.Join(main, filepath.FromSlash(localSettings)), `{"model":"opus","a":1}`)
	wt := mkdir(t, filepath.Join(base, "wt"))
	put(t, filepath.Join(wt, ".git"), "gitdir: "+gitdir+"\n")
	legacy := put(t, filepath.Join(wt, filepath.FromSlash(localSettings)), `{"model":"haiku","b":1}`)
	all := Discover(testEnv(home, wt), []string{"claude"})
	if diff := cmp.Diff([]string{legacy, root}, layerPaths(localLayers(all))); diff != "" {
		t.Fatalf("local settings layers, low to high (-want +got):\n%s", diff)
	}
	for _, o := range EffectiveKeys(all) {
		if o.Name == "model" && all[o.Layer].Path != root {
			t.Errorf("model resolves to %s, want the root file", all[o.Layer].Path)
		}
	}
}

func TestClaudeLocalSettingsWorktreeRelativeGitdir(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	base := t.TempDir()
	main := mkdir(t, filepath.Join(base, "main"))
	mkdir(t, filepath.Join(main, ".git", "worktrees", "wt"))
	put(t, filepath.Join(main, ".git", "worktrees", "wt", "commondir"), "../..")
	want := put(t, filepath.Join(main, filepath.FromSlash(localSettings)), `{}`)
	wt := mkdir(t, filepath.Join(base, "wt"))
	put(t, filepath.Join(wt, ".git"), "gitdir: ../main/.git/worktrees/wt\n")
	got := layerPaths(localLayers(Discover(testEnv(home, wt), []string{"claude"})))
	if !slices.Contains(got, want) {
		t.Errorf("layers %v lack the main checkout file %s", got, want)
	}
}

func TestClaudeLocalSettingsBrokenWorktree(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	wt := mkdir(t, t.TempDir())
	put(t, filepath.Join(wt, ".git"), "gitdir: "+filepath.Join(wt, "missing")+"\n")
	want := filepath.Join(wt, filepath.FromSlash(localSettings))
	ls := localLayers(Discover(testEnv(home, wt), []string{"claude"}))
	if len(ls) != 1 || ls[0].Path != want || ls[0].Rank != 30 {
		t.Errorf("layers = %v, want the project root file at rank 30", briefs(ls))
	}
}

func TestClaudeLocalSettingsRootAboveWorkingDirectory(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	root := t.TempDir()
	mkdir(t, filepath.Join(root, ".git"))
	cwd := mkdir(t, filepath.Join(root, "sub"))
	got := layerPaths(localLayers(Discover(testEnv(home, cwd), []string{"claude"})))
	want := []string{filepath.Join(cwd, filepath.FromSlash(localSettings)), filepath.Join(root, filepath.FromSlash(localSettings))}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("local settings layers, low to high (-want +got):\n%s", diff)
	}
}

// The three cases where Claude Code reads the working directory instead.
func TestClaudeLocalSettingsWorkingDirectoryOnly(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		goos     string
		rootHome bool
		noGit    bool
	}{
		{"windows", "windows", false, false},
		{"repository root at home", "linux", true, false},
		{"no git root", "linux", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			if !tc.noGit {
				mkdir(t, filepath.Join(root, ".git"))
			}
			cwd := mkdir(t, filepath.Join(root, "sub"))
			home := t.TempDir()
			if tc.rootHome {
				home = root
			}
			env := testEnv(home, cwd)
			env.GOOS = tc.goos
			got := layerPaths(localLayers(Discover(env, []string{"claude"})))
			want := []string{filepath.Join(cwd, filepath.FromSlash(localSettings))}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("local settings layers (-want +got):\n%s", diff)
			}
		})
	}
}

// exclusiveLayers discovers Claude Code with user, project and (optionally)
// managed servers.
func exclusiveLayers(t *testing.T, withManaged bool) []Layer {
	t.Helper()
	home := t.TempDir()
	cwd := mkdir(t, t.TempDir())
	sys := mkdir(t, t.TempDir())
	put(t, filepath.Join(home, ".claude.json"), `{"mcpServers":{"user-only":{"command":"u"},"both":{"command":"u"}}}`)
	put(t, filepath.Join(cwd, ".mcp.json"), `{"mcpServers":{"proj-only":{"command":"p"},"both":{"command":"p"}}}`)
	if withManaged {
		put(t, filepath.Join(sys, "managed-mcp.json"), `{"mcpServers":{"both":{"command":"m"},"managed-only":{"command":"m"}}}`)
	}
	env := testEnv(home, cwd)
	env.SystemDirs = map[string]string{"claude": sys}
	return Discover(env, []string{"claude"})
}

// managed-mcp.json takes exclusive control of Claude Code's servers.
func TestClaudeManagedMCPIsExclusive(t *testing.T) {
	t.Parallel()
	ls := exclusiveLayers(t, true)
	for _, l := range ls {
		ignored := l.Status == StatusFound && l.Scope != Managed && !l.Settings
		if got := l.IgnoredServers != ""; got != ignored {
			t.Errorf("%s (%s): ignored = %v, want %v", l.Path, l.Scope, got, ignored)
		}
		if ignored && l.IgnoredServers != "managed-mcp.json takes exclusive control" {
			t.Errorf("reason = %q", l.IgnoredServers)
		}
	}
	got := map[string]Origin{}
	for _, o := range EffectiveServers(ls) {
		got[o.Name] = o
	}
	if o := got["user-only"]; o.Layer != -1 || len(o.Also) != 1 {
		t.Errorf("user-only = %+v, want Layer -1 and one ignored layer", o)
	}
	if o := got["proj-only"]; o.Layer != -1 {
		t.Errorf("proj-only = %+v, want Layer -1", o)
	}
	if o := got["managed-only"]; o.Layer < 0 || ls[o.Layer].Scope != Managed {
		t.Errorf("managed-only = %+v, want the managed layer", o)
	}
	if o := got["both"]; o.Layer < 0 || ls[o.Layer].Scope != Managed || len(o.Also) != 2 {
		t.Errorf("both = %+v, want the managed layer shadowing two ignored layers", o)
	}
}

func TestClaudeWithoutManagedMCPIsUnchanged(t *testing.T) {
	t.Parallel()
	ls := exclusiveLayers(t, false)
	for _, l := range ls {
		if l.IgnoredServers != "" {
			t.Errorf("%s ignored without managed-mcp.json: %q", l.Path, l.IgnoredServers)
		}
	}
	for _, o := range EffectiveServers(ls) {
		if o.Layer < 0 {
			t.Errorf("%s has no winner", o.Name)
		}
	}
}

// Codex ignores some keys in a project config.
func TestCodexProjectIgnoredKeys(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	cwd := mkdir(t, t.TempDir())
	put(t, filepath.Join(home, ".codex", "config.toml"), "model_provider = \"user\"\nmodel = \"u\"\n")
	proj := put(t, filepath.Join(cwd, ".codex", "config.toml"), "model_provider = \"proj\"\nmodel = \"p\"\nprofile = \"x\"\nnotify = [\"a\"]\n")
	ls := Discover(testEnv(home, cwd), []string{"codex"})
	if diff := cmp.Diff([]string{"model_provider", "notify", "profile"}, findLayer(t, ls, proj).IgnoredKeys); diff != "" {
		t.Errorf("IgnoredKeys (-want +got):\n%s", diff)
	}
	got := map[string]Origin{}
	for _, o := range EffectiveKeys(ls) {
		got[o.Name] = o
	}
	if o := got["model"]; ls[o.Layer].Path != proj {
		t.Errorf("model resolves to %s, want the project file", ls[o.Layer].Path)
	}
	if o := got["model_provider"]; ls[o.Layer].Scope != User || len(o.Also) != 1 {
		t.Errorf("model_provider = %+v, want the user layer with the project one ignored", o)
	}
	if o := got["notify"]; o.Layer != -1 || len(o.Also) != 1 {
		t.Errorf("notify = %+v, want Layer -1", o)
	}
}

// Codex's /etc/codex/config.toml is the system scope, the lowest layer;
// opencode's system files stay managed.
func TestSystemScope(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	cwd := mkdir(t, t.TempDir())
	sys := mkdir(t, t.TempDir())
	path := put(t, filepath.Join(sys, "config.toml"), "model = \"s\"\n")
	env := testEnv(home, cwd)
	env.SystemDirs = map[string]string{"codex": sys, "opencode": sys}
	put(t, filepath.Join(sys, "opencode.json"), `{}`)
	ls := Discover(env, []string{"codex", "opencode"})
	if l := findLayer(t, ls, path); l.Scope != SystemScope || l.Status != StatusFound {
		t.Errorf("codex system layer = %s %s, want %s found", l.Scope, l.Status, SystemScope)
	}
	if l := findLayer(t, ls, filepath.Join(sys, "opencode.json")); l.Scope != Managed {
		t.Errorf("opencode system layer scope = %s, want %s", l.Scope, Managed)
	}
	for _, l := range ls {
		if l.Harness == "codex" && l.Scope != SystemScope && l.Rank <= findLayer(t, ls, path).Rank {
			t.Errorf("%s ranks %d, not above the system layer", l.Path, l.Rank)
		}
	}
}

// A file that grows past the cap after its size was checked is too large.
func TestReadCappedStopsAtTheCap(t *testing.T) {
	t.Parallel()
	data, tooLarge, err := readCapped(zeros{})
	if err != nil || !tooLarge || len(data) != MaxFileSize+1 {
		t.Errorf("readCapped = %d bytes, tooLarge %v, err %v", len(data), tooLarge, err)
	}
	_, tooLarge, _ = readCapped(strings.NewReader("{}"))
	if tooLarge {
		t.Error("a small file is not too large")
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

var _ io.Reader = zeros{}
