package apply

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// Overlapping secrets, where neither contains the other, merge into one mark:
// no tail of the second one survives.
func TestReplaceSecretsMergesOverlaps(t *testing.T) {
	t.Parallel()
	const a, b = "XXXXsecretOVL1", "secretOVL1YYYYTAIL" // gitleaks:allow (fake redaction-test fixture)
	for _, tc := range []struct{ name, text, want string }{
		{"overlap", "XXXXsecretOVL1YYYYTAIL", redactedMark},
		{"overlap in text", "--k=XXXXsecretOVL1YYYYTAIL;", "--k=" + redactedMark + ";"},
		{"adjacent", a + b, redactedMark},
		{"contained", "pre " + b + " post", "pre " + redactedMark + " post"},
		{"separate", a + " " + b, redactedMark + " " + redactedMark},
		{"none", "nothing here", "nothing here"},
	} {
		if got := replaceSecrets(tc.text, []string{a, b}); got != tc.want {
			t.Errorf("%s: replaceSecrets(%q) = %q, want %q", tc.name, tc.text, got, tc.want)
		}
	}
	if got := NewSecretSet([]string{a, b}).Mask("XXXXsecretOVL1YYYYTAIL"); got != redactedMark {
		t.Errorf("Mask = %q, want %q", got, redactedMark)
	}
}

// FuzzMaskText masks a document that holds a secret in a string, an array
// item and a comment, and checks that no panic occurs and that the secret
// does not survive in the output. In a normal run only the seeds run.
func FuzzMaskText(f *testing.F) {
	for _, seed := range []string{"tokenvalue", "a b+c&d=e%20", "uni\u00e9\u20ac", "#hash", "1234567890", "short"} {
		for fmtID := range uint8(3) {
			f.Add(fmtID, seed)
		}
	}
	templates := []struct {
		f    Format
		text string
	}{
		{TOML, "a = \"%s\"\n# note %s\nb = ['%s']\n"},
		{JSONC, "{\"a\": \"%s\", // %s\n \"b\": [\"%s\"]}\n"},
		{YAML, "a: \"%s\" # %s\nb:\n  - '%s'\n"},
	}
	f.Fuzz(func(t *testing.T, fmtID uint8, tail string) {
		if !utf8.ValidString(tail) || strings.ContainsFunc(tail, func(r rune) bool { return r < ' ' || r == '\\' || r == 0x7f || r == '"' || r == '\'' }) {
			return // the decoders replace invalid bytes and read escapes: the secret would not be the decoded value
		}
		tpl := templates[int(fmtID)%len(templates)]
		secret := "Zq9" + tail
		set := newSecretSet(nil, []string{secret})
		m := scalarMasker{
			str: func(path []string, v string) (string, bool) { return set.maskAt(path, v), false },
			scalar: func(_ []string, raw string) string {
				if set.Known(raw) {
					return redactedMark
				}
				return ""
			},
			comment: set.Mask,
		}
		text := strings.ReplaceAll(tpl.text, "%s", secret)
		if _, err := parseLive(tpl.f, text); err != nil {
			return // not a document of this format: callers never mask it
		}
		out, err := maskText(tpl.f, text, m)
		if err != nil {
			return
		}
		if strings.Contains(out, secret) {
			t.Errorf("secret survives in %q", out)
		}
	})
}
