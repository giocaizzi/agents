//go:build windows

package layers

import (
	"io/fs"
	"os"
)

// openNoFollow checks path with Lstat (a symlink or a non-regular file is
// refused), opens it and requires the descriptor to be the same file, so a
// swap between the two is caught.
func openNoFollow(path string) (*os.File, *openFailure) {
	before, err := os.Lstat(path)
	switch {
	case missing(err):
		return nil, &openFailure{status: StatusMissing}
	case err != nil:
		return nil, &openFailure{status: StatusUnreadable, err: cause(err)}
	case before.Mode()&fs.ModeSymlink != 0:
		return nil, &openFailure{status: StatusSymlink}
	case !before.Mode().IsRegular():
		return nil, &openFailure{status: StatusIrregular}
	}
	f, err := os.Open(path) //nolint:gosec // G304: reading the native file is the purpose
	if err != nil {
		return nil, &openFailure{status: StatusUnreadable, err: cause(err)}
	}
	after, err := f.Stat()
	if err != nil || !os.SameFile(before, after) {
		_ = f.Close()
		return nil, &openFailure{status: StatusUnreadable, err: "changed while reading"}
	}
	return f, nil
}
