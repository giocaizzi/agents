package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// xfail records a known bug: failed is true while the bug is present. The test
// is skipped as an expected failure then, and fails once the bug is fixed so
// the marker is removed with the fix.
func xfail(t *testing.T, reason string, failed bool) {
	t.Helper()
	if !failed {
		t.Fatalf("xpass: %s: the bug is fixed, drop the xfail", reason)
	}
	t.Skip("xfail: " + reason)
}

// writeTree writes files (slash paths relative to dir) and returns dir.
func writeTree(t *testing.T, dir string, files map[string]string) string {
	t.Helper()
	for name, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// nativeListJSON runs mcp list -json for claude with -dir proj and the given
// managed directory, and returns the output and its native rows.
func nativeListJSON(t *testing.T, proj, managedDir string) (string, []nativeServerView) {
	t.Helper()
	d, out, errb, _ := hermeticEnv(t, "harnesses = [\"claude\"]\n")
	if managedDir != "" {
		d.SystemDirs = map[string]string{"claude": managedDir}
	}
	if code := d.Run(context.Background(), []string{"mcp", "list", "-json", "-dir", proj}); code != 0 {
		t.Fatalf("exit = %d, stderr %q", code, errb.String())
	}
	var doc struct {
		Native []nativeServerView `json:"native"`
	}
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	return out.String(), doc.Native
}

// A password in a URL's userinfo is a credential by the URL's own structure
// (net/url's Redacted masks it); mcp list now prints user and project files
// such as ~/.claude.json and .mcp.json by default.
func TestXFailNativeURLUserinfoPasswordIsRedacted(t *testing.T) {
	t.Parallel()
	const password = "sk-userinfo-password-0001"
	proj := writeTree(t, t.TempDir(), map[string]string{
		".git/HEAD": "ref: refs/heads/main\n",
		".mcp.json": `{"mcpServers":{"remote":{"type":"http","url":"https://user:` + password + `@mcp.example.com/mcp"}}}`,
	})
	out, _ := nativeListJSON(t, proj, "")
	xfail(t, "mcp list prints the password of a native server URL", strings.Contains(out, password))
}

// With a managed-mcp.json deployed, Claude Code loads only its servers: user,
// project and local servers do not load at all
// (https://code.claude.com/docs/en/managed-mcp, "Exclusive control with
// managed-mcp.json"), so none of them is effective.
func TestXFailClaudeManagedMCPIsExclusive(t *testing.T) {
	t.Parallel()
	managed := writeTree(t, t.TempDir(), map[string]string{
		"managed-mcp.json": `{"mcpServers":{"corp":{"command":"corp-server"}}}`,
	})
	proj := writeTree(t, t.TempDir(), map[string]string{
		".git/HEAD": "ref: refs/heads/main\n",
		".mcp.json": `{"mcpServers":{"repo":{"command":"repo-server"}}}`,
	})
	_, rows := nativeListJSON(t, proj, managed)
	effective := false
	for _, r := range rows {
		if r.Harness == "claude" && r.Name == "repo" && r.Status == nativeEffective {
			effective = true
		}
	}
	xfail(t, "a project server shows as effective although managed-mcp.json excludes it", effective)
}
