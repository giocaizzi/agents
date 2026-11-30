//go:build !windows

package layers

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A FIFO in place of a native file is reported, never opened (opening it would
// block).
func TestDiscoverFIFOIsNotAFile(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	cwd := mkdir(t, t.TempDir())
	fifo := filepath.Join(cwd, ".mcp.json")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo unsupported: %v", err)
	}
	done := make(chan []Layer, 1)
	go func() { done <- Discover(testEnv(home, cwd), []string{"claude"}) }()
	select {
	case ls := <-done:
		l := findLayer(t, ls, fifo)
		if l.Status != StatusIrregular {
			t.Errorf("status = %q, want %q", l.Status, StatusIrregular)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Discover blocked on a FIFO")
	}
}
