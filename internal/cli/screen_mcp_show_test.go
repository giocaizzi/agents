package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const (
	mcpSecretEnv    = "s3cr3t-env-value"
	mcpSecretHeader = "s3cr3t-header-value"
	mcpSecretClient = "s3cr3t-client-id"
)

// mcpShowConfig is a config with a global server holding secrets, a server
// defined in two scopes and a workspace; the workspace also has a .mcp.json
// source. WSPATH is replaced by a temporary directory.
const mcpShowConfig = `harnesses = ["claude", "codex"]

[mcp.servers.docs]
url = "https://mcp.example.com/mcp"
headers = { Authorization = "Bearer ` + mcpSecretHeader + `" }
oauth = { client_id = "` + mcpSecretClient + `", callback_port = 8765 }

[mcp.servers.shared]
command = "npx"
args = ["-y", "example-server"]
env = { API_KEY = "` + mcpSecretEnv + `" }

[mcp.workspaces.app]
path = "WSPATH"

[mcp.workspaces.app.servers.shared]
command = "example-local"
`

var runOfSpaces = regexp.MustCompile(` {2,}`)

// mcpRunResult is one invocation with the temporary directories replaced by
// <home> and /ws/app.
type mcpRunResult struct {
	code     int
	out, err string
}

func runMCPShowCmd(t *testing.T, cfg string, args ...string) mcpRunResult {
	t.Helper()
	root := filepath.Join(t.TempDir(), "app")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	src := `{"mcpServers":{"fromfile":{"command":"file-server","env":{"TOKEN":"` + mcpSecretEnv + `"}}}}`
	if err := os.WriteFile(filepath.Join(root, ".mcp.json"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	d, out, errb, _ := hermeticEnv(t, strings.ReplaceAll(cfg, "WSPATH", filepath.ToSlash(root)))
	code := d.Run(context.Background(), args)
	norm := func(s string) string {
		home := d.Getenv("HOME")
		s = strings.ReplaceAll(s, filepath.ToSlash(root), "/ws/app")
		s = strings.ReplaceAll(s, root, "/ws/app")
		s = strings.ReplaceAll(s, filepath.ToSlash(home), "<home>")
		s = strings.ReplaceAll(s, home, "<home>")
		// -json escapes a Windows separator: mask the escaped paths too.
		s = strings.ReplaceAll(s, strings.ReplaceAll(root, `\`, `\\`), "/ws/app")
		s = strings.ReplaceAll(s, strings.ReplaceAll(home, `\`, `\\`), "<home>")
		return runOfSpaces.ReplaceAllString(s, "  ") // column widths depend on the temporary paths
	}
	return mcpRunResult{code: code, out: norm(out.String()), err: norm(errb.String())}
}

func assertNoMCPSecrets(t *testing.T, r mcpRunResult) {
	t.Helper()
	for _, s := range []string{r.out, r.err} {
		for _, secret := range []string{mcpSecretEnv, mcpSecretHeader, mcpSecretClient} {
			if strings.Contains(s, secret) {
				t.Errorf("output holds the secret %q:\n%s", secret, s)
			}
		}
	}
}

func TestScreenMCPList(t *testing.T) {
	t.Parallel()
	r := runMCPShowCmd(t, mcpShowConfig, "mcp", "list")
	if r.code != 0 {
		t.Fatalf("exit = %d, stderr %q", r.code, r.err)
	}
	assertNoMCPSecrets(t, r)
	assertGolden(t, "screen_mcp_list", r.out)
}

func TestMCPListJSON(t *testing.T) {
	t.Parallel()
	r := runMCPShowCmd(t, mcpShowConfig, "mcp", "list", "-json")
	if r.code != 0 {
		t.Fatalf("exit = %d, stderr %q", r.code, r.err)
	}
	assertNoMCPSecrets(t, r)
	if !json.Valid([]byte(r.out)) {
		t.Fatalf("invalid JSON:\n%s", r.out)
	}
	var doc mcpListDoc
	if err := json.Unmarshal([]byte(r.out), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Servers) != 4 {
		t.Fatalf("servers = %d, want 4:\n%s", len(doc.Servers), r.out)
	}
	for _, s := range doc.Servers {
		if s.Name == "shared" && s.Scope == "global" && s.Env["API_KEY"] != "«redacted»" {
			t.Errorf("env = %v", s.Env)
		}
		if s.Name == "docs" && s.Headers["Authorization"] != "«redacted»" {
			t.Errorf("headers = %v", s.Headers)
		}
	}
}

func TestMCPListEmpty(t *testing.T) {
	t.Parallel()
	r := runMCPShowCmd(t, "harnesses = [\"claude\"]\n", "mcp", "list", "-json")
	if r.code != 0 {
		t.Fatalf("exit = %d, stderr %q", r.code, r.err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(r.out), &doc); err != nil {
		t.Fatal(err)
	}
	if string(doc["servers"]) != "[]" {
		t.Errorf("servers = %s, want []", doc["servers"])
	}
	r = runMCPShowCmd(t, "harnesses = [\"claude\"]\n", "mcp", "list")
	if r.code != 0 || !strings.Contains(r.out, "none") {
		t.Errorf("exit %d, no empty state:\n%s", r.code, r.out)
	}
}

func TestScreenMCPShow(t *testing.T) {
	t.Parallel()
	r := runMCPShowCmd(t, mcpShowConfig, "mcp", "show")
	if r.code != 0 {
		t.Fatalf("exit = %d, stderr %q", r.code, r.err)
	}
	assertNoMCPSecrets(t, r)
	assertGolden(t, "screen_mcp_show", r.out)
}

func TestScreenMCPShowServer(t *testing.T) {
	t.Parallel()
	r := runMCPShowCmd(t, mcpShowConfig, "mcp", "show", "docs")
	if r.code != 0 {
		t.Fatalf("exit = %d, stderr %q", r.code, r.err)
	}
	assertNoMCPSecrets(t, r)
	assertGolden(t, "screen_mcp_show_server", r.out)
}

func TestScreenMCPShowSeveralScopes(t *testing.T) {
	t.Parallel()
	r := runMCPShowCmd(t, mcpShowConfig, "mcp", "show", "shared")
	if r.code != 0 {
		t.Fatalf("exit = %d, stderr %q", r.code, r.err)
	}
	assertNoMCPSecrets(t, r)
	assertGolden(t, "screen_mcp_show_shared", r.out)
}

func TestMCPShowJSON(t *testing.T) {
	t.Parallel()
	r := runMCPShowCmd(t, mcpShowConfig, "mcp", "show", "-json", "docs")
	if r.code != 0 {
		t.Fatalf("exit = %d, stderr %q", r.code, r.err)
	}
	assertNoMCPSecrets(t, r)
	var doc mcpShowDoc
	if err := json.Unmarshal([]byte(r.out), &doc); err != nil {
		t.Fatalf("%v:\n%s", err, r.out)
	}
	if doc.Server.Name != "docs" || doc.Server.OAuth == nil || doc.Server.OAuth.ClientID != "«redacted»" || doc.Server.OAuth.CallbackPort != 8765 {
		t.Errorf("server = %+v", doc.Server)
	}
	if len(doc.Targets) == 0 {
		t.Errorf("no targets:\n%s", r.out)
	}
	for _, tg := range doc.Targets {
		if tg.Status != "create" {
			t.Errorf("target %+v, want create", tg)
		}
	}

	r = runMCPShowCmd(t, mcpShowConfig, "mcp", "show", "-json")
	if r.code != 0 {
		t.Fatalf("exit = %d, stderr %q", r.code, r.err)
	}
	assertNoMCPSecrets(t, r)
	var cfg mcpConfigDoc
	if err := json.Unmarshal([]byte(r.out), &cfg); err != nil || cfg.Config.Section != "mcp" || len(cfg.Config.Keys) == 0 {
		t.Fatalf("config doc: %v\n%s", err, r.out)
	}
}

func TestMCPShowSourceServerJSON(t *testing.T) {
	t.Parallel()
	r := runMCPShowCmd(t, mcpShowConfig, "mcp", "show", "-json", "fromfile")
	if r.code != 0 {
		t.Fatalf("exit = %d, stderr %q", r.code, r.err)
	}
	assertNoMCPSecrets(t, r)
	var doc mcpShowDoc
	if err := json.Unmarshal([]byte(r.out), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Server.Scope != "app" || doc.Server.Env["TOKEN"] != "«redacted»" {
		t.Errorf("server = %+v", doc.Server)
	}
}

func TestMCPShowUnknown(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"mcp", "show", "nope"}, {"mcp", "show", "-json", "nope"}} {
		r := runMCPShowCmd(t, mcpShowConfig, args...)
		if r.code != 1 {
			t.Fatalf("%v: exit = %d, want 1", args, r.code)
		}
		if r.out != "" {
			t.Errorf("stdout = %q, want empty", r.out)
		}
		if !strings.Contains(r.err, "agents mcp list") {
			t.Errorf("stderr lacks the hint: %q", r.err)
		}
	}
}
