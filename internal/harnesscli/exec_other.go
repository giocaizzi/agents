//go:build !windows

package harnesscli

import (
	"errors"
	"fmt"
	"io/fs"
	"syscall"
)

func fileIdentity(_ string, fi fs.FileInfo) (string, error) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return "", errors.New("installation file identity is unavailable")
	}
	return fmt.Sprintf("%d/%d", st.Dev, st.Ino), nil
}

// readUserPath has nothing to read outside windows: the user PATH there is a
// shell concern the vendor scripts do not edit.
func readUserPath() ([]string, error) { return nil, nil }

func writeUserPath([]string) error { return nil }
