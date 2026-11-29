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
env = { TOKEN = "` + litEnv + `", MODE = "s", DEBUG = "1", TRANSPORT_HINT = "stdio" }
`

// checkShortSecretOutput runs args on shortSecretConfig and checks that keys,
// types and unrelated values stay intact next to the redacted short values.
func checkShortSecretOutput(t *testing.T, args []string) {
	t.Helper()
	e := newStdEnv(t, "")
	cfg := e.writeConfig(t, shortSecretConfig)
	if code := e.run(append(args, "-file", cfg)...); code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, e.errOut)
	}
	out := e.out.String()
	assertNoLiterals(t, "stdout", out, litEnv)
	for _, want := range []string{"permissions", "mcpServers", "docs-mcp", "stdio", "redacted"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "permi«") || strings.Contains(out, "«redacted»cp") {
		t.Errorf("a key was mangled:\n%s", out)
	}
}

// A short literal env value (DEBUG = "1", MODE = "s") is redacted at its key
// only: keys, types and unrelated values that contain or equal its text stay
// intact in render and diff output.
func TestLiteralSecretsShortValuesRender(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"render", "-full"}, {"render", "-full", "-json"}, {"apply", "-n"}, {"apply", "-n", "-json"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			checkShortSecretOutput(t, args)
		})
	}
	t.Run("render -full leaves", func(t *testing.T) {
		t.Parallel()
		e := newStdEnv(t, "")
		cfg := e.writeConfig(t, shortSecretConfig)
		if code := e.run("render", "-full", "-file", cfg); code != 0 {
			t.Fatalf("render exit = %d, stderr = %s", code, e.errOut)
		}
		for _, want := range []string{`"type": "stdio"`, `"MODE": "«redacted»"`, `"DEBUG": "«redacted»"`, `"TRANSPORT_HINT": "«redacted»"`} {
			if !strings.Contains(e.out.String(), want) {
				t.Errorf("render -full lacks %s:\n%s", want, e.out)
			}
		}
	})
}

func TestLiteralSecretsShortValuesKeepModes(t *testing.T) {
	t.Parallel()
	t.Run("settings.json keeps its mode", func(t *testing.T) {
		t.Parallel()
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
		info, err = os.Stat(filepath.Join(e.home, ".claude.json"))
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != 0o600 {
			t.Errorf(".claude.json holds literal secrets but its mode is %o, want 600", got)
		}
	})
}

// Removing an MCP server from the config prints its old values as «removed»
// on the - lines of every native file. Codex's config.toml is written with
// TOML literal strings ('...'), which the removed-value mask does not match,
// so the old header and env values print in clear text there.
func TestLiteralSecretsRemovedServerRedacted(t *testing.T) {
	t.Parallel()
	const servers = `
[mcp.servers.keep]
command = "keep-server"
`
	const gone = `[mcp.servers.gone]
url = "https://gone.example.com/mcp"
headers = { Authorization = "Bearer ` + litHeader + `" }
oauth = { client_id = "` + litClient + `", callback_port = 8765 }
[mcp.servers.gone2]
command = "gone-server"
env = { TOKEN = "` + litEnv + `" }
`
	for _, harness := range []string{"claude", "opencode", "codex", "omp"} {
		t.Run(harness, func(t *testing.T) {
			t.Parallel()
			e := newStdEnv(t, "")
			base := "schema_version = 1\nharnesses = [\"" + harness + "\"]\n" + servers
			if code := e.run("apply", "-file", e.writeConfig(t, base+gone)); code != 0 {
				t.Fatalf("apply exit = %d, stderr = %s", code, e.errOut)
			}
			cfg := e.writeConfig(t, base)
			for _, args := range [][]string{{"apply", "-n"}, {"apply", "-n", "-json"}} {
				if code := e.run(append(args, "-file", cfg)...); code != 0 {
					t.Fatalf("%v exit = %d, stderr = %s", args, code, e.errOut)
				}
				if !strings.Contains(e.out.String(), "removed") {
					t.Errorf("%v: no removed mark:\n%s", args, e.out)
				}
				assertNoLiterals(t, strings.Join(args, " "), e.out.String(), litHeader, litEnv, litClient)
			}
		})
	}
}

// A workspace server removed from mcp.workspaces prints its old values as
// «removed» in the workspace's native files, TOML literal strings included.
func TestLiteralSecretsRemovedWorkspaceServerRedacted(t *testing.T) {
	t.Parallel()
	for _, harness := range []string{"claude", "codex", "omp"} {
		t.Run(harness, func(t *testing.T) {
			t.Parallel()
			e := newStdEnv(t, "")
			ws := filepath.Join(e.home, "ops")
			base := "schema_version = 1\nharnesses = [\"" + harness + "\"]\n[mcp.workspaces.ops]\npath = \"" + filepath.ToSlash(ws) + "\"\n" +
				"[mcp.workspaces.ops.servers.keep]\ncommand = \"keep-server\"\n"
			gone := "[mcp.workspaces.ops.servers.gone]\ncommand = \"gone-server\"\nenv = { TOKEN = \"" + litWsEnv + "\" }\n" +
				"[mcp.workspaces.ops.servers.gone2]\nurl = \"https://gone.example.com/mcp\"\nheaders = { Authorization = \"Bearer " + litHeader + "\" }\n" +
				"oauth = { client_id = \"" + litClient + "\" }\n"
			if code := e.run("apply", "-file", e.writeConfig(t, base+gone)); code != 0 {
				t.Fatalf("apply exit = %d, stderr = %s", code, e.errOut)
			}
			cfg := e.writeConfig(t, base)
			for _, args := range [][]string{{"apply", "-n"}, {"apply", "-n", "-json"}} {
				e.out.Reset()
				if code := e.run(append(args, "-file", cfg)...); code != 0 {
					t.Fatalf("%v exit = %d, stderr = %s", args, code, e.errOut)
				}
				assertNoLiterals(t, strings.Join(args, " "), e.out.String(), litWsEnv, litHeader, litClient)
			}
		})
	}
}
