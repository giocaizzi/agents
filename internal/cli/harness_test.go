package cli_test

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/harnesscli"
)

// fakeInstaller keeps older file-target tests independent of CLI installation.
// Its zero value reports present CLIs; missing opts into install scenarios.
type fakeInstaller struct {
	missing   bool
	paths     map[string]string
	files     map[string]bool
	mutations []string
	runErr    error
	onRun     func([]string)
}

func (f *fakeInstaller) LookPath(name string) (string, error) {
	if p := f.paths[name]; p != "" {
		return p, nil
	}
	if slices.Contains([]string{"npm", "bun", "brew", "winget"}, name) {
		return "/tools/" + name, nil
	}
	if f.missing {
		return "", fs.ErrNotExist
	}
	return "/tools/" + name, nil
}

func (f *fakeInstaller) Run(_ context.Context, argv []string, _ io.Reader, stdout, stderr io.Writer) error {
	f.mutations = append(f.mutations, strings.Join(argv, " "))
	if f.onRun != nil {
		f.onRun(argv)
	}
	_, _ = io.WriteString(stdout, "installer stdout\n")
	_, _ = io.WriteString(stderr, "installer stderr\n")
	return f.runErr
}

func (*fakeInstaller) Output(_ context.Context, argv []string) ([]byte, error) {
	return []byte("version 1.2.3 " + strings.Join(argv, " ")), nil
}

func (f *fakeInstaller) Fetch(_ context.Context, url string) ([]byte, error) {
	f.mutations = append(f.mutations, "fetch "+url)
	return []byte("installer"), nil
}

func (f *fakeInstaller) Lstat(name string) (fs.FileInfo, error) {
	if f.files[name] {
		return installerFileInfo{name: name}, nil
	}
	return nil, fs.ErrNotExist
}

func (f *fakeInstaller) Remove(name string) error {
	f.mutations = append(f.mutations, "remove "+name)
	delete(f.files, name)
	return nil
}

func (f *fakeInstaller) RemoveAll(name string) error {
	return f.Remove(name)
}

func (f *fakeInstaller) Fingerprint(name string) (string, error) {
	if f.files[name] || strings.HasPrefix(name, "/tools/") {
		return name, nil
	}
	return "", fs.ErrNotExist
}

func (f *fakeInstaller) RemoveOwned(name, identity string) error {
	id, err := f.Fingerprint(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil || id != identity {
		return errors.New("installation identity changed")
	}
	return f.Remove(name)
}

func (f *fakeInstaller) WriteTemp(pattern string, _ []byte) (string, error) {
	f.mutations = append(f.mutations, "temp "+pattern)
	return "/installer.sh", nil
}

func (*fakeInstaller) UserPath() ([]string, error) { return nil, nil }
func (f *fakeInstaller) SetUserPath(paths []string) error {
	f.mutations = append(f.mutations, "path "+strings.Join(paths, ";"))
	return nil
}

type installerFileInfo struct{ name string }

func (f installerFileInfo) Name() string     { return filepath.Base(f.name) }
func (installerFileInfo) Size() int64        { return 1 }
func (installerFileInfo) Mode() fs.FileMode  { return 0o700 }
func (installerFileInfo) ModTime() time.Time { return time.Time{} }
func (installerFileInfo) IsDir() bool        { return false }
func (installerFileInfo) Sys() any           { return nil }

func installStatePath(e *stdEnv) string {
	return filepath.Join(config.ResolveDirs(e.deps.Getenv, e.deps.GOOS, e.home).State, harnesscli.StateFile)
}

func seedInstallState(t *testing.T, e *stdEnv, h config.Harness) {
	t.Helper()
	st, err := harnesscli.LoadState(installStatePath(e))
	if err != nil {
		t.Fatal(err)
	}
	rec, _ := harnesscli.RecipeFor(h, e.deps.GOOS)
	method, _ := rec.Method(config.MethodNPM)
	binary := "/tools/" + string(h)
	if fake, ok := e.deps.Installer.(*fakeInstaller); ok {
		if fake.paths == nil {
			fake.paths = map[string]string{}
		}
		fake.paths[rec.Binary] = binary
	}
	st.Harnesses[string(h)] = harnesscli.Entry{
		Method: config.MethodNPM, Binary: binary, BinaryIdentity: binary,
		Manager: "/tools/npm", ManagerIdentity: "/tools/npm", Context: "version 1.2.3 npm prefix -g",
		Package: method.Package, Version: "1.2.3",
	}
	if err := st.Save(); err != nil {
		t.Fatal(err)
	}
}

func TestHarnessUsageAndExitCodes(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"install"}, 2, "at least one"},
		{[]string{"remove"}, 2, "at least one"},
		{[]string{"install", "vscode"}, 2, "not an installable"},
		{[]string{"remove", "unknown"}, 2, "not an installable"},
		{[]string{"install", "claude", "unknown"}, 2, "not an installable"},
		{[]string{"unknown"}, 2, "unknown subcommand: unknown"},
		{[]string{"status", "extra"}, 2, "no arguments"},
		{[]string{"install", "-bogus"}, 2, "flag parse error"},
		{[]string{"remove", "claude"}, 1, "refused remove claude"},
		{[]string{"install", "claude"}, 0, "present claude user"},
	} {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			t.Parallel()
			e := newStdEnv(t, "")
			e.deps.Installer = &fakeInstaller{}
			if code := e.run(append([]string{"harness"}, tt.args...)...); code != tt.code || !strings.Contains(e.out.String()+e.errOut.String(), tt.want) {
				t.Errorf("code=%d want=%d, stdout=%s stderr=%s", code, tt.code, e.out, e.errOut)
			}
		})
	}
}

