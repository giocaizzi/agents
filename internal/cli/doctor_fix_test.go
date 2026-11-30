package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/giocaizzi/agents/internal/doctor"
	"github.com/giocaizzi/agents/internal/term"
	usg "github.com/giocaizzi/agents/internal/usage"
)

const fixTOML = `# my agents
harnesses = ["claude"]

[models]
default = "driver"

[models.tiers.driver]
claude = "old-1" # the main model
`

const fixYAML = `# my agents
harnesses: [claude]
models:
  default: driver
  tiers:
    driver:
      claude: old-1 # the main model
`

// fixEnv is a doctor environment whose config (file name given, the extension
// picks the format) has one better-model finding. It returns the config path.
func fixEnv(t *testing.T, file, cfg string) (d Deps, out, errb *bytes.Buffer, cfgPath string) {
	t.Helper()
	d, out, errb, cache := doctorEnvConfig(t, "models-better", cfg)
	cfgPath = filepath.Join(d.Getenv("HOME"), file)
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	env := d.Getenv
	d.Getenv = func(k string) string {
		if k == "AGENTS_CONFIG" {
			return cfgPath
		}
		return env(k)
	}
	snaps := []usg.Snapshot{{
		Provider: "anthropic", Account: "acct", Harnesses: []string{"claude"},
		Plan:   usg.Plan{Kind: usg.KindIndividual, Billing: usg.BillingFlat, Payer: usg.PayerSelf, Name: "Max"},
		Status: usg.StatusOK, Source: "api", FetchedAt: usageNow,
	}}
	if err := writeUsageCache(cache, snaps, usageNow.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	return d, out, errb, cfgPath
}

// withTerminal gives d the stdin text and says whether it is a terminal.
func withTerminal(d Deps, stdin string, tty bool) Deps {
	d.Stdin = strings.NewReader(stdin)
	d.IsTTY = func(io.Writer) bool { return tty }
	return d
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestDoctorFixApplied(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ file, cfg string }{
		"toml": {"agents.toml", fixTOML},
		"yaml": {"agents.yaml", fixYAML},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d, out, errb, path := fixEnv(t, tc.file, tc.cfg)
			d = withTerminal(d, "y\n", true)
			if code := runDoctorFixed(t, d, "-fix"); code != 0 {
				t.Fatalf("exit = %d, stderr %q", code, errb)
			}
			// Only the value changed: the comments stay.
			want := strings.Replace(tc.cfg, "old-1", "new-2", 1)
			if diff := cmp.Diff(want, readFile(t, path)); diff != "" {
				t.Errorf("file (-want +got):\n%s", diff)
			}
			for _, w := range []string{"models.tiers.driver.claude", "old-1 → new-2"} {
				if !strings.Contains(out.String(), w) {
					t.Errorf("stdout lacks %q:\n%s", w, out)
				}
			}
			if !strings.Contains(errb.String(), "apply? [y/N]") {
				t.Errorf("no prompt on stderr: %q", errb)
			}
			if strings.Count(out.String(), "agents doctor") != 2 {
				t.Errorf("want the report and the remaining findings:\n%s", out)
			}
		})
	}
}

func TestDoctorFixDeclined(t *testing.T) {
	t.Parallel()
	d, out, _, path := fixEnv(t, "agents.toml", fixTOML)
	d = withTerminal(d, "n\n", true)
	if code := runDoctorFixed(t, d, "-fix"); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if got := readFile(t, path); got != fixTOML {
		t.Errorf("file changed:\n%s", got)
	}
	if !strings.Contains(out.String(), reasonDeclined) {
		t.Errorf("stdout lacks the declined reason:\n%s", out)
	}
}

func TestDoctorFixNoTerminal(t *testing.T) {
	t.Parallel()
	d, out, errb, path := fixEnv(t, "agents.toml", fixTOML)
	d = withTerminal(d, "y\n", false)
	if code := runDoctorFixed(t, d, "-fix"); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if got := readFile(t, path); got != fixTOML {
		t.Errorf("file changed:\n%s", got)
	}
	if !strings.Contains(out.String(), reasonNoTTY) || strings.Contains(errb.String(), "apply?") {
		t.Errorf("stdout %q stderr %q", out, errb)
	}
}

