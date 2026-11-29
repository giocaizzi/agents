package harnesscli

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/giocaizzi/agents/internal/config"
)

func TestNativeRecordValidation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		change func(*Entry)
	}{
		{"relative path", func(e *Entry) { e.Paths = []string{"../Documents"} }},
		{"traversal", func(e *Entry) { e.Paths[0] += "/../claude" }},
		{"wrong binary", func(e *Entry) { e.Binary = "/user/claude" }},
		{"unrecorded PATH", func(e *Entry) { e.PathEntries = []string{`C:\Tools`} }},
		{"missing identity", func(e *Entry) { e.BinaryIdentity = "" }},
		{"duplicate path", func(e *Entry) { e.Paths = append(e.Paths, e.Paths[0]) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f, st, in := newFake(t), newState(t), testInputs(Linux)
			e := recordNative(t, f, st, in.Env(), config.Claude)
			tc.change(&e)
			st.Harnesses["claude"] = e
			res := Run(t.Context(), f, in, st, []Action{{Kind: KindRemove, Harness: config.Claude}}, false, io.Discard)
			if len(res) != 1 || res[0].Word != WordDrift || len(f.removed)+len(f.removedAll)+len(f.setUserPath) != 0 {
				t.Fatalf("invalid record caused cleanup: %+v removed=%v trees=%v PATH=%v", res, f.removed, f.removedAll, f.setUserPath)
			}
		})
	}
}

func TestPackageContextDrift(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		change func(*fakeEx, *State)
	}{
		{"prefix", func(f *fakeEx, _ *State) { f.outputs["npm prefix -g"] = "/another-prefix" }},
		{"manager", func(f *fakeEx, _ *State) { f.bins["npm"] = "/tools/another-npm" }},
		{"binary", func(f *fakeEx, _ *State) { f.files["/tools/pi"] = 0o755 }},
		{"package", func(_ *fakeEx, st *State) { e := st.Harnesses["pi"]; e.Package = "unrelated"; st.Harnesses["pi"] = e }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f, st := newFake(t), newState(t)
			recordPackage(t, f, st, config.Pi, config.MethodNPM, "@earendil-works/pi-coding-agent")
			f.outputs["npm ls -g --depth=0 @earendil-works/pi-coding-agent"] = "@earendil-works/pi-coding-agent@1.0"
			tc.change(f, st)
			res := reviewRemove(t, f, testInputs(Linux), st, config.Pi)
			if len(res) != 1 || res[0].Word != WordDrift || len(f.runs) != 0 {
				t.Fatalf("context drift ran uninstall: %+v runs=%v", res, f.runs)
			}
		})
	}
}

