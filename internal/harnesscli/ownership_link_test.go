//go:build !windows

package harnesscli

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A directory link is fingerprinted and removed as the link, never its target.
func TestFingerprintAndRemoveOwnedDirectoryLinkKeepsTarget(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	first, second := filepath.Join(base, "first"), filepath.Join(base, "second")
	for _, d := range []string{first, second} {
		reviewWrite(t, filepath.Join(d, "sentinel"), "keep")
	}
	link := filepath.Join(base, "bin")
	if err := os.Symlink(first, link); err != nil {
		t.Fatal(err)
	}
	id, err := fingerprint(link)
	if err != nil {
		t.Fatalf("fingerprint directory link: %v", err)
	}
	if rmErr := os.Remove(link); rmErr != nil {
		t.Fatal(rmErr)
	}
	if lnErr := os.Symlink(second, link); lnErr != nil {
		t.Fatal(lnErr)
	}
	if staleErr := removeOwned(link, id); staleErr == nil {
		t.Fatal("removeOwned accepted a re-pointed directory link")
	}
	id, err = fingerprint(link)
	if err != nil {
		t.Fatal(err)
	}
	if rmErr := removeOwned(link, id); rmErr != nil {
		t.Fatalf("removeOwned: %v", rmErr)
	}
	if _, err := os.Lstat(link); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("link remains: %v", err)
	}
	for _, d := range []string{first, second} {
		if _, err := os.Stat(filepath.Join(d, "sentinel")); err != nil {
			t.Fatalf("target %s damaged: %v", d, err)
		}
	}
}
