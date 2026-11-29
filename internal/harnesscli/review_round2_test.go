package harnesscli

import (
	"slices"
	"testing"

	"github.com/giocaizzi/agents/internal/config"
)

func TestRound2PendingRemovalNotPresent(t *testing.T) {
	t.Parallel()
	f := &reviewPathEx{fakeEx: newFake(t), failSet: true}
	st, in := newState(t), testInputs(Windows, config.OMP)
	e := recordNative(t, f.fakeEx, st, in.Env(), config.OMP)
	added := in.Env().Expand("~/AppData/Local/omp")
	e.PathEntries = []string{added}
	e.PathOccurrences, e.PathTotals = []int{1}, []int{1}
	e.PathSnapshot = []string{`C:\Tools`, added}
	st.Harnesses["omp"] = e
	f.userPath = []string{`C:\Tools`, added}
	res := reviewRemove(t, f, in, st, config.OMP)
	if len(res) != 1 || res[0].Word != WordError {
		t.Fatalf("first removal=%+v", res)
	}
	clear(f.bins)
	if _, err := f.Lstat(e.Binary); err == nil {
		t.Fatal("test requires the executable to have been removed")
	}
	loaded, err := LoadState(st.path)
	if err != nil {
		t.Fatal(err)
	}
	probes := Probe(t.Context(), f, in, loaded)
	if s := statusOf(probes, config.OMP); s.Source != SourceMissing || s.Path != "" || s.Version != "" || !s.Owned || !s.Removing {
		t.Fatalf("pending cleanup is not executable presence: %+v", s)
	}
	actions, findings := PlanInstall(in, probes, []config.Harness{config.OMP}, "")
	if len(findings) == 0 && slices.ContainsFunc(actions, func(a Action) bool { return a.Kind == KindPresent }) {
		t.Fatalf("install reports an absent partially removed CLI as present: %v", actions)
	}
	actions, findings = PlanApply(in, probes, loaded)
	if len(actions) == 0 && len(findings) == 0 {
		t.Fatal("apply silently leaves a selected CLI absent after partial removal")
	}
}

func TestRound2PathOccurrenceReplacement(t *testing.T) {
	t.Parallel()
	f, st, in := newFake(t), newState(t), testInputs(Windows)
	e := recordNative(t, f, st, in.Env(), config.OMP)
	added := in.Env().Expand("~/AppData/Local/omp")
	before := []string{added, `C:\Tools`}
	after := []string{added, `C:\Tools`, added}
	var err error
	e.PathEntries, e.PathOccurrences, e.PathTotals, err = addedEntries(before, after)
	if err != nil {
		t.Fatal(err)
	}
	e.PathSnapshot = after
	st.Harnesses["omp"] = e
	// User deletes their original first occurrence, then appends it after a
	// newly installed tool. Counts stay equal; the recorded occurrence index
	// now points to the user's new segment, not the installer's old segment.
	f.userPath = []string{`C:\Tools`, added, `C:\Later`, added}
	want := []string{`C:\Tools`, `C:\Later`, added}
	res := reviewRemove(t, f, in, st, config.OMP)
	unchanged := []string{`C:\Tools`, added, `C:\Later`, added}
	if !slices.Equal(f.userPath, want) && !slices.Equal(f.userPath, unchanged) {
		t.Fatalf("removed the user's replacement occurrence, not the installer occurrence: got=%q want=%q (or unchanged on drift); results=%+v", f.userPath, want, res)
	}
	if len(res) != 1 || res[0].Word != WordDrift || len(f.removed)+len(f.removedAll)+len(f.setUserPath) != 0 {
		t.Fatalf("ambiguous snapshot changed owned actions: %+v", res)
	}
}
