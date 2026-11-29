package harnesscli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/giocaizzi/agents/internal/config"
)

type fakeInfo struct {
	name string
	mode fs.FileMode
}

func (f fakeInfo) Name() string       { return f.name }
func (f fakeInfo) Size() int64        { return 0 }
func (f fakeInfo) Mode() fs.FileMode  { return f.mode }
func (f fakeInfo) ModTime() time.Time { return time.Time{} }
func (f fakeInfo) IsDir() bool        { return f.mode.IsDir() }
func (f fakeInfo) Sys() any           { return nil }

// fakeEx is an in-memory machine: a file table, a PATH, scripted command
// output, and a record of everything that was run or deleted.
type fakeEx struct {
	t           *testing.T
	files       map[string]fs.FileMode
	bins        map[string]string // PATH lookups
	outputs     map[string]string // joined argv -> stdout; present means success
	runErr      func(argv []string) error
	onRun       func(argv []string)
	runs        [][]string
	removed     []string
	removedAll  []string
	fetched     []string
	temps       map[string][]byte
	userPath    []string
	setUserPath [][]string
}

func newFake(t *testing.T) *fakeEx {
	t.Helper()
	return &fakeEx{
		t: t, files: map[string]fs.FileMode{}, bins: map[string]string{},
		outputs: map[string]string{}, temps: map[string][]byte{},
	}
}

func (f *fakeEx) LookPath(name string) (string, error) {
	if p, ok := f.bins[name]; ok {
		return p, nil
	}
	if slices.Contains([]string{"npm", "bun", "brew", "winget"}, name) {
		return "/tools/" + name, nil
	}
	return "", errNotFound
}

var errNotFound = errors.New("not found")

func (f *fakeEx) Run(_ context.Context, argv []string, stdin io.Reader, _, _ io.Writer) error {
	if stdin != nil {
		if b, _ := io.ReadAll(stdin); len(b) != 0 {
			f.t.Errorf("stdin must be empty, got %q", b)
		}
	}
	f.runs = append(f.runs, slices.Clone(argv))
	if f.runErr != nil {
		if err := f.runErr(argv); err != nil {
			return err
		}
	}
	if f.onRun != nil {
		f.onRun(argv)
	}
	return nil
}

func (f *fakeEx) Output(_ context.Context, argv []string) ([]byte, error) {
	if out, ok := f.outputs[strings.Join(argv, " ")]; ok {
		return []byte(out), nil
	}
	if slices.Contains([]string{"npm prefix -g", "bun pm bin -g", "brew --prefix", "winget --info"}, strings.Join(argv, " ")) {
		return []byte("/prefix"), nil
	}
	if len(argv) == 2 && argv[1] == "--version" {
		return []byte("tool 1.2.3\n"), nil
	}
	return nil, errNotFound
}

func (f *fakeEx) Fetch(_ context.Context, url string) ([]byte, error) {
	if !strings.HasPrefix(url, "https://") {
		f.t.Errorf("fetch of a non-https URL %s", url)
	}
	f.fetched = append(f.fetched, url)
	return []byte("#!/bin/sh\n"), nil
}

func (f *fakeEx) Lstat(name string) (fs.FileInfo, error) {
	if m, ok := f.files[name]; ok {
		return fakeInfo{name: filepath.Base(name), mode: m}, nil
	}
	return nil, fs.ErrNotExist
}

func (f *fakeEx) Remove(name string) error {
	f.removed = append(f.removed, name)
	delete(f.files, name)
	return nil
}

