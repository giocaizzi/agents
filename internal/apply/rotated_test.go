package apply

import (
	"strings"
	"testing"
)

// Rotating a secret shows the key on both sides with marks that reveal no
// value: «redacted» on the old side and «redacted, changed» on the new one.
func TestDiffRotatedSecretShowsKey(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, file string
		format     Format
		root       string
		keys       []string // table.leaf of the secret under the server s
	}{
		{"json", "c.json", JSON, "mcpServers", []string{"env.TOKEN", "headers.Authorization", "oauth.clientId"}},
		{"toml", "c.toml", TOML, "mcp_servers", []string{"env.TOKEN", "http_headers.Authorization", "oauth.client_id"}},
		{"yaml", "c.yaml", YAML, "mcpServers", []string{"env.TOKEN", "headers.Authorization", "oauth.clientId"}},
	}
	for _, tc := range tests {
		for _, key := range tc.keys {
			t.Run(tc.name+"/"+key, func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				table, leaf, _ := strings.Cut(key, ".")
				build := func(v string) map[string]any {
					return map[string]any{tc.root: map[string]any{"s": map[string]any{
						"command": "run", table: map[string]any{leaf: v},
					}}}
				}
				const oldV, newV = "old-S3CRET-value", "new-S3CRET-value"
				path := dir + "/" + tc.file
				e := engineIn(dir)
				runOne(t, e, Target{Path: path, Format: tc.format, Managed: build(oldV), Literal: []string{oldV}})
				e.DryRun = true
				res := runOne(t, e, Target{Path: path, Format: tc.format, Managed: build(newV), Literal: []string{newV}})
				if res.Err != nil {
					t.Fatal(res.Err)
				}
				if strings.Contains(res.Diff, "S3CRET") {
					t.Errorf("diff leaks a value:\n%s", res.Diff)
				}
				minus, plus := diffLinesWith(res.Diff, leaf)
				if !strings.Contains(minus, "«redacted»") || !strings.Contains(plus, "«redacted, changed»") {
					t.Errorf("want a - line with «redacted» and a + line with «redacted, changed»:\n%s", res.Diff)
				}
			})
		}
	}
}

// A secret that did not change prints «redacted» on both sides alike, so it
// is never a diff line of its own.
func TestDiffUnchangedSecretHasNoDiffLine(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := dir + "/c.json"
	build := func(cmd string) map[string]any {
		return map[string]any{"mcpServers": map[string]any{"s": map[string]any{
			"command": cmd, "env": map[string]any{"TOKEN": "same-S3CRET"},
		}}}
	}
	e := engineIn(dir)
	runOne(t, e, Target{Path: path, Format: JSON, Managed: build("a"), Literal: []string{"same-S3CRET"}})
	e.DryRun = true
	res := runOne(t, e, Target{Path: path, Format: JSON, Managed: build("b"), Literal: []string{"same-S3CRET"}})
	if strings.Contains(res.Diff, "S3CRET") || strings.Contains(res.Diff, "changed»") {
		t.Errorf("diff:\n%s", res.Diff)
	}
	if minus, plus := diffLinesWith(res.Diff, "TOKEN"); minus != "" || plus != "" {
		t.Errorf("TOKEN is a diff line: %q %q", minus, plus)
	}
}

// A secret that expands from the environment and rotates shows the same marks.
func TestDiffRotatedExpandedSecretShowsKey(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := dir + "/c.json"
	build := func(v string) map[string]any {
		return map[string]any{"mcpServers": map[string]any{"s": map[string]any{
			"command": "run", "env": map[string]any{"TOKEN": v},
		}}}
	}
	e := engineIn(dir)
	runOne(t, e, Target{Path: path, Format: JSON, Managed: build("old-S3CRET"), Sensitive: []string{"old-S3CRET"}})
	e.DryRun = true
	res := runOne(t, e, Target{Path: path, Format: JSON, Managed: build("new-S3CRET"), Sensitive: []string{"new-S3CRET"}})
	if strings.Contains(res.Diff, "S3CRET") {
		t.Errorf("diff leaks a value:\n%s", res.Diff)
	}
	if !strings.Contains(res.Diff, `-        "TOKEN": "«redacted»"`) || !strings.Contains(res.Diff, `+        "TOKEN": "«redacted, changed»"`) {
		t.Errorf("diff:\n%s", res.Diff)
	}
}

// diffLinesWith returns the last - and + line of diff that mention key.
func diffLinesWith(diff, key string) (minus, plus string) {
	for l := range strings.SplitSeq(diff, "\n") {
		switch {
		case strings.HasPrefix(l, "-") && strings.Contains(l, key):
			minus = l
		case strings.HasPrefix(l, "+") && strings.Contains(l, key):
			plus = l
		}
	}
	return minus, plus
}
