package cli_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// An expanded ${VAR} value shorter than MinSubstringSecret prints redacted
// outside the env and headers positions too: in args, inside a URL and in
// harness settings, for every harness, in apply -n and render -full (text
// and -json), as docs/config.md promises.
func TestShortExpandedSecretsRedacted(t *testing.T) {
	t.Parallel()
	const short = "Qz7k9"
	cfg := func(h string) string {
		return "schema_version = 1\nharnesses = [\"" + h + "\"]\n" +
			"[harness." + h + ".settings]\nmy_token = \"${SHORT}\"\n" +
			"[mcp.servers.local]\ncommand = \"srv\"\nargs = [\"--key\", \"${SHORT}\"]\nenv = { T = \"${SHORT}\" }\n" +
			"[mcp.servers.remote]\nurl = \"https://h.example.com/mcp?k=${SHORT}\"\n"
	}
	for _, h := range []string{"claude", "copilot", "vscode", "codex", "opencode", "pi", "omp", "antigravity"} {
		t.Run(h, func(t *testing.T) {
			t.Parallel()
			e := newStdEnv(t, "")
			env := map[string]string{"HOME": e.home, "SHORT": short}
			e.deps.Getenv = func(k string) string { return env[k] }
			p := e.writeConfig(t, cfg(h))
			for _, args := range [][]string{{"apply", "-n"}, {"apply", "-n", "-json"}, {"render", "-full"}, {"render", "-full", "-json"}} {
				if code := e.run(append(args, "-file", p)...); code != 0 {
					t.Fatalf("%v exit = %d, stderr = %s", args, code, e.errOut)
				}
				assertNoLiterals(t, strings.Join(args, " "), e.out.String(), short)
			}
		})
	}
}

// The first apply over opencode's legacy layout (servers straight under mcp)
// deletes those entries; their old env, headers and args values print
// redacted on the - lines, whatever their length.
func TestOpenCodeLegacyLayoutSecretsRedacted(t *testing.T) {
	t.Parallel()
	t.Run("legacy mcp.<name> entries", func(t *testing.T) {
		t.Parallel()
		e := newStdEnv(t, "")
		dir := filepath.Join(e.home, ".config", "opencode")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		live := `{
  "mcp": {
    "local": {"type": "local", "command": ["srv", "--k", "` + longTok + `"], "environment": {"T": "` + longTok + `", "S": "` + shortTok + `"}},
    "remote": {"type": "remote", "url": "https://h.example.com/` + longTok + `", "headers": {"A": "` + shortTok + `"}}
  }
}
`
		if err := os.WriteFile(filepath.Join(dir, "opencode.jsonc"), []byte(live), 0o600); err != nil {
			t.Fatal(err)
		}
		p := e.writeConfig(t, "schema_version = 1\nharnesses = [\"opencode\"]\n"+
			"[mcp.servers.local]\ncommand = \"srv\"\nargs = [\"--k\", \""+longTok+"\"]\nenv = { T = \""+longTok+"\", S = \""+shortTok+"\" }\n"+
			"[mcp.servers.remote]\nurl = \"https://h.example.com/"+longTok+"\"\nheaders = { A = \""+shortTok+"\" }\n")
		for _, args := range [][]string{{"apply", "-n"}, {"apply", "-n", "-json"}} {
			if code := e.run(append(args, "-file", p)...); code != 0 {
				t.Fatalf("%v exit = %d, stderr = %s", args, code, e.errOut)
			}
			assertNoLiterals(t, strings.Join(args, " "), e.out.String(), longTok, shortTok)
		}
	})
}

// A literal written at an MCP secret position through harness.<h>.settings
// is masked by position in apply -n and in render -full, even when the target
// carries no secret from mcp.servers.
func TestRenderPassthroughSecretPositionRedacted(t *testing.T) {
	t.Parallel()
	const tok = "passthru-S3CRET"
	cases := map[string]string{
		"codex":    "[harness.codex.settings.mcp_servers.x]\ncommand = \"c\"\n[harness.codex.settings.mcp_servers.x.env]\nPIN = \"" + tok + "\"\n",
		"opencode": "[harness.opencode.settings.mcp.servers.x]\ncommand = [\"c\"]\n[harness.opencode.settings.mcp.servers.x.environment]\nPIN = \"" + tok + "\"\n",
		"pi":       "[harness.pi.settings.mcpServers.x]\ncommand = \"c\"\n[harness.pi.settings.mcpServers.x.env]\nPIN = \"" + tok + "\"\n",
	}
	for h, extra := range cases {
		t.Run(h, func(t *testing.T) {
			t.Parallel()
			e := newStdEnv(t, "")
			p := e.writeConfig(t, "schema_version = 1\nharnesses = [\""+h+"\"]\n"+extra)
			for _, args := range [][]string{{"apply", "-n"}, {"render", "-full"}, {"render", "-full", "-json"}} {
				if code := e.run(append(args, "-file", p)...); code != 0 {
					t.Fatalf("%v exit = %d, stderr = %s", args, code, e.errOut)
				}
				assertNoLiterals(t, strings.Join(args, " "), e.out.String(), tok)
			}
		})
	}
}

// A literal at an MCP secret position that comes through harness.<h>.settings
// is a secret of the target: apply tightens a wider live file to 0600.
func TestPassthroughSecretPositionTightensMode(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("file modes are not enforced on Windows")
	}
	e := newStdEnv(t, "")
	dir := filepath.Join(e.home, ".codex")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	live := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(live, []byte("model = \"m\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(live, 0o644); err != nil {
		t.Fatal(err)
	}
	p := e.writeConfig(t, "schema_version = 1\nharnesses = [\"codex\"]\n"+
		"[harness.codex.settings.mcp_servers.x]\ncommand = \"c\"\n[harness.codex.settings.mcp_servers.x.env]\nPIN = \"passthru-S3CRET\"\n")
	if code := e.run("apply", "-file", p); code != 0 {
		t.Fatalf("apply exit = %d, stderr = %s", code, e.errOut)
	}
	info, err := os.Stat(live)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("config.toml holds a secret through settings but its mode is %o, want 600", got)
	}
}