func TestHarnessStatusJSONGolden(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	e.deps.Installer = &fakeInstaller{missing: true, paths: map[string]string{"claude": "/tools/claude", "copilot": "/tools/copilot"}}
	seedInstallState(t, e, config.Claude)
	p := e.writeConfig(t, claudeConfig)
	const golden = `{"harnesses":[
{"name":"claude","provider":"single","selected":"yes","installable":true,"source":"agents","path":"/tools/claude","version":"1.2.3","method":"native","recorded_method":"npm"},
{"name":"copilot","provider":"single","selected":"no","installable":true,"source":"user","path":"/tools/copilot","version":"1.2.3","method":"native","recorded_method":""},
{"name":"vscode","provider":"single","selected":"no","installable":false,"source":"missing","path":"","version":"","method":"none","recorded_method":""},
{"name":"codex","provider":"single","selected":"no","installable":true,"source":"missing","path":"","version":"","method":"native","recorded_method":""},
{"name":"opencode","provider":"mixed","selected":"no","installable":true,"source":"missing","path":"","version":"","method":"native","recorded_method":""},
{"name":"pi","provider":"mixed","selected":"no","installable":true,"source":"missing","path":"","version":"","method":"npm","recorded_method":""},
{"name":"omp","provider":"mixed","selected":"no","installable":true,"source":"missing","path":"","version":"","method":"native","recorded_method":""},
{"name":"antigravity","provider":"single","selected":"no","installable":true,"source":"missing","path":"","version":"","method":"native","recorded_method":""}]}`
	for _, command := range [][]string{{"harness", "status"}, {"harness"}} {
		if code := e.run(append(command, "-file", p, "-json")...); code != 0 {
			t.Fatalf("exit=%d: %s", code, e.errOut)
		}
		if got, want := strings.Join(strings.Fields(e.out.String()), ""), strings.Join(strings.Fields(golden), ""); got != want {
			t.Errorf("status JSON golden mismatch\ngot: %s\nwant: %s", got, want)
		}
	}
}

