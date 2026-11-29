package cli_test

import (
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
