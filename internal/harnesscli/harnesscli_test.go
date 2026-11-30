package harnesscli

import (
	"context"
	"flag"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/finding"
)

var update = flag.Bool("update", false, "rewrite docs/install.md")

var ctx = context.Background()

// plan probes the fake machine and plans an apply.
func plan(t *testing.T, f *fakeEx, in Inputs, st *State) ([]Action, []finding.Finding) {
	t.Helper()
	return PlanApply(in, Probe(ctx, f, in, st), st)
}

func run(f *fakeEx, in Inputs, st *State, actions []Action, dry bool) []Result {
	return Run(ctx, f, in, st, actions, dry, io.Discard)
}

func words(rs []Result) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.Word+" "+string(r.Harness))
	}
	return out
}

func kinds(as []Action) []string {
	out := make([]string, 0, len(as))
	for _, a := range as {
		out = append(out, a.Kind+" "+string(a.Harness))
	}
	return out
}

func hasMessage(fs []finding.Finding, msg string) bool {
	return slices.ContainsFunc(fs, func(f finding.Finding) bool { return f.Message == msg })
}

// 1: selected + missing + enabled installs with the default method; no argv
// holds a pipe; windows native runs powershell on a file.
func TestInstallDefaults(t *testing.T) {
	t.Parallel()
	for _, goos := range OSes() {
		for _, h := range config.All() {
			t.Run(goos+"/"+string(h), func(t *testing.T) { installDefault(t, goos, h) })
		}
	}
}

func installDefault(t *testing.T, goos string, h config.Harness) {
	t.Helper()
	t.Parallel()
	rec, _ := RecipeFor(h, goos)
	env := testEnv(goos)
	in, f, st := testInputs(goos, h), newFake(t), newState(t)
	actions, fnd := plan(t, f, in, st)
	if !rec.Installable() {
		if len(actions) != 0 || len(fnd) != 1 || fnd[0].Severity != finding.Info {
			t.Fatalf("detect-only: actions %v findings %v", actions, fnd)
		}
		return
	}
	want := []Action{{Kind: KindInstall, Harness: h, Method: rec.Default}}
	if diff := cmp.Diff(want, actions); diff != "" || len(fnd) != 0 {
		t.Fatalf("actions (-want +got):\n%s\nfindings %v", diff, fnd)
	}
	f.onRun = func([]string) {
		if rec.Default == config.MethodNative {
			f.nativeEffect(rec, env)
		} else {
			f.bins[rec.Binary] = "/usr/bin/" + rec.Binary
			f.files[f.bins[rec.Binary]] = 0o755
		}
	}
	rs := run(f, in, st, actions, false)
	if len(rs) != 1 || rs[0].Word != WordInstall || rs[0].Version != "1.2.3" {
		t.Fatalf("results %+v", rs)
	}
	for _, argv := range f.runs {
		if slices.ContainsFunc(argv, func(a string) bool { return strings.Contains(a, "|") }) {
			t.Errorf("argv holds a pipe: %v", argv)
		}
	}
	if rec.Default == config.MethodNative {
		checkNativeArgv(t, f, rec, goos)
	}
	back, err := LoadState(st.path)
	if err != nil {
		t.Fatal(err)
	}
	if e, ok := back.Entry(h); !ok || e.Method != rec.Default || e.Version != "1.2.3" || e.InstalledAt == "" {
		t.Errorf("recorded entry %+v ok=%v", e, ok)
	}
}

func checkNativeArgv(t *testing.T, f *fakeEx, rec Recipe, goos string) {
	t.Helper()
	argv := f.runs[0]
	if want := rec.Native.Interpreter[0]; argv[0] != want {
		t.Errorf("interpreter %q, want %q", argv[0], want)
	}
	if goos == Windows && (argv[0] != "powershell.exe" || !slices.Contains(argv, "-File") || !slices.Contains(argv, "-NonInteractive")) {
		t.Errorf("windows native argv %v", argv)
	}
	if !strings.HasPrefix(argv[len(rec.Native.Interpreter)], "/tmp/agents-install-") {
		t.Errorf("script is not a temp file: %v", argv)
	}
	if !slices.Equal(f.fetched, []string{rec.Native.URL}) {
		t.Errorf("fetched %v", f.fetched)
	}
}

// 2, 3: a CLI that is already there is never installed; only a recorded one
// is reported as agents'.
func TestPresentCLIs(t *testing.T) {
	t.Parallel()
	for _, goos := range OSes() {
		t.Run(goos+"/user", func(t *testing.T) { presentUser(t, goos) })
		t.Run(goos+"/agents", func(t *testing.T) { presentAgents(t, goos) })
	}
	t.Run("app and missing", presentApp)
}

