package harnesscli

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// These tests run against the real HKCU\Environment and the real NTFS volume
// of the Windows CI runner. HKCU\Environment\Path is process-global, so every
// test that mutates it holds userPathMu for its whole body (they are parallel
// with the rest of the package but mutually exclusive with each other).
var userPathMu sync.Mutex

// lockUserPath serializes registry tests and releases on cleanup. Registered
// before snapshotUserPath so the restore runs while the lock is still held.
func lockUserPath(t *testing.T) {
	t.Helper()
	if os.Getenv("CI") == "" {
		t.Skip("rewrites the real HKCU user Path and restores it afterwards: runs only on CI (set CI=1 to run it locally)")
	}
	userPathMu.Lock()
	t.Cleanup(userPathMu.Unlock)
}

// snapshotUserPath records the raw Path value and type and restores them (or
// deletes the value when it did not exist) on cleanup, even after a failure.
func snapshotUserPath(t *testing.T) {
	t.Helper()
	k, err := registry.OpenKey(registry.CURRENT_USER, userEnvKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		t.Fatalf("open HKCU\\%s: %v", userEnvKey, err)
	}
	orig, typ, err := k.GetStringValue("Path")
	existed := false
	switch {
	case err == nil:
		existed = true
	case errors.Is(err, registry.ErrNotExist):
	default:
		_ = k.Close()
		t.Fatalf("read original user Path: %v", err)
	}
	t.Cleanup(func() {
		defer func() { _ = k.Close() }()
		var rerr error
		switch {
		case !existed:
			rerr = k.DeleteValue("Path")
			if errors.Is(rerr, registry.ErrNotExist) {
				rerr = nil
			}
		case typ == registry.EXPAND_SZ:
			rerr = k.SetExpandStringValue("Path", orig)
		default:
			rerr = k.SetStringValue("Path", orig)
		}
		if rerr != nil {
			t.Errorf("restore user Path (value %q, type %d): %v", orig, typ, rerr)
		}
		broadcastEnvChange()
	})
}

// putUserPath force-sets the raw Path value with an explicit registry type.
func putUserPath(t *testing.T, val string, typ uint32) {
	t.Helper()
	k, err := registry.OpenKey(registry.CURRENT_USER, userEnvKey, registry.SET_VALUE)
	if err != nil {
		t.Fatalf("open HKCU\\%s: %v", userEnvKey, err)
	}
	defer func() { _ = k.Close() }()
	if typ == registry.EXPAND_SZ {
		err = k.SetExpandStringValue("Path", val)
	} else {
		err = k.SetStringValue("Path", val)
	}
	if err != nil {
		t.Fatalf("seed user Path: %v", err)
	}
}

func rawUserPath(t *testing.T) (string, uint32) {
	t.Helper()
	k, err := registry.OpenKey(registry.CURRENT_USER, userEnvKey, registry.QUERY_VALUE)
	if err != nil {
		t.Fatalf("open HKCU\\%s: %v", userEnvKey, err)
	}
	defer func() { _ = k.Close() }()
	val, typ, err := k.GetStringValue("Path")
	if err != nil {
		t.Fatalf("read user Path: %v", err)
	}
	return val, typ
}

// oddPath has leading, trailing and repeated semicolons, mixed-case duplicates
// and an unexpanded variable; every segment must survive verbatim.
var oddPath = []string{
	"", `C:\AgentsTest\Bin`, "", "", `c:\agentstest\bin`, `%USERPROFILE%\agents-test`, `C:\AgentsTest\BIN`, "",
}

func TestWindowsUserPathRoundTripPreservesSegmentsAndType(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		seed uint32
	}{
		{"expandable stays expandable", registry.EXPAND_SZ},
		{"plain string stays plain", registry.SZ},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			lockUserPath(t)
			snapshotUserPath(t)
			putUserPath(t, `C:\seed`, tc.seed)

			if err := writeUserPath(oddPath); err != nil {
				t.Fatalf("writeUserPath: %v", err)
			}
			got, err := readUserPath()
			if err != nil {
				t.Fatalf("readUserPath: %v", err)
			}
			if !slices.Equal(got, oddPath) {
				t.Fatalf("segments changed:\n got %q\nwant %q", got, oddPath)
			}
			raw, typ := rawUserPath(t)
			if want := ";C:\\AgentsTest\\Bin;;;c:\\agentstest\\bin;%USERPROFILE%\\agents-test;C:\\AgentsTest\\BIN;"; raw != want {
				t.Fatalf("raw value = %q, want %q", raw, want)
			}
			if typ != tc.seed {
				t.Fatalf("registry type = %d, want %d preserved", typ, tc.seed)
			}
		})
	}
}