func TestDoctorFixDryRun(t *testing.T) {
	t.Parallel()
	d, out, errb, path := fixEnv(t, "agents.toml", fixTOML)
	d = withTerminal(d, "y\n", true)
	if code := runDoctorFixed(t, d, "-fix", "-n"); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if got := readFile(t, path); got != fixTOML {
		t.Errorf("file changed:\n%s", got)
	}
	if !strings.Contains(out.String(), `+claude = "new-2"`) || strings.Contains(errb.String(), "apply?") {
		t.Errorf("stdout %q stderr %q", out, errb)
	}
}

func TestDoctorFixOriginNotAFile(t *testing.T) {
	t.Parallel()
	d, out, _, _ := fixEnv(t, "agents.toml", fixTOML)
	_ = out
	state, err := d.doctorCompute(fixedNow, func(string, ...any) {}, &configFlags{})
	if err != nil {
		t.Fatal(err)
	}
	state.res.Origin["models.tiers.driver.claude"] = "env AGENTS_X"
	fx := fix{key: "models.tiers.driver.claude", tier: "driver", harness: "claude", to: "new-2"}
	if _, skip := prepareFix(state.res, fx); skip != "set by env AGENTS_X, not a config file" {
		t.Errorf("skip = %q", skip)
	}
}

func TestDoctorFixProfileOverlay(t *testing.T) {
	t.Parallel()
	cfg := `harnesses = ["claude"]
profile = "work"

[models]
default = "driver"

[models.tiers.driver]
claude = "base-1"

[profiles.work.models.tiers.driver]
claude = "old-1" # overlay
`
	d, _, errb, path := fixEnv(t, "agents.toml", cfg)
	d = withTerminal(d, "y\n", true)
	if code := runDoctorFixed(t, d, "-fix"); code != 0 {
		t.Fatalf("exit = %d, stderr %q", code, errb)
	}
	want := strings.Replace(cfg, `old-1" # overlay`, `new-2" # overlay`, 1)
	if diff := cmp.Diff(want, readFile(t, path)); diff != "" {
		t.Errorf("file (-want +got):\n%s", diff)
	}
}

func TestPlanFixesNeedsChoice(t *testing.T) {
	t.Parallel()
	sug := func(id string) doctor.Finding {
		return doctor.Finding{
			Kind: doctor.KindBetterModel, Harness: "claude", Tier: "driver", Text: "driver: A → " + id,
			Current: &doctor.ModelRef{ID: "anthropic/a"}, Suggested: &doctor.ModelRef{ID: id},
		}
	}
	settings := []doctor.Setting{{Harness: "claude", Tier: "driver", Model: "a", Key: "models.tiers.driver.claude"}}
	// Two different suggestions for one key are never guessed; a finding
	// without a concrete fix is not touched.
	fixes, choices := planFixes([]doctor.Finding{sug("anthropic/b"), sug("anthropic/c"), {Kind: doctor.KindUnknownModel}}, settings)
	if len(fixes) != 0 || len(choices) != 2 {
		t.Fatalf("fixes %v choices %v", fixes, choices)
	}
	fixes, choices = planFixes([]doctor.Finding{sug("anthropic/b")}, settings)
	if len(choices) != 0 || len(fixes) != 1 || fixes[0].to != "b" || fixes[0].from != "a" {
		t.Fatalf("fixes %v choices %v", fixes, choices)
	}
	// A provider-qualified model stays qualified.
	settings[0].Model = "anthropic/a"
	fixes, _ = planFixes([]doctor.Finding{sug("anthropic/b")}, settings)
	if len(fixes) != 1 || fixes[0].to != "anthropic/b" {
		t.Errorf("fixes %v", fixes)
	}
}

