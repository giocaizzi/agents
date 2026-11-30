package term_test

import (
	"bytes"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/giocaizzi/agents/internal/term"
)

var tagged = term.Style{B: "<b>", M: "<m>", R: "<r>", G: "<g>", Y: "<y>", C: "<c>", D: "<d>", O: "</>"}

func TestHeading(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, cmd, sub, meta string
		style                term.Style
		want                 string
	}{
		{
			"colour", "models", "tier list", "catalog 2026-11-20", tagged,
			"<b>agents models — tier list</>   <d>catalog 2026-11-20</>\n\n",
		},
		{"plain", "models", "tier list", "m", term.Style{}, "agents models — tier list   m\n\n"},
		{"bare", "doctor", "", "", term.Style{}, "agents doctor\n\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			tt.style.Heading(&buf, tt.cmd, tt.sub, tt.meta)
			if diff := cmp.Diff(tt.want, buf.String()); diff != "" {
				t.Errorf("Heading mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestSection(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	tagged.Section(&buf, "Native files")
	if diff := cmp.Diff("  <b>Native files</>\n", buf.String()); diff != "" {
		t.Errorf("Section mismatch (-want +got):\n%s", diff)
	}
	buf.Reset()
	term.Style{}.Section(&buf, "Native files")
	if diff := cmp.Diff("  Native files\n", buf.String()); diff != "" {
		t.Errorf("Section plain mismatch (-want +got):\n%s", diff)
	}
}

func TestKV(t *testing.T) {
	t.Parallel()
	pairs := [][2]string{{"owner", "agents"}, {"managed keys", "3"}}
	var buf bytes.Buffer
	tagged.KV(&buf, pairs)
	want := "  <d>owner       </>  agents\n  <d>managed keys</>  3\n"
	if diff := cmp.Diff(want, buf.String()); diff != "" {
		t.Errorf("KV mismatch (-want +got):\n%s", diff)
	}
	buf.Reset()
	term.Style{}.KV(&buf, pairs)
	want = "  owner         agents\n  managed keys  3\n"
	if diff := cmp.Diff(want, buf.String()); diff != "" {
		t.Errorf("KV plain mismatch (-want +got):\n%s", diff)
	}
}

func TestEmpty(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, msg string
		style     term.Style
		want      string
	}{
		{"message colour", "nothing to report", tagged, "  <g>✓</> nothing to report\n"},
		{"message plain", "nothing to report", term.Style{}, "  ✓ nothing to report\n"},
		{"none colour", "", tagged, "  <d>none</>\n"},
		{"none plain", "", term.Style{}, "  none\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			tt.style.Empty(&buf, tt.msg)
			if diff := cmp.Diff(tt.want, buf.String()); diff != "" {
				t.Errorf("Empty mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestSummary(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	tagged.Summary(&buf, 3, 1, 0)
	if diff := cmp.Diff("  <d>3 ok · 1 warning · 0 errors</>\n", buf.String()); diff != "" {
		t.Errorf("Summary mismatch (-want +got):\n%s", diff)
	}
	buf.Reset()
	term.Style{}.Summary(&buf, 0, 2, 1)
	if diff := cmp.Diff("  0 ok · 2 warnings · 1 error\n", buf.String()); diff != "" {
		t.Errorf("Summary plain mismatch (-want +got):\n%s", diff)
	}
}
