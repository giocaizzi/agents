// Package arch_test holds the architecture fitness checks: rules about the
// repository itself that fail `go test ./...` instead of living in a document.
package arch_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

const modulePath = "github.com/giocaizzi/agents"

// moduleRoot is the directory holding go.mod.
func moduleRoot(t *testing.T) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "go", "env", "GOMOD").Output()
	if err != nil {
		t.Fatalf("go env GOMOD: %v", err)
	}
	return filepath.Dir(strings.TrimSpace(string(out)))
}

// trackedFiles lists the git-tracked files of the module root.
func trackedFiles(t *testing.T, root string) []string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", "ls-files", "-z")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	var files []string
	for f := range strings.SplitSeq(string(out), "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files
}

// grepTracked returns "file:line: text" for each line of a tracked text file
// that matches re. Binary files (a NUL byte) and unreadable ones are skipped.
func grepTracked(t *testing.T, re *regexp.Regexp, only func(path string) bool) []string {
	t.Helper()
	root := moduleRoot(t)
	var hits []string
	for _, rel := range trackedFiles(t, root) {
		if only != nil && !only(rel) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil || bytes.IndexByte(data, 0) >= 0 {
			continue
		}
		for i, line := range strings.Split(string(data), "\n") {
			if re.MatchString(line) {
				hits = append(hits, rel+":"+strconv.Itoa(i+1)+": "+strings.TrimSpace(line))
			}
		}
	}
	return hits
}

// The tool is standalone: no file may name a dotfiles manager. The name is
// built from two halves so that this file does not match itself.
var managerName = regexp.MustCompile(`(?i)chez` + `moi`)

func TestNoDotfilesManagerReferences(t *testing.T) {
	t.Parallel()
	for _, hit := range grepTracked(t, managerName, nil) {
		t.Errorf("agents is standalone and knows no dotfiles manager; reword or delete: %s", hit)
	}
}

func TestNoManagerEnvVars(t *testing.T) {
	t.Parallel()
	re := regexp.MustCompile(`CHEZ` + `MOI_`)
	hits := grepTracked(t, re, func(p string) bool { return strings.HasSuffix(p, ".go") })
	for _, hit := range hits {
		t.Errorf("no Go file may read a manager environment variable; take the path from the config or a flag: %s", hit)
	}
}

// inward lists the packages that must not depend on the CLI that drives them.
var inward = []string{"harness", "config", "apply", "instructions"}

func TestInnerPackagesDoNotImportCLI(t *testing.T) {
	t.Parallel()
	root := moduleRoot(t)
	cli := modulePath + "/internal/cli"
	for _, name := range inward {
		pkg := modulePath + "/internal/" + name
		cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "-json=ImportPath", pkg)
		cmd.Dir = root
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go list -deps %s: %v", pkg, err)
		}
		dec := json.NewDecoder(bytes.NewReader(out))
		for dec.More() {
			var p struct {
				ImportPath string `json:"ImportPath"`
			}
			if err := dec.Decode(&p); err != nil {
				t.Fatalf("decode go list output: %v", err)
			}
			if p.ImportPath == cli {
				t.Errorf("internal/%s depends on internal/cli; the CLI calls inward, so move the shared code into internal/%s or a new package both import", name, name)
			}
		}
	}
}

// Pretty output goes through internal/term: no non-test file of internal/cli
// may hand-build an ANSI escape.
func TestCLIHasNoHandBuiltEscapes(t *testing.T) {
	t.Parallel()
	re := regexp.MustCompile(`\\x1[bB]|\\033|\\u001[bB]|\\e\[`)
	hits := grepTracked(t, re, func(p string) bool {
		return strings.HasPrefix(p, "internal/cli/") && strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go")
	})
	for _, hit := range hits {
		t.Errorf("internal/cli must use the internal/term helpers, not a hand-built escape: %s", hit)
	}
}

// helpPaths walks the command tree through `agents help` output and returns
// every command path, groups included.
func helpPaths(t *testing.T, bin, root string, path []string) []string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), bin, append([]string{"help"}, path...)...)
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("agents help %v: %v", path, err)
	}
	var children []string
	in := false
	for line := range strings.SplitSeq(string(out), "\n") {
		switch {
		case line == "COMMANDS":
			in = true
		case in && strings.HasPrefix(line, "  "):
			children = append(children, strings.Fields(line)[0])
		case in:
			in = false
		}
	}
	paths := make([]string, 1, 1+len(children))
	paths[0] = strings.Join(path, " ")
	for _, c := range children {
		paths = append(paths, helpPaths(t, bin, root, append(append([]string{}, path...), c))...)
	}
	return paths
}

// Every command with a -json flag must be documented with it in docs/cli.md:
// a line naming the command path and -json.
func TestJSONFlagsAreDocumented(t *testing.T) {
	t.Parallel()
	root := moduleRoot(t)
	bin := filepath.Join(t.TempDir(), "agents")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.CommandContext(t.Context(), "go", "build", "-o", bin, "./cmd/agents")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	doc, err := os.ReadFile(filepath.Join(root, "docs", "cli.md"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(doc), "\n")
	var missing []string
	for _, p := range helpPaths(t, bin, root, nil) {
		if p == "" || p == "help" {
			continue
		}
		cmd := exec.CommandContext(t.Context(), bin, append(strings.Fields(p), "--help")...)
		cmd.Dir = root
		out, _ := cmd.Output()
		if !strings.Contains(string(out), "\n  -json") {
			continue
		}
		found := false
		for _, l := range lines {
			if strings.Contains(l, "-json") && strings.Contains(l, p) {
				found = true
				break
			}
		}
		if !found {
			missing = append(missing, p)
		}
	}
	if len(missing) > 0 {
		t.Errorf("docs/cli.md must mention -json together with each of these commands: %s", strings.Join(missing, ", "))
	}
}
