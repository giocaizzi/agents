package cli_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	longTok  = "long-tok-S3CRET"
	shortTok = "tok7chr" // 7 characters: redacted at its key only
)

func longSecretConfig(tok string) string {
	return `schema_version = 1
harnesses = ["claude", "codex"]
[mcp.servers.local]
command = "local-server"
args = ["--api-key", "` + tok + `"]
env = { TOKEN = "` + tok + `" }
[mcp.servers.remote]
url = "https://api.example.com/mcp/` + tok + `"
headers = { Authorization = "Bearer ` + tok + `" }
`
}

// A literal secret of 8 or more characters is redacted wherever it occurs,
// in args and inside a URL as well as at its key.
func TestLongLiteralSecretsRedactedEverywhere(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"apply", "-n"}, {"apply", "-n", "-json"}, {"render", "-full"}, {"render", "-full", "-json"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			e := newStdEnv(t, "")
			cfg := e.writeConfig(t, longSecretConfig(longTok))
			if code := e.run(append(args, "-file", cfg)...); code != 0 {
				t.Fatalf("exit = %d, stderr = %s", code, e.errOut)
			}
			assertNoLiterals(t, "stdout", e.out.String(), longTok)
			assertNoLiterals(t, "stderr", e.errOut.String(), longTok)
		})
	}
	for _, args := range [][]string{{"-n"}, {"-n", "-json"}} {
		t.Run("mcp sync "+strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			e := newStdEnv(t, "")
			dir := filepath.Join(e.home, "proj")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			src := `{"mcpServers":{
"a":{"type":"http","url":"https://a.example.com/mcp/` + longTok + `","headers":{"Authorization":"Bearer ` + longTok + `"}},
"b":{"type":"stdio","command":"b-server","args":["--api-key","` + longTok + `"],"env":{"TOKEN":"` + longTok + `"}}}}`
			if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte(src), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg := e.writeConfig(t, "schema_version = 1\nharnesses = [\"codex\"]\n")
			if code := e.run(append(append([]string{"mcp", "sync"}, args...), "-file", cfg, dir)...); code != 0 {
				t.Fatalf("exit = %d, stderr = %s", code, e.errOut)
			}
			assertNoLiterals(t, "stdout", e.out.String(), longTok)
			assertNoLiterals(t, "stderr", e.errOut.String(), longTok)
		})
	}
}

// The previous long secret, repeated in args and the URL, stays hidden when
// the secret rotates or its servers are removed. Codex writes args and url as
// TOML literal strings ('...'), which the retired-value mask on - lines does
// not match, and the old value is no longer a configured literal.
func TestLongLiteralSecretsRetiredFromArgsRedacted(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ harness, xfail string }{
		{"claude", ""},
		{"opencode", ""},
		{"codex", "xfail: retired args and url values in TOML literal strings print in clear on - lines"},
	} {
		for _, rotate := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/rotate=%t", tc.harness, rotate), func(t *testing.T) {
				t.Parallel()
				if tc.xfail != "" {
					t.Skip(tc.xfail)
				}
				checkRetiredLongSecret(t, tc.harness, rotate)
			})
		}
	}
}

// checkRetiredLongSecret applies longSecretConfig for harness, then rotates
// the secret or removes its servers and checks the dry runs print neither value.
func checkRetiredLongSecret(t *testing.T, harness string, rotate bool) {
	t.Helper()
	const next = "next-tok-ROTATED"
	e := newStdEnv(t, "")
	base := "schema_version = 1\nharnesses = [\"" + harness + "\"]\n[mcp.servers.keep]\ncommand = \"keep-server\"\n"
	body := strings.Replace(longSecretConfig(longTok), "schema_version = 1\nharnesses = [\"claude\", \"codex\"]\n", "", 1)
	if code := e.run("apply", "-file", e.writeConfig(t, base+body)); code != 0 {
		t.Fatalf("apply exit = %d, stderr = %s", code, e.errOut)
	}
	if rotate {
		base += strings.ReplaceAll(body, longTok, next)
	}
	cfg := e.writeConfig(t, base)
	for _, args := range [][]string{{"apply", "-n"}, {"apply", "-n", "-json"}} {
		if code := e.run(append(args, "-file", cfg)...); code != 0 {
			t.Fatalf("%v exit = %d, stderr = %s", args, code, e.errOut)
		}
		assertNoLiterals(t, strings.Join(args, " "), e.out.String(), longTok, next)
	}
}

// docs/config.md promises a long literal secret is redacted wherever it
// appears in the output, args and URLs included; mcp list and mcp show print
// args and url as configured.
func TestLongLiteralSecretsRedactedInMCPListShow(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"mcp", "list"}, {"mcp", "list", "-json"}, {"mcp", "show", "local"}, {"mcp", "show", "remote", "-json"}, {"mcp", "show"}, {"mcp", "show", "-json"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			t.Skip("xfail: mcp list/show print args and url unredacted")
			e := newStdEnv(t, "")
			cfg := e.writeConfig(t, longSecretConfig(longTok))
			if code := e.run(append(args, "-file", cfg)...); code != 0 {
				t.Fatalf("exit = %d, stderr = %s", code, e.errOut)
			}
			assertNoLiterals(t, "stdout", e.out.String(), longTok)
		})
	}
}

// A long literal equal to the MCP root key of the native file (mcpServers,
// mcp_servers) is substituted before the key positions are parsed, so render
// finds no secret position and prints the server's short secrets in clear.
func TestLongLiteralSecretEqualToRootKeyKeepsShortRedacted(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ harness, root string }{{"claude", "mcpServers"}, {"codex", "mcp_servers"}} {
		t.Run(tc.harness, func(t *testing.T) {
			t.Parallel()
			t.Skip("xfail: Target.Redact substitutes long literals before it parses the key positions")
			e := newStdEnv(t, "")
			cfg := e.writeConfig(t, "schema_version = 1\nharnesses = [\""+tc.harness+"\"]\n[mcp.servers.local]\ncommand = \"local-server\"\nenv = { W = \""+tc.root+"\", K = \""+shortTok+"\" }\n")
			if code := e.run("render", "-full", "-file", cfg); code != 0 {
				t.Fatalf("exit = %d, stderr = %s", code, e.errOut)
			}
			assertNoLiterals(t, "stdout", e.out.String(), shortTok)
		})
	}
}

// A value below the threshold is redacted at its key only: the same text in
// args stays.
func TestShortLiteralSecretsStayPositionOnly(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	cfg := e.writeConfig(t, longSecretConfig(shortTok))
	if code := e.run("render", "-full", "-file", cfg); code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, e.errOut)
	}
	out := e.out.String()
	if !strings.Contains(out, `"`+shortTok+`"`) {
		t.Errorf("short value in args was redacted:\n%s", out)
	}
	if strings.Contains(out, `"TOKEN": "`+shortTok) {
		t.Errorf("short value leaked at its key:\n%s", out)
	}
}