func TestPathSegmentOccurrences(t *testing.T) {
	t.Parallel()
	before := []string{"", `C:\Tools`, `C:\owned`, ""}
	after := []string{"", `C:\Tools`, `C:\owned`, "", `C:\owned`, `C:\owned\.`}
	added, occurrences, totals, err := addedEntries(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(added, []string{`C:\owned`, `C:\owned\.`}) {
		t.Errorf("added=%q", added)
	}
	kept := removeEntries(after, []string{`C:\owned`}, []int{2})
	want := []string{"", `C:\Tools`, `C:\owned`, "", `C:\owned\.`}
	if !slices.Equal(kept, want) {
		t.Errorf("kept=%q want=%q", kept, want)
	}
	if !slices.Equal(occurrences, []int{2, 1}) || !slices.Equal(totals, []int{2, 1}) {
		t.Errorf("occurrences=%v totals=%v", occurrences, totals)
	}
}

type partialDiskEx struct {
	reviewDiskEx

	failPath string
}

func (f *partialDiskEx) RemoveOwned(p, identity string) error {
	if p == f.failPath {
		f.failPath = ""
		if err := os.Remove(filepath.Join(p, "release")); err != nil {
			return err
		}
		return fs.ErrPermission // Like a partially successful directory cleanup.
	}
	return f.reviewDiskEx.RemoveOwned(p, identity)
}

func TestPartialDirectoryRemovalRetry(t *testing.T) {
	t.Parallel()
	base, in, st, e := reviewNative(t)
	f := &partialDiskEx{reviewDiskEx: base, failPath: e.Paths[1]}
	res := reviewRemove(t, f, in, st, config.Claude)
	if len(res) != 1 || res[0].Word != WordError {
		t.Fatalf("first removal=%+v", res)
	}
	loaded, err := LoadState(st.path)
	if err != nil {
		t.Fatal(err)
	}
	res = reviewRemove(t, f, in, loaded, config.Claude)
	if len(res) != 1 || res[0].Word != WordRemove || len(loaded.Harnesses) != 0 {
		t.Fatalf("retry=%+v state=%+v", res, loaded.Harnesses)
	}
}

type pathSaveConflictEx struct {
	*fakeEx

	statePath string
	conflict  bool
}

func (f *pathSaveConflictEx) SetUserPath(entries []string) error {
	if err := f.fakeEx.SetUserPath(entries); err != nil {
		return err
	}
	if f.conflict {
		f.conflict = false
		b, err := os.ReadFile(f.statePath)
		if err != nil {
			return err
		}
		return os.WriteFile(f.statePath, append(b, ' '), 0o600)
	}
	return nil
}

func TestPathCleanupRetryAfterStateConflict(t *testing.T) {
	t.Parallel()
	st, in := newState(t), testInputs(Windows)
	f := &pathSaveConflictEx{fakeEx: newFake(t), statePath: st.path, conflict: true}
	e := recordNative(t, f.fakeEx, st, in.Env(), config.OMP)
	added := in.Env().Expand("~/AppData/Local/omp")
	e.PathEntries = []string{added}
	e.PathOccurrences, e.PathTotals = []int{2}, []int{2}
	st.Harnesses["omp"] = e
	f.userPath = []string{"", added, added, ""}
	res := reviewRemove(t, f, in, st, config.OMP)
	if len(res) != 1 || res[0].Word != WordError {
		t.Fatalf("first removal=%+v", res)
	}
	loaded, err := LoadState(st.path)
	if err != nil {
		t.Fatal(err)
	}
	res = reviewRemove(t, f, in, loaded, config.OMP)
	if len(res) != 1 || res[0].Word != WordRemove || !slices.Equal(f.userPath, []string{"", added, ""}) || len(f.setUserPath) != 1 {
		t.Fatalf("retry=%+v PATH=%q writes=%v", res, f.userPath, f.setUserPath)
	}
}

func TestFingerprintSameBytesReplacement(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "binary")
	reviewWrite(t, p, "same contents")
	before, err := fingerprint(p)
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if renameErr := os.Rename(p, p+"-old"); renameErr != nil {
		t.Fatal(renameErr)
	}
	reviewWrite(t, p, "same contents")
	if timeErr := os.Chtimes(p, fi.ModTime(), fi.ModTime()); timeErr != nil {
		t.Fatal(timeErr)
	}
	after, err := fingerprint(p)
	if err != nil {
		t.Fatal(err)
	}
	if before == after {
		t.Fatal("replacement with identical bytes and mtime retained identity")
	}
	if err := removeOwned(p, before); err == nil {
		t.Fatal("removed replacement using the previous identity")
	}
	if _, err := os.Stat(p); errors.Is(err, fs.ErrNotExist) {
		t.Fatal("replacement was deleted")
	}
}

func TestPrependedPathOccurrence(t *testing.T) {
	t.Parallel()
	before := []string{"first", `C:\owned`, "last"}
	after := append([]string{`C:\owned`}, before...)
	added, occurrences, totals, err := addedEntries(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(added, []string{`C:\owned`}) || !slices.Equal(occurrences, []int{1}) || !slices.Equal(totals, []int{2}) {
		t.Fatalf("added=%q occurrences=%v totals=%v", added, occurrences, totals)
	}
	if got := removeEntries(after, added, occurrences); !slices.Equal(got, before) {
		t.Errorf("remaining=%q want=%q", got, before)
	}
	if _, _, _, err := addedEntries(before, []string{"last", "first"}); err == nil {
		t.Error("accepted installer mutation of baseline segments")
	}
}

func TestNativeSelfUpdateIsDrift(t *testing.T) {
	t.Parallel()
	f, in, st, e := reviewNative(t)
	reviewWrite(t, e.Binary, "native self-update")
	res := reviewRemove(t, f, in, st, config.Claude)
	if len(res) != 1 || res[0].Word != WordDrift {
		t.Fatalf("removal=%+v", res)
	}
	if b, err := os.ReadFile(e.Binary); err != nil || string(b) != "native self-update" {
		t.Fatalf("self-update removed: body=%q err=%v", b, err)
	}
}

func TestAmbiguousPathOccurrenceIsDrift(t *testing.T) {
	t.Parallel()
	st, in, f := newState(t), testInputs(Windows), newFake(t)
	e := recordNative(t, f, st, in.Env(), config.OMP)
	added := in.Env().Expand("~/AppData/Local/omp")
	e.PathEntries, e.PathOccurrences, e.PathTotals = []string{added}, []int{1}, []int{1}
	st.Harnesses["omp"] = e
	f.userPath = []string{added, "user", added}
	res := reviewRemove(t, f, in, st, config.OMP)
	if len(res) != 1 || res[0].Word != WordDrift || len(f.removed)+len(f.setUserPath) != 0 {
		t.Fatalf("ambiguous occurrence changed installation: %+v removed=%v writes=%v", res, f.removed, f.setUserPath)
	}
}