func TestDoctorFixJSON(t *testing.T) {
	t.Parallel()
	type doc struct {
		Findings []doctor.Finding `json:"findings"`
		Fixes    fixReport        `json:"fixes"`
	}
	t.Run("applied", func(t *testing.T) {
		t.Parallel()
		d, out, errb, path := fixEnv(t, "agents.toml", fixTOML)
		d = withTerminal(d, "y\n", true)
		if code := runDoctorFixed(t, d, "-fix", "-json"); code != 0 {
			t.Fatalf("exit = %d", code)
		}
		var got doc
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatalf("stdout is not one JSON document: %v\n%s", err, out)
		}
		want := []fixView{{"models.tiers.driver.claude", path, "old-1", "new-2"}}
		if diff := cmp.Diff(want, got.Fixes.Applied); diff != "" {
			t.Errorf("applied (-want +got):\n%s", diff)
		}
		if !strings.Contains(errb.String(), `+claude = "new-2"`) || !strings.Contains(errb.String(), "apply?") {
			t.Errorf("diff and prompt belong on stderr: %q", errb)
		}
	})
	t.Run("empty lists", func(t *testing.T) {
		t.Parallel()
		d, out, _, _ := doctorEnv(t, "models-fresh")
		d = withTerminal(d, "", false)
		if code := runDoctorFixed(t, d, "-fix", "-json"); code != 0 {
			t.Fatalf("exit = %d", code)
		}
		for _, w := range []string{`"applied": []`, `"skipped": []`, `"needs_choice": []`} {
			if !strings.Contains(out.String(), w) {
				t.Errorf("stdout lacks %s:\n%s", w, out)
			}
		}
	})
}

func TestDoctorFixYesApplies(t *testing.T) {
	t.Parallel()
	{
		d, out, errb, path := fixEnv(t, "agents.toml", fixTOML)
		d = withTerminal(d, "", false)
		if code := runDoctorFixed(t, d, "-fix", "-yes"); code != 0 {
			t.Fatalf("exit = %d, stderr %q", code, errb)
		}
		if diff := cmp.Diff(strings.Replace(fixTOML, "old-1", "new-2", 1), readFile(t, path)); diff != "" {
			t.Errorf("file (-want +got):\n%s", diff)
		}
		if !strings.Contains(out.String(), `+claude = "new-2"`) || strings.Contains(errb.String(), "apply?") {
			t.Errorf("stdout %q stderr %q", out, errb)
		}
	}
}

func TestDoctorFixYesDryRun(t *testing.T) {
	t.Parallel()
	{
		d, out, _, path := fixEnv(t, "agents.toml", fixTOML)
		d = withTerminal(d, "", false)
		if code := runDoctorFixed(t, d, "-fix", "-yes", "-n"); code != 0 {
			t.Fatalf("exit = %d", code)
		}
		if got := readFile(t, path); got != fixTOML {
			t.Errorf("file changed:\n%s", got)
		}
		if !strings.Contains(out.String(), reasonDryRun) {
			t.Errorf("stdout lacks the preview reason:\n%s", out)
		}
	}
}

func TestDoctorFixYesJSON(t *testing.T) {
	t.Parallel()
	{
		d, out, errb, path := fixEnv(t, "agents.toml", fixTOML)
		d = withTerminal(d, "", false)
		if code := runDoctorFixed(t, d, "-fix", "-yes", "-json"); code != 0 {
			t.Fatalf("exit = %d", code)
		}
		var got struct {
			Fixes fixReport `json:"fixes"`
		}
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatalf("stdout is not one JSON document: %v\n%s", err, out)
		}
		want := []fixView{{"models.tiers.driver.claude", path, "old-1", "new-2"}}
		if diff := cmp.Diff(want, got.Fixes.Applied); diff != "" {
			t.Errorf("applied (-want +got):\n%s", diff)
		}
		if !strings.Contains(errb.String(), `+claude = "new-2"`) {
			t.Errorf("diff belongs on stderr: %q", errb)
		}
	}
}

