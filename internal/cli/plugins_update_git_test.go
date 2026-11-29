package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/giocaizzi/agents/internal/pluginmgmt"
)

const piPluginConfig = `
[plugins]
registry = "acme/harness"

[plugins.enabled]
dev-tools = ["antigravity", "pi"]
`

func hermeticGit(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "octocat")
	t.Setenv("GIT_AUTHOR_EMAIL", "octocat@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "octocat")
	t.Setenv("GIT_COMMITTER_EMAIL", "octocat@example.com")
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func commitPluginVersion(t *testing.T, repo, version string) {
	t.Helper()
	writePluginVersion(t, repo, "dev-tools", version)
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "commit", "-q", "-m", "release "+version)
}

// gitRegistryBehind clones an origin holding dev-tools 1.0.0 into the
// checkout, then publishes 1.1.0 to the origin, so the checkout is one commit
// behind its remote.
func (e pluginEnv) gitRegistryBehind(t *testing.T) {
	t.Helper()
	hermeticGit(t)
	origin := filepath.Join(e.root, "origin.git")
	seed := filepath.Join(e.root, "seed")
	runGit(t, e.root, "init", "-q", "--bare", "-b", "main", origin)
	runGit(t, e.root, "init", "-q", "-b", "main", seed)
	runGit(t, seed, "remote", "add", "origin", origin)
	commitPluginVersion(t, seed, "1.0.0")
	runGit(t, seed, "push", "-q", "origin", "HEAD:main")
	mkdir(t, filepath.Dir(e.checkout))
	runGit(t, e.root, "clone", "-q", origin, e.checkout)
	commitPluginVersion(t, seed, "1.1.0")
	runGit(t, seed, "push", "-q", "origin", "HEAD:main")
}

// piUpdateRun runs plugins update for antigravity and pi with git run for
// real and agy played by installAgy.
func (e pluginEnv) piUpdateRun(t *testing.T, f *fakeRunner, extra ...string) (code int, out string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	d := e.deps(&stdout, &stderr)
	d.LookPath = func(bin string) (string, error) { return "/bin/" + bin, nil }
	args := append([]string{"-file", e.cfg, "-harnesses", "antigravity,pi"}, extra...)
	code = d.pluginsUpdate(t.Context(), args, f.run, func() time.Time { return clock })
	return code, stdout.String() + stderr.String()
}

// TestPluginsUpdateAdvancesCheckoutInsidePullWindow is the regression for an
// update that skipped the pull because of a recent stamp, planned the newer
// remote version, reinstalled the old checkout and still reported success.
func TestPluginsUpdateAdvancesCheckoutInsidePullWindow(t *testing.T) { //nolint:paralleltest // t.Setenv forbids parallel
	tests := []struct {
		name     string
		local    func(t *testing.T, checkout string) // local state of the checkout
		dryRun   bool
		wantCode int
		want     []string
		wantTree string // dev-tools version in the checkout afterwards
		wantAgy  string // installed Antigravity version afterwards
	}{
		{
			name:     "clean checkout fast-forwards and both harnesses verify",
			wantTree: "1.1.0", wantAgy: "1.1.0",
			want: []string{
				"pulled less than 24h ago, skipped",
				"registry checkout fast-forwarded to",
				"antigravity: dev-tools 1.0.0 → 1.1.0",
				"pi: dev-tools 1.0.0 → 1.1.0 (through the registry checkout)",
				"updated 2 harness(es)",
			},
		},
		{
			name: "dry run only says it would fast-forward", dryRun: true,
			wantTree: "1.0.0", wantAgy: "1.0.0",
			want: []string{"would fast-forward the registry checkout to", "would update 2 harness(es)"},
		},
		{
			name: "diverged checkout is not overwritten",
			local: func(t *testing.T, checkout string) {
				t.Helper()
				commitPluginVersion(t, checkout, "1.0.1-local")
			},
			wantCode: exitFindings, wantTree: "1.0.1-local", wantAgy: "1.0.0",
			want: []string{"cannot fast-forward to the fetched upstream"},
		},
		{
			name: "dirty checkout is not overwritten",
			local: func(t *testing.T, checkout string) {
				t.Helper()
				writePluginVersion(t, checkout, "dev-tools", "1.0.0-dirty")
			},
			wantCode: exitFindings, wantTree: "1.0.0-dirty", wantAgy: "1.0.0",
			want: []string{"cannot fast-forward to the fetched upstream"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newPluginEnv(t, piPluginConfig)
			e.gitRegistryBehind(t)
			if tt.local != nil {
				tt.local(t, e.checkout)
			}
			e.setStamp(t, time.Hour)
			writeFile(t, filepath.Join(e.home, ".pi", "agent", "settings.json"), `{"packages": [`+strconv.Quote(e.checkout)+`]}`)
			writeFile(t, filepath.Join(e.home, ".gemini", "config", "plugins", "dev-tools", "plugin.json"), `{"version": "1.0.0"}`)

			f := &fakeRunner{real: "git", onRun: func(name string, args []string) { installAgy(t, e.home, name, args) }}
			var extra []string
			if tt.dryRun {
				extra = append(extra, "-n")
			}
			code, out := e.piUpdateRun(t, f, extra...)
			if code != tt.wantCode {
				t.Fatalf("code = %d, want %d, output:\n%s", code, tt.wantCode, out)
			}
			wantOutput(t, out, tt.want...)
			if slices.ContainsFunc(f.calls, func(c string) bool { return strings.Contains(c, " pull --ff-only") }) {
				t.Errorf("pulled inside the window: %v", f.calls)
			}
			wantVersion(t, "checkout", filepath.Join(e.checkout, "plugins", "dev-tools"), tt.wantTree)
			wantVersion(t, "antigravity", filepath.Join(e.home, ".gemini", "config", "plugins", "dev-tools"), tt.wantAgy)
			if tt.wantCode != 0 && slices.ContainsFunc(f.calls, func(c string) bool { return strings.HasPrefix(c, "agy ") }) {
				t.Errorf("native commands ran after a failed fast-forward: %v", f.calls)
			}
		})
	}
}

