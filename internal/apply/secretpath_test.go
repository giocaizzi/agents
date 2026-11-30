package apply

import (
	"strings"
	"testing"
)

func TestSecretPath(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		path []string
		want bool
	}{
		{[]string{"mcpServers", "a", "env", "K"}, true},
		{[]string{"mcpServers", "a", "headers", "K"}, true},
		{[]string{"mcp_servers", "a", "http_headers", "K"}, true},
		{[]string{"mcp", "servers", "a", "environment", "K"}, true},
		{[]string{"mcpServers", "a", "oauth", "clientId"}, true},
		{[]string{"mcp_servers", "a", "oauth", "client_id"}, true},
		{[]string{"servers", "a", "oauthClientId"}, true},
		{[]string{"mcp", "a", "environment", "K"}, true},
		{[]string{"mcp", "a", "headers", "K"}, true},
		{[]string{"mcpServers", "a", "type"}, false},
		{[]string{"mcpServers", "a", "oauth", "callbackPort"}, false},
		{[]string{"permissions", "env", "K"}, false},
		{[]string{"mcpServers", "a", "env"}, false},
	} {
		if got := SecretPath(tc.path); got != tc.want {
			t.Errorf("SecretPath(%v) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

// A short literal secret is redacted at its key only: the same text in a
// type, a key or a word stays.
func TestDiffRedactsShortLiteralByPosition(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := dir + "/c.json"
	managed := map[string]any{"mcpServers": map[string]any{"s": map[string]any{
		"type": "stdio", "command": "run", "env": map[string]any{"MODE": "s", "HINT": "stdio"},
	}}}
	e := engineIn(dir)
	e.DryRun = true
	res := runOne(t, e, Target{Path: path, Format: JSON, Managed: managed, Literal: []string{"s", "stdio"}})
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	for _, want := range []string{`"type": "stdio"`, `"s": {`, `"command": "run"`, `"MODE": "«redacted»"`, `"HINT": "«redacted»"`} {
		if !strings.Contains(res.Diff, want) {
			t.Errorf("diff lacks %s:\n%s", want, res.Diff)
		}
	}
	live := "{\n  \"mcpServers\": {\n    \"s\": {\n      \"type\": \"stdio\",\n      \"env\": {\"MODE\": \"s\"}\n    }\n  }\n}\n"
	body := Target{Format: JSON, Literal: []string{"s", "stdio"}}.Redact(live)
	if !strings.Contains(body, `"type": "stdio"`) || !strings.Contains(body, `"«redacted»"`) || strings.Contains(body, `"MODE": "s"`) {
		t.Errorf("Redact:\n%s", body)
	}
}
