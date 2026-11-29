//go:build !windows

package harnesscli

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestRound2FingerprintRejectsFIFO(t *testing.T) {
	t.Parallel()
	if os.Getenv("AGENTS_REVIEW_FIFO_CHILD") == "1" {
		assertFIFOIdentityRejected(t)
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRound2FingerprintRejectsFIFO$")
	// The race runtime otherwise sleeps for one second at exit, which would
	// consume this child's entire deadline even after successful FIFO rejection.
	cmd.Env = append(os.Environ(), "AGENTS_REVIEW_FIFO_CHILD=1", "GORACE="+os.Getenv("GORACE")+" atexit_sleep_ms=0")
	out, err := cmd.CombinedOutput()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatal("fingerprint blocks opening a FIFO; every ownership probe hangs instead of reporting drift")
	}
	if err != nil {
		t.Fatalf("fingerprint child: %v\n%s", err, out)
	}
}

func assertFIFOIdentityRejected(t *testing.T) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "claude")
	if err := syscall.Mkfifo(p, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := fingerprint(p); err == nil {
		t.Fatal("special installation files must be rejected")
	}
	link := p + "-link"
	if err := os.Symlink(p, link); err != nil {
		t.Fatal(err)
	}
	if _, err := fingerprint(link); err == nil {
		t.Fatal("symlinks to special installation files must be rejected")
	}
	// A replacement after the type check must not block in the opener.
	f, err := openIdentityTarget(p)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if fi, statErr := f.Stat(); statErr != nil || fi.Mode()&os.ModeNamedPipe == 0 {
		t.Fatalf("opened object type=%v err=%v", fi, statErr)
	}
	regular := p + "-regular"
	reviewWrite(t, regular, "binary")
	regularLink := regular + "-link"
	if linkErr := os.Symlink(regular, regularLink); linkErr != nil {
		t.Fatal(linkErr)
	}
	if opened, openErr := openIdentityTarget(regularLink); openErr == nil {
		_ = opened.Close()
		t.Fatal("identity opener followed a replacement symlink")
	}
}