func presentUser(t *testing.T, goos string) {
	t.Helper()
	t.Parallel()
	f, st := newFake(t), newState(t)
	f.bins["claude"] = "/usr/local/bin/claude"
	in := testInputs(goos, config.Claude)
	actions, fnd := plan(t, f, in, st)
	if len(actions) != 0 || len(fnd) != 0 {
		t.Fatalf("actions %v findings %v", actions, fnd)
	}
	s := Probe(ctx, f, in, st)[0]
	if s.Source != SourceUser || s.Path != "/usr/local/bin/claude" || s.Version != "1.2.3" || s.InState {
		t.Errorf("status %+v", s)
	}
}

func presentAgents(t *testing.T, goos string) {
	t.Helper()
	t.Parallel()
	f, st := newFake(t), newState(t)
	recordNative(t, f, st, testEnv(goos), config.Claude)
	in := testInputs(goos, config.Claude)
	actions, fnd := plan(t, f, in, st)
	if len(actions) != 0 || len(fnd) != 0 {
		t.Fatalf("actions %v findings %v", actions, fnd)
	}
	if s := Probe(ctx, f, in, st)[0]; s.Source != SourceAgents || !s.Owned || s.Recorded != config.MethodNative {
		t.Errorf("status %+v", s)
	}
}

func presentApp(t *testing.T) {
	t.Parallel()
	f, st := newFake(t), newState(t)
	in := testInputs(Darwin)
	f.files["/Applications/Visual Studio Code.app"] = fs.ModeDir | 0o755
	got := map[config.Harness]string{}
	for _, s := range Probe(ctx, f, in, st) {
		got[s.Harness] = s.Source
	}
	if got[config.VSCode] != SourceApp || got[config.Claude] != SourceMissing {
		t.Errorf("sources %v", got)
	}
}

// 4, 5: prune removes an agents-installed CLI of a deselected harness and
// never a user-installed one.
func TestPrune(t *testing.T) {
	t.Parallel()
	env := testEnv(Linux)
	f, st := newFake(t), newState(t)
	e := recordNative(t, f, st, env, config.Claude)
	f.bins["copilot"] = "/usr/bin/copilot" // user
	in := testInputs(Linux, config.Copilot)
	in.Prune = true
	actions, fnd := plan(t, f, in, st)
	if diff := cmp.Diff([]Action{{Kind: KindRemove, Harness: config.Claude, Method: "native", After: true}}, actions); diff != "" || len(fnd) != 0 {
		t.Fatalf("actions (-want +got):\n%s\nfindings %v", diff, fnd)
	}
	if got := Phase(actions, false); len(got) != 0 {
		t.Errorf("a prune ran before the file targets: %v", got)
	}
	rs := run(f, in, st, Phase(actions, true), false)
	if !slices.Equal(words(rs), []string{"remove claude"}) {
		t.Fatalf("results %+v", rs)
	}
	for _, p := range e.Paths {
		if _, ok := f.files[p]; ok {
			t.Errorf("%s was not removed", p)
		}
	}
	if _, ok := st.Entry(config.Claude); ok {
		t.Error("entry stays after removal")
	}
	if slices.Contains(f.removed, "/usr/bin/copilot") {
		t.Error("a user CLI was removed")
	}

	// 5: nothing recorded, nothing to prune.
	f2, st2 := newFake(t), newState(t)
	f2.bins["claude"] = "/usr/bin/claude"
	in.Selected = []config.Harness{config.Copilot}
	if actions, _ := plan(t, f2, in, st2); len(kinds(Phase(actions, true))) != 0 {
		t.Errorf("pruned a user CLI: %v", actions)
	}
}

// 6: harnesses = [] with prune removes the recorded claude and codex and only
// those; no config home is ever deleted.
func TestContractEmptySelectionPrune(t *testing.T) {
	t.Parallel()
	for _, goos := range OSes() {
		t.Run(goos, func(t *testing.T) { contractEmptyPrune(t, goos) })
	}
}

func contractEmptyPrune(t *testing.T, goos string) {
	t.Helper()
	t.Parallel()
	env := testEnv(goos)
	f, st := newFake(t), newState(t)
	recordNative(t, f, st, env, config.Claude)
	recordNative(t, f, st, env, config.Codex)
	f.bins["copilot"] = "/usr/bin/copilot"
	f.files["/usr/bin/copilot"] = 0o755
	homes := []string{".claude", ".codex", ".pi", ".omp", ".gemini"}
	for _, h := range homes {
		f.files[env.Expand("~/"+h)] = fs.ModeDir
		f.files[env.Expand("~/"+h+"/user-data")] = 0o644
	}
	in := testInputs(goos)
	in.Prune = true
	actions, fnd := plan(t, f, in, st)
	if len(fnd) != 0 {
		t.Fatalf("findings %v", fnd)
	}
	if got := kinds(actions); !slices.Equal(got, []string{"remove claude", "remove codex"}) {
		t.Fatalf("actions %v", got)
	}
	rs := run(f, in, st, actions, false)
	if !slices.Equal(words(rs), []string{"remove claude", "remove codex"}) {
		t.Fatalf("results %+v", rs)
	}
	if len(st.Harnesses) != 0 {
		t.Errorf("state keeps %v", st.Harnesses)
	}
	if _, ok := f.files["/usr/bin/copilot"]; !ok {
		t.Error("copilot was removed")
	}
	for _, h := range homes {
		if _, ok := f.files[env.Expand("~/"+h+"/user-data")]; !ok {
			t.Errorf("user data in ~/%s was deleted", h)
		}
	}
	checkCodexRemoval(t, f, env)
}

