package layers

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/giocaizzi/agents/internal/apply"
	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/harness"
)

// userPaths is every path of a User spec of h resolved under home (linux).
func userPaths(h, home string) []string {
	env := testEnv(home, home)
	var out []string
	for _, s := range specs {
		if s.Harness != h || s.Scope != User {
			continue
		}
		switch s.Base { //nolint:exhaustive // only the user-level bases occur on User specs
		case Home:
			out = append(out, filepath.Join(env.Home, filepath.FromSlash(s.Path)))
		case VSCodeUser:
			out = append(out, filepath.Join(vscodeUserDir(env), filepath.FromSlash(s.Path)))
		}
	}
	return out
}

// The user layers of the table must be the files agents writes: every native
// file a renderer targets is some User spec of its harness, so the table
// cannot drift from the renderers. Language-server files and workspace files
// are not harness config layers and are listed as exceptions.
func TestUserSpecsMatchRenderedTargets(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the fixture uses Unix paths")
	}
	home := t.TempDir()
	fixture := filepath.Join("..", "harness", "testdata", "parity")
	copyTree(t, filepath.Join(fixture, "instructions"), filepath.Join(home, ".config", "agents", "instructions"))
	env := map[string]string{"HOME": home, "MCP_ACCOUNT": "acct", "MCP_CLIENT_ID": "client-123", "AGENTS_OTEL_ENDPOINT": "https://otel.example.com"}
	getenv := func(k string) string { return env[k] }
	r, err := config.Load(config.Options{
		Getenv: getenv, GOOS: "linux", Home: home,
		ConfigPath: filepath.Join(fixture, "config.toml"), Profile: "personal",
	})
	if err != nil {
		t.Fatalf("load fixture: %v", err)
	}
	r.Harnesses = config.All()
	plan, err := harness.Render(r, harness.Env{
		Home: home, Hostname: "host.example", Arch: "arm64", GOOS: "linux",
		Getenv: getenv, Dirs: r.Dirs,
		LookPath: func(name string) (string, error) { return "/usr/bin/" + name, nil },
	})
	if err != nil {
		t.Fatalf("render: %v", err)
	}

	workspaces := filepath.Join(home, "ops") // the fixture's MCP workspace
	exceptions := []string{
		filepath.Join(home, ".copilot", "lsp-config.json"), // copilot language servers
		filepath.Join(home, ".omp", "agent", "lsp.json"),   // omp language servers
	}
	claudePlugin := filepath.Join(r.Dirs.Data, "claude-plugins") + string(filepath.Separator) // claude language-server plugin
	checked := map[string]bool{}
	for _, tg := range plan.Targets {
		if tg.Format == apply.Text || !strings.HasPrefix(tg.Path, home+string(filepath.Separator)) {
			continue
		}
		if slices.Contains(exceptions, tg.Path) ||
			strings.HasPrefix(tg.Path, claudePlugin) || strings.HasPrefix(tg.Path, workspaces+string(filepath.Separator)) {
			continue
		}
		checked[tg.Owner] = true
		if !slices.Contains(userPaths(tg.Owner, home), tg.Path) {
			t.Errorf("%s renders %s, which is no User spec of the layer table (%v)", tg.Owner, tg.Path, userPaths(tg.Owner, home))
		}
	}
	if len(checked) == 0 {
		t.Fatal("no target was checked")
	}
	for _, h := range config.All() {
		if !checked[string(h)] {
			t.Logf("no checked target for %s", h)
		}
	}
}

func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(dst, e.Name()), string(data))
	}
}
