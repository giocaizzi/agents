package apply

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A TOML file may hold the special floats inf and nan, which JSON cannot:
// a live file holding them applies, keeps them as written, and a managed
// value holding them is written back in TOML syntax.
func TestTOMLSpecialFloats(t *testing.T) {
	t.Parallel()
	live := "a = inf\nb = -inf\nc = nan\nd = +inf\ne = 1.5\n[x]\nf = [inf, -nan]\n"
	managed := map[string]any{"m": map[string]any{"pos": math.Inf(1), "neg": math.Inf(-1), "nan": math.NaN(), "s": "v"}}
	dir := t.TempDir()
	path := filepath.Join(dir, "c.toml")
	if err := os.WriteFile(path, []byte(live), 0o600); err != nil {
		t.Fatal(err)
	}
	tg := Target{Path: path, Format: TOML, Managed: managed}
	res := runOne(t, engineIn(dir), tg)
	if res.Err != nil {
		t.Fatalf("apply: %v", res.Err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(got), live) {
		t.Errorf("live keys rewritten:\n%s", got)
	}
	for _, want := range []string{"pos = inf", "neg = -inf", "nan = nan"} {
		if !strings.Contains(string(got), want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	// A second apply finds nothing to change: nan equals nan here.
	if res := runOne(t, engineIn(dir), tg); res.Err != nil || res.Status != StatusUnchanged {
		t.Errorf("second apply = %s, %v; want unchanged", res.Status, res.Err)
	}
}
