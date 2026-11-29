package config_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/giocaizzi/agents/internal/config"
)

func TestReviewYAMLRecursiveMerge(t *testing.T) {
	t.Parallel()
	if os.Getenv("AGENTS_REVIEW_YAML_CHILD") == "1" {
		// Make a parser recursion bug fail in milliseconds, not at the runtime's 1 GiB limit.
		debug.SetMaxStack(128 << 10)
		for _, tt := range []struct {
			name string
			yaml string
		}{
			{name: "self merge", yaml: "ui: &self\n  <<: *self\n"},
			{name: "merge list", yaml: "ui: &self\n  <<: [*self]\n"},
			{name: "ancestor merge", yaml: "&root\nui:\n  <<: *root\n"},
			{name: "mapping alias", yaml: "ui: &self\n  theme: *self\n"},
			{name: "sequence alias", yaml: "harnesses: &self [*self]\n"},
			{name: "merge sequence alias", yaml: "ui:\n  <<: &self [*self]\n"},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				_, err := config.Load(config.Options{
					Getenv: func(string) string { return "" }, Home: t.TempDir(), GOOS: "linux",
					ConfigPath: "cycle.yaml",
					ReadFile:   func(string) ([]byte, error) { return []byte(tt.yaml), nil },
				})
				if err == nil || !strings.Contains(err.Error(), "cycle.yaml:") || !strings.Contains(err.Error(), "recursive") {
					t.Fatalf("recursive YAML error = %v, want a located cycle error", err)
				}
			})
		}
		return
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestReviewYAMLRecursiveMerge$")
	cmd.Env = append(os.Environ(), "AGENTS_REVIEW_YAML_CHILD=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		if bytes.Contains(out, []byte("stack overflow")) {
			t.Fatalf("recursive merge crashes instead of returning a config error: %v (stack overflow)", err)
		}
		t.Fatalf("parser subprocess: %v\n%s", err, out)
	}
}

func TestReviewYAMLMergeExpansionBudget(t *testing.T) {
	t.Parallel()
	var source strings.Builder
	source.WriteString("models:\n  tiers:\n    base: &a0 {}\n")
	// Empty mappings expand only through merge sources: no scalar values can
	// accidentally account for this exponential traversal.
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&source, "    tier%d: &a%d {<<: [*a%d, *a%d]}\n", i, i, i-1, i-1)
	}
	_, err := config.Load(config.Options{
		Getenv: func(string) string { return "" }, Home: t.TempDir(), GOOS: "linux",
		ConfigPath: "expansion.yaml",
		ReadFile:   func(string) ([]byte, error) { return []byte(source.String()), nil },
	})
	if err == nil || !strings.Contains(err.Error(), "expansion.yaml:") || !strings.Contains(err.Error(), "expands to more than") {
		t.Fatalf("merge expansion error = %v, want a located expansion limit error", err)
	}
}
