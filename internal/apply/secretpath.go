package apply

import (
	"slices"
	"strings"
)

// SecretPath reports whether the key path of a native file addresses a value
// that holds a secret: a leaf of the env or headers table of an MCP server,
// or its OAuth client id, in any of the shapes the native files use (a server
// table under mcpServers, mcp_servers or servers).
func SecretPath(path []string) bool {
	for i, key := range path {
		if !isServerTable(key) {
			continue
		}
		// path[i+1] is the server name.
		rest := path[min(i+2, len(path)):]
		switch {
		case len(rest) == 2 && slices.Contains([]string{"env", "environment", "headers", "http_headers"}, rest[0]):
			return true
		case len(rest) == 2 && rest[0] == "oauth" && (rest[1] == "clientId" || rest[1] == "client_id"):
			return true
		case len(rest) == 1 && rest[0] == "oauthClientId":
			return true
		}
	}
	return false
}

// isServerTable reports whether key names a table of MCP servers in a native
// file: the server name follows it.
func isServerTable(key string) bool {
	return key == "mcpServers" || key == "mcp_servers" || key == "servers"
}

func pathKey(path []string) string { return strings.Join(path, "\x00") }

// secretPaths returns the key paths, joined by pathKey, whose value is a
// literal secret of t: at a secret position, in the managed content or in
// any of texts, with a value in Literal (or at a path where the managed
// content holds one, so a rotated previous value is covered). Every proper
// prefix of such a path is included, so an inline table that holds one is
// masked whole.
func (t Target) secretPaths(texts ...string) map[string]bool {
	out := map[string]bool{}
	if len(t.Literal) == 0 {
		return out
	}
	managedPaths := map[string]bool{}
	if doc, err := normalize(t.Managed); err == nil {
		walkSecrets(doc, nil, func(path []string, v string) {
			if slices.Contains(t.Literal, v) {
				managedPaths[pathKey(path)] = true
			}
		})
	}
	add := func(path []string) {
		for n := 1; n <= len(path); n++ {
			out[pathKey(path[:n])] = true
		}
	}
	for _, text := range texts {
		doc, err := parseLive(t.Format, text)
		if err != nil {
			continue
		}
		walkSecrets(doc, nil, func(path []string, v string) {
			if slices.Contains(t.Literal, v) || managedPaths[pathKey(path)] {
				add(path)
			}
		})
	}
	for k := range managedPaths {
		add(strings.Split(k, "\x00"))
	}
	return out
}

// walkSecrets calls visit with the path and value of every string leaf at a
// secret position of doc.
func walkSecrets(doc any, path []string, visit func(path []string, v string)) {
	switch n := doc.(type) {
	case *Object:
		for _, k := range n.Keys {
			walkSecrets(n.Values[k], append(slices.Clone(path), k), visit)
		}
	case string:
		if SecretPath(path) {
			visit(path, n)
		}
	}
}
