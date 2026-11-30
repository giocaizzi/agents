package term

import (
	"bytes"
	"testing"
)

var tagged = Style{B: "<B>", M: "<M>", G: "<G>", C: "<C>", D: "<D>", O: "</>"}

const sampleTOML = "# files: a\n\nschema_version = 1\nharnesses = [\"claude\", 'codex']  # two\n\n[models.tiers.main]  # tier\nclaude = \"m1\"\nok = true\nlist = [\n  \"x\", # note\n  2.5,\n]\n"

const sampleYAML = "# c\nmodels:\n  default: \"main\"  # d\n  tiers:\n    - name: a\n      n: 3\nurl: http://x:80/y\nflag: false\n"

func render(f func(Style, *bytes.Buffer, string), s Style, src string) string {
	var b bytes.Buffer
	f(s, &b, src)
	return b.String()
}

func toml(s Style, b *bytes.Buffer, src string) { s.HighlightTOML(b, src) }
func yaml(s Style, b *bytes.Buffer, src string) { s.HighlightYAML(b, src) }

func TestHighlight_EmptyStyleIsIdentity(t *testing.T) {
	t.Parallel()
	for _, src := range []string{sampleTOML, sampleYAML, "", "no newline = 1", "[t]   \nk = 'a # b'   \n\n"} {
		if got := render(toml, Style{}, src); got != src {
			t.Errorf("toml: %q -> %q", src, got)
		}
		if got := render(yaml, Style{}, src); got != src {
			t.Errorf("yaml: %q -> %q", src, got)
		}
	}
}

func TestHighlightTOML_Primitives(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, src, want string }{
		{"comment", "# hi\n", "<D># hi</>\n"},
		{"table header", "[a.b]\n", "<B>[a.b]</>\n"},
		{"array of tables with comment", "[[a]]  # c\n", "<B>[[a]]</>  <D># c</>\n"},
		{"key and number", "n = 1\n", "<M>n</> = <C>1</>\n"},
		{"string and bool", "s = \"x # y\"\nb = true\n", "<M>s</> = <G>\"x # y\"</>\n<M>b</> = <C>true</>\n"},
		{"trailing comment", "k = 'v' # c\n", "<M>k</> = <G>'v'</> <D># c</>\n"},
		{"array", "a = [\"x\", 2]\n", "<M>a</> = [<G>\"x\"</>, <C>2</>]\n"},
		{"quoted key", "\"a.b\" = 1\n", "<M>\"a.b\"</> = <C>1</>\n"},
	}
	for _, tt := range tests {
		if got := render(toml, tagged, tt.src); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestHighlightYAML_Primitives(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, src, want string }{
		{"comment", "# hi\n", "<D># hi</>\n"},
		{"section key", "models:\n", "<B>models</>:\n"},
		{"leaf key string comment", "  d: \"main\"  # c\n", "  <M>d</>: <G>\"main\"</>  <D># c</>\n"},
		{"list item key", "  - n: 3\n", "  - <M>n</>: <C>3</>\n"},
		{"colon inside value", "u: http://x:80\n", "<M>u</>: http://x:80\n"},
		{"bool", "f: false\n", "<M>f</>: <C>false</>\n"},
	}
	for _, tt := range tests {
		if got := render(yaml, tagged, tt.src); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}