func TestWindowsUserPathCreatedWhenUnsetIsExpandable(t *testing.T) {
	t.Parallel()
	lockUserPath(t)
	snapshotUserPath(t)
	k, err := registry.OpenKey(registry.CURRENT_USER, userEnvKey, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	delErr := k.DeleteValue("Path")
	_ = k.Close()
	if delErr != nil && !errors.Is(delErr, registry.ErrNotExist) {
		t.Fatalf("delete user Path: %v", delErr)
	}

	got, err := readUserPath()
	if err != nil || got != nil {
		t.Fatalf("readUserPath on unset Path = %q, %v; want nil, nil", got, err)
	}
	want := []string{`C:\AgentsTest\Only`}
	if err := writeUserPath(want); err != nil {
		t.Fatalf("writeUserPath: %v", err)
	}
	raw, typ := rawUserPath(t)
	if raw != want[0] || typ != registry.EXPAND_SZ {
		t.Fatalf("created Path = %q type %d, want %q type %d (a new Path must stay expandable)", raw, typ, want[0], registry.EXPAND_SZ)
	}
}

// mkJunction creates link -> target with a real NTFS junction and registers
// cleanup that removes the junction itself (never its target).
func mkJunction(t *testing.T, link, target string) {
	t.Helper()
	if out, err := exec.CommandContext(t.Context(), "cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Fatalf("mklink /J %s %s: %v\n%s", link, target, err, out)
	}
	t.Cleanup(func() { _ = os.Remove(link) })
}

func TestWindowsRemoveOwnedJunctionIsNotFollowed(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	target := filepath.Join(base, "target")
	sentinel := filepath.Join(target, "sentinel.txt")
	if err := os.MkdirAll(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sentinel, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "install", "bin-junction")
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	mkJunction(t, link, target)

	id, err := fingerprint(link)
	if err != nil {
		t.Fatalf("fingerprint junction: %v", err)
	}
	if err := removeOwned(link, id); err != nil {
		t.Fatalf("removeOwned junction: %v", err)
	}
	if _, err := os.Lstat(link); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("junction still present after removal: %v", err)
	}
	if b, err := os.ReadFile(sentinel); err != nil || string(b) != "keep" {
		t.Fatalf("removal followed the junction and damaged the target: %q, %v", b, err)
	}
}

func TestWindowsRemoveOwnedRefusesRetargetedJunction(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	first, second := filepath.Join(base, "first"), filepath.Join(base, "second")
	for _, d := range []string{first, second} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "sentinel.txt"), []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(base, "link")
	mkJunction(t, link, first)
	id, err := fingerprint(link)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	mkJunction(t, link, second)

	if err := removeOwned(link, id); err == nil {
		t.Fatal("removeOwned accepted a junction re-pointed after the identity was recorded")
	}
	for _, d := range []string{first, second} {
		if _, err := os.Stat(filepath.Join(d, "sentinel.txt")); err != nil {
			t.Fatalf("target %s damaged: %v", d, err)
		}
	}
}

func TestWindowsNativeAncestorsRejectsJunctionAncestor(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	protectedHome := filepath.Join(t.TempDir(), ".claude")
	victim := filepath.Join(protectedHome, "bin", "tool.exe")
	if err := os.MkdirAll(filepath.Dir(victim), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(victim, []byte("protected"), 0o600); err != nil {
		t.Fatal(err)
	}
	// home\local is a junction into the protected config home.
	mkJunction(t, filepath.Join(home, "local"), protectedHome)

	env := Env{GOOS: Windows, Home: home}
	ex := reviewDiskEx{newFake(t)}
	through := filepath.Join(home, "local", "bin", "tool.exe")
	if nativeAncestors(ex, env, through) {
		t.Fatal("a junction ancestor pointing into a protected config home was accepted")
	}

	// A plain directory chain below the same home is still accepted.
	plain := filepath.Join(home, "real", "bin", "tool.exe")
	if err := os.MkdirAll(filepath.Dir(plain), 0o700); err != nil {
		t.Fatal(err)
	}
	if !nativeAncestors(ex, env, plain) {
		t.Fatal("a plain directory ancestor chain was rejected")
	}
	if b, err := os.ReadFile(victim); err != nil || string(b) != "protected" {
		t.Fatalf("protected file damaged: %q, %v", b, err)
	}
}
