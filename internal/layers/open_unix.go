//go:build !windows

package layers

import (
	"errors"
	"os"
	"syscall"
)

// openNoFollow opens path read-only without following a symlink in the last
// element and without blocking on a FIFO or device; the caller checks the
// descriptor (Stat), not the path.
func openNoFollow(path string) (*os.File, *openFailure) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0) //nolint:gosec // G304: reading the native file is the purpose
	switch {
	case err == nil:
		return f, nil
	case missing(err):
		return nil, &openFailure{status: StatusMissing}
	case errors.Is(err, syscall.ELOOP), errors.Is(err, syscall.EMLINK):
		// O_NOFOLLOW on a symlink: ELOOP (Linux, macOS), EMLINK (FreeBSD).
		return nil, &openFailure{status: StatusSymlink}
	}
	return nil, &openFailure{status: StatusUnreadable, err: cause(err)}
}
