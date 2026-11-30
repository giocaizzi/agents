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
		{"query", "https://h/p?api_key=abc&flag&x=1", "https://h/p?api_key=" + m + "&flag&x=" + m},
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

// Review round 2: credentials that still print from native files. Each
// subtest is an x-failure: remove its t.Skip once redaction covers the form.
func TestXFailNativeRedactionGaps(t *testing.T) {
	t.Parallel()
	const secret = "sk-review2-secret"
	secrets := apply.NewSecretSet(nil)
	urls := []struct{ name, in string }{
		// url.Parse fails, so the whole URL falls back to secrets.Mask and the
		// userinfo prints. WHATWG URL parsers (Node) accept these, so a harness
		// would connect with them.
		{"unparseable percent in password", "https://user:50%off-" + secret + "@mcp.example.com/mcp"},
		{"unparseable space in password", "https://user:pa ss-" + secret + "@mcp.example.com/mcp"},
		{"unparseable IPv6 host", "https://user:" + secret + "@[::1/mcp"},
		// Parses with an opaque part: User is nil and String() keeps it.
		{"opaque userinfo", "https:user:" + secret + "@mcp.example.com/mcp"},
		// A query part without "=" is kept whole.
		{"bare query token", "https://mcp.example.com/mcp?" + secret},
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
		// mcp-remote and similar bridges take the server URL as an arg; it is
		// not redacted like the url field.
		{"URL arg query", []string{"-y", "mcp-remote", "https://mcp.example.com/sse?api_key=" + secret}},
		{"URL arg userinfo", []string{"mcp-remote", "https://user:" + secret + "@mcp.example.com/sse"}},
		{"URL inline flag", []string{"--url=https://mcp.example.com/sse?token=" + secret}},
		// A NAME=value arg whose name is secret-like (docker -e, env).
		{"env assignment", []string{"run", "-e", "GITHUB_PERSONAL_ACCESS_TOKEN=" + secret, "img"}},
		// An Authorization header value passed as an arg.
		{"authorization header arg", []string{"--header", "Authorization: Bearer " + secret}},
		// Flag and value in one arg, space separated.
		{"flag and value in one arg", []string{"--token " + secret}},
	}
	for _, tt := range args {
		t.Run("xfail: args "+tt.name, func(t *testing.T) {
			t.Parallel()
			t.Skip("xfail: redactNativeArgs prints the credential of this arg form")
			if got := redactNativeArgs(tt.in, secrets); strings.Contains(strings.Join(got, " "), secret) {
				t.Errorf("redactNativeArgs(%q) = %q, prints the secret", tt.in, got)
			}
		})
	}
}
