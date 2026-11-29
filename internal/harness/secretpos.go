package harness

import (
	"reflect"
	"slices"

	"github.com/giocaizzi/agents/internal/apply"
)

// secretsIn returns the values among secrets that managed holds at a
// classified key position: a leaf of the env or headers table of an MCP
// server, or its OAuth client id, in any native shape. Values elsewhere (a
// key, a type, an argument that happens to be equal) do not count.
func secretsIn(secrets []string, managed any) []string {
	if len(secrets) == 0 {
		return nil
	}
	var out []string
	walkSecretLeaves(managed, nil, func(v string) {
		if slices.Contains(secrets, v) && !slices.Contains(out, v) {
			out = append(out, v)
		}
	})
	return out
}

// walkSecretLeaves calls visit with every string of node at a secret
// position.
func walkSecretLeaves(node any, path []string, visit func(string)) {
	if v, ok := node.(string); ok {
		if apply.SecretPath(path) {
			visit(v)
		}
		return
	}
	for key, child := range entries(node) {
		walkSecretLeaves(child, append(slices.Clone(path), key), visit)
	}
}

// entries returns the children of a map-like managed node: an ordered
// object or a map with string keys. Anything else has none.
func entries(node any) map[string]any {
	switch n := node.(type) {
	case map[string]any:
		return n
	case *apply.Object:
		if n == nil {
			return nil
		}
		return n.Values
	}
	rv := reflect.ValueOf(node)
	if !rv.IsValid() || rv.Kind() != reflect.Map || rv.Type().Key().Kind() != reflect.String {
		return nil
	}
	out := make(map[string]any, rv.Len())
	for it := rv.MapRange(); it.Next(); {
		out[it.Key().String()] = it.Value().Interface()
	}
	return out
}
