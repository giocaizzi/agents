package apply

import (
	"errors"
	"fmt"
	"io/fs"
)

// ErrNoKey is returned by SetKey when the key is not in the document.
var ErrNoKey = errors.New("key not in the document")

// SetKey returns src (TOML or YAML) with the existing key at path set to
// value, edited in place so comments, key order and layout survive. It never
// adds a key: a missing path is ErrNoKey.
func SetKey(src string, f Format, path []string, value any) (string, error) {
	if f != TOML && f != YAML {
		return "", fmt.Errorf("set key: %s files are not supported", formatName(f))
	}
	if len(path) == 0 {
		return "", errors.New("set key: empty path")
	}
	live, err := parseLive(f, src)
	if err != nil {
		return "", err
	}
	if getPath(live, path) == nil {
		return "", ErrNoKey
	}
	merged, _ := clone(live).(*Object)
	setPath(merged, path, value)
	return renderOrPatch(f, src, live, merged)
}

// DiffKey is the unified diff of an edit of the key at path in the file at
// filePath: values of other keys show as «unmanaged» and secrets as «redacted».
func DiffKey(filePath string, f Format, path []string, oldText, newText string) string {
	return buildDiff(Target{Path: filePath, Format: f}, [][]string{path}, oldText, newText)
}

// WriteFile replaces path with data atomically (temp file, sync, rename).
func WriteFile(path string, data []byte, mode fs.FileMode) error {
	return writeAtomic(path, data, mode, nil)
}

// ErrChanged is wrapped by WriteFileIfUnchanged when the file no longer holds
// the text it was read as.
var ErrChanged = errChanged

// WriteFileIfUnchanged is WriteFile that first checks, just before the
// replace, that path still holds read; otherwise it writes nothing and the
// error wraps ErrChanged.
func WriteFileIfUnchanged(path string, data []byte, mode fs.FileMode, read string) error {
	return writeAtomic(path, data, mode, unchangedSince(path, read, true))
}
