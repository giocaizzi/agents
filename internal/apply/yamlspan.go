package apply

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v4"
)

const (
	tagNull  = "!!null"
	tagStr   = "!!str"
	tagFloat = "!!float"
)

// parseYAML parses a YAML mapping document into the canonical *Object model,
// preserving key order. An empty or null YAML document parses as an empty
// Object.
func parseYAML(text string) (*Object, error) {
	if strings.TrimSpace(text) == "" {
		return NewObject(), nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return nil, fmt.Errorf("parse live file: %w", err)
	}
	if doc.Kind == 0 || len(doc.Content) == 0 {
		return NewObject(), nil
	}
	root := doc.Content[0]
	if root.Kind == yaml.ScalarNode && root.ShortTag() == tagNull {
		return NewObject(), nil
	}
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("live file is not an object at the top level")
	}
	v, err := yamlNodeToValue(root)
	if err != nil {
		return nil, fmt.Errorf("parse live file: %w", err)
	}
	obj, ok := v.(*Object)
	if !ok {
		return nil, errors.New("live file is not an object at the top level")
	}
	return obj, nil
}

//nolint:nilnil // a nil value is YAML null, not a missing result
func yamlNodeToValue(n *yaml.Node) (any, error) {
	if n == nil {
		return nil, nil
	}
	switch n.Kind {
	case yaml.AliasNode:
		return yamlNodeToValue(n.Alias)
	case yaml.DocumentNode:
		if len(n.Content) == 0 {
			return nil, nil //nolint:nilnil // empty document is null
		}
		return yamlNodeToValue(n.Content[0])
	case yaml.MappingNode:
		obj := NewObject()
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i].Value
			v, err := yamlNodeToValue(n.Content[i+1])
			if err != nil {
				return nil, err
			}
			obj.Set(k, v)
		}
		return obj, nil
	case yaml.SequenceNode:
		out := make([]any, 0, len(n.Content))
		for _, elem := range n.Content {
			v, err := yamlNodeToValue(elem)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	case yaml.ScalarNode:
		return yamlScalarToValue(n)
	default:
		return nil, fmt.Errorf("unsupported yaml node kind %d", n.Kind)
	}
}

// yamlSpecialFloat returns the YAML 1.2 core schema spelling of a special
// float of the document model (see specialFloat).
func yamlSpecialFloat(n json.Number) (string, bool) {
	switch n {
	case numInf:
		return ".inf", true
	case numNegInf:
		return "-.inf", true
	case numNaN:
		return ".nan", true
	}
	return "", false
}

//nolint:nilnil // a nil value is YAML null
func yamlScalarToValue(n *yaml.Node) (any, error) {
	switch n.ShortTag() {
	case tagNull:
		return nil, nil
	case "!!bool":
		var b bool
		if err := n.Decode(&b); err != nil {
			return nil, fmt.Errorf("decode yaml bool: %w", err)
		}
		return b, nil
	case "!!int":
		var i int64
		if err := n.Decode(&i); err == nil {
			return json.Number(strconv.FormatInt(i, 10)), nil
		}
		var u uint64
		if err := n.Decode(&u); err == nil {
			return json.Number(strconv.FormatUint(u, 10)), nil
		}
		return json.Number(n.Value), nil
	case tagFloat:
		var f float64
		if err := n.Decode(&f); err == nil {
			if sf, ok := specialFloat(f); ok {
				return sf, nil
			}
			return json.Number(strconv.FormatFloat(f, 'g', -1, 64)), nil
		}
		return json.Number(n.Value), nil
	case "!!timestamp":
		var t time.Time
		if err := n.Decode(&t); err == nil {
			return t, nil
		}
		return n.Value, nil
	default:
		return n.Value, nil
	}
}

// encodeYAML renders doc as two-space indented YAML ending in a newline.
func encodeYAML(doc *Object) (string, error) {
	n, err := valueToYAMLNode(doc)
	if err != nil {
		return "", err
	}
	return encodeYAMLNode(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{n}})
}

func encodeYAMLNode(doc *yaml.Node) (string, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return "", fmt.Errorf("encode yaml: %w", err)
	}
	if err := enc.Close(); err != nil {
		return "", fmt.Errorf("close yaml encoder: %w", err)
	}
	return buf.String(), nil
}

func valueToYAMLNode(v any) (*yaml.Node, error) {
	switch t := v.(type) {
	case *Object:
		n := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		if len(t.Keys) == 0 {
			n.Style = yaml.FlowStyle
			return n, nil
		}
		n.Content = make([]*yaml.Node, 0, 2*len(t.Keys))
		for _, k := range t.Keys {
			kn := &yaml.Node{Kind: yaml.ScalarNode, Tag: tagStr, Value: k}
			vn, err := valueToYAMLNode(t.Values[k])
			if err != nil {
				return nil, err
			}
			n.Content = append(n.Content, kn, vn)
		}
		return n, nil
	case []any:
		n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		if len(t) == 0 {
			n.Style = yaml.FlowStyle
			return n, nil
		}
		n.Content = make([]*yaml.Node, 0, len(t))
		for _, e := range t {
			en, err := valueToYAMLNode(e)
			if err != nil {
				return nil, err
			}
			n.Content = append(n.Content, en)
		}
		return n, nil
	case string:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: tagStr, Value: t}, nil
	case bool:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(t)}, nil
	case json.Number:
		if v, ok := yamlSpecialFloat(t); ok {
			return &yaml.Node{Kind: yaml.ScalarNode, Tag: tagFloat, Value: v}, nil
		}
		tag := tagFloat
		if _, err := t.Int64(); err == nil {
			tag = "!!int"
		}
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: string(t)}, nil
	case time.Time:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!timestamp", Value: t.Format(time.RFC3339Nano)}, nil
	case nil:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: tagNull, Value: "null"}, nil
	default:
		return nil, fmt.Errorf("yaml cannot hold a %T", v)
	}
}