func TestHarnessStatusDetectedApplication(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	e.deps.GOOS = "darwin"
	if err := os.Mkdir(filepath.Join(e.home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	e.deps.Installer = &fakeInstaller{missing: true, files: map[string]bool{"/Applications/Visual Studio Code.app": true}}
	if code := e.run("harness"); code != 0 {
		t.Fatalf("exit=%d: %s", code, e.errOut)
	}
	for _, want := range []string{"claude       single    ✓ detected  missing", "vscode       single    –           app", "/Applications/Visual Studio Code.app"} {
		if !strings.Contains(e.out.String(), want) {
			t.Errorf("missing %q in %s", want, e.out)
		}
	}
}

func TestHarnessInstallAndRemove(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	fake := &fakeInstaller{missing: true, paths: map[string]string{}}
	fake.onRun = func(argv []string) {
		if slices.Contains(argv, "install") {
			fake.paths["claude"] = "/tools/claude"
		}
	}
	e.deps.Installer = fake
	if code := e.run("harness", "install", "-method", "npm", "claude"); code != 0 || !strings.Contains(e.out.String(), "  ✓ install claude npm 1.2.3\n") {
		t.Fatalf("exit=%d out=%s stderr=%s", code, e.out, e.errOut)
	}
	if !strings.Contains(e.errOut.String(), "installer stdout") || !strings.Contains(e.errOut.String(), "installer stderr") {
		t.Errorf("installer output not routed to stderr: %s", e.errOut)
	}
	if code := e.run("harness", "install", "claude"); code != 0 || !strings.Contains(e.out.String(), "  ✓ present claude agents\n") {
		t.Errorf("exit=%d out=%s", code, e.out)
	}
	if code := e.run("harness", "remove", "claude"); code != 0 || !strings.Contains(e.out.String(), "  ✓ remove claude npm\n") {
		t.Errorf("exit=%d out=%s stderr=%s", code, e.out, e.errOut)
	}
	st, err := harnesscli.LoadState(installStatePath(e))
	if err != nil || len(st.Harnesses) != 0 {
		t.Errorf("state=%v err=%v", st, err)
	}
}

func TestHarnessMissingAndInvalidMethods(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"remove", "claude"}, 0, "0 done\n"},
		{[]string{"install", "-method", "none", "claude"}, 1, "  ✗ error install claude\n"},
		{[]string{"install", "-method", "winget", "claude"}, 1, "  ✗ error install claude\n"},
		{[]string{"install", "-n", "-method", "npm", "pi"}, 0, "  [dry-run] install pi npm\n" + "      npm install -g @earendil-works/pi-coding-agent --ignore-scripts\n"},
	} {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			t.Parallel()
			e := newStdEnv(t, "")
			fake := &fakeInstaller{missing: true}
			e.deps.Installer = fake
			if code := e.run(append([]string{"harness"}, tt.args...)...); code != tt.code || !strings.Contains(e.out.String(), tt.want) {
				t.Errorf("exit=%d want=%d out=%s stderr=%s", code, tt.code, e.out, e.errOut)
			}
			if len(fake.mutations) != 0 {
				t.Errorf("unexpected mutations: %v", fake.mutations)
			}
		})
	}
}

func TestHarnessCorruptStateRefusesOperations(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	fake := &fakeInstaller{missing: true}
	e.deps.Installer = fake
	path := installStatePath(e)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("invalid"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"harness", "status"}, {"harness", "install", "claude"}, {"harness", "remove", "claude"}, {"apply"}} {
		if code := e.run(args...); code != 1 || !strings.Contains(e.errOut.String(), "corrupt") {
			t.Errorf("args=%v exit=%d stderr=%s", args, code, e.errOut)
		}
	}
	if len(fake.mutations) > 0 {
		t.Errorf("mutated with corrupt state: %v", fake.mutations)
	}
}

func TestHarnessDriftForgetsRecordedInstallation(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	seedInstallState(t, e, config.Codex)
	fake := &fakeInstaller{missing: true}
	e.deps.Installer = fake
	// A native record whose binary vanished is drift, never a removal.
	st, err := harnesscli.LoadState(installStatePath(e))
	if err != nil {
		t.Fatal(err)
	}
	st.Harnesses["codex"] = harnesscli.Entry{Method: config.MethodNative, Binary: "/old/codex", Paths: []string{"/old/codex"}}
	if err := st.Save(); err != nil {
		t.Fatal(err)
	}
	if code := e.run("harness", "remove", "codex"); code != 0 || !strings.Contains(e.out.String(), "  ! drift remove codex\n") {
		t.Errorf("exit=%d out=%s stderr=%s", code, e.out, e.errOut)
	}
	if len(fake.mutations) > 0 {
		t.Errorf("drift removed files: %v", fake.mutations)
	}
}

