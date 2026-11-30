package apply

import (
	"io/fs"
	"slices"
	"unicode/utf8"
)

// Format is the on-disk syntax of a Target.
type Format int

// Supported formats.
const (
	JSON Format = iota
	JSONC
	TOML
	YAML
	Text
)

// formats lists every Format in the order of its manifest name.
func formats() []Format { return []Format{JSON, JSONC, TOML, YAML, Text} }

func formatName(f Format) string {
	switch f {
	case JSON:
		return "json"
	case JSONC:
		return "jsonc"
	case TOML:
		return "toml"
	case YAML:
		return "yaml"
	case Text:
		return "text"
	}
	return ""
}

func parseFormat(name string) (Format, bool) {
	for _, f := range formats() {
		if formatName(f) == name {
			return f, true
		}
	}
	return 0, false
}

// Target is one native file and the keys agents manages in it.
type Target struct {
	Owner   string     // harness name, for messages and Engine.Retire
	Path    string     // absolute
	Format  Format     // syntax of the file
	Managed any        // JSON/JSONC/TOML: map[string]any or *Object (ordered); Text: string (whole file content)
	Union   [][]string // key paths whose arrays merge as a union (live elements kept, managed ones appended when new)
	// Legacy lists key paths of a known earlier manager, deleted only on the
	// first apply of this path (no manifest entry yet): a one-time migration.
	// Every later deletion comes from the manifest, never from this list.
	Legacy [][]string
	// Sensitive holds expanded secret values this target carries; diffs
	// print them redacted, wherever they occur in the text.
	Sensitive []string
	// Literal holds the secret values this target carries at a classified key
	// (MCP env, headers, OAuth client id). They may be short, so they are
	// redacted only as whole scalars, never inside other words.
	Literal   []string
	Mode      fs.FileMode // mode for a new file; 0 means 0o600
	CheckOnly bool        // never written: compared only (drift)
}

// holdsSecrets reports whether the target carries a secret value, so its file
// is kept private (0600).
func (t Target) holdsSecrets() bool { return len(t.Sensitive) > 0 || len(t.Literal) > 0 }

// wholeSecrets returns the secrets of t that a text body, which has no
// structure to mask, redacts wherever they occur: the expanded ones and the
// literal ones of at least MinSubstringSecret characters.
func (t Target) wholeSecrets() []string {
	out := slices.Clone(t.Sensitive)
	for _, v := range t.Literal {
		if utf8.RuneCountInString(v) >= MinSubstringSecret {
			out = append(out, v)
		}
	}
	return out
}

// Redact replaces the secrets of t in text, the managed content of t in its
// format, with «redacted»: the value at a secret position, whether or not t
// knows it as a secret (it may come through harness settings), and the long
// secrets inside args items and URLs. Nothing else is rewritten.
func (t Target) Redact(text string) string {
	if t.Format == Text {
		return redact(text, t.wholeSecrets())
	}
	doc, err := parseLive(t.Format, text)
	if err != nil {
		return t.redactUnparsed(text)
	}
	set := newSecretSet(slices.Concat(t.Literal, t.Sensitive, secretValues(doc)), t.Sensitive)
	out, err := maskText(t.Format, text, scalarMasker{
		scalar: func(path []string, raw string) string {
			if _, ok := secretPos(path); ok || set.Known(raw) {
				return redactedMark
			}
			return ""
		},
		comment: set.Mask,
		str: func(path []string, v string) (string, bool) {
			if _, ok := secretPos(path); ok {
				return redactedMark, true
			}
			return set.maskAt(path, v), false
		},
	})
	if err != nil {
		return t.redactUnparsed(text)
	}
	return out
}

// redactUnparsed redacts a body that could not be parsed, so its scalars
// cannot be located: the literal secrets as whole strings and every long or
// expanded secret wherever it occurs.
func (t Target) redactUnparsed(text string) string {
	return redact(maskWhole(t.Format, text, t.Literal, redactedMark), t.wholeSecrets())
}

// Status is the outcome for one Target.
type Status string

// Possible statuses.
const (
	StatusCreate    Status = "create"
	StatusUpdate    Status = "update"
	StatusDelete    Status = "delete" // a file agents made and no longer produces
	StatusUnchanged Status = "unchanged"
	StatusDrift     Status = "drift"   // CheckOnly target differs, or a file agents wrote was edited and is left alone
	StatusRefused   Status = "refused" // symlink target that is not CheckOnly
)

// Result reports what happened to one Target. Results of files that the
// manifest lists but the run no longer produces follow the targets' results.
type Result struct {
	Target Target
	Status Status
	Diff   string // unified diff of the change; set only when diffs were requested and the file changes
	Err    error
}