func checkCodexRemoval(t *testing.T, f *fakeEx, env Env) {
	t.Helper()
	for _, p := range f.removedAll {
		if protected(env, p) {
			t.Errorf("RemoveAll on a protected path %s", p)
		}
	}
	wantAll := env.Expand("~/.codex/packages/standalone")
	if !slices.Contains(f.removedAll, wantAll) {
		t.Errorf("codex releases %s not removed: %v", wantAll, f.removedAll)
	}
	if env.GOOS == Windows {
		bin := env.Expand("~/AppData/Local/Programs/OpenAI/Codex/bin")
		if !slices.Contains(f.removed, bin) || slices.Contains(f.removedAll, bin) {
			t.Errorf("the junction %s must be removed without following: removed %v removedAll %v", bin, f.removed, f.removedAll)
		}
	}
}

// 7, 8: prune needs an explicit list that neither the flag nor the
// environment narrowed.
func TestPruneRefusals(t *testing.T) {
	t.Parallel()
	env := testEnv(Linux)
	for name, tc := range map[string]struct {
		detected, narrowed bool
		msg                string
	}{
		"detected": {detected: true, msg: "prune needs an explicit harnesses list"},
		"narrowed": {narrowed: true, msg: "prune is refused when -harnesses or AGENTS_HARNESSES narrows the run"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, st := newFake(t), newState(t)
			recordNative(t, f, st, env, config.Claude)
			in := testInputs(Linux, config.Copilot)
			in.Prune, in.Detected, in.Narrowed = true, tc.detected, tc.narrowed
			actions, fnd := plan(t, f, in, st)
			if len(Phase(actions, true)) != 0 {
				t.Errorf("removal planned: %v", actions)
			}
			if !hasMessage(fnd, tc.msg) || !finding.HasErrors(fnd) {
				t.Errorf("findings %v, want error %q", fnd, tc.msg)
			}
		})
	}
}

// 9: method none and install.enabled=false install nothing; a detected
// selection never installs.
func TestNoInstall(t *testing.T) {
	t.Parallel()
	cases := map[string]func(*Inputs){
		"none":     func(in *Inputs) { in.Methods = map[config.Harness]string{config.Claude: "none"} },
		"disabled": func(in *Inputs) { in.Enabled = false },
		"detected": func(in *Inputs) { in.Detected = true },
	}
	for name, mut := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := testInputs(Linux, config.Claude)
			mut(&in)
			actions, fnd := plan(t, newFake(t), in, newState(t))
			if len(actions) != 0 || len(fnd) != 1 || fnd[0].Severity != finding.Info {
				t.Errorf("actions %v findings %v", actions, fnd)
			}
		})
	}
	t.Run("not offered", func(t *testing.T) {
		t.Parallel()
		in := testInputs(Linux, config.Pi)
		in.Methods = map[config.Harness]string{config.Pi: "native"}
		actions, fnd := plan(t, newFake(t), in, newState(t))
		if len(actions) != 0 || !finding.HasErrors(fnd) || !strings.Contains(fnd[0].Message, "not offered") {
			t.Errorf("actions %v findings %v", actions, fnd)
		}
	})
}

// 10: vscode is detect-only.
func TestVSCode(t *testing.T) {
	t.Parallel()
	in := testInputs(Linux, config.VSCode)
	actions, fnd := plan(t, newFake(t), in, newState(t))
	if len(actions) != 0 || len(fnd) != 1 || fnd[0].Severity != finding.Info {
		t.Errorf("actions %v findings %v", actions, fnd)
	}
	for _, name := range []config.Harness{config.VSCode, "nonesuch"} {
		in := testInputs(Linux)
		actions, fnd := PlanInstall(in, Probe(ctx, newFake(t), in, newState(t)), []config.Harness{name}, "")
		if len(actions) != 0 || !finding.HasErrors(fnd) {
			t.Errorf("install %s: actions %v findings %v", name, actions, fnd)
		}
		if _, fnd := PlanRemove(nil, []config.Harness{name}); !finding.HasErrors(fnd) {
			t.Errorf("remove %s: findings %v", name, fnd)
		}
	}
}

