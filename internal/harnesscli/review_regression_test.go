package harnesscli

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/giocaizzi/agents/internal/config"
)

// reviewDiskEx uses real files only below t.TempDir; commands remain fake.
type reviewDiskEx struct{ *fakeEx }

func (f reviewDiskEx) Lstat(p string) (fs.FileInfo, error)  { return os.Lstat(p) }
func (f reviewDiskEx) Remove(p string) error                { return os.Remove(p) }
func (f reviewDiskEx) RemoveAll(p string) error             { return os.RemoveAll(p) }
func (f reviewDiskEx) Fingerprint(p string) (string, error) { return fingerprint(p) }
func (f reviewDiskEx) RemoveOwned(p, identity string) error { return removeOwned(p, identity) }

func reviewWrite(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
}

func reviewNative(t *testing.T) (reviewDiskEx, Inputs, *State, Entry) {
	t.Helper()
	in := testInputs(runtime.GOOS, config.Claude)
	in.Home = t.TempDir()
	f, st := reviewDiskEx{newFake(t)}, newState(t)
	rec, _ := RecipeFor(config.Claude, runtime.GOOS)
	f.onRun = func([]string) {
		reviewWrite(t, in.Env().Expand(rec.Native.Binary), "agents binary")
		reviewWrite(t, in.Env().Expand(rec.Native.Paths[1])+"/release", "agents release")
	}
	res := Run(t.Context(), f, in, st, []Action{{Kind: KindInstall, Harness: config.Claude, Method: config.MethodNative}}, false, io.Discard)
	if len(res) != 1 || res[0].Err != nil {
		t.Fatalf("install: %+v", res)
	}
	e, _ := st.Entry(config.Claude)
	return f, in, st, e
}

func reviewRemove(t *testing.T, ex Executor, in Inputs, st *State, h config.Harness) []Result {
	t.Helper()
	actions, findings := PlanRemove(Probe(t.Context(), ex, in, st), []config.Harness{h})
	if len(findings) != 0 {
		t.Fatalf("findings: %v", findings)
	}
	return Run(t.Context(), ex, in, st, actions, false, io.Discard)
}

func TestReviewNativeOwnershipBoundaries(t *testing.T) {
	t.Parallel()
	t.Run("tampered paths cannot delete unrelated data", func(t *testing.T) {
		t.Parallel()
		f, in, st, e := reviewNative(t)
		victim := filepath.Join(in.Home, "Documents", "important")
		reviewWrite(t, victim, "user data")
		e.Paths = append(e.Paths, filepath.Dir(victim))
		st.Harnesses["claude"] = e
		if err := st.Save(); err != nil {
			t.Fatal(err)
		}
		loaded, err := LoadState(st.path)
		if err != nil {
			return // Rejecting invalid state is safe.
		}
		res := reviewRemove(t, f, in, loaded, config.Claude)
		if _, err := os.Stat(victim); err != nil {
			t.Fatalf("tampered state deleted user data: %v; results=%+v", err, res)
		}
	})
	t.Run("same pathname user replacement survives", func(t *testing.T) {
		t.Parallel()
		f, in, st, e := reviewNative(t)
		if err := os.Remove(e.Binary); err != nil {
			t.Fatal(err)
		}
		reviewWrite(t, e.Binary, "user replacement")
		res := reviewRemove(t, f, in, st, config.Claude)
		if body, err := os.ReadFile(e.Binary); err != nil || string(body) != "user replacement" {
			t.Fatalf("removed replacement: body=%q err=%v results=%+v", body, err, res)
		}
	})
	t.Run("symlinked ancestor cannot redirect deletion into config", func(t *testing.T) {
		t.Parallel()
		f, in, st, _ := reviewNative(t)
		share := filepath.Join(in.Home, ".local", "share")
		if err := os.Rename(share, share+"-old"); err != nil {
			t.Fatal(err)
		}
		configHome := filepath.Join(in.Home, ".claude")
		victim := filepath.Join(configHome, "claude", "settings.json")
		reviewWrite(t, victim, "user settings")
		if err := os.Symlink(configHome, share); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		res := reviewRemove(t, f, in, st, config.Claude)
		if _, err := os.Stat(victim); err != nil {
			t.Fatalf("followed symlink ancestor and deleted config: %v; results=%+v", err, res)
		}
	})
}

func TestReviewPackageManagerContextChange(t *testing.T) {
	t.Parallel()
	f, st := newFake(t), newState(t)
	recordPackage(t, f, st, config.Pi, config.MethodNPM, "@earendil-works/pi-coding-agent")
	e := st.Harnesses["pi"]
	e.Binary = "/old-node/bin/pi"
	st.Harnesses["pi"] = e
	// Switching Node versions changes npm's global prefix. The new package is user-owned.
	f.bins["pi"] = "/new-node/bin/pi"
	f.outputs["npm ls -g --depth=0 @earendil-works/pi-coding-agent"] = "@earendil-works/pi-coding-agent@2.0.0"
	res := reviewRemove(t, f, testInputs(Linux), st, config.Pi)
	if len(f.runs) != 0 {
		t.Fatalf("uninstalled a package in the replacement npm prefix: %v; results=%+v", f.runs, res)
	}
}

type reviewPathEx struct {
	*fakeEx

	failSet bool
}

func (f *reviewPathEx) SetUserPath(entries []string) error {
	if f.failSet {
		return errors.New("registry temporarily unavailable")
	}
	return f.fakeEx.SetUserPath(entries)
}

func TestReviewWindowsPathOwnership(t *testing.T) {
	t.Parallel()
	t.Run("preserve user-added equivalent entry", func(t *testing.T) {
		t.Parallel()
		f, st := newFake(t), newState(t)
		in := testInputs(Windows)
		e := recordNative(t, f, st, in.Env(), config.OMP)
		added := in.Env().Expand("~/AppData/Local/omp")
		userEntry := added + `\.`
		e.PathEntries = []string{added}
		e.PathOccurrences, e.PathTotals = []int{1}, []int{1}
		e.PathSnapshot = []string{`C:\Tools`, added}
		st.Harnesses["omp"] = e
		f.userPath = []string{`C:\Tools`, added, userEntry, ""}
		res := reviewRemove(t, f, in, st, config.OMP)
		if !slices.Equal(f.userPath, []string{`C:\Tools`, userEntry, ""}) {
			t.Fatalf("changed unrelated PATH entries: %q; results=%+v", f.userPath, res)
		}
	})
	t.Run("retry registry cleanup after binary removal", func(t *testing.T) {
		t.Parallel()
		f := &reviewPathEx{fakeEx: newFake(t), failSet: true}
		st, in := newState(t), testInputs(Windows)
		e := recordNative(t, f.fakeEx, st, in.Env(), config.OMP)
		added := in.Env().Expand("~/AppData/Local/omp")
		e.PathEntries = []string{added}
		e.PathOccurrences, e.PathTotals = []int{1}, []int{1}
		e.PathSnapshot = []string{`C:\Tools`, added}
		st.Harnesses["omp"] = e
		f.userPath = []string{`C:\Tools`, added}
		res := reviewRemove(t, f, in, st, config.OMP)
		if len(res) != 1 || res[0].Word != WordError {
			t.Fatalf("first remove: %+v", res)
		}
		clear(f.bins) // The successfully removed executable is no longer resolvable.
		f.failSet = false
		res = reviewRemove(t, f, in, st, config.OMP)
		if !slices.Equal(f.userPath, []string{`C:\Tools`}) {
			t.Fatalf("retry forgot pending PATH cleanup: %q; results=%+v", f.userPath, res)
		}
	})
}
