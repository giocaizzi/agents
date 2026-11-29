package harnesscli

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var errNotFoundContext = errors.New("package manager context is empty")

// validNative validates the entire record before any deletion or registry edit.
// Environment overrides are deliberately re-expanded: a changed context is drift.
func validNative(env Env, rec Recipe, e Entry) bool {
	if rec.Native == nil || e.Binary != env.Expand(rec.Native.Binary) || !absoluteClean(env.GOOS, e.Binary) || e.BinaryIdentity == "" || e.Package != "" {
		return false
	}
	if id, ok := e.PathIdentities[e.Binary]; ok && id != e.BinaryIdentity {
		return false
	}
	allowed := make([]string, len(rec.Native.Paths))
	for i, p := range rec.Native.Paths {
		allowed[i] = env.Expand(p)
	}
	last := -1
	binaryCovered := false
	for _, p := range e.Paths {
		if !absoluteClean(env.GOOS, p) || protected(env, p) || e.PathIdentities[p] == "" {
			return false
		}
		i := slices.Index(allowed[last+1:], p)
		if i < 0 {
			return false
		}
		last += i + 1
		binaryCovered = binaryCovered || covers(env.GOOS, p, e.Binary)
	}
	if len(e.PathIdentities) != len(e.Paths) {
		return false
	}
	if !e.Removing && !binaryCovered {
		return false
	}
	return validPathEntries(env, e)
}

