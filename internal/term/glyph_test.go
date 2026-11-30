package term_test

import (
	"bytes"
	"testing"

	"github.com/giocaizzi/agents/internal/term"
)

func TestGlyph(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		style term.Style
		kind  term.Kind
		want  string
	}{
		{"ok colour", tagged, term.OK, "<g>✓</>"},
		{"warn colour", tagged, term.Warn, "<y>!</>"},
		{"err colour", tagged, term.Err, "<r>✗</>"},
		{"skip colour", tagged, term.Skip, "<d>–</>"},
		{"info colour", tagged, term.Info, "<c>i</>"},
		{"ok plain keeps glyph", term.Style{}, term.OK, "✓"},
		{"err plain keeps glyph", term.Style{}, term.Err, "✗"},
		{"ok ascii", term.Style{ASCII: true}, term.OK, "ok"},
		{"warn ascii", term.Style{ASCII: true}, term.Warn, "!"},
		{"err ascii", term.Style{ASCII: true}, term.Err, "x"},
		{"skip ascii", term.Style{ASCII: true}, term.Skip, "-"},
		{"info ascii", term.Style{ASCII: true}, term.Info, "i"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.style.Glyph(tt.kind); got != tt.want {
				t.Errorf("Glyph = %q, want %q", got, tt.want)
			}
		})
	}
}

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestNewStyleASCIIOnlyOnDumb(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	if got := term.NewStyle(&buf, env(map[string]string{"TERM": "dumb"})); got != (term.Style{ASCII: true}) {
		t.Errorf("TERM=dumb: got %+v, want empty colours with ASCII", got)
	}
	for name, e := range map[string]map[string]string{"no color": {"NO_COLOR": "1"}, "non-tty": {}} {
		if got := term.NewStyle(&buf, env(e)); got != (term.Style{}) {
			t.Errorf("%s: got %+v, want empty Style with Unicode glyphs", name, got)
		}
	}
}
