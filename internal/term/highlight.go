package term

import (
	"io"
	"strconv"
	"strings"
)

// HighlightTOML writes src with TOML syntax colouring: table headers blue,
// keys mauve, strings green, comments dim, numbers and booleans cyan. It is a
// line-based approximation, not a parser, and only inserts escapes: with an
// empty Style the output equals src byte for byte.
func (s Style) HighlightTOML(w io.Writer, src string) {
	s.highlight(w, src, '=', false)
}

// HighlightYAML is HighlightTOML for YAML: keys that open a nested block are
// blue, leaf keys mauve.
func (s Style) HighlightYAML(w io.Writer, src string) {
	s.highlight(w, src, ':', true)
}

func (s Style) highlight(w io.Writer, src string, sep byte, yaml bool) {
	var b strings.Builder
	for line := range strings.SplitAfterSeq(src, "\n") {
		body, nl := strings.CutSuffix(line, "\n")
		b.WriteString(s.highlightLine(body, sep, yaml))
		if nl {
			b.WriteByte('\n')
		}
	}
	_, _ = io.WriteString(w, b.String())
}

func (s Style) highlightLine(line string, sep byte, yaml bool) string {
	trimmed := strings.TrimLeft(line, " \t")
	indent := line[:len(line)-len(trimmed)]
	switch {
	case trimmed == "":
		return line
	case trimmed[0] == '#':
		return indent + s.D + trimmed + s.O
	case !yaml && trimmed[0] == '[':
		head, comment := splitComment(trimmed)
		bare := strings.TrimRight(head, " \t")
		out := indent + s.B + bare + s.O + head[len(bare):]
		if comment != "" {
			out += s.D + comment + s.O
		}
		return out
	}
	items := 0
	if yaml {
		for strings.HasPrefix(trimmed, "- ") {
			items++
			trimmed = strings.TrimLeft(trimmed[2:], " ")
		}
	}
	prefix := strings.Repeat("- ", items)
	i := keyEnd(trimmed, sep, yaml)
	if i < 0 {
		return indent + prefix + s.highlightValue(trimmed)
	}
	key, rest := trimmed[:i], trimmed[i:]
	gap := key[len(strings.TrimRight(key, " \t")):]
	key = key[:len(key)-len(gap)]
	color := s.M
	if yaml {
		if v, _ := splitComment(rest[1:]); strings.TrimSpace(v) == "" {
			color = s.B
		}
	}
	return indent + prefix + color + key + s.O + gap + string(rest[0]) + s.highlightValue(rest[1:])
}

// keyEnd returns the index of the key separator outside quotes, or -1. YAML
// needs the colon to end the line or be followed by a space.
func keyEnd(s string, sep byte, yaml bool) int {
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == '\\' && quote == '"' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '#' && (i == 0 || s[i-1] == ' '):
			return -1
		case c == sep:
			if yaml && i+1 < len(s) && s[i+1] != ' ' {
				continue
			}
			return i
		}
	}
	return -1
}

// splitComment splits s at a comment start outside quotes.
func splitComment(s string) (code, comment string) {
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == '\\' && quote == '"' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '#' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t'):
			return s[:i], s[i:]
		}
	}
	return s, ""
}

// highlightValue colours strings, a trailing comment, numbers and booleans.
func (s Style) highlightValue(v string) string {
	code, comment := splitComment(v)
	var b strings.Builder
	for i := 0; i < len(code); {
		c := code[i]
		switch {
		case c == '"' || c == '\'':
			j := quoteEnd(code, i)
			b.WriteString(s.G + code[i:j] + s.O)
			i = j
		case isWordByte(c):
			j := i
			for j < len(code) && isWordByte(code[j]) {
				j++
			}
			word := code[i:j]
			if isScalarLiteral(word) && (i == 0 || strings.IndexByte(" \t[{,", code[i-1]) >= 0) {
				word = s.C + word + s.O
			}
			b.WriteString(word)
			i = j
		default:
			b.WriteByte(c)
			i++
		}
	}
	if comment != "" {
		b.WriteString(s.D + comment + s.O)
	}
	return b.String()
}

// quoteEnd returns the index after the quoted string that starts at s[i].
func quoteEnd(s string, i int) int {
	q := s[i]
	j := i + 1
	for j < len(s) && s[j] != q {
		if q == '"' && s[j] == '\\' {
			j++
		}
		j++
	}
	return min(j+1, len(s))
}

func isWordByte(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || c == '.' || c == '+' || c == '-'
}

func isScalarLiteral(w string) bool {
	if w == "true" || w == "false" {
		return true
	}
	_, err := strconv.ParseFloat(strings.ReplaceAll(w, "_", ""), 64)
	return err == nil
}
