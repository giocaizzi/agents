package apply

import "slices"

// SecretPath reports whether the key path of a native file addresses a value
// that holds a secret: a leaf of the env or headers table of an MCP server,
// or its OAuth client id, in any of the shapes the native files use (a server
// table under mcpServers, mcp_servers, servers or, in opencode's legacy
// layout, mcp itself).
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
// file: the server name follows it. opencode's legacy layout holds the servers
// straight under mcp.
func isServerTable(key string) bool {
	return key == "mcpServers" || key == "mcp_servers" || key == "servers" || key == "mcp"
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