func TestHarnessInstallerFailure(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	e.deps.Installer = &fakeInstaller{missing: true, runErr: errors.New("install failed")}
	if code := e.run("harness", "install", "-method", "npm", "claude"); code != 1 || !strings.Contains(e.out.String(), "  ✗ error install claude\n") || !strings.Contains(e.errOut.String(), "install failed") {
		t.Errorf("exit=%d out=%s stderr=%s", code, e.out, e.errOut)
	}
}

func TestApplyInstallFilesRemoveOrdering(t *testing.T) {
	t.Parallel()
	for _, dry := range []bool{false, true} {
		t.Run(map[bool]string{false: "run", true: "dry"}[dry], func(t *testing.T) {
			t.Parallel()
			e := newStdEnv(t, "")
			fake := &fakeInstaller{missing: true, paths: map[string]string{}}
			settings := filepath.Join(e.home, ".claude", "settings.json")
			var order []string
			fake.onRun = func(argv []string) {
				_, statErr := os.Stat(settings)
				order = append(order, fmt.Sprintf("%s files=%t", strings.Join(argv, " "), statErr == nil))
				if len(argv) > 1 && argv[1] == "install" {
					fake.paths["claude"] = "/tools/claude"
				}
			}
			e.deps.Installer = fake
			seedInstallState(t, e, config.Codex)
			before, err := os.ReadFile(installStatePath(e))
			if err != nil {
				t.Fatal(err)
			}
			p := e.writeConfig(t, claudeConfig+"[install.method]\nclaude = \"npm\"\n")
			args := []string{"apply", "-prune", "-file", p}
			if dry {
				args = append(args, "-n")
			}
			if code := e.run(args...); code != 0 {
				t.Fatalf("exit=%d out=%s stderr=%s", code, e.out, e.errOut)
			}
			assertInstallOrder(t, e.out.String(), order, dry)
			if dry {
				assertInstallDryRun(t, e, fake, before)
			}
		})
	}
}

// assertInstallOrder checks the screen lists the install before the removal
// and the created file, and that a real run installs before the files are
// written and removes after.
func assertInstallOrder(t *testing.T, out string, order []string, dry bool) {
	t.Helper()
	install, remove, file := strings.Index(out, "claude npm"), strings.Index(out, "codex npm"), strings.Index(out, "+ created")
	if install < 0 || remove <= install || file <= remove {
		t.Errorf("screen not ordered install, remove, files:\n%s", out)
	}
	if dry {
		return
	}
	if len(order) != 2 || !strings.HasSuffix(order[0], "files=false") || !strings.HasSuffix(order[1], "files=true") {
		t.Errorf("operations not ordered install, files, remove: %q", order)
	}
}

func TestApplyInstallFailureStillWritesAndPrunes(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	fake := &fakeInstaller{missing: true}
	fake.onRun = func(argv []string) {
		if len(argv) > 1 && argv[1] == "install" {
			fake.runErr = errors.New("install failed")
		} else {
			fake.runErr = nil
		}
	}
	e.deps.Installer = fake
	seedInstallState(t, e, config.Codex)
	p := e.writeConfig(t, claudeConfig+"[install.method]\nclaude = \"npm\"\n")
	if code := e.run("apply", "-prune", "-file", p); code != 1 {
		t.Fatalf("exit=%d out=%s stderr=%s", code, e.out, e.errOut)
	}
	for _, want := range []string{"✗ error install claude\n", "+ created", "✓ removed codex npm\n"} {
		if !strings.Contains(e.out.String(), want) {
			t.Errorf("missing %q in %s", want, e.out)
		}
	}
}