func validPathEntries(env Env, e Entry) bool {
	if len(e.PathEntries) != len(e.PathOccurrences) || len(e.PathEntries) != len(e.PathTotals) {
		return false
	}
	binDir := path.Dir(strings.ReplaceAll(e.Binary, `\`, "/"))
	if env.GOOS == Windows {
		binDir = strings.ReplaceAll(binDir, "/", `\`)
	}
	for i, p := range e.PathEntries {
		if env.GOOS != Windows || p != binDir {
			return false
		}
		if e.PathOccurrences[i] < 1 || e.PathTotals[i] < e.PathOccurrences[i] {
			return false
		}
		for j := range i {
			if p == e.PathEntries[j] && e.PathOccurrences[i] == e.PathOccurrences[j] {
				return false
			}
		}
	}
	if !pathSnapshotMatches(e.PathSnapshot, e) {
		return false
	}
	return !e.PathCleanupReady || (e.Removing && len(e.Paths) == 0 && pathSnapshotMatches(e.PathCleanupBefore, e) &&
		slices.Equal(removeEntries(e.PathCleanupBefore, e.PathEntries, e.PathOccurrences), e.PathCleanupAfter))
}

func absoluteClean(goos, p string) bool {
	if goos == Windows {
		p = strings.ReplaceAll(p, `\`, "/")
		return len(p) > 3 && p[1:3] == ":/" && path.Clean(p) == p && !strings.ContainsAny(p[3:], ":\x00")
	}
	return path.IsAbs(p) && path.Clean(p) == p
}

// nativeAncestors rejects links/junctions between the user's home and the
// deletion parent. The home itself may be an OS-provided alias (e.g. /var).
func nativeAncestors(ex Executor, env Env, p string) bool {
	p = strings.ReplaceAll(p, `\`, "/")
	home := strings.ReplaceAll(env.Home, `\`, "/")
	for parent := path.Dir(p); parent != "." && parent != "/" && !samePath(env.GOOS, parent, home); parent = path.Dir(parent) {
		if env.GOOS == Windows && len(parent) == 2 && parent[1] == ':' {
			break
		}
		check := parent
		if env.GOOS == Windows {
			check = strings.ReplaceAll(parent, "/", `\`)
		}
		fi, err := ex.Lstat(check)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false
		}
		if err == nil && (!fi.IsDir() || fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0) {
			return false
		}
	}
	return true
}

// Fingerprint records contents and metadata, including the resolved target of
// links. Native self-updates change this evidence and are conservatively drift.
func (System) Fingerprint(name string) (string, error) {
	if testing.Testing() {
		return "", errTesting
	}
	return fingerprint(name)
}

func fingerprint(name string) (string, error) {
	fi, err := os.Lstat(name)
	if err != nil {
		return "", fmt.Errorf("identify installation: %w", err)
	}
	if !fi.IsDir() && !fi.Mode().IsRegular() && fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) == 0 {
		return "", errors.New("installation object has a special file type")
	}
	h := sha256.New()
	if fi.Mode()&fs.ModeIrregular != 0 && fi.Mode()&fs.ModeSymlink == 0 {
		// A Windows junction (mount point) is irregular and EvalSymlinks leaves
		// it unresolved. Identify the link itself without opening or following it.
		return linkFingerprint(h, name, fi)
	}
	resolved, err := filepath.EvalSymlinks(name)
	if err != nil {
		return "", fmt.Errorf("resolve installation: %w", err)
	}
	fileID, err := fileIdentity(name, fi)
	if err != nil {
		return "", err
	}
	fmt.Fprintf(h, "%s\x00%d\x00%s", resolved, fi.Mode(), fileID)
	if fi.IsDir() {
		return hex.EncodeToString(h.Sum(nil)), nil
	}
	before, statErr := os.Lstat(resolved)
	if statErr != nil {
		return "", fmt.Errorf("stat installation target: %w", statErr)
	}
	if !before.IsDir() && !before.Mode().IsRegular() {
		return "", errors.New("installation target has a special file type")
	}
	f, openErr := openIdentityTarget(resolved)
	if openErr != nil {
		return "", fmt.Errorf("read installation identity: %w", openErr)
	}
	defer func() { _ = f.Close() }()
	target, statErr := f.Stat()
	if statErr != nil {
		return "", fmt.Errorf("stat installation identity: %w", statErr)
	}
	if (!target.IsDir() && !target.Mode().IsRegular()) || !os.SameFile(before, target) {
		return "", errors.New("installation target changed before opening")
	}
	targetID, idErr := fileIdentity(resolved, target)
	if idErr != nil {
		return "", idErr
	}
	fmt.Fprintf(h, "\x00%s", targetID)
	if target.IsDir() {
		return hex.EncodeToString(h.Sum(nil)), nil
	}
	if !target.Mode().IsRegular() {
		return "", errors.New("installation target is not a regular file")
	}
	fmt.Fprintf(h, "\x00%d\x00%d", target.Size(), target.ModTime().UnixNano())
	if _, copyErr := io.Copy(h, f); copyErr != nil {
		return "", fmt.Errorf("hash installation identity: %w", copyErr)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// linkFingerprint identifies a reparse point by its path, mode, file id and
// recorded target; it never reads the target's contents.
func linkFingerprint(h hash.Hash, name string, fi fs.FileInfo) (string, error) {
	target, err := os.Readlink(name)
	if err != nil {
		return "", fmt.Errorf("read installation link: %w", err)
	}
	fileID, err := fileIdentity(name, fi)
	if err != nil {
		return "", err
	}
	fmt.Fprintf(h, "link\x00%s\x00%d\x00%s\x00%s", name, fi.Mode(), fileID, target)
	return hex.EncodeToString(h.Sum(nil)), nil
}

// RemoveOwned anchors deletion to a resolved parent. Root.RemoveAll cannot
// traverse a replaced child link/junction outside that parent.
func (System) RemoveOwned(name, identity string) error {
	if testing.Testing() {
		return errTesting
	}
	return removeOwned(name, identity)
}

func removeOwned(name, identity string) error {
	parent, err := filepath.EvalSymlinks(filepath.Dir(name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("resolve removal parent: %w", err)
	}
	root, err := os.OpenRoot(parent)
	if err != nil {
		return fmt.Errorf("open removal boundary: %w", err)
	}
	defer func() { _ = root.Close() }()
	current, err := fingerprint(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil || current != identity {
		return errors.New("installation identity changed before removal")
	}
	opened, err := root.Stat(".")
	if err != nil {
		return fmt.Errorf("stat removal boundary: %w", err)
	}
	live, err := os.Stat(filepath.Dir(name))
	if err != nil || !os.SameFile(opened, live) {
		return errors.New("installation parent changed before removal")
	}
	if err := root.RemoveAll(filepath.Base(name)); err != nil {
		return fmt.Errorf("remove owned installation: %w", err)
	}
	return nil
}