// 11: a recorded CLI the user replaced or removed is forgotten, never removed.
func TestDrift(t *testing.T) {
	t.Parallel()
	env := testEnv(Linux)
	t.Run("replaced, selected", func(t *testing.T) {
		t.Parallel()
		f, st := newFake(t), newState(t)
		recordNative(t, f, st, env, config.Claude)
		f.bins["claude"] = "/opt/claude/bin/claude" // another binary wins on PATH
		in := testInputs(Linux, config.Claude)
		actions, _ := plan(t, f, in, st)
		if got := kinds(actions); !slices.Equal(got, []string{"forget claude"}) {
			t.Fatalf("actions %v", got)
		}
		rs := run(f, in, st, actions, false)
		if !slices.Equal(words(rs), []string{"drift claude"}) || len(st.Harnesses) != 0 {
			t.Errorf("results %+v state %v", rs, st.Harnesses)
		}
		if len(f.removed)+len(f.removedAll) != 0 || len(f.runs) != 0 {
			t.Errorf("drift touched the machine: %v %v %v", f.removed, f.removedAll, f.runs)
		}
	})
	t.Run("deleted, selected, reinstalled", func(t *testing.T) {
		t.Parallel()
		f, st := newFake(t), newState(t)
		recordNative(t, f, st, env, config.Claude)
		clear(f.files)
		clear(f.bins)
		in := testInputs(Linux, config.Claude)
		actions, _ := plan(t, f, in, st)
		if got := kinds(actions); !slices.Equal(got, []string{"forget claude", "install claude"}) {
			t.Fatalf("actions %v", got)
		}
	})
	t.Run("pruned but a path vanished", func(t *testing.T) {
		t.Parallel()
		f, st := newFake(t), newState(t)
		e := recordNative(t, f, st, env, config.Claude)
		delete(f.files, e.Paths[1])
		in := testInputs(Linux)
		in.Prune = true
		actions, _ := plan(t, f, in, st)
		rs := run(f, in, st, actions, false)
		if !slices.Equal(words(rs), []string{"drift claude"}) || len(f.removed)+len(f.removedAll) != 0 {
			t.Errorf("results %+v removed %v %v", rs, f.removed, f.removedAll)
		}
	})
	t.Run("ownership lost between plan and run", func(t *testing.T) {
		t.Parallel()
		f, st := newFake(t), newState(t)
		recordNative(t, f, st, env, config.Claude)
		in := testInputs(Linux)
		in.Prune = true
		actions, _ := plan(t, f, in, st)
		f.bins["claude"] = "/elsewhere/claude"
		rs := run(f, in, st, actions, false)
		if !slices.Equal(words(rs), []string{"drift claude"}) || len(f.removed)+len(f.removedAll) != 0 {
			t.Errorf("results %+v", rs)
		}
	})
}

// codexFx is the machine a native codex install runs on.
type codexFx struct {
	env      Env
	rec      Recipe
	in       Inputs
	existing string // a codex file a previous install left behind
}

func codexFixture() codexFx {
	env := testEnv(Linux)
	rec, _ := RecipeFor(config.Codex, Linux)
	return codexFx{env, rec, testInputs(Linux, config.Codex), env.Expand("~/.local/bin/codex-code-mode-host")}
}

// 12: only new paths are recorded; a failure records nothing; a dry run
// executes nothing and writes no state.
func TestNativeInstallRecording(t *testing.T) {
	t.Parallel()
	t.Run("only new paths", nativeRecOnlyNewPaths)
	t.Run("failure", nativeRecFailure)
	t.Run("binary never appears", nativeRecBinaryNeverAppears)
	t.Run("dry run", nativeRecDryRun)
	t.Run("dry run removal", nativeRecDryRunRemoval)
}

func nativeRecOnlyNewPaths(t *testing.T) {
	t.Parallel()
	fx := codexFixture()
	env, rec, in, existing := fx.env, fx.rec, fx.in, fx.existing
	f, st := newFake(t), newState(t)
	f.files[existing] = 0o755
	f.onRun = func([]string) { f.nativeEffect(rec, env) }
	actions, _ := plan(t, f, in, st)
	rs := run(f, in, st, actions, false)
	if len(rs) != 1 || rs[0].Word != WordInstall {
		t.Fatalf("results %+v", rs)
	}
	e, _ := st.Entry(config.Codex)
	want := []string{env.Expand("~/.local/bin/codex"), env.Expand("~/.codex/packages/standalone")}
	if diff := cmp.Diff(want, e.Paths); diff != "" {
		t.Errorf("paths (-want +got):\n%s", diff)
	}
}

func nativeRecFailure(t *testing.T) {
	t.Parallel()
	in := codexFixture().in
	f, st := newFake(t), newState(t)
	f.runErr = func([]string) error { return io.ErrUnexpectedEOF }
	actions, _ := plan(t, f, in, st)
	rs := run(f, in, st, actions, false)
	if rs[0].Word != WordError || rs[0].Err == nil || len(st.Harnesses) != 0 {
		t.Errorf("results %+v", rs)
	}
	if _, err := os.Stat(st.path); !os.IsNotExist(err) {
		t.Errorf("state written after a failed install: %v", err)
	}
	if len(f.removed) != 1 || !strings.HasPrefix(f.removed[0], "/tmp/") {
		t.Errorf("temp script not cleaned: %v", f.removed)
	}
}