func TestApplyPruneSelectionGuard(t *testing.T) {
	t.Parallel()
	for _, narrowed := range []bool{false, true} {
		t.Run(map[bool]string{false: "detected", true: "flag"}[narrowed], func(t *testing.T) {
			t.Parallel()
			e := newStdEnv(t, "")
			fake := &fakeInstaller{}
			e.deps.Installer = fake
			seedInstallState(t, e, config.Codex)
			p := e.writeConfig(t, "schema_version = 1\n")
			args := []string{"apply", "-n", "-prune", "-file", p}
			if narrowed {
				args = append(args, "-harnesses", "claude")
			}
			if code := e.run(args...); code != 1 || !strings.Contains(e.out.String(), "error prune\n") || strings.Contains(e.out.String(), "remove codex") {
				t.Errorf("exit=%d out=%s stderr=%s", code, e.out, e.errOut)
			}
			if len(fake.mutations) > 0 {
				t.Errorf("guard ran mutations: %v", fake.mutations)
			}
		})
	}
}

func TestApplyExplicitEmptyPrunesOnlyRecordedCLIs(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	e.deps.Installer = &fakeInstaller{}
	seedInstallState(t, e, config.Codex)
	p := e.writeConfig(t, "schema_version = 1\nharnesses = []\n[install]\nprune = true\n")
	if code := e.run("apply", "-file", p); code != 0 || !strings.Contains(e.out.String(), "✓ removed codex npm\n") || strings.Contains(e.out.String(), "claude") {
		t.Errorf("exit=%d out=%s stderr=%s", code, e.out, e.errOut)
	}
	st, err := harnesscli.LoadState(installStatePath(e))
	if err != nil || len(st.Harnesses) != 0 {
		t.Errorf("state=%v err=%v", st, err)
	}
}

func TestCheckInstallFindings(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, config, where, severity, message, goos string
		code                                         int
	}{
		{name: "disabled", config: claudeConfig + "[install]\nenabled = false\n", where: "claude", severity: "info", message: "install.enabled is false"},
		{name: "none", config: claudeConfig + "[install.method]\nclaude = \"none\"\n", where: "claude", severity: "info", message: "method is none"},
		{name: "application", config: "schema_version = 1\nharnesses = [\"vscode\"]\n", where: "vscode", severity: "info", message: "only detects"},
		{name: "prune auto-detection", config: "schema_version = 1\n[install]\nprune = true\n", where: "install.prune", severity: "warning", message: "explicit harnesses"},
		{name: "invalid linux method", config: claudeConfig + "[install.method]\nclaude = \"winget\"\n", where: "install.method.claude", severity: "error", message: "not offered", code: 1},
		{name: "invalid windows method", config: claudeConfig + "[install.method]\nclaude = \"brew\"\n", where: "install.method.claude", severity: "error", message: "not offered", goos: "windows", code: 1},
		{name: "unselected invalid method", config: "schema_version = 1\nharnesses = []\n[install.method]\npi = \"native\"\n", where: "install.method.pi", severity: "error", message: "not offered", code: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newStdEnv(t, "")
			e.deps.Installer = &fakeInstaller{missing: true}
			if tt.goos != "" {
				e.deps.GOOS = tt.goos
				env := map[string]string{"USERPROFILE": e.home}
				e.deps.Getenv = func(k string) string { return env[k] }
			}
			p := e.writeConfig(t, tt.config)
			if code := e.run("check", "-json", "-file", p); code != tt.code {
				t.Fatalf("exit=%d want=%d out=%s stderr=%s", code, tt.code, e.out, e.errOut)
			}
			var got struct {
				Findings []map[string]string `json:"findings"`
			}
			if err := json.Unmarshal(e.out.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if !containsInstallFinding(got.Findings, tt.where, tt.severity, tt.message) {
				t.Errorf("missing %s %s %q in %s", tt.severity, tt.where, tt.message, e.out)
			}
		})
	}
}

