package layers

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
	"syscall"

	"github.com/giocaizzi/agents/internal/apply"
)

// maxErrLen caps an error cause shown for a layer.
const maxErrLen = 200

// fileState is what reading one path gave.
type fileState struct {
	status Status
	err    string
	doc    *apply.Object
}

// reader reads each distinct file once per discovery. It never writes.
type reader struct {
	cache map[string]fileState
}

func (rd *reader) read(path string, f apply.Format) fileState {
	key := path + "\x00" + f.String()
	if st, ok := rd.cache[key]; ok {
		return st
	}
	st := readFile(path, f)
	rd.cache[key] = st
	return st
}

// readFile reads and parses one file without following a symlink.
func readFile(path string, f apply.Format) fileState {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
		return fileState{status: StatusMissing}
	case err != nil:
		return fileState{status: StatusUnreadable, err: cause(err)}
	case info.Mode()&fs.ModeSymlink != 0:
		return fileState{status: StatusSymlink}
	case !info.Mode().IsRegular():
		return fileState{status: StatusIrregular}
	case info.Size() > MaxFileSize:
		return fileState{status: StatusTooLarge}
	}
	data, err := os.ReadFile(path) //nolint:gosec // G304: reading the native file is the purpose; symlinks and non-regular files are refused above
	if err != nil {
		return fileState{status: StatusUnreadable, err: cause(err)}
	}
	doc, err := apply.Parse(f, string(data))
	if err != nil {
		return fileState{status: StatusInvalid, err: cause(err)}
	}
	return fileState{status: StatusFound, doc: doc}
}

// cause is a short, single-line reason for err, without the file's path.
func cause(err error) string {
	if pe, ok := errors.AsType[*fs.PathError](err); ok {
		err = pe.Err
	}
	s := strings.Join(strings.Fields(err.Error()), " ")
	if len(s) > maxErrLen {
		s = s[:maxErrLen] + "..."
	}
	return s
}

// layer reads path and builds the layer of spec s. tables are the server
// tables (with the project directory already substituted) and under the key
// prefix they and the settings keys live below.
func (rd *reader) layer(env Env, s Spec, path, base string, rank int, under []string, tables [][]string) Layer {
	l := Layer{
		Harness: s.Harness,
		Scope:   s.Scope,
		Path:    path,
		Base:    base,
		Under:   under,
		Format:  s.Format,
		Rank:    rank,
		Note:    s.Note,
	}
	st := rd.read(path, s.Format)
	l.Status, l.Err = st.status, st.err
	if st.status != StatusFound {
		return l
	}
	l.Settings = s.Settings
	var managed [][]string
	if env.Managed != nil {
		managed = env.Managed(path, base)
	}
	if s.Settings {
		l.Keys, l.ManagedKeys = settingKeys(st.doc, under, managed)
	}
	l.Servers = readServers(st.doc, tables, managed)
	return l
}

// lookupObject follows path through nested objects.
func lookupObject(doc *apply.Object, path []string) *apply.Object {
	cur := doc
	for _, k := range path {
		if cur == nil {
			return nil
		}
		v, _ := cur.Get(k)
		cur, _ = v.(*apply.Object)
	}
	return cur
}

// settingKeys are the sorted top-level keys of the document below under, and
// those among them that managed records as written.
func settingKeys(doc *apply.Object, under []string, managed [][]string) (keys, managedKeys []string) {
	obj := lookupObject(doc, under)
	if obj == nil {
		return nil, nil
	}
	keys = slices.Sorted(maps.Keys(obj.Values))
	written := map[string]bool{}
	for _, p := range managed {
		if len(p) > len(under) && slices.Equal(p[:len(under)], under) {
			written[p[len(under)]] = true
		}
	}
	for _, k := range keys {
		if written[k] {
			managedKeys = append(managedKeys, k)
		}
	}
	return keys, managedKeys
}
