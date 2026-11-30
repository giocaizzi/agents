package apply

import (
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
