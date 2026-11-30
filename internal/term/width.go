package term

import (
	"io"
	"os"
	"strconv"

	xterm "golang.org/x/term"
)

const defaultCols = 80

// IsTTY reports whether w is a terminal. Unlike [NewStyle] it ignores
// NO_COLOR and TERM: it says where the output goes, not how to colour it.
func IsTTY(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && xterm.IsTerminal(int(f.Fd()))
}

// Cols returns the width to truncate to: the real terminal width when w is a
// terminal, else COLUMNS when it is a positive number, else 80. It is used
// only to truncate, never to wrap.
func Cols(w io.Writer, getenv func(string) string) int {
	if f, ok := w.(*os.File); ok && xterm.IsTerminal(int(f.Fd())) {
		if n, _, err := xterm.GetSize(int(f.Fd())); err == nil && n > 0 {
			return n
		}
	}
	if getenv == nil {
		getenv = os.Getenv
	}
	if n, err := strconv.Atoi(getenv("COLUMNS")); err == nil && n > 0 {
		return n
	}
	return defaultCols
}
