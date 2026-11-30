package cli_test

import (
	"strings"
	"testing"
)

// Rotating a literal secret keeps a diff that names the key and reveals no
// value: «redacted» on the old side, «redacted, changed» on the new one.
func TestRotatedLiteralSecretsShowKey(t *testing.T) {
	t.Parallel()
	const oldV, newV = "old-S3CRET", "new-S3CRET"
	config := func(v, harness string) string {
		return `schema_version = 1
harnesses = ["` + harness + `"]
[mcp.servers.docs]
url = "https://docs.example.com/mcp"
headers = { Authorization = "Bearer ` + v + `" }
oauth = { client_id = "id-` + v + `", callback_port = 8765 }
[mcp.servers.local]
command = "local-server"
env = { TOKEN = "` + v + `" }
`
	}
	for _, harness := range []string{"claude", "codex"} {
		for _, args := range [][]string{{"apply", "-n"}, {"apply", "-n", "-json"}} {
			t.Run(harness+" "+strings.Join(args, " "), func(t *testing.T) {
				t.Parallel()
				e := newStdEnv(t, "")
				if code := e.run("apply", "-file", e.writeConfig(t, config(oldV, harness))); code != 0 {
					t.Fatalf("apply exit = %d, stderr = %s", code, e.errOut)
				}
				cfg := e.writeConfig(t, config(newV, harness))
				if code := e.run(append(args, "-file", cfg)...); code != 0 {
					t.Fatalf("exit = %d, stderr = %s", code, e.errOut)
				}
				checkRotatedOutput(t, e.out.String(), e.errOut.String())
			})
		}
	}
}

func checkRotatedOutput(t *testing.T, out, errOut string) {
	t.Helper()
	assertNoLiterals(t, "stdout", out, "S3CRET")
	assertNoLiterals(t, "stderr", errOut, "S3CRET")
	for _, want := range []string{"Authorization", "TOKEN", "«redacted, changed»", "«redacted»"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if n := strings.Count(out, "«redacted, changed»"); n != 3 {
		t.Errorf("%d changed marks, want 3 (env, header, client id):\n%s", n, out)
	}
}
