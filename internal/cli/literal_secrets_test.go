package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	litEnv    = "lit-env-S3CRET"
	litHeader = "lit-header-S3CRET"
	litClient = "lit-client-S3CRET"
	litWsEnv  = "lit-ws-env-S3CRET"
)

func literalSecretsConfig(ws string) string {
	return `schema_version = 1
harnesses = ["claude", "codex"]
[mcp.servers.docs]
url = "https://docs.example.com/mcp"
headers = { Authorization = "Bearer ` + litHeader + `" }
oauth = { client_id = "` + litClient + `", callback_port = 8765 }
[mcp.servers.local]
command = "local-server"
env = { TOKEN = "` + litEnv + `" }
[mcp.workspaces.ops]
path = "` + filepath.ToSlash(ws) + `"
[mcp.workspaces.ops.servers.wsrv]
command = "ws-server"
env = { TOKEN = "` + litWsEnv + `" }
`
}

func assertNoLiterals(t *testing.T, what, out string, secrets ...string) {
	t.Helper()
	for _, s := range secrets {
		if strings.Contains(out, s) {
			t.Errorf("%s leaked %q:\n%s", what, s, out)
		}
	}
}

func TestLiteralSecretsRedacted(t *testing.T) {
	t.Parallel()
	all := []string{litEnv, litHeader, litClient, litWsEnv}
	for _, args := range [][]string{
		{"apply", "-n"},
		{"apply", "-n", "-json"},
		{"render", "-full"},
		{"render", "-full", "-json"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			e := newStdEnv(t, "")
			ws := filepath.Join(e.home, "ops")
			cfg := e.writeConfig(t, literalSecretsConfig(ws))
			if code := e.run(append(args, "-file", cfg)...); code != 0 {
				t.Fatalf("exit = %d, stderr = %s", code, e.errOut)
			}
			assertNoLiterals(t, "stdout", e.out.String(), all...)
			assertNoLiterals(t, "stderr", e.errOut.String(), all...)
			if !strings.Contains(e.out.String(), "redacted") {
				t.Errorf("no redacted mark:\n%s", e.out)
			}
		})
	}
}

func TestLiteralSecretsApplyWritesValues(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	ws := filepath.Join(e.home, "ops")
	cfg := e.writeConfig(t, literalSecretsConfig(ws))
	if code := e.run("apply", "-file", cfg); code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, e.errOut)
	}
	assertNoLiterals(t, "apply stdout", e.out.String(), litEnv, litHeader, litClient, litWsEnv)
	claude, err := os.ReadFile(filepath.Join(e.home, ".claude.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{litEnv, litHeader, litClient} {
		if !strings.Contains(string(claude), want) {
			t.Errorf(".claude.json lacks %q:\n%s", want, claude)
		}
	}
	mcp, err := os.ReadFile(filepath.Join(ws, ".mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mcp), litWsEnv) {
		t.Errorf(".mcp.json lacks %q:\n%s", litWsEnv, mcp)
	}
}

func TestLiteralSecretsMCPSync(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"-n"}, {"-n", "-json"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			e := newStdEnv(t, "")
			dir := filepath.Join(e.home, "proj")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			src := `{"mcpServers":{
"a":{"type":"http","url":"https://a.example.com/mcp","headers":{"Authorization":"Bearer ` + litHeader + `"},"oauth":{"clientId":"` + litClient + `"}},
"b":{"type":"stdio","command":"b-server","env":{"TOKEN":"` + litEnv + `"}}}}`
			if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte(src), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg := e.writeConfig(t, "schema_version = 1\nharnesses = [\"codex\"]\n")
			if code := e.run(append(append([]string{"mcp", "sync"}, args...), "-file", cfg, dir)...); code != 0 {
				t.Fatalf("exit = %d, stderr = %s", code, e.errOut)
			}
			assertNoLiterals(t, "stdout", e.out.String(), litEnv, litHeader, litClient)
			assertNoLiterals(t, "stderr", e.errOut.String(), litEnv, litHeader, litClient)
			if !strings.Contains(e.out.String(), "redacted") {
				t.Errorf("no redacted mark:\n%s", e.out)
			}
		})
	}
}
