package cli_test

import (
	"slices"
	"testing"
)

// Flags after the harness names behave exactly like flags before them.
func TestHarnessFlagsAfterPositional(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name          string
		before, after []string
	}{
		{"install", []string{"harness", "install", "-n", "-method", "npm", "pi"}, []string{"harness", "install", "pi", "-n", "-method", "npm"}},
		{"install value flag last", []string{"harness", "install", "-n", "pi", "claude"}, []string{"harness", "install", "pi", "claude", "-n"}},
		{"remove", []string{"harness", "remove", "-n", "claude"}, []string{"harness", "remove", "claude", "-n"}},
		{"show", []string{"harness", "show", "-json", "claude"}, []string{"harness", "show", "claude", "-json"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e, p := showEnv(t)
			run := func(args []string) (int, string) {
				code := e.run(slices.Concat(args, []string{"-file", p})...)
				return code, e.out.String()
			}
			c1, o1 := run(tt.before)
			c2, o2 := run(tt.after)
			if c1 != c2 || o1 != o2 || o1 == "" {
				t.Errorf("codes %d %d\nbefore: %s\nafter: %s", c1, c2, o1, o2)
			}
		})
	}
}
