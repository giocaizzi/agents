//go:build !windows

package layers

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/giocaizzi/agents/internal/apply"
)

// A FIFO in place of a native file is reported, never blocked on (the file is
// opened non-blocking and checked through the descriptor).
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

// A symlink is refused when the file is opened, never followed, whatever it
// points to.
func TestReadFileRefusesSymlinkAtOpen(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	target := put(t, filepath.Join(dir, "real.json"), `{}`)
	for name, to := range map[string]string{"file": target, "dir": dir, "dangling": filepath.Join(dir, "none")} {
		link := filepath.Join(dir, name+".json")
		if err := os.Symlink(to, link); err != nil {
			t.Fatal(err)
		}
		if st := readFile(link, apply.JSON); st.status != StatusSymlink || st.doc != nil {
			t.Errorf("%s: status = %q, want %q", name, st.status, StatusSymlink)
		}
	}
}
