package harness

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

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

// walkSecretLeaves calls visit with the text of every string (not a
// reference) and number of node at or under a secret position (an array or
// table there is part of the secret).
func walkSecretLeaves(node any, path []string, visit func(string)) {
	walkLeaves(node, path, false, visit)
}

func walkLeaves(node any, path []string, under bool, visit func(string)) {
	under = under || apply.SecretPath(path)
	switch v := node.(type) {
	case nil, bool:
		return
	case string:
		if under && !isReference(v) {
			visit(v)
		}
		return
	case []any:
		for i, e := range v {
			walkLeaves(e, append(slices.Clone(path), strconv.Itoa(i)), under, visit)
		}
		return
	}
	if children := entries(node); children != nil {
		for key, child := range children {
			walkLeaves(child, append(slices.Clone(path), key), under, visit)
		}
		return
	}
	if under && isNumber(node) {
		visit(fmt.Sprint(node))
	}
}

// isReference reports whether v holds an environment reference (${VAR} or
// opencode's {env:VAR}) that the harness resolves itself: no secret.
func isReference(v string) bool {
	return strings.Contains(v, "${") || strings.Contains(v, "{env:")
}

// isNumber reports whether v is a Go or JSON number.
func isNumber(v any) bool {
	if _, ok := v.(json.Number); ok {
		return true
	}
	switch reflect.ValueOf(v).Kind() { //nolint:exhaustive // every other kind is no number
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return true
	}
	return false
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
