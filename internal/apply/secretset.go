package apply

import (
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// MinSubstringSecret is the shortest secret, in characters (runes), that is
// also redacted inside the items of an MCP server's args and inside its URL.
// A shorter one is redacted only at its key position, so it cannot alter
// unrelated words.
const MinSubstringSecret = 8

// scalarMasker decides what stands in for the values of a document. It never
// sees a key, and the structure of the document never changes.
type scalarMasker struct {
	// path returns the mark that replaces the whole value at path (any value
	// that is not an object), or "" to look inside it.
	path func(path []string) string
	// str returns the replacement of the string v at path. whole says the
	// result is a mark that replaces the scalar as a double-quoted string;
	// otherwise it is the new decoded text, written in the original quoting.
	str func(path []string, v string) (out string, whole bool)
	// scalar returns the mark that replaces the non-string scalar written raw
	// (a number, a boolean) at path, or "" to keep it; nil keeps them all.
	scalar func(path []string, raw string) string
	// comment returns the comment text with its secrets replaced; nil keeps
	// the comments.
	comment func(text string) string
}

// scalarMark returns the mark for a non-string scalar, or "".
func (m scalarMasker) scalarMark(path []string, raw string) string {
	if m.scalar == nil {
		return ""
	}
	return m.scalar(path, raw)
}

// SecretSet holds the secret values to mask inside strings: the literal ones of
// at least MinSubstringSecret characters, which are replaced inside the items
// of an MCP server's args and inside its URL, and the expanded ones, of any
// length, which are replaced inside every string value.
type SecretSet struct {
	args, anywhere *strings.Replacer
	known          map[string]bool // the secrets of args, as written
}

// NewSecretSet returns the set of the secrets that are long enough to be
// masked inside args items and URLs.
func NewSecretSet(secrets []string) SecretSet { return newSecretSet(secrets, nil) }

func newSecretSet(args, anywhere []string) SecretSet {
	// The literal secrets need MinSubstringSecret characters; the expanded
	// ones are masked whatever their length.
	long := slices.DeleteFunc(slices.Clone(args), func(s string) bool {
		return utf8.RuneCountInString(s) < MinSubstringSecret
	})
	all := slices.Concat(long, anywhere)
	known := make(map[string]bool, len(all))
	for _, s := range all {
		known[s] = s != ""
	}
	return SecretSet{args: replacerOf(all), anywhere: replacerOf(anywhere), known: known}
}

// Known reports whether v, the text of a non-string scalar, is a whole secret
// of the set.
func (s SecretSet) Known(v string) bool { return s.known[v] }

// replacerOf returns a replacer of the non-empty secrets, in the forms a
// decoded string can hold them (raw, query and path escaped), longest first;
// nil when there are none.
func replacerOf(secrets []string) *strings.Replacer {
	var pairs []string
	for _, s := range secrets {
		if s == "" {
			continue
		}
		for _, f := range []string{s, url.QueryEscape(s), url.PathEscape(s)} {
			if !slices.Contains(pairs, f) {
				pairs = append(pairs, f)
			}
		}
	}
	if len(pairs) == 0 {
		return nil
	}
	slices.SortStableFunc(pairs, func(a, b string) int { return len(b) - len(a) })
	args := make([]string, 0, 2*len(pairs))
	for _, p := range pairs {
		args = append(args, p, redactedMark)
	}
	return strings.NewReplacer(args...)
}

// Mask returns v, an item of an MCP server's args or its URL, with every
// secret of the set replaced by «redacted».
func (s SecretSet) Mask(v string) string {
	if s.args == nil {
		return v
	}
	return s.args.Replace(v)
}

// maskAt returns v, the string at path of a native file, with the secrets
// that apply there replaced: the long ones inside args and URLs, the expanded
// ones everywhere.
func (s SecretSet) maskAt(path []string, v string) string {
	r := s.anywhere
	if substringPath(path) {
		r = s.args
	}
	if r == nil {
		return v
	}
	return r.Replace(v)
}

// substringPath reports whether the key path of a native file addresses a
// string where a long secret may be written inside other text: the URL of an
// MCP server (the key a native table holds it in is url, httpUrl or serverUrl) and the items of its args (opencode writes the command and its
// args in one array: every item after the first).
func substringPath(path []string) bool {
	for i, key := range path {
		if !isServerTable(key) {
			continue
		}
		rest := path[min(i+2, len(path)):]
		switch {
		case len(rest) == 1 && slices.Contains([]string{"url", "httpUrl", "serverUrl"}, rest[0]):
			return true
		case len(rest) == 2 && rest[0] == "args":
			return true
		case len(rest) == 2 && rest[0] == "command":
			n, err := strconv.Atoi(rest[1])
			return err == nil && n > 0
		}
	}
	return false
}