func nativeRecBinaryNeverAppears(t *testing.T) {
	t.Parallel()
	in := codexFixture().in
	f, st := newFake(t), newState(t)
	actions, _ := plan(t, f, in, st)
	rs := run(f, in, st, actions, false)
	if rs[0].Word != WordError || len(st.Harnesses) != 0 {
		t.Errorf("results %+v", rs)
	}
}

func nativeRecDryRun(t *testing.T) {
	t.Parallel()
	in := codexFixture().in
	f, st := newFake(t), newState(t)
	actions, _ := plan(t, f, in, st)
	rs := run(f, in, st, actions, true)
	if rs[0].Word != WordInstall || len(rs[0].Lines) != 1 || !strings.Contains(rs[0].Lines[0], "https://chatgpt.com/codex/install.sh") {
		t.Errorf("results %+v", rs)
	}
	if len(f.runs)+len(f.fetched)+len(f.temps)+len(f.removed) != 0 || len(st.Harnesses) != 0 {
		t.Errorf("dry run touched the machine: %v %v", f.runs, f.fetched)
	}
	if _, err := os.Stat(st.path); !os.IsNotExist(err) {
		t.Errorf("dry run wrote state: %v", err)
	}
}

func nativeRecDryRunRemoval(t *testing.T) {
	t.Parallel()
	env := codexFixture().env
	f, st := newFake(t), newState(t)
	recordNative(t, f, st, env, config.Codex)
	before := readFile(t, st.path)
	in := testInputs(Linux)
	in.Prune = true
	actions, _ := plan(t, f, in, st)
	rs := run(f, in, st, actions, true)
	if rs[0].Word != WordRemove || len(rs[0].Lines) != 3 {
		t.Errorf("results %+v", rs)
	}
	if len(f.removed)+len(f.removedAll)+len(f.runs) != 0 || readFile(t, st.path) != before {
		t.Error("dry run removal changed something")
	}
}

// Windows: the user PATH entries an install added are recorded and exactly
// those are removed; omp removal deletes the recorded binary and runs no
// vendor uninstall.
func TestWindowsUserPath(t *testing.T) {
	t.Parallel()
	env := testEnv(Windows)
	rec, _ := RecipeFor(config.OMP, Windows)
	f, st := newFake(t), newState(t)
	other := `C:\Tools`
	added := env.Expand("~/AppData/Local/omp")
	f.userPath = []string{other}
	f.onRun = func([]string) {
		f.nativeEffect(rec, env)
		f.userPath = append(f.userPath, added)
	}
	in := testInputs(Windows, config.OMP)
	actions, _ := plan(t, f, in, st)
	if rs := run(f, in, st, actions, false); rs[0].Word != WordInstall {
		t.Fatalf("results %+v", rs)
	}
	e, _ := st.Entry(config.OMP)
	if !slices.Equal(e.PathEntries, []string{added}) || !slices.Equal(e.Paths, []string{env.Expand("~/AppData/Local/omp/omp.exe")}) {
		t.Fatalf("entry %+v", e)
	}
	f.userPath = append(f.userPath, `C:\Later`) // added by someone else afterwards
	f.runs, f.fetched = nil, nil
	in = testInputs(Windows)
	in.Prune = true
	actions, _ = plan(t, f, in, st)
	if rs := run(f, in, st, actions, false); !slices.Equal(words(rs), []string{"remove omp"}) {
		t.Fatalf("results %+v", rs)
	}
	if len(f.runs) != 0 || len(f.fetched) != 0 {
		t.Errorf("omp removal ran a command: %v", f.runs)
	}
	if !slices.Equal(f.userPath, []string{other, `C:\Later`}) {
		t.Errorf("user PATH %v", f.userPath)
	}
	f.removed = slices.DeleteFunc(f.removed, func(p string) bool { return strings.HasPrefix(p, "/tmp/") })
	if !slices.Equal(f.removed, []string{env.Expand("~/AppData/Local/omp/omp.exe")}) || len(f.removedAll) != 0 {
		t.Errorf("removed %v %v", f.removed, f.removedAll)
	}
}

