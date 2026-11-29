package cli

import (
	"strings"
	"testing"
)

// TestDoctorDryRunNeedsFix: -n only previews fixes, so without -fix it is a
// usage error, like -yes.
func TestDoctorDryRunNeedsFix(t *testing.T) {
	t.Parallel()
	d, out, errb, _ := fixEnv(t, "agents.toml", fixTOML)
	if code := runDoctorFixed(t, d, "-n"); code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	if out.Len() != 0 || !strings.Contains(errb.String(), "-n needs -fix") {
		t.Errorf("stdout %q stderr %q", out, errb)
	}
}
