package config

import (
	"slices"
	"testing"
)

func TestSecretKey(t *testing.T) {
	t.Parallel()
	for key, want := range map[string]bool{
		"mcp.servers.a.env.X":                        true,
		"mcp.servers.a.headers.Authorization":        true,
		"mcp.servers.a.oauth.client_id":              true,
		"mcp.servers.a.oauth.callback_port":          false,
		"mcp.servers.a.url":                          false,
		"mcp.workspaces.w.servers.a.env.X":           true,
		"mcp.workspaces.w.servers.a.headers.H":       true,
		"mcp.workspaces.w.servers.a.oauth.client_id": true,
		"mcp.workspaces.w.path":                      false,
		"models.default":                             false,
	} {
		if got := SecretKey(key); got != want {
			t.Errorf("SecretKey(%q) = %v, want %v", key, got, want)
		}
	}
}

func TestSecrets(t *testing.T) {
	t.Parallel()
	c := &Config{}
	c.MCP.Servers = map[string]MCPServer{
		"a": {
			URL:     "https://x",
			Env:     map[string]string{"T": "lit-env", "R": "${REF}"},
			Headers: map[string]string{"H": "lit-hdr"},
			OAuth:   OAuth{ClientID: "lit-id"},
		},
	}
	c.MCP.Workspaces = map[string]Workspace{
		"w": {Servers: map[string]MCPServer{"b": {Env: map[string]string{"T": "ws-env", "E": ""}}}},
	}
	want := []string{"lit-env", "lit-hdr", "lit-id", "ws-env"}
	if got := Secrets(c); !slices.Equal(got, want) {
		t.Errorf("Secrets = %v, want %v", got, want)
	}
}