func (f *fakeEx) RemoveAll(name string) error {
	f.removedAll = append(f.removedAll, name)
	for p := range f.files {
		if p == name || strings.HasPrefix(p, name+"/") || strings.HasPrefix(p, name+`\`) {
			delete(f.files, p)
		}
	}
	return nil
}

func (f *fakeEx) Fingerprint(name string) (string, error) {
	if mode, ok := f.files[name]; ok {
		return fmt.Sprintf("%s:%d", name, mode), nil
	}
	if strings.HasPrefix(name, "/tools/") {
		return name, nil
	}
	return "", fs.ErrNotExist
}

func (f *fakeEx) RemoveOwned(name, identity string) error {
	fi, err := f.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	id, err := f.Fingerprint(name)
	if err != nil || id != identity {
		return errors.New("installation identity changed")
	}
	if fi.IsDir() && fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) == 0 {
		return f.RemoveAll(name)
	}
	return f.Remove(name)
}

func (f *fakeEx) WriteTemp(pattern string, data []byte) (string, error) {
	p := "/tmp/" + strings.Replace(pattern, "*", strconv.Itoa(len(f.temps)), 1)
	f.temps[p] = data
	return p, nil
}

func (f *fakeEx) UserPath() ([]string, error) { return slices.Clone(f.userPath), nil }

func (f *fakeEx) SetUserPath(e []string) error {
	f.userPath = slices.Clone(e)
	f.setUserPath = append(f.setUserPath, slices.Clone(e))
	return nil
}

// nativeEffect makes the files a native installer would create appear.
func (f *fakeEx) nativeEffect(rec Recipe, env Env) {
	binary := env.Expand(rec.Native.Binary)
	f.files[binary] = 0o644
	for _, tmpl := range rec.Native.Paths {
		p := env.Expand(tmpl)
		switch {
		case p == binary, strings.HasSuffix(p, "codex-code-mode-host"), strings.HasSuffix(p, ".bak"), strings.HasSuffix(p, ".new"):
			f.files[p] = 0o644
		case rec.Harness == config.Codex && strings.HasSuffix(norm(env.GOOS, p), "/bin"):
			f.files[p] = fs.ModeIrregular // a junction
		default:
			f.files[p] = fs.ModeDir | 0o755
		}
	}
}

func testEnv(goos string) Env {
	home := "/home/u"
	if goos == Windows {
		home = `C:\Users\u`
	}
	return Env{GOOS: goos, Home: home, Getenv: func(string) string { return "" }}
}

func testInputs(goos string, selected ...config.Harness) Inputs {
	env := testEnv(goos)
	return Inputs{Selected: selected, Enabled: true, GOOS: goos, Home: env.Home, Getenv: env.Getenv}
}

func newState(t *testing.T) *State {
	t.Helper()
	st, err := LoadState(filepath.Join(t.TempDir(), StateFile))
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// recordNative stores an agents-installed native CLI of h and puts its files
// and PATH entry on the fake machine.
func recordNative(t *testing.T, f *fakeEx, st *State, env Env, h config.Harness) Entry {
	t.Helper()
	rec, ok := RecipeFor(h, env.GOOS)
	if !ok || rec.Native == nil {
		t.Fatalf("no native recipe for %s on %s", h, env.GOOS)
	}
	f.nativeEffect(rec, env)
	e := Entry{Method: config.MethodNative, Binary: env.Expand(rec.Native.Binary), Version: "1.0.0", PathIdentities: map[string]string{}}
	e.BinaryIdentity, _ = f.Fingerprint(e.Binary)
	for _, p := range rec.Native.Paths {
		e.Paths = append(e.Paths, env.Expand(p))
		e.PathIdentities[env.Expand(p)], _ = f.Fingerprint(env.Expand(p))
	}
	f.bins[rec.Binary] = e.Binary
	st.Harnesses[string(h)] = e
	if err := st.Save(); err != nil {
		t.Fatal(err)
	}
	return e
}

func recordPackage(t *testing.T, f *fakeEx, st *State, h config.Harness, method, pkg string) {
	t.Helper()
	binary, manager := "/tools/"+string(h), "/tools/"+method
	f.bins[string(h)] = binary
	st.Harnesses[string(h)] = Entry{
		Method: method, Package: pkg, Version: "1.0.0",
		Binary: binary, BinaryIdentity: binary, Manager: manager, ManagerIdentity: manager, Context: "/prefix",
	}
	if err := st.Save(); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
