package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An expanded ${VAR} value shorter than MinSubstringSecret prints in clear
// outside the env and headers positions: in args, inside a URL and in
// harness settings, for every harness, in apply -n and render -full (text
// and -json). docs/config.md promises every expanded secret prints redacted.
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
		t.Run("xfail: "+h, func(t *testing.T) {
			t.Parallel()
			t.Skip("xfail: a short ${VAR} value is masked only at env/headers positions (apply.replacerOf drops expanded values under MinSubstringSecret)")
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
// deletes those entries; their old env, headers and args values print in
// clear on the - lines, whatever their length, because neither the secret
// positions nor the args/URL rule know the mcp.<name> table.
func TestOpenCodeLegacyLayoutSecretsRedacted(t *testing.T) {
	t.Parallel()
	t.Run("xfail: legacy mcp.<name> entries", func(t *testing.T) {
		t.Parallel()
		t.Skip("xfail: SecretPath and substringPath do not cover opencode's legacy mcp.<name> table, and the moved values count as kept, not retired")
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
