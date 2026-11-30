package cli

import (
	"slices"
	"testing"

	"github.com/giocaizzi/agents/internal/apply"
)

func TestRedactNativeURL(t *testing.T) {
	t.Parallel()
	m := apply.RedactedMark
	secrets := apply.NewSecretSet([]string{"hunter2-literal"})
	tests := []struct{ name, in, want string }{
		{"plain", "https://mcp.example.com/mcp", "https://mcp.example.com/mcp"},
		{"password", "https://user:pw@mcp.example.com/mcp", "https://user:" + m + "@mcp.example.com/mcp"},
		{"user only", "https://user@mcp.example.com/", "https://user@mcp.example.com/"},
		{"query", "https://h/p?api_key=abc&flag&x=1", "https://h/p?api_key=" + m + "&flag&x=" + m},
		{"fragment", "https://h/p#tok", "https://h/p"},
		{"all", "https://u:p@h:8443/p?a=b#f", "https://u:" + m + "@h:8443/p?a=" + m},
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