// 13: package removals run the exact argv; a failed ownership check is drift.
func TestPackageRemoval(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		goos   string
		h      config.Harness
		method string
		pkg    string
		check  string
		out    string
		remove []string
	}{
		{"npm", Linux, config.Pi, "npm", "@earendil-works/pi-coding-agent", "npm ls -g --depth=0 @earendil-works/pi-coding-agent", "`-- @earendil-works/pi-coding-agent@1.0.0", []string{"npm", "uninstall", "-g", "@earendil-works/pi-coding-agent"}},
		{"bun", Linux, config.OMP, "bun", "@oh-my-pi/pi-coding-agent", "bun pm ls -g", "@oh-my-pi/pi-coding-agent@1.0.0", []string{"bun", "remove", "-g", "@oh-my-pi/pi-coding-agent"}},
		{"brew cask", Darwin, config.Claude, "brew", "claude-code", "brew list --cask claude-code", "ok", []string{"brew", "uninstall", "--cask", "claude-code"}},
		{"brew formula", Linux, config.OMP, "brew", "can1357/tap/omp", "brew list can1357/tap/omp", "ok", []string{"brew", "uninstall", "can1357/tap/omp"}},
		{"winget", Windows, config.Copilot, "winget", "GitHub.Copilot", "winget list --id GitHub.Copilot -e", "GitHub.Copilot 1.0", []string{"winget", "uninstall", "--id", "GitHub.Copilot", "-e", "--disable-interactivity"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f, st := newFake(t), newState(t)
			recordPackage(t, f, st, tc.h, tc.method, tc.pkg)
			in := testInputs(tc.goos)
			in.Prune = true
			f.outputs[tc.check] = tc.out
			actions, _ := plan(t, f, in, st)
			if rs := run(f, in, st, actions, false); !slices.Equal(words(rs), []string{"remove " + string(tc.h)}) {
				t.Fatalf("results %+v", rs)
			}
			if diff := cmp.Diff([][]string{tc.remove}, f.runs); diff != "" {
				t.Errorf("argv (-want +got):\n%s", diff)
			}
			if len(st.Harnesses) != 0 {
				t.Errorf("state %v", st.Harnesses)
			}

			// ownership check failing: drift, no uninstall.
			f2, st2 := newFake(t), newState(t)
			recordPackage(t, f2, st2, tc.h, tc.method, tc.pkg)
			actions, _ = plan(t, f2, in, st2)
			if rs := run(f2, in, st2, actions, false); !slices.Equal(words(rs), []string{"drift " + string(tc.h)}) || len(f2.runs) != 0 {
				t.Errorf("results %+v runs %v", rs, f2.runs)
			}
		})
	}
	t.Run("uninstall fails", func(t *testing.T) {
		t.Parallel()
		f, st := newFake(t), newState(t)
		recordPackage(t, f, st, config.Pi, "npm", "@earendil-works/pi-coding-agent")
		f.outputs["npm ls -g --depth=0 @earendil-works/pi-coding-agent"] = "@earendil-works/pi-coding-agent"
		f.runErr = func([]string) error { return io.ErrClosedPipe }
		in := testInputs(Linux)
		in.Prune = true
		actions, _ := plan(t, f, in, st)
		rs := run(f, in, st, actions, false)
		if rs[0].Word != WordError || len(st.Harnesses) != 1 {
			t.Errorf("results %+v state %v", rs, st.Harnesses)
		}
	})
}

// 14: state file handling.
func TestState(t *testing.T) {
	t.Parallel()
	t.Run("corrupt", stateCorrupt)
	t.Run("atomic round trip", stateAtomicRoundTrip)
	t.Run("conflict", stateConflict)
}

func stateCorrupt(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"garbage":      "{not json",
		"version":      `{"version":2,"harnesses":{}}`,
		"unknown key":  `{"version":1,"harnesses":{},"extra":1}`,
		"unknown name": `{"version":1,"harnesses":{"nonesuch":{}}}`,
		"trailing":     `{"version":1,"harnesses":{}} {}`,
	} {
		p := filepath.Join(t.TempDir(), StateFile)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadState(p); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
}

