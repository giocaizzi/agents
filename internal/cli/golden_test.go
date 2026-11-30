package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// assertGolden compares got with testdata/<name>.golden. Run the package with
// -update to rewrite the file (the flag is shared with the other goldens).
// A golden is a colour-off screen, so it must hold no escape byte.
func assertGolden(t *testing.T, name, got string) {
	t.Helper()
	if strings.ContainsRune(got, '\x1b') {
		t.Fatalf("golden %s: output has an escape byte; render with an empty term.Style", name)
	}
	got = slashPaths(got)
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden (run with -update): %v", err)
	}
	if diff := cmp.Diff(strings.ReplaceAll(string(want), "\r\n", "\n"), got); diff != "" {
		t.Errorf("output differs from %s (-want +got):\n%s", path, diff)
	}
}

// slashPaths turns Windows path separators into slashes, so one golden holds
// the screen of every OS: goldens are written on Unix and hold no backslash.
// A JSON-escaped separator (\\) becomes one slash too.
func slashPaths(s string) string {
	if runtime.GOOS != "windows" {
		return s
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, `\\`, "/"), `\`, "/")
}

func TestAssertGolden(t *testing.T) {
	t.Parallel()
	assertGolden(t, "golden_selftest", "agents x\n\n  ✓ ok\n")
}

// screenPending lists the commands that have no golden screen test yet, with
// the unit that adds it. A unit deletes its entries when it adds
// testdata/screen_<command path with _>.golden.
// screenRaw lists commands that are raw or interactive by design.
var (
	screenPending = map[string]string{}
	screenRaw     = map[string]string{
		"config schema": "raw JSON schema by design",
		"prompt edit":   "interactive editor",
		"help":          "help tree, covered by help goldens",
	}
)

// leafPaths returns the path of every runnable command: those without
// subcommands and those that run a default one ("Without a subcommand, ...").
func leafPaths(n helpNode, prefix string) []string {
	var out []string
	if len(n.children) == 0 || strings.Contains(n.defaults, "Without a subcommand") {
		out = append(out, strings.TrimSpace(prefix))
	}
	for _, c := range n.children {
		out = append(out, leafPaths(c, prefix+" "+c.name)...)
	}
	return out
}

// TestEveryCommandHasScreenGolden fails when a command of the help tree has
// no golden screen and no allowlist entry, or an entry is stale.
func TestEveryCommandHasScreenGolden(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for _, path := range leafPaths(helpTree(), "") {
		seen[path] = true
		golden := filepath.Join("testdata", "screen_"+strings.ReplaceAll(path, " ", "_")+".golden")
		_, statErr := os.Stat(golden)
		hasGolden := statErr == nil
		reason, pending := screenPending[path]
		_, raw := screenRaw[path]
		switch {
		case hasGolden && (pending || raw):
			t.Errorf("%q has %s: remove its allowlist entry", path, golden)
		case !hasGolden && !pending && !raw:
			t.Errorf("%q has no golden screen: add %s via assertGolden, or list it in screenRaw with a reason", path, golden)
		case pending && reason == "":
			t.Errorf("%q: empty allowlist reason", path)
		}
	}
	for _, m := range []map[string]string{screenPending, screenRaw} {
		for path := range m {
			if !seen[path] {
				t.Errorf("allowlist entry %q is not a command of the help tree", path)
			}
		}
	}
}
