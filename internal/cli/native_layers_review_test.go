package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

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

// With a managed-mcp.json deployed, Claude Code loads only its servers: user,
// project and local servers do not load at all
// (https://code.claude.com/docs/en/managed-mcp, "Exclusive control with
// managed-mcp.json"), so none of them is effective.
func TestClaudeManagedMCPIsExclusive(t *testing.T) {
	t.Parallel()
	managed := writeTree(t, t.TempDir(), map[string]string{
		"managed-mcp.json": `{"mcpServers":{"corp":{"command":"corp-server"}}}`,
	})
	proj := writeTree(t, t.TempDir(), map[string]string{
		".git/HEAD": "ref: refs/heads/main\n",
		".mcp.json": `{"mcpServers":{"repo":{"command":"repo-server"}}}`,
	})
	_, rows := nativeListJSON(t, proj, managed)
	status := map[string]string{}
	for _, r := range rows {
		if r.Harness == "claude" {
			status[r.Name] = r.Status
		}
	}
	if status["repo"] != nativeIgnored || status["corp"] != nativeEffective {
		t.Errorf("claude statuses = %v, want repo %q and corp %q", status, nativeIgnored, nativeEffective)
	}
}
