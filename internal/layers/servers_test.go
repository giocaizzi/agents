package layers

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/giocaizzi/agents/internal/apply"
)

func TestReadServersShapes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		format  apply.Format
		text    string
		tables  [][]string
		managed [][]string
		want    []Server
	}{
		{
			name:   "mcpServers stdio and http",
			format: apply.JSON,
			text: `{"mcpServers":{
				"zeta":{"type":"http","url":"https://example.com/mcp","headers":{"Authorization":"Bearer tok"},"oauth":{"clientId":"cid"}},
				"alpha":{"command":"npx","args":["-y","pkg",7],"env":{"API_KEY":"k","N":3}},
				"bare":"not an object"}}`,
			tables: mcpServers,
			want: []Server{
				{Name: "alpha", Transport: "stdio", Command: "npx", Args: []string{"-y", "pkg", "7"}, Env: map[string]string{"API_KEY": "k", "N": "3"}, KeyPath: []string{"mcpServers", "alpha"}},
				{Name: "zeta", Transport: "http", URL: "https://example.com/mcp", Headers: map[string]string{"Authorization": "Bearer tok"}, ClientID: "cid", KeyPath: []string{"mcpServers", "zeta"}},
			},
		},
		{
			name:   "non-string args keep their position",
			format: apply.JSON,
			text:   `{"mcpServers":{"a":{"command":"srv","args":["--port",8080,true,{"k":"v"},[1],null,1.5,"x"]}}}`,
			tables: mcpServers,
			want: []Server{
				{Name: "a", Transport: "stdio", Command: "srv", Args: []string{"--port", "8080", "true", apply.RedactedMark, apply.RedactedMark, apply.RedactedMark, "1.5", "x"}, KeyPath: []string{"mcpServers", "a"}},
			},
		},
		{
			name:   "codex toml",
			format: apply.TOML,
			text: `
[mcp_servers.local]
command = "srv"
args = ["--flag"]
[mcp_servers.local.env]
TOKEN = "t"

[mcp_servers.remote]
url = "https://example.com/mcp"
[mcp_servers.remote.http_headers]
X-Key = "h"
`,
			tables: codexMCP,
			want: []Server{
				{Name: "local", Transport: "stdio", Command: "srv", Args: []string{"--flag"}, Env: map[string]string{"TOKEN": "t"}, KeyPath: []string{"mcp_servers", "local"}},
				{Name: "remote", Transport: "http", URL: "https://example.com/mcp", Headers: map[string]string{"X-Key": "h"}, KeyPath: []string{"mcp_servers", "remote"}},
			},
		},
		{
			name:   "opencode nested servers with a command array",
			format: apply.JSONC,
			text: `{
				// comment
				"mcp": {"servers": {"fs": {"type":"local","command":["npx","-y","fs"],"environment":{"ROOT":"/r"}}}}
			}`,
			tables: opencodeMCP,
			want: []Server{
				{Name: "fs", Transport: "local", Command: "npx", Args: []string{"-y", "fs"}, Env: map[string]string{"ROOT": "/r"}, KeyPath: []string{"mcp", "servers", "fs"}},
			},
		},
		{
			name:   "opencode legacy layout skips the servers key and non-servers",
			format: apply.JSONC,
			text: `{"mcp": {
				"servers": {"dup": {"command":["new"]}},
				"dup": {"command":["old"]},
				"legacy": {"type":"remote","url":"https://example.com/mcp"},
				"other": {"foo": 1},
				"flag": true
			}}`,
			tables: opencodeMCP,
			want: []Server{
				{Name: "dup", Transport: "stdio", Command: "new", KeyPath: []string{"mcp", "servers", "dup"}},
				{Name: "legacy", Transport: "remote", URL: "https://example.com/mcp", KeyPath: []string{"mcp", "legacy"}},
			},
		},
		{
			name:   "vscode servers",
			format: apply.JSONC,
			text:   `{"servers":{"gh":{"type":"http","url":"https://example.com/mcp","headers":{"A":"b"}},"inputs":[]}}`,
			tables: vscodeMCP,
			want: []Server{
				{Name: "gh", Transport: "http", URL: "https://example.com/mcp", Headers: map[string]string{"A": "b"}, KeyPath: []string{"servers", "gh"}},
			},
		},
		{
			name:   "serverUrl, httpUrl and oauth variants",
			format: apply.JSON,
			text: `{"mcpServers":{
				"a":{"serverUrl":"https://a.example.com"},
				"b":{"httpUrl":"https://b.example.com","oauth":{"client_id":"snake"}},
				"c":{"url":"https://c.example.com","oauthClientId":"flat"},
				"d":{"url":"https://d.example.com","oauth":{"scopes":["x"]},"oauthClientId":"fallback"}}}`,
			tables: mcpServers,
			want: []Server{
				{Name: "a", Transport: "http", URL: "https://a.example.com", KeyPath: []string{"mcpServers", "a"}},
				{Name: "b", Transport: "http", URL: "https://b.example.com", ClientID: "snake", KeyPath: []string{"mcpServers", "b"}},
				{Name: "c", Transport: "http", URL: "https://c.example.com", ClientID: "flat", KeyPath: []string{"mcpServers", "c"}},
				{Name: "d", Transport: "http", URL: "https://d.example.com", ClientID: "fallback", KeyPath: []string{"mcpServers", "d"}},
			},
		},
		{
			name:   "managed by prefix",
			format: apply.JSON,
			text:   `{"mcpServers":{"ours":{"command":"x","env":{"K":"v"}},"theirs":{"command":"y"}}}`,
			tables: mcpServers,
			managed: [][]string{
				{"mcpServers", "ours", "env", "K"},
				{"mcpServers", "theirs2"},
			},
			want: []Server{
				{Name: "ours", Transport: "stdio", Command: "x", Env: map[string]string{"K": "v"}, Managed: true, KeyPath: []string{"mcpServers", "ours"}},
				{Name: "theirs", Transport: "stdio", Command: "y", KeyPath: []string{"mcpServers", "theirs"}},
			},
		},
		{
			name:   "no table",
			format: apply.JSON,
			text:   `{"other":{}}`,
			tables: mcpServers,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc, err := apply.Parse(tc.format, tc.text)
			if err != nil {
				t.Fatal(err)
			}
			got := readServers(doc, tc.tables, tc.managed)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("servers (-want +got):\n%s", diff)
			}
		})
	}
}
