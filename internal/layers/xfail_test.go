package layers

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// xfail records a known bug: failed is true while the bug is present. The test
// is skipped as an expected failure then, and fails once the bug is fixed so
// the marker is removed with the fix.
func xfail(t *testing.T, reason string, failed bool) {
	t.Helper()
	if !failed {
		t.Fatalf("xpass: %s: the bug is fixed, drop the xfail", reason)
	}
	t.Skip("xfail: " + reason)
}

// The cause of an invalid layer must hold no value of the file (the contract
// TestDiscoverStatuses checks for JSON). A YAML scalar with an explicit tag it
// cannot satisfy makes go-yaml quote the whole value in its error.
func TestXFailInvalidYAMLCauseHoldsNoValue(t *testing.T) {
	t.Parallel()
	const secret = "sk-yaml-tag-secret-0001"
	home := t.TempDir()
	cwd := mkdir(t, t.TempDir())
	path := put(t, filepath.Join(cwd, ".omp", "config.yml"), "apiKey: !!bool "+secret+"\n")
	l := findLayer(t, Discover(testEnv(home, cwd), []string{"omp"}), path)
	if l.Status != StatusInvalid {
		t.Fatalf("status = %q, want %q", l.Status, StatusInvalid)
	}
	xfail(t, "an invalid YAML layer's cause quotes the settings value: "+l.Err, strings.Contains(l.Err, secret))
}

// Claude Code reads .claude/settings.local.json at the repository root, except
// in a worktree (the main checkout's root) and, among others, on Windows or
// when the repository root is the home directory (the working directory).
// https://code.claude.com/docs/en/settings, "Keep personal settings out of a
// repository".
func TestXFailClaudeLocalSettingsPlacement(t *testing.T) {
	t.Parallel()
	const local = ".claude/settings.local.json"
	localLayers := func(ls []Layer) []Layer {
		return slices.DeleteFunc(slices.Clone(ls), func(l Layer) bool {
			return l.Scope != Local || !strings.HasSuffix(filepath.ToSlash(l.Path), local)
		})
	}
	// winner is the local settings layer of the highest rank.
	winner := func(ls []Layer) Layer {
		var w Layer
		for _, l := range ls {
			if l.Scope == Local && strings.HasSuffix(filepath.ToSlash(l.Path), local) && l.Rank >= w.Rank {
				w = l
			}
		}
		return w
	}
	t.Run("worktree reads the main checkout root", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		base := t.TempDir()
		main := mkdir(t, filepath.Join(base, "main"))
		gitdir := mkdir(t, filepath.Join(main, ".git", "worktrees", "wt"))
		put(t, filepath.Join(gitdir, "commondir"), "../..\n")
		want := put(t, filepath.Join(main, filepath.FromSlash(local)), `{"model":"opus"}`)
		wt := mkdir(t, filepath.Join(base, "wt"))
		put(t, filepath.Join(wt, ".git"), "gitdir: "+gitdir+"\n")
		ls := localLayers(Discover(testEnv(home, wt), []string{"claude"}))
		xfail(t, "the local settings layer of a worktree is not the main checkout's file", !slices.ContainsFunc(ls, func(l Layer) bool { return l.Path == want }))
	})
	for _, tc := range []struct {
		name     string
		goos     string
		rootHome bool
	}{
		{"windows keeps the working directory", "windows", false},
		{"repository root at home keeps the working directory", "linux", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			mkdir(t, filepath.Join(root, ".git"))
			cwd := mkdir(t, filepath.Join(root, "sub"))
			home := t.TempDir()
			if tc.rootHome {
				home = root
			}
			env := testEnv(home, cwd)
			env.GOOS = tc.goos
			want := filepath.Join(cwd, filepath.FromSlash(local))
			w := winner(Discover(env, []string{"claude"}))
			xfail(t, "the winning local settings layer is "+w.Path+", not the working directory's", w.Path != want)
		})
	}
}
