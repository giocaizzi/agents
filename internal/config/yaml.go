package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"go.yaml.in/yaml/v4"
)

// Config file formats.
const (
	formatTOML = "toml"
	formatYAML = "yaml"
)

// maxYAMLNodes bounds the nodes one document may expand to, aliases included,
// so a self-multiplying anchor cannot exhaust memory.
const maxYAMLNodes = 1_000_000

// lineIndex maps a key path to the 1-based YAML line of its key.
type lineIndex map[string]int

func pathKey(path []string) string { return strings.Join(path, "\x00") }

// line returns the line of the deepest indexed prefix of key, or 0.
func (ix lineIndex) line(key []string) int {
	for n := len(key); n > 0; n-- {
		if l, ok := ix[pathKey(key[:n])]; ok {
			return l
		}
	}
	return 0
}

// parseYAML reads one YAML document and converts it to the map a TOML file
// decodes to: string keys, int64 and float64 numbers, null values dropped,
// anchors, aliases and merge keys resolved. The index names the line of every
// key path.
func parseYAML(path string, data []byte) (map[string]any, lineIndex, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return map[string]any{}, lineIndex{}, nil
		}
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	var extra yaml.Node
	switch err := dec.Decode(&extra); {
	case err == nil:
		line := extra.Line
		if line == 0 && len(extra.Content) > 0 {
			line = extra.Content[0].Line
		}
		return nil, nil, fmt.Errorf("%s:%d: a config file holds one YAML document; remove the second one", path, line)
	case !errors.Is(err, io.EOF):
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	root := &doc
	if root.Kind == yaml.DocumentNode {
		if len(root.Content) == 0 {
			return map[string]any{}, lineIndex{}, nil
		}
		root = root.Content[0]
	}
	c := &yamlConv{path: path, lines: lineIndex{}}
	if root.Kind == yaml.ScalarNode && root.ShortTag() == "!!null" {
		return map[string]any{}, c.lines, nil
	}
	if root.Kind != yaml.MappingNode && !(root.Kind == yaml.AliasNode && root.Alias != nil && root.Alias.Kind == yaml.MappingNode) {
		return nil, nil, c.errAt(root, "the top level must be a mapping")
	}
	v, err := c.value(root, nil)
	if err != nil {
		return nil, nil, err
	}
	m, _ := v.(map[string]any)
	return m, c.lines, nil
}

type yamlConv struct {
	path  string
	lines lineIndex
	nodes int
}

func (c *yamlConv) errAt(n *yaml.Node, format string, args ...any) error {
	return fmt.Errorf("%s:%d: %s", c.path, n.Line, fmt.Sprintf(format, args...))
}

func (c *yamlConv) value(n *yaml.Node, path []string) (any, error) {
	if c.nodes++; c.nodes > maxYAMLNodes {
		return nil, c.errAt(n, "the document expands to more than %d nodes", maxYAMLNodes)
	}
	switch n.Kind {
	case yaml.AliasNode:
		if n.Alias == nil {
			return nil, c.errAt(n, "alias %q has no anchor", n.Value)
		}
		return c.value(n.Alias, path)
	case yaml.MappingNode:
		return c.mapping(n, path)
	case yaml.SequenceNode:
		out := make([]any, 0, len(n.Content))
		for i, e := range n.Content {
			sub := append(path[:len(path):len(path)], strconv.Itoa(i))
			c.lines[pathKey(sub)] = e.Line
			v, err := c.value(e, sub)
			if err != nil {
				return nil, err
			}
			if v == nil {
				return nil, c.errAt(e, "null is not allowed in a list")
			}
			out = append(out, v)
		}
		return out, nil
	case yaml.ScalarNode:
		return c.scalar(n)
	default:
		return nil, c.errAt(n, "unsupported YAML node")
	}
}

