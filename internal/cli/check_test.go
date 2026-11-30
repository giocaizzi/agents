package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const claudeConfig = `schema_version = 1
harnesses = ["claude"]
`

func TestCheck_Ok(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	p := e.writeConfig(t, claudeConfig)
	if code := e.run("check", "-file", p); code != 0 {
		t.Fatalf("exit = %d, out = %s, err = %s", code, e.out, e.errOut)
	}
}

func TestCheck_ValidationError(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	p := e.writeConfig(t, claudeConfig+"[models]\ndefault = \"missing\"\n")
	if code := e.run("check", "-file", p); code != 1 {
		t.Fatalf("exit = %d, out = %s", code, e.out)
	}
	if !strings.Contains(e.out.String(), "models.default") {
		t.Errorf("out = %q", e.out)
	}

	if code := e.run("check", "-json", "-file", p); code != 1 {
		t.Fatalf("json exit = %d", code)
	}
	var got struct {
		Findings []map[string]string `json:"findings"`
	}
	if err := json.Unmarshal(e.out.Bytes(), &got); err != nil {
		t.Fatalf("%v: %s", err, e.out)
	}
	want := []map[string]string{{
		"where":    "models.default",
		"message":  `tier "missing" is not declared under models.tiers`,
		"severity": "error",
	}}
	if diff := cmp.Diff(want, got.Findings); diff != "" {
		t.Errorf("findings (-want +got):\n%s", diff)
	}
}

func TestCheck_JsonWithNoFindingsIsAnEmptyList(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	p := e.writeConfig(t, claudeConfig)
	if code := e.run("check", "-json", "-file", p); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if got := strings.Join(strings.Fields(e.out.String()), ""); got != `{"findings":[]}` {
		t.Errorf("out = %s", got)
	}
}

func TestCheck_Stdin(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, claudeConfig)
	if code := e.run("check", "-file", "-"); code != 0 {
		t.Fatalf("exit = %d, out = %s, err = %s", code, e.out, e.errOut)
	}
}

func TestCheck_LoadError(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	p := e.writeConfig(t, "bogus = 1\n")
	if code := e.run("check", "-file", p); code != 1 || e.errOut.Len() == 0 {
		t.Fatalf("exit = %d, stderr = %q", code, e.errOut)
	}
}

func TestCheck_BadFlag(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	if code := e.run("check", "-nope"); code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
}

func TestCheck_LiveDrift(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	p := e.writeConfig(t, claudeConfig)
	if code := e.run("check", "-live", "-file", p); code != 1 || !strings.Contains(e.out.String(), "differs from what apply would write (create)") {
		t.Fatalf("before apply: exit = %d, out = %s", code, e.out)
	}
	if code := e.run("apply", "-file", p); code != 0 {
		t.Fatalf("apply exit = %d, err = %s", code, e.errOut)
	}
	if code := e.run("check", "-live", "-file", p); code != 0 {
		t.Fatalf("after apply: exit = %d, out = %s", code, e.out)
	}
	if err := os.WriteFile(filepath.Join(e.home, ".claude", "settings.json"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := e.run("check", "-live", "-file", p); code != 1 || !strings.Contains(e.out.String(), "(update)") {
		t.Fatalf("after edit: exit = %d, out = %s", code, e.out)
	}
}

// readOnlySandboxConfig sets sandbox_mode = read-only, which Claude's
// on/off sandbox approximates by turning the sandbox on, with a note.
const readOnlySandboxConfig = claudeConfig + "[autonomy]\nsandbox_mode = \"read-only\"\n"

func TestNotes_PrintedAsNoteAndReportedAsInfo(t *testing.T) {
	t.Parallel()
	t.Run("apply -n prints note: on stderr and not as a warning", func(t *testing.T) {
		t.Parallel()
		e := newStdEnv(t, "")
		p := e.writeConfig(t, readOnlySandboxConfig)
		if code := e.run("apply", "-n", "-file", p); code != 0 {
			t.Fatalf("exit = %d, err = %s", code, e.errOut)
		}
		if !strings.Contains(e.errOut.String(), "note: ") || strings.Contains(e.errOut.String(), "warning: note") {
			t.Errorf("stderr = %q, want a note: line and no 'warning: note'", e.errOut)
		}
	})
	t.Run("render prints note: on stderr", func(t *testing.T) {
		t.Parallel()
		e := newStdEnv(t, "")
		p := e.writeConfig(t, readOnlySandboxConfig)
		if code := e.run("render", "-file", p); code != 0 {
			t.Fatalf("exit = %d, err = %s", code, e.errOut)
		}
		if !strings.Contains(e.errOut.String(), "note: ") {
			t.Errorf("stderr = %q, want a note: line", e.errOut)
		}
	})
	t.Run("check reports the note as an info finding, not a warning", func(t *testing.T) {
		t.Parallel()
		assertReadOnlyNoteIsInfo(t)
	})
}

func assertReadOnlyNoteIsInfo(t *testing.T) {
	t.Helper()
	e := newStdEnv(t, "")
	p := e.writeConfig(t, readOnlySandboxConfig)
	if code := e.run("check", "-json", "-file", p); code != 0 {
		t.Fatalf("exit = %d, out = %s", code, e.out)
	}
	var got struct {
		Findings []map[string]string `json:"findings"`
	}
	if err := json.Unmarshal(e.out.Bytes(), &got); err != nil {
		t.Fatalf("%v: %s", err, e.out)
	}
	found := false
	for _, f := range got.Findings {
		if strings.Contains(f["message"], "read-only") {
			found = true
			if f["severity"] != "info" {
				t.Errorf("read-only finding severity = %q, want info: %v", f["severity"], f)
			}
		}
	}
	if !found {
		t.Errorf("no read-only note among findings: %v", got.Findings)
	}
}

// TestCheck_WarnsPruneOnANarrowedRun: install.prune with a selection from
// -harnesses or AGENTS_HARNESSES warns that apply will refuse to prune.
func TestCheck_WarnsPruneOnANarrowedRun(t *testing.T) {
	t.Parallel()
	const msg = "prune is refused when -harnesses or AGENTS_HARNESSES narrows the run"
	for name, tc := range map[string]struct {
		env  string
		args []string
		want bool
	}{
		"config": {},
		"flag":   {args: []string{"-harnesses", "claude"}, want: true},
		"env":    {env: "claude", want: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newStdEnv(t, "")
			p := e.writeConfig(t, "schema_version = 1\nharnesses = [\"claude\", \"codex\"]\n[install]\nenabled = false\nprune = true\n")
			getenv := e.deps.Getenv
			e.deps.Getenv = func(k string) string {
				if k == "AGENTS_HARNESSES" {
					return tc.env
				}
				return getenv(k)
			}
			if code := e.run(append([]string{"check", "-json", "-file", p}, tc.args...)...); code != 0 {
				t.Fatalf("exit = %d, out = %s, err = %s", code, e.out, e.errOut)
			}
			var got struct {
				Findings []map[string]string `json:"findings"`
			}
			if err := json.Unmarshal(e.out.Bytes(), &got); err != nil {
				t.Fatalf("%v: %s", err, e.out)
			}
			warned := slices.ContainsFunc(got.Findings, func(f map[string]string) bool {
				return f["where"] == "install.prune" && f["message"] == msg && f["severity"] == "warning"
			})
			if warned != tc.want {
				t.Errorf("warned = %v, want %v; findings = %v", warned, tc.want, got.Findings)
			}
		})
	}
}