func TestDoctorFixYesNeedsFix(t *testing.T) {
	t.Parallel()
	{
		d, out, errb, _ := fixEnv(t, "agents.toml", fixTOML)
		if code := runDoctorFixed(t, d, "-yes"); code != 2 {
			t.Fatalf("exit = %d, want 2", code)
		}
		if out.Len() != 0 || !strings.Contains(errb.String(), "-yes needs -fix") {
			t.Errorf("stdout %q stderr %q", out, errb)
		}
	}
}

func TestScreenDoctorFixGolden(t *testing.T) {
	t.Parallel()
	rep := fixReport{
		Skipped: []skipView{
			{"models.tiers.driver.claude", reasonDryRun},
			{"models.tiers.scout.codex", "set by env AGENTS_X, not a config file"},
		},
		NeedsChoice: []choiceView{{"better-model", "pi", "scout", "scout: Old 1 → New 2 or New 3"}},
	}
	var buf bytes.Buffer
	renderFixes(&buf, term.Style{}, rep)
	assertGolden(t, "screen_doctor_fix", buf.String())
}

func TestDoctorFixYesRefusesSymlinkedConfig(t *testing.T) {
	t.Parallel()
	d, out, errb, path := fixEnv(t, "agents.toml", fixTOML)
	target := path + ".real"
	if err := os.Rename(path, target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	d = withTerminal(d, "", false)
	if code := runDoctorFixed(t, d, "-fix", "-yes"); code != 0 {
		t.Fatalf("exit = %d, stderr %q", code, errb)
	}
	if got := readFile(t, target); got != fixTOML {
		t.Errorf("symlink target changed:\n%s", got)
	}
	if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("link replaced: info %v, err %v", info, err)
	}
	if !strings.Contains(out.String(), "config file is a symlink") {
		t.Errorf("stdout lacks the symlink reason:\n%s", out)
	}
}

// editOnRead is a stdin that edits a file the first time it is read, which is
// when the confirmation prompt waits for an answer.
type editOnRead struct {
	r    io.Reader
	edit func()
	once bool
}

func (e *editOnRead) Read(p []byte) (int, error) {
	if !e.once {
		e.once = true
		e.edit()
	}
	return e.r.Read(p)
}

func TestDoctorFixRefusesConfigChangedDuringPrompt(t *testing.T) {
	t.Parallel()
	for _, asJSON := range []bool{false, true} {
		t.Run(map[bool]string{false: "text", true: "json"}[asJSON], func(t *testing.T) {
			t.Parallel()
			d, out, errb, path := fixEnv(t, "agents.toml", fixTOML)
			edited := fixTOML + "# edited while the prompt waited\n"
			d = withTerminal(d, "y\n", true)
			d.Stdin = &editOnRead{r: strings.NewReader("y\n"), edit: func() {
				if err := os.WriteFile(path, []byte(edited), 0o600); err != nil {
					t.Error(err)
				}
			}}
			args := []string{"-fix"}
			if asJSON {
				args = append(args, "-json")
			}
			if code := runDoctorFixed(t, d, args...); code != 1 {
				t.Fatalf("exit = %d, want 1", code)
			}
			if got := readFile(t, path); got != edited {
				t.Errorf("the edit was overwritten:\n%s", got)
			}
			want := "✗ doctor -fix: " + path + " changed since it was read; run doctor -fix again"
			if !strings.Contains(errb.String(), want) {
				t.Errorf("stderr lacks %q:\n%s", want, errb)
			}
			if asJSON {
				checkChangedJSON(t, out.Bytes())
			}
		})
	}
}

func checkChangedJSON(t *testing.T, stdout []byte) {
	t.Helper()
	var got struct {
		Fixes fixReport `json:"fixes"`
	}
	if err := json.Unmarshal(stdout, &got); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout)
	}
	if diff := cmp.Diff([]skipView{{"models.tiers.driver.claude", reasonChanged}}, got.Fixes.Skipped); diff != "" {
		t.Errorf("skipped (-want +got):\n%s", diff)
	}
	if len(got.Fixes.Applied) != 0 {
		t.Errorf("applied = %v", got.Fixes.Applied)
	}
}