func wantOutput(t *testing.T, out string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("output missing %q:\n%s", w, out)
		}
	}
}

func wantVersion(t *testing.T, what, dir, want string) {
	t.Helper()
	if got := pluginmgmt.ReadPluginVersion(dir); got != want {
		t.Errorf("%s dev-tools = %q, want %q", what, got, want)
	}
}

// TestPluginsUpdateExitZeroWithoutInstallFails is the regression for a native
// CLI that exits 0 without installing the planned version.
func TestPluginsUpdateExitZeroWithoutInstallFails(t *testing.T) {
	t.Parallel()
	e := newPluginEnv(t, pluginConfig)
	writePluginVersion(t, e.checkout, "dev-tools", "1.1.0")
	writePluginVersion(t, e.checkout, "foundations", "1.0.0")
	mkdir(t, filepath.Join(e.home, ".claude", "plugins", "cache", "acme-harness", "dev-tools", "1.0.0"))

	code, out := e.updateRun(t, &fakeRunner{}, "-harness", "claude")
	if code != exitFindings {
		t.Fatalf("code = %d, output:\n%s", code, out)
	}
	for _, w := range []string{"claude: not at the planned version after the update: dev-tools is still 1.0.0, want 1.1.0", "1 harness(es) failed to update"} {
		if !strings.Contains(out, w) {
			t.Errorf("output missing %q:\n%s", w, out)
		}
	}
	if strings.Contains(out, "claude: dev-tools 1.0.0 → 1.1.0") {
		t.Errorf("unverified transition reported:\n%s", out)
	}
}

// TestPluginsUpdateLeavesSupersededCaches is the regression for update pruning
// a version a session started before it still loads: neither the update that
// replaces a version nor a later no-op update deletes any plugin cache.
func TestPluginsUpdateLeavesSupersededCaches(t *testing.T) {
	t.Parallel()
	e := newPluginEnv(t, pluginConfig)
	writePluginVersion(t, e.checkout, "dev-tools", "1.1.0")
	writePluginVersion(t, e.checkout, "foundations", "1.0.0")
	claudeCache := filepath.Join(e.home, ".claude", "plugins", "cache", "acme-harness", "dev-tools")
	ompCache := filepath.Join(e.home, ".omp", "plugins", "cache", "plugins")
	mkdir(t, filepath.Join(claudeCache, "1.0.0"))
	for _, v := range []string{"1.0.0", "1.1.0"} {
		mkdir(t, filepath.Join(ompCache, "acme-harness___dev-tools___"+v))
	}
	f := &fakeRunner{onRun: func(name string, args []string) {
		if name == harnessClaude && args[1] == verbUpdate {
			mkdir(t, filepath.Join(claudeCache, "1.1.0"))
		}
	}}
	for i, want := range []string{"updated 1 harness(es)", "nothing to update"} {
		code, out := e.updateRun(t, f, "-harness", "claude")
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("run %d: code = %d, output missing %q:\n%s", i+1, code, want, out)
		}
	}
	for _, dir := range []string{
		filepath.Join(claudeCache, "1.0.0"),
		filepath.Join(ompCache, "acme-harness___dev-tools___1.0.0"),
	} {
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("superseded cache removed by update: %v", err)
		}
	}
}
