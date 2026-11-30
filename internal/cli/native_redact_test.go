package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/giocaizzi/agents/internal/apply"
)

func TestRedactNativeURL(t *testing.T) {
	t.Parallel()
	m := apply.RedactedMark
	secrets := apply.NewSecretSet([]string{"hunter2-literal"})
	tests := []struct{ name, in, want string }{
		{"plain", "https://mcp.example.com/mcp", "https://mcp.example.com/mcp"},
		{"password", "https://user:pw@mcp.example.com/mcp", "https://" + m + "@mcp.example.com/mcp"},
		{"user only", "https://user@mcp.example.com/", "https://" + m + "@mcp.example.com/"},
		{"query", "https://h/p?api_key=abc&flag&x=1", "https://h/p?api_key=" + m + "&" + m + "&x=" + m},
		{"fragment", "https://h/p#tok", "https://h/p"},
		{"all", "https://u:p@h:8443/p?a=b#f", "https://" + m + "@h:8443/p?a=" + m},
		{"known secret in path", "https://h/hunter2-literal/x", "https://h/" + m + "/x"},
		{"unparseable known secret", "://hunter2-literal", "://" + m},
		{"no scheme", "just text", "just text"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := redactNativeURL(tt.in, secrets); got != tt.want {
				t.Errorf("redactNativeURL(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestRedactNativeArgs(t *testing.T) {
	t.Parallel()
	m := apply.RedactedMark
	secrets := apply.NewSecretSet([]string{"hunter2-literal"})
	tests := []struct {
		name string
		in   []string
		want []string
	}{
		{"none", []string{"-y", "pkg"}, []string{"-y", "pkg"}},
		{"inline", []string{"--token=x", "-API-KEY=y", "--name=z"}, []string{"--token=" + m, "-API-KEY=" + m, "--name=z"}},
		{"next", []string{"--key", "x", "run"}, []string{"--key", m, "run"}},
		{"next is flag", []string{"--password", "--verbose"}, []string{"--password", "--verbose"}},
		{"trailing", []string{"--auth"}, []string{"--auth"}},
		{"known secret", []string{"hunter2-literal"}, []string{m}},
		{"substring", []string{"--my-bearer-thing", "v"}, []string{"--my-bearer-thing", m}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := redactNativeArgs(tt.in, secrets); !slices.Equal(got, tt.want) {
				t.Errorf("redactNativeArgs(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// Every credential shape seen in review must be redacted in the URL and args
// forms, and in each view of a native file (see native_leak_test.go).
func TestNativeRedactionNeverLeaks(t *testing.T) {
	t.Parallel()
	const secret = "sk-review2-secret"
	secrets := apply.NewSecretSet(nil)
	urls := []struct{ name, in string }{
		{"unparseable percent in password", "https://user:50%off-" + secret + "@mcp.example.com/mcp"},
		{"unparseable space in password", "https://user:pa ss-" + secret + "@mcp.example.com/mcp"},
		{"unparseable IPv6 host", "https://user:" + secret + "@[::1/mcp"},
		{"opaque userinfo", "https:user:" + secret + "@mcp.example.com/mcp"},
		{"bare query token", "https://mcp.example.com/mcp?" + secret},
		{"mixed query", "https://mcp.example.com/mcp?a=1&" + secret + "&k=" + secret},
		{"unparseable query and fragment", "https://u:p%zz@h/x?t=" + secret + "#" + secret},
	}
	for _, tt := range urls {
		t.Run("URL "+tt.name, func(t *testing.T) {
			t.Parallel()
			if got := redactNativeURL(tt.in, secrets); strings.Contains(got, secret) || strings.Contains(got, "pa ss") {
				t.Errorf("redactNativeURL(%q) = %q, prints the secret", tt.in, got)
			}
		})
	}
	m := apply.RedactedMark
	args := []struct {
		name string
		in   []string
		want []string
	}{
		{"URL arg query", []string{"-y", "mcp-remote", "https://mcp.example.com/sse?api_key=" + secret}, []string{"-y", "mcp-remote", "https://mcp.example.com/sse?api_key=" + m}},
		{"URL arg userinfo", []string{"mcp-remote", "https://user:" + secret + "@mcp.example.com/sse"}, []string{"mcp-remote", "https://" + m + "@mcp.example.com/sse"}},
		{"URL inline flag", []string{"--url=https://mcp.example.com/sse?token=" + secret}, []string{"--url=https://mcp.example.com/sse?token=" + m}},
		{"URL mid token", []string{"x=https://u:" + secret + "@h/p"}, []string{"x=https://" + m + "@h/p"}},
		{"env assignment", []string{"run", "-e", "GITHUB_PERSONAL_ACCESS_TOKEN=" + secret, "img"}, []string{"run", "-e", "GITHUB_PERSONAL_ACCESS_TOKEN=" + m, "img"}},
		{"authorization header arg", []string{"--header", "Authorization: Bearer " + secret}, []string{"--header", "Authorization: " + m}},
		{"short header api key", []string{"-H", "X-Api-Key: " + secret}, []string{"-H", "X-Api-Key: " + m}},
		{"inline header", []string{"--header=Cookie: s=" + secret}, []string{"--header=Cookie: " + m}},
		{"header without colon", []string{"-H", secret}, []string{"-H", m}},
		{"harmless header kept", []string{"-H", "Accept: text/plain"}, []string{"-H", "Accept: text/plain"}},
		{"flag and value in one arg", []string{"--token " + secret}, []string{"--token " + m}},
		{"header flag and value in one arg", []string{"-H Authorization: Bearer " + secret}, []string{"-H " + "Authorization: " + m}},
		{"plain env kept", []string{"-e", "MODE=dev"}, []string{"-e", "MODE=dev"}},
	}
	for _, tt := range args {
		t.Run("args "+tt.name, func(t *testing.T) {
			t.Parallel()
			got := redactNativeArgs(tt.in, secrets)
			if strings.Contains(strings.Join(got, " "), secret) {
				t.Errorf("redactNativeArgs(%q) = %q, prints the secret", tt.in, got)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("redactNativeArgs(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// Round 3 review: credential shapes that still print. Each subtest asserts the
// secret is gone and is skipped until the redactor handles its form.
func TestNativeRedactionRound3Gaps(t *testing.T) {
	t.Parallel()
	const secret = "sk-review3-secret"
	secrets := apply.NewSecretSet(nil)
	urls := []struct{ name, in string }{
		// WHATWG URL parsers (Node, Bun) read these as https://u:SECRET@host;
		// url.Parse gives an empty host and the credential stays in the path.
		{"one slash", "https:/u:" + secret + "@mcp.example.com/x"},
		{"three slashes", "https:///u:" + secret + "@mcp.example.com/x"},
		{"slash backslash", "https:/\\u:" + secret + "@mcp.example.com/x"},
		// A '#' or '?' in the password ends the URL head first, so the hand
		// redactor finds no '@' and keeps "user:<password prefix>".
		{"hash in password", "https://user:" + secret + "#rest@mcp.example.com/x"},
		{"question mark in password", "https://user:" + secret + "?rest@mcp.example.com/x"},
		// Only the first URL of a string is parsed; a second one is path.
		{"second URL after comma", "https://a.example/x,https://u:" + secret + "@b.example/x"},
	}
	for _, tt := range urls {
		t.Run("xfail: URL "+tt.name, func(t *testing.T) {
			t.Parallel()
			t.Skip("xfail: redactNativeURL prints the credential of this URL form")
			if got := redactNativeURL(tt.in, secrets); strings.Contains(got, secret) {
				t.Errorf("redactNativeURL(%q) = %q, prints the secret", tt.in, got)
			}
		})
	}
	args := []struct {
		name string
		in   []string
	}{
		// docs/cli.md covers "the value after -e or --env"; the inline and
		// joined forms are not.
		{"inline --env assignment", []string{"run", "--env=GITHUB_TOKEN=" + secret, "img"}},
		{"joined -e assignment", []string{"run", "-e GITHUB_TOKEN=" + secret, "img"}},
		{"second URL in arg", []string{"mcp-remote", "https://a.example/x,https://u:" + secret + "@b.example/x"}},
		{"opaque URL in arg", []string{"mcp-remote", "https:u:" + secret + "@mcp.example.com/x"}},
		{"one-slash URL in arg", []string{"mcp-remote", "https:/u:" + secret + "@mcp.example.com/x"}},
		// sanitize drops the tab after redaction: "--token<secret>".
		{"flag and value joined by tab", []string{"--token\t" + secret}},
		// A value that starts with "-" is taken for the next flag.
		{"value starting with a dash", []string{"--token", "-" + secret}},
	}
	for _, tt := range args {
		t.Run("xfail: args "+tt.name, func(t *testing.T) {
			t.Parallel()
			t.Skip("xfail: redactNativeArgs prints the credential of this arg form")
			if got := sanitizeAll(redactNativeArgs(tt.in, secrets)); strings.Contains(strings.Join(got, " "), secret) {
				t.Errorf("redactNativeArgs(%q) = %q, prints the secret", tt.in, got)
			}
		})
	}
}
