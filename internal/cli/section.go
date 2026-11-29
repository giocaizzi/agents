package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/giocaizzi/agents/internal/apply"
	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/term"
)

// sectionRow is one leaf of the resolved config: its dotted key, compact JSON
// value and the layer that set it.
type sectionRow struct {
	Key    string          `json:"key"`
	Value  json.RawMessage `json:"value"`
	Origin string          `json:"origin"`
}

// sectionView is the -json document of a show screen.
type sectionView struct {
	Section string       `json:"section"`
	Keys    []sectionRow `json:"keys"`
}

func newSectionView(prefix string, rows []sectionRow) sectionView {
	return sectionView{Section: prefix, Keys: nonNil(rows)}
}

// sectionRows lists the leaves of the resolved config under prefix (all when
// empty), sorted by key. A key for which secret returns true carries the
// redacted mark instead of its value.
func sectionRows(r *config.Resolved, prefix string, secret func(key string) bool) ([]sectionRow, error) {
	raw, err := json.Marshal(r.Config)
	if err != nil {
		return nil, fmt.Errorf("marshal config: %w", err)
	}
	var tree map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&tree); err != nil {
		return nil, fmt.Errorf("decode config: %w", err)
	}
	if len(r.Config.Harnesses) == 0 {
		names := make([]any, 0, len(r.Harnesses))
		for _, h := range r.Harnesses {
			names = append(names, string(h))
		}
		tree["harnesses"] = names
	}
	var rows []sectionRow
	for _, key := range slices.Sorted(maps.Keys(r.Origin)) {
		if prefix != "" && key != prefix && !strings.HasPrefix(key, prefix+".") {
			continue
		}
		v, ok := lookup(tree, key)
		if !ok {
			continue
		}
		if secret != nil && secret(key) {
			v = apply.RedactedMark
		}
		val, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("format %s: %w", key, err)
		}
		rows = append(rows, sectionRow{Key: key, Value: val, Origin: r.Origin[key]})
	}
	return rows, nil
}

// renderSection writes a titled block with one aligned line per row: key
// relative to prefix, value, dim origin.
func renderSection(w io.Writer, st term.Style, title string, rows []sectionRow, prefix string) {
	st.Section(w, title)
	if len(rows) == 0 {
		fmt.Fprint(w, "  ")
		st.Empty(w, "")
		return
	}
	keys := make([]string, len(rows))
	vals := make([]string, len(rows))
	kw, vw := 0, 0
	for i, row := range rows {
		keys[i] = sanitize(strings.TrimPrefix(strings.TrimPrefix(row.Key, prefix), "."))
		vals[i] = sanitize(string(row.Value))
		kw = max(kw, term.Width(keys[i]))
		vw = max(vw, term.Width(vals[i]))
	}
	for i, row := range rows {
		fmt.Fprintf(w, "    %s%s%s  %s  %s%s%s\n", st.M, term.Pad(keys[i], kw), st.O,
			term.Pad(vals[i], vw), st.D, sanitize(row.Origin), st.O)
	}
}

// mcpSecret reports whether key holds a value that must not be printed: the
// env and headers values and the OAuth client id of an MCP server, global or
// workspace.
func mcpSecret(key string) bool {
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
