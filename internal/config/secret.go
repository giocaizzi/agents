package config

import (
	"slices"
	"strings"
)

// SecretKey reports whether the dotted config key holds a value that must not
// be printed: the env and headers values and the OAuth client id of an MCP
// server, global (mcp.servers.<name>...) or workspace
// (mcp.workspaces.<ws>.servers.<name>...). It is the one classifier behind
// every redaction of literal config values.
func SecretKey(key string) bool {
	rest, ok := strings.CutPrefix(key, "mcp.servers.")
	if !ok {
		var ws string
		ws, ok = strings.CutPrefix(key, "mcp.workspaces.")
		if !ok {
			return false
		}
		_, rest, ok = strings.Cut(ws, ".servers.")
		if !ok {
			return false
		}
	}
	return strings.Contains(rest, ".env.") || strings.Contains(rest, ".headers.") ||
		strings.HasSuffix(rest, ".oauth.client_id")
}

// SecretValues returns, sorted and without duplicates, the non-empty values
// among the headers, env and OAuth client id of the MCP server configured at
// base (for example "mcp.servers.docs") that SecretKey marks as secret. A
// value holding a ${VAR} reference is left out: it is a reference, and its
// expansion is tracked separately.
func SecretValues(base string, headers, env map[string]string, clientID string) []string {
	var out []string
	add := func(key, v string) {
		if v != "" && !strings.Contains(v, "${") && SecretKey(key) {
			out = append(out, v)
		}
	}
	for k, v := range headers {
		add(base+".headers."+k, v)
	}
	for k, v := range env {
		add(base+".env."+k, v)
	}
	add(base+".oauth.client_id", clientID)
	slices.Sort(out)
	return slices.Compact(out)
}

// Secrets returns the literal secret values of every MCP server in c,
// global and workspace, sorted and without duplicates.
func Secrets(c *Config) []string {
	var out []string
	for name, s := range c.MCP.Servers {
		out = append(out, SecretValues("mcp.servers."+name, s.Headers, s.Env, s.OAuth.ClientID)...)
	}
	for ws, w := range c.MCP.Workspaces {
		for name, s := range w.Servers {
			out = append(out, SecretValues("mcp.workspaces."+ws+".servers."+name, s.Headers, s.Env, s.OAuth.ClientID)...)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