func stateAtomicRoundTrip(t *testing.T) {
	t.Parallel()
	st := newState(t)
	st.Harnesses["claude"] = Entry{Method: "native", Binary: "/b", Version: "1.0.0", InstalledAt: "2026-11-29T10:00:00Z"}
	if err := st.Save(); err != nil {
		t.Fatal(err)
	}
	if err := st.Save(); err != nil { // a second save after our own
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(filepath.Dir(st.path))
	if len(entries) != 1 {
		t.Errorf("temp files left behind: %v", entries)
	}
	body := readFile(t, st.path)
	for _, want := range []string{`"version": 1`, `"paths": []`, `"path_entries": []`, `"package": ""`} {
		if !strings.Contains(body, want) {
			t.Errorf("state lacks %s:\n%s", want, body)
		}
	}
	back, err := LoadState(st.path)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(st.Harnesses["claude"], back.Harnesses["claude"]); diff != "" {
		t.Error(diff)
	}
}

func stateConflict(t *testing.T) {
	t.Parallel()
	a := newState(t)
	a.Harnesses["claude"] = Entry{Method: "native"}
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	b, err := LoadState(a.path)
	if err != nil {
		t.Fatal(err)
	}
	a.Harnesses["codex"] = Entry{Method: "native"}
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	b.Harnesses["pi"] = Entry{Method: "npm"}
	if err := b.Save(); err == nil {
		t.Error("a stale writer overwrote the file")
	}
	fresh := newState(t)
	if err := os.WriteFile(fresh.path, []byte(`{"version":1,"harnesses":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fresh.Save(); err == nil {
		t.Error("a file created in between was overwritten")
	}
}

// PlanInstall and PlanRemove.
func TestExplicitInstallRemove(t *testing.T) {
	t.Parallel()
	env := testEnv(Linux)
	f, st := newFake(t), newState(t)
	recordNative(t, f, st, env, config.Claude)
	f.bins["copilot"] = "/usr/bin/copilot"
	in := testInputs(Linux)
	probes := Probe(ctx, f, in, st)

	actions, fnd := PlanInstall(in, probes, []config.Harness{config.Claude, config.Copilot, config.Pi, config.Pi}, "")
	want := []Action{
		{Kind: KindPresent, Harness: config.Claude, Source: SourceAgents},
		{Kind: KindPresent, Harness: config.Copilot, Source: SourceUser},
		{Kind: KindInstall, Harness: config.Pi, Method: "npm"},
	}
	if diff := cmp.Diff(want, actions); diff != "" || len(fnd) != 0 {
		t.Errorf("install (-want +got):\n%s\n%v", diff, fnd)
	}
	if rs := run(f, in, st, actions[:2], false); !slices.Equal(words(rs), []string{"present claude", "present copilot"}) || rs[1].Source != SourceUser {
		t.Errorf("results %+v", rs)
	}

	// bun is not offered for pi: the override is validated.
	if got, bad := PlanInstall(in, probes, []config.Harness{config.Pi}, "bun"); len(got) != 0 || !finding.HasErrors(bad) {
		t.Errorf("pi via bun: %v %v", got, bad)
	}
	if _, bad := PlanInstall(in, probes, []config.Harness{config.Pi}, "none"); !finding.HasErrors(bad) {
		t.Error("method none must be refused")
	}
	if got, _ := PlanInstall(in, probes, []config.Harness{config.OpenCode}, "npm"); len(got) != 1 || got[0].Method != "npm" {
		t.Errorf("override ignored: %v", got)
	}

	actions, fnd = PlanRemove(probes, []config.Harness{config.Claude, config.Copilot, config.Codex})
	want = []Action{
		{Kind: KindRemove, Harness: config.Claude, Method: "native"},
		{Kind: KindRefused, Harness: config.Copilot, Source: SourceUser},
	}
	if diff := cmp.Diff(want, actions); diff != "" || len(fnd) != 0 {
		t.Errorf("remove (-want +got):\n%s\n%v", diff, fnd)
	}
	rs := run(f, in, st, actions, false)
	if !slices.Equal(words(rs), []string{"remove claude", "refused copilot"}) {
		t.Errorf("results %+v", rs)
	}
	if slices.Contains(f.removed, "/usr/bin/copilot") {
		t.Error("refused CLI was removed")
	}
}

// 15: recipe invariants.
func TestRecipeInvariants(t *testing.T) {
	t.Parallel()
	defaults := map[config.Harness][3]string{ // darwin, linux, windows
		config.Claude:      {"native", "native", "native"},
		config.Copilot:     {"native", "native", "winget"},
		config.VSCode:      {"none", "none", "none"},
		config.Codex:       {"native", "native", "native"},
		config.OpenCode:    {"native", "native", "npm"},
		config.Pi:          {"npm", "npm", "npm"},
		config.OMP:         {"native", "native", "native"},
		config.Antigravity: {"native", "native", "native"},
	}
	for _, h := range config.All() {
		for i, goos := range OSes() {
			checkRecipe(t, h, goos, defaults[h][i])
		}
	}
	if Allowed("nonesuch", Linux) != nil || Default("nonesuch", Linux) != "" {
		t.Error("an unknown harness has a recipe")
	}
	if _, ok := RecipeFor(config.Claude, "plan9"); ok {
		t.Error("an unknown OS has a recipe")
	}
}

func checkRecipe(t *testing.T, h config.Harness, goos, wantDefault string) {
	t.Helper()
	rec, ok := RecipeFor(h, goos)
	if !ok {
		t.Fatalf("no recipe for %s on %s", h, goos)
	}
	if got := Default(h, goos); got != wantDefault {
		t.Errorf("Default(%s, %s) = %q, want %q", h, goos, got, wantDefault)
	}
	allowed := Allowed(h, goos)
	if !slices.Contains(allowed, Default(h, goos)) || !slices.Contains(allowed, config.MethodNone) {
		t.Errorf("Allowed(%s, %s) = %v does not hold the default and none", h, goos, allowed)
	}
	for _, m := range allowed {
		if !slices.Contains(config.InstallMethodNames(), m) {
			t.Errorf("%s/%s offers unknown method %q", h, goos, m)
		}
	}
	if rec.Installable() != (h != config.VSCode) || Installable(h) != rec.Installable() {
		t.Errorf("%s: installable %v", h, rec.Installable())
	}
	if h == config.VSCode && len(allowed) != 1 {
		t.Errorf("vscode allows %v", allowed)
	}
	if rec.Binary == "" || len(rec.VersionArgs) == 0 {
		t.Errorf("%s: binary %q version %v", h, rec.Binary, rec.VersionArgs)
	}
	for _, argv := range recipeArgvs(t, rec, goos) {
		if slices.ContainsFunc(argv, func(a string) bool { return strings.Contains(a, "|") }) {
			t.Errorf("%s/%s: argv holds a pipe: %v", h, goos, argv)
		}
	}
}

// recipeArgvs checks the shape of the methods and the native script of rec
// and returns every argv it can run.
func recipeArgvs(t *testing.T, rec Recipe, goos string) [][]string {
	t.Helper()
	var argvs [][]string
	for _, m := range rec.Methods {
		argvs = append(argvs, m.Install, m.Remove, m.Check)
		if len(m.Install) == 0 || len(m.Remove) == 0 || len(m.Check) == 0 || m.Package == "" {
			t.Errorf("%s/%s/%s: incomplete method %+v", rec.Harness, goos, m.Name, m)
		}
	}
	n := rec.Native
	if n == nil {
		return argvs
	}
	env := testEnv(goos)
	if !strings.HasPrefix(n.URL, "https://") || len(n.Interpreter) == 0 || !covers(goos, env.Expand(n.Paths[0]), env.Expand(n.Binary)) {
		t.Errorf("%s/%s: native %+v", rec.Harness, goos, n)
	}
	if goos == Windows && n.Interpreter[0] != "powershell.exe" {
		t.Errorf("%s: windows interpreter %v", rec.Harness, n.Interpreter)
	}
	return append(argvs, nativeArgv(n, "file"))
}

func TestExpandAndHelpers(t *testing.T) {
	t.Parallel()
	env := Env{GOOS: Linux, Home: "/home/u", Getenv: func(k string) string {
		return map[string]string{"CODEX_HOME": "/data/codex"}[k]
	}}
	for tmpl, want := range map[string]string{
		"~/.local/bin/claude":                       "/home/u/.local/bin/claude",
		"{CODEX_HOME|~/.codex}/packages/standalone": "/data/codex/packages/standalone",
		"{CODEX_INSTALL_DIR|~/.local/bin}/codex":    "/home/u/.local/bin/codex",
		"/Applications/Visual Studio Code.app":      "/Applications/Visual Studio Code.app",
	} {
		if got := env.Expand(tmpl); got != want {
			t.Errorf("Expand(%q) = %q, want %q", tmpl, got, want)
		}
	}
	win := Env{GOOS: Windows, Home: `C:\Users\u`, Getenv: func(k string) string {
		return map[string]string{"LOCALAPPDATA": `D:\Local`}[k]
	}}
	if got := win.Expand("{CODEX_INSTALL_DIR|{LOCALAPPDATA|~/AppData/Local}/Programs/OpenAI/Codex/bin}/codex.exe"); got != `D:\Local\Programs\OpenAI\Codex\bin\codex.exe` {
		t.Errorf("windows expand: %q", got)
	}
	if got := win.Expand("~/.local/bin/claude.exe"); got != `C:\Users\u\.local\bin\claude.exe` {
		t.Errorf("windows home: %q", got)
	}
	for in, want := range map[string]string{
		"claude 2.1.89 (Claude Code)":                       "2.1.89",
		"GitHub Copilot CLI 1.0.117.\nRun 'copilot update'": "1.0.117",
		"tool (1.2.3)":             "1.2.3",
		"codex-cli 0.5.0-beta.1\n": "0.5.0-beta.1",
		"1.2.3":                    "1.2.3",
		"v2":                       "unknown",
		"":                         "unknown",
	} {
		if got := ParseVersion(in); got != want {
			t.Errorf("ParseVersion(%q) = %q, want %q", in, got, want)
		}
	}
	for p, want := range map[string]bool{
		"/home/u":                              true,
		"/home":                                true,
		"/home/u/.claude":                      true,
		"/home/u/.claude/settings.json":        true,
		"/home/u/.codex":                       true,
		"/home/u/.codex/config.toml":           true,
		"/home/u/.codex/packages/standalone":   false,
		"/home/u/.codex/packages/standalone/x": false,
		"/home/u/.codex/packages":              true,
		"/home/u/.pi/agent":                    true,
		"/home/u/.omp":                         true,
		"/home/u/.gemini/antigravity-cli":      true,
		"/home/u/.local/bin/claude":            false,
		"/home/u/.local/share/claude":          false,
		"/home/u/.opencode/bin/opencode":       false,
	} {
		if got := protected(testEnv(Linux), p); got != want {
			t.Errorf("protected(%q) = %v, want %v", p, got, want)
		}
	}
	if !protected(testEnv(Windows), `C:\Users\u\.CLAUDE\x`) || protected(testEnv(Windows), `C:\Users\u\AppData\Local\omp\omp.exe`) {
		t.Error("windows protection")
	}
}

func TestInstallDocDrift(t *testing.T) {
	t.Parallel()
	const docPath = "../../docs/install.md"
	got := Markdown()
	if *update {
		if err := os.WriteFile(docPath, got, 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Error("docs/install.md is stale; run go test ./internal/harnesscli -run TestInstallDocDrift -update")
	}
}
