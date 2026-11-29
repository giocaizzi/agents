//go:build !windows

package harnesscli

// readUserPath has nothing to read outside windows: the user PATH there is a
// shell concern the vendor scripts do not edit.
func readUserPath() ([]string, error) { return nil, nil }

func writeUserPath([]string) error { return nil }