// patchYAML edits a live YAML document AST in place so unmanaged keys, key
// order, and comments survive.
func patchYAML(src string, live, merged *Object) (string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
		return "", fmt.Errorf("scan yaml: %w", err)
	}
	if doc.Kind == 0 || len(doc.Content) == 0 ||
		(doc.Content[0].Kind == yaml.ScalarNode && doc.Content[0].ShortTag() == tagNull) {
		return encodeYAML(merged)
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return "", errors.New("live file is not an object at the top level")
	}
	if err := patchYAMLMapping(root, live, merged); err != nil {
		return "", err
	}
	return encodeYAMLNode(&doc)
}

func patchYAMLMapping(m *yaml.Node, live, merged *Object) error {
	seen := make(map[string]bool, len(m.Content)/2)
	next := make([]*yaml.Node, 0, len(m.Content))
	for i := 0; i+1 < len(m.Content); i += 2 {
		kn, vn := m.Content[i], m.Content[i+1]
		k := kn.Value
		mv, keep := merged.Values[k]
		if !keep {
			continue
		}
		seen[k] = true
		lv := live.Values[k]
		if equal(lv, mv) {
			next = append(next, kn, vn)
			continue
		}
		nv, err := patchYAMLValue(vn, lv, mv)
		if err != nil {
			return err
		}
		next = append(next, kn, nv)
	}
	for _, k := range merged.Keys {
		if seen[k] {
			continue
		}
		kn := &yaml.Node{Kind: yaml.ScalarNode, Tag: tagStr, Value: k}
		vn, err := valueToYAMLNode(merged.Values[k])
		if err != nil {
			return err
		}
		next = append(next, kn, vn)
	}
	m.Content = next
	if len(m.Content) == 0 {
		m.Style = yaml.FlowStyle
	} else {
		m.Style = 0
	}
	return nil
}

// patchYAMLValue returns the node for a changed value: the live node edited in
// place when both sides are mappings, else a fresh node that keeps the live
// comments.
func patchYAMLValue(vn *yaml.Node, lv, mv any) (*yaml.Node, error) {
	lo, lok := lv.(*Object)
	mo, mok := mv.(*Object)
	if lok && mok && vn.Kind == yaml.MappingNode {
		if err := patchYAMLMapping(vn, lo, mo); err != nil {
			return nil, err
		}
		return vn, nil
	}
	nv, err := valueToYAMLNode(mv)
	if err != nil {
		return nil, err
	}
	nv.LineComment = vn.LineComment
	nv.FootComment = vn.FootComment
	return nv, nil
}

// maskYAML masks the values of src through m, so a diff shows the structure
// without the values. The document is re-encoded.
func maskYAML(src string, m scalarMasker) (string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
		return "", fmt.Errorf("scan yaml: %w", err)
	}
	if doc.Kind == 0 || len(doc.Content) == 0 {
		return src, nil
	}
	root := doc.Content[0]
	if root.Kind == yaml.MappingNode {
		maskYAMLMapping(root, nil, m)
	}
	if m.comment != nil {
		maskYAMLComments(&doc, m.comment)
	}
	return encodeYAMLNode(&doc)
}

// maskYAMLComments rewrites the comments of n and its descendants through f.
func maskYAMLComments(n *yaml.Node, f func(string) string) {
	n.HeadComment = f(n.HeadComment)
	n.LineComment = f(n.LineComment)
	n.FootComment = f(n.FootComment)
	for _, c := range n.Content {
		maskYAMLComments(c, f)
	}
}

func maskYAMLMapping(n *yaml.Node, path []string, m scalarMasker) {
	for i := 0; i+1 < len(n.Content); i += 2 {
		maskYAMLValue(n, i+1, appendPath(path, n.Content[i].Value), m)
	}
}

// maskYAMLValue masks the value at n.Content[i], at path.
func maskYAMLValue(n *yaml.Node, i int, path []string, m scalarMasker) {
	vn := n.Content[i]
	if vn.Kind == yaml.MappingNode && len(vn.Content) > 0 {
		maskYAMLMapping(vn, path, m)
		return
	}
	if mk := m.path(path); mk != "" {
		n.Content[i] = &yaml.Node{Kind: yaml.ScalarNode, Tag: tagStr, Style: yaml.DoubleQuotedStyle, Value: mk}
		return
	}
	switch {
	case vn.Kind == yaml.SequenceNode:
		for j := range vn.Content {
			maskYAMLValue(vn, j, appendPath(path, strconv.Itoa(j)), m)
		}
	case vn.Kind == yaml.ScalarNode && vn.ShortTag() == tagStr:
		out, whole := m.str(path, vn.Value)
		switch {
		case whole:
			n.Content[i] = &yaml.Node{Kind: yaml.ScalarNode, Tag: tagStr, Style: yaml.DoubleQuotedStyle, Value: out}
		case out != vn.Value:
			vn.Value = out
		}
	case vn.Kind == yaml.ScalarNode:
		if mk := m.scalarMark(path, vn.Value); mk != "" {
			n.Content[i] = &yaml.Node{Kind: yaml.ScalarNode, Tag: tagStr, Style: yaml.DoubleQuotedStyle, Value: mk}
		}
	}
}