func (c *yamlConv) mapping(n *yaml.Node, path []string) (map[string]any, error) {
	out := make(map[string]any, len(n.Content)/2)
	var merges []*yaml.Node
	for i := 0; i+1 < len(n.Content); i += 2 {
		if k := n.Content[i]; k.Kind == yaml.ScalarNode && k.ShortTag() == "!!merge" {
			merges = append(merges, n.Content[i+1])
		}
	}
	// Merge sources first, the earliest winning; explicit keys override them.
	for i := len(merges) - 1; i >= 0; i-- {
		srcs := []*yaml.Node{merges[i]}
		if merges[i].Kind == yaml.SequenceNode {
			srcs = merges[i].Content
		}
		for j := len(srcs) - 1; j >= 0; j-- {
			src := srcs[j]
			if src.Kind == yaml.AliasNode && src.Alias != nil {
				src = src.Alias
			}
			if src.Kind != yaml.MappingNode {
				return nil, c.errAt(srcs[j], "a merge key needs a mapping or a list of mappings")
			}
			m, err := c.mapping(src, path)
			if err != nil {
				return nil, err
			}
			for k, v := range m {
				out[k] = v
			}
		}
	}
	seen := make(map[string]bool, len(n.Content)/2)
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if k.Kind == yaml.AliasNode && k.Alias != nil {
			k = k.Alias
		}
		if k.Kind == yaml.ScalarNode && k.ShortTag() == "!!merge" {
			continue
		}
		if k.Kind != yaml.ScalarNode || k.ShortTag() != "!!str" {
			return nil, c.errAt(n.Content[i], "mapping keys must be strings; quote the key")
		}
		if seen[k.Value] {
			return nil, c.errAt(n.Content[i], "duplicate key %q", k.Value)
		}
		seen[k.Value] = true
		sub := append(path[:len(path):len(path)], k.Value)
		c.lines[pathKey(sub)] = n.Content[i].Line
		val, err := c.value(v, sub)
		if err != nil {
			return nil, err
		}
		if val == nil {
			delete(out, k.Value)
			continue
		}
		out[k.Value] = val
	}
	return out, nil
}

func (c *yamlConv) scalar(n *yaml.Node) (any, error) {
	switch n.ShortTag() {
	case "!!null":
		return nil, nil //nolint:nilnil // null means unset
	case "!!timestamp":
		return nil, c.errAt(n, "%q is a YAML timestamp; quote the value", n.Value)
	}
	var v any
	if err := n.Decode(&v); err != nil {
		return nil, c.errAt(n, "%v", trimYAML(err))
	}
	switch t := v.(type) {
	case int:
		return int64(t), nil
	case int64:
		return t, nil
	case uint64:
		if t > math.MaxInt64 {
			return nil, c.errAt(n, "%s does not fit a 64-bit integer; quote the value", n.Value)
		}
		return int64(t), nil
	case float64, bool, string:
		return t, nil
	case nil:
		return nil, nil //nolint:nilnil // null means unset
	default:
		return nil, c.errAt(n, "unsupported value %q (%T); quote the value", n.Value, v)
	}
}

func trimYAML(err error) string {
	return strings.TrimPrefix(err.Error(), "yaml: ")
}

// decodeYAMLStrict runs the strict TOML decode on the converted map and maps
// every error back to the YAML line of its key.
func decodeYAMLStrict(path string, m map[string]any, lines lineIndex) error {
	_, err := decodeStrict(m)
	if err == nil {
		return nil
	}
	if sm, ok := errors.AsType[*toml.StrictMissingError](err); ok {
		errs := make([]error, 0, len(sm.Errors))
		for i := range sm.Errors {
			key := sm.Errors[i].Key()
			errs = append(errs, yamlKeyError(path, lines.line(key), "unknown key %q", strings.Join(key, ".")))
		}
		return errors.Join(errs...)
	}
	if de, ok := errors.AsType[*toml.DecodeError](err); ok {
		msg := strings.ReplaceAll(strings.TrimPrefix(de.Error(), "toml: "), "TOML ", "YAML ")
		if strings.HasSuffix(msg, "of type string") {
			msg += "; quote the value"
		}
		return yamlKeyError(path, lines.line(de.Key()), "%s", msg)
	}
	return fmt.Errorf("%s: %w", path, err)
}

func yamlKeyError(path string, line int, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	if line == 0 {
		return fmt.Errorf("%s: %s", path, msg)
	}
	return fmt.Errorf("%s:%d: %s", path, line, msg)
}
