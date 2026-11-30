package apply

import (
	"path/filepath"
	"strings"
	"testing"
)

const structTok = "long-tok-S3CRET"

// A secret equal to a structural key does not rewrite the key: the mask works
// on values, so the short secrets of the server stay redacted by position.
func TestRedactNeverRewritesKeys(t *testing.T) {
	t.Parallel()
	text := `{"mcpServers":{"s":{"command":"run","env":{"A":"mcpServers","B":"tok7chr"}}}}`
	got := Target{Format: JSON, Literal: []string{"mcpServers", "tok7chr"}}.Redact(text)
	if strings.Contains(got, "tok7chr") || !strings.Contains(got, `"mcpServers":{"s"`) || !strings.Contains(got, `"command":"run"`) {
		t.Errorf("Redact = %s", got)
	}
}

// Ordinary words that are also secret values stay visible as a command, a
// server name, a key and a path, and are masked inside args and a URL. A value
// of 7 characters (more bytes) is not substring-masked.
func TestSubstringMaskOnlyInArgsAndURL(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "production", "c.json")
	managed := map[string]any{"mcpServers": map[string]any{
		"production": map[string]any{
			"command": "localhost",
			"args":    []any{"--host", "localhost", "--note", "€€€€€€€x"},
			"env":     map[string]any{"production": "production", "localhost": "localhost", "EURO": "€€€€€€€"},
		},
		"remote": map[string]any{"url": "https://localhost/mcp?env=production", "headers": map[string]any{"H": "localhost"}},
	}}
	e := engineIn(dir)
	e.DryRun = true
	res := runOne(t, e, Target{Path: path, Format: JSON, Managed: managed, Literal: []string{"production", "localhost", "€€€€€€€"}})
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	for _, want := range []string{
		`"production": {`, `"command": "localhost"`, filepath.FromSlash("/production/c.json"),
		`"production": "«redacted»"`, `"localhost": "«redacted»"`, `"EURO": "«redacted»"`,
		`"--host"`, `"«redacted»",`, `"€€€€€€€x"`, `"url": "https://«redacted»/mcp?env=«redacted»"`,
	} {
		if !strings.Contains(res.Diff, want) {
			t.Errorf("diff lacks %s:\n%s", want, res.Diff)
		}
	}
	body := Target{Format: JSON, Managed: managed, Literal: []string{"production", "localhost"}}.Redact(`{"mcpServers":{"production":{"command":"localhost","args":["localhost"],"env":{"production":"production"}}}}`)
	if want := `{"mcpServers":{"production":{"command":"localhost","args":["«redacted»"],"env":{"production":"«redacted»"}}}}`; body != want {
		t.Errorf("Redact = %s, want %s", body, want)
	}
}

// The long secret is replaced inside the decoded args items and URL of a
// server, whatever the quoting of the file, and the keys stay.
func TestMaskTextReplacesSecretsInsideArgsAndURL(t *testing.T) {
	t.Parallel()
	set := NewSecretSet([]string{structTok})
	m := scalarMasker{str: func(path []string, v string) (string, bool) {
		return set.maskAt(path, v), false
	}}
	cases := map[string]struct {
		f    Format
		text string
		keep []string
	}{
		"json escaped": {JSON, `{"mcpServers":{"s":{"args":["--k","long-tok-S\u0033CRET"],"url":"https://h/` + structTok + `"}}}`, []string{`"--k"`, `"args"`}},
		"toml literal": {TOML, "[mcp_servers.s]\nargs = ['--k', '" + structTok + "']\nurl = 'https://h/" + structTok + "'\n", []string{"'--k'", "args = ["}},
		"toml basic":   {TOML, "[mcp_servers.s]\nargs = [\"--k\", \"" + structTok + "\"]\n", []string{`"--k"`}},
		"yaml":         {YAML, "servers:\n  s:\n    args:\n      - --k\n      - " + structTok + "\n    url: https://h/" + structTok + "\n", []string{"--k"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := maskText(tc.f, tc.text, m)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(got, structTok) || !strings.Contains(got, redactedMark) {
				t.Errorf("secret not masked:\n%s", got)
			}
			for _, k := range tc.keep {
				if !strings.Contains(got, k) {
					t.Errorf("lost %s:\n%s", k, got)
				}
			}
		})
	}
}
