package cli_test

import (
	"os"
	"path/filepath"
	"runtime"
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

// shortSecretConfig has one long and one one-letter literal env value.
const shortSecretConfig = `schema_version = 1
harnesses = ["claude"]
[mcp.servers.docs]
command = "docs-mcp"
env = { TOKEN = "` + litEnv + `", MODE = "s" }
`

// A short literal env value (DEBUG = "1", MODE = "s") is still classified as a
// secret, but it must not mark targets that merely contain its characters as
// sensitive, nor mangle keys and unrelated values in render and diff output.
// harness.secretsIn matches literal values as substrings of fmt.Sprint(managed)
// and apply.Redact replaces substrings, so MODE = "s" redacts every "s" in
// every target and marks every target sensitive.
func TestLiteralSecretsShortValuesRender(t *testing.T) {
	t.Parallel()
	t.Run("xfail: a one-letter env value mangles render -full", func(t *testing.T) {
		t.Parallel()
		t.Skip("xfail: short literal secrets redact substrings of keys and unrelated values")
		e := newStdEnv(t, "")
		cfg := e.writeConfig(t, shortSecretConfig)
		if code := e.run("render", "-full", "-file", cfg); code != 0 {
			t.Fatalf("render exit = %d, stderr = %s", code, e.errOut)
		}
		for _, want := range []string{`"permissions"`, `"mcpServers"`, `"docs-mcp"`} {
			if !strings.Contains(e.out.String(), want) {
				t.Errorf("render -full lacks %s:\n%s", want, e.out)
			}
		}
		assertNoLiterals(t, "render -full", e.out.String(), litEnv)
	})
}

func TestLiteralSecretsShortValuesKeepModes(t *testing.T) {
	t.Parallel()
	t.Run("xfail: a one-letter env value tightens a file that holds no secret", func(t *testing.T) {
		t.Parallel()
		t.Skip("xfail: every target whose text contains the short value gets Sensitive set, so apply chmods ~/.claude/settings.json to 0600")
		if runtime.GOOS == "windows" {
			t.Skip("file modes are not enforced on Windows")
		}
		e := newStdEnv(t, "")
		cfg := e.writeConfig(t, shortSecretConfig)
		settings := filepath.Join(e.home, ".claude", "settings.json")
		if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(settings, []byte("{\n  \"theme\": \"dark\"\n}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(settings, 0o644); err != nil {
			t.Fatal(err)
		}
		if code := e.run("apply", "-file", cfg); code != 0 {
			t.Fatalf("apply exit = %d, stderr = %s", code, e.errOut)
		}
		info, err := os.Stat(settings)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != 0o644 {
			t.Errorf("settings.json holds no secret but its mode became %o, want 644", got)
		}
	})
}
