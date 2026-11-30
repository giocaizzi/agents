package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/giocaizzi/agents/internal/term"
)

// writeJSON writes v as the one JSON document of a -json run: indented two
// spaces, no HTML escaping, a trailing newline.
func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return fmt.Errorf("encode json: %w", err)
	}
	return nil
}

// nonNil returns s, or an empty slice when s is nil, so JSON prints [] and
// never null.
func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// indent runs fn and writes what it prints two spaces deeper, so a KV block
// or a table sits under its section title (Section's content is indented four).
func indent(w io.Writer, fn func(io.Writer)) {
	var b strings.Builder
	fn(&b)
	for line := range strings.Lines(b.String()) {
		fmt.Fprint(w, "  "+line)
	}
}

// tty reports whether w is a terminal, through Deps.IsTTY when set. Raw-body
// screens (render, prompt show, config show) decorate only when it is true.
func (d Deps) tty(w io.Writer) bool {
	if d.IsTTY != nil {
		return d.IsTTY(w)
	}
	return term.IsTTY(w)
}

// fail reports a fatal error of command cmd as "✗ cmd: message" on stderr and
// returns exit code 1. It writes nothing to stdout, so a failed -json run
// leaves stdout empty.
func (d Deps) fail(cmd string, err error) int {
	return d.failCode(cmd, err, exitFindings)
}

// failCode is fail with another exit code, such as exitUsage.
func (d Deps) failCode(cmd string, err error, code int) int {
	st := term.NewStyle(d.Stderr, d.Getenv)
	fmt.Fprintf(d.Stderr, "%s %s: %v\n", st.Glyph(term.Err), cmd, err)
	return code
}

// usageFail reports a usage error as "✗ cmd: message", then the help of
// helpPath (with its flags when fs is set), and returns exitUsage.
func (d Deps) usageFail(cmd string, err error, helpPath string, fs *flag.FlagSet) int {
	d.failCode(cmd, err, exitUsage)
	fmt.Fprintln(d.Stderr)
	d.printHelp(d.Stderr, helpPath, fs)
	return exitUsage
}

// answerYes is the word for a true cell or a confirmed prompt.
const answerYes = "yes"

// kvSource is the key of a KV line that names where something comes from.
const kvSource = "source"