func assertInstallDryRun(t *testing.T, e *stdEnv, fake *fakeInstaller, before []byte) {
	t.Helper()
	after, err := os.ReadFile(installStatePath(e))
	if err != nil || string(after) != string(before) {
		t.Errorf("dry run changed install state: %v", err)
	}
	if len(fake.mutations) > 0 {
		t.Errorf("dry run mutated: %v", fake.mutations)
	}
	if _, err := os.Stat(filepath.Join(e.home, ".claude")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("dry run wrote files: %v", err)
	}
}

func containsInstallFinding(findings []map[string]string, where, severity, message string) bool {
	return slices.ContainsFunc(findings, func(f map[string]string) bool {
		return f["where"] == where && f["severity"] == severity && strings.Contains(f["message"], message)
	})
}

func TestHarnessStatusScreens(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	e.deps.Installer = &fakeInstaller{missing: true, paths: map[string]string{"copilot": "/tools/copilot"}}
	p := e.writeConfig(t, claudeConfig)
	for _, name := range []string{"screen_harness", "screen_harness_status"} {
		args := []string{"harness", "-file", p}
		if name == "screen_harness_status" {
			args = []string{"harness", "status", "-file", p}
		}
		if code := e.run(args...); code != 0 {
			t.Fatalf("exit=%d: %s", code, e.errOut)
		}
		assertScreenGolden(t, name, e.out.String())
	}
}

func TestHarnessStatusRecordedMethodOnlyWhenDifferent(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	e.deps.Installer = &fakeInstaller{missing: true}
	p := e.writeConfig(t, claudeConfig)
	if code := e.run("harness", "-file", p); code != 0 || strings.Contains(e.out.String(), "RECORDED_METHOD") {
		t.Errorf("exit=%d, column shown without a record:\n%s%s", code, e.out, e.errOut)
	}
	e.deps.Installer = &fakeInstaller{missing: true, paths: map[string]string{"claude": "/tools/claude"}}
	seedInstallState(t, e, config.Claude)
	if code := e.run("harness", "-file", p); code != 0 || !strings.Contains(e.out.String(), "RECORDED_METHOD") {
		t.Errorf("exit=%d, column hidden though the record differs:\n%s%s", code, e.out, e.errOut)
	}
}

func TestHarnessStatusJSONEmptyListsAreArrays(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	e.deps.Installer = &fakeInstaller{missing: true}
	if code := e.run("harness", "-json"); code != 0 || !json.Valid(e.out.Bytes()) || e.errOut.Len() != 0 {
		t.Fatalf("exit=%d out=%s stderr=%s", code, e.out, e.errOut)
	}
}

func TestHarnessActionScreens(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	e.deps.Installer = &fakeInstaller{missing: true, paths: map[string]string{}}
	if code := e.run("harness", "install", "-n", "-method", "npm", "pi"); code != 0 {
		t.Fatalf("install exit=%d: %s", code, e.errOut)
	}
	assertScreenGolden(t, "screen_harness_install", e.out.String())
	e = newStdEnv(t, "")
	e.deps.Installer = &fakeInstaller{}
	seedInstallState(t, e, config.Codex)
	if code := e.run("harness", "remove", "-n", "codex"); code != 0 {
		t.Fatalf("remove exit=%d: %s", code, e.errOut)
	}
	assertScreenGolden(t, "screen_harness_remove", e.out.String())
}

// assertScreenGolden mirrors assertGolden of package cli, which this external
// test package cannot call; it reads the shared -update flag by name.
func assertScreenGolden(t *testing.T, name, got string) {
	t.Helper()
	if strings.ContainsRune(got, '\x1b') {
		t.Fatalf("golden %s: output has an escape byte", name)
	}
	if runtime.GOOS == "windows" {
		// Goldens hold slash paths (see slashPaths in golden_test.go).
		got = strings.ReplaceAll(strings.ReplaceAll(got, `\\`, "/"), `\`, "/")
	}
	path := filepath.Join("testdata", name+".golden")
	if f := flag.Lookup("update"); f != nil && f.Value.String() == "true" {
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden (run with -update): %v", err)
	}
	if string(want) != got {
		t.Errorf("output differs from %s\ngot:\n%s\nwant:\n%s", path, got, want)
	}
}
