package term

import (
	"fmt"
	"io"
	"strings"
)

// Heading writes the screen heading "agents <cmd> — <subtitle>" in bold blue,
// then meta dim after it when not empty, then a blank line.
func (s Style) Heading(w io.Writer, cmd, subtitle, meta string) {
	title := "agents " + cmd
	if subtitle != "" {
		title += " — " + subtitle
	}
	fmt.Fprintf(w, "%s%s%s", s.B, title, s.O)
	if meta != "" {
		fmt.Fprintf(w, "   %s%s%s", s.D, meta, s.O)
	}
	fmt.Fprint(w, "\n\n")
}

// Section writes a section title in bold blue, indented two spaces. Its
// content is indented four; the caller writes one blank line between sections.
func (s Style) Section(w io.Writer, title string) {
	fmt.Fprintf(w, "  %s%s%s\n", s.B, title, s.O)
}

// KV writes an aligned "key  value" block indented two spaces, keys dim.
func (s Style) KV(w io.Writer, pairs [][2]string) {
	kw := 0
	for _, p := range pairs {
		kw = max(kw, Width(p[0]))
	}
	for _, p := range pairs {
		fmt.Fprintf(w, "  %s%s%s  %s\n", s.D, Pad(p[0], kw), s.O, p[1])
	}
}

// Empty writes the empty state: a green "✓ msg" line, or a dim "none" when
// msg is empty.
func (s Style) Empty(w io.Writer, msg string) {
	if msg == "" {
		fmt.Fprintf(w, "  %snone%s\n", s.D, s.O)
		return
	}
	fmt.Fprintf(w, "  %s %s\n", s.Glyph(OK), msg)
}

// Summary writes the dim footer "3 ok · 1 warning · 0 errors".
func (s Style) Summary(w io.Writer, ok, warn, errs int) {
	plural := func(n int, one, many string) string {
		if n == 1 {
			return fmt.Sprintf("%d %s", n, one)
		}
		return fmt.Sprintf("%d %s", n, many)
	}
	parts := []string{
		fmt.Sprintf("%d ok", ok),
		plural(warn, "warning", "warnings"),
		plural(errs, "error", "errors"),
	}
	fmt.Fprintf(w, "  %s%s%s\n", s.D, strings.Join(parts, " · "), s.O)
}
