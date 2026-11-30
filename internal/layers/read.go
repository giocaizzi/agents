package layers

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"regexp"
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

// openFailure is why openNoFollow gave no file.
type openFailure struct {
	status Status
	err    string
}

// readFile reads and parses one file. The file is opened without following a
// symlink and without blocking, then checked through the open descriptor, so a
// file swapped in after discovery cannot dodge the checks.
func readFile(path string, f apply.Format) fileState {
	file, fail := openNoFollow(path)
	if fail != nil {
		return fileState{status: fail.status, err: fail.err}
	}
	defer file.Close()
	info, err := file.Stat()
	switch {
	case err != nil:
		return fileState{status: StatusUnreadable, err: cause(err)}
	case !info.Mode().IsRegular():
		return fileState{status: StatusIrregular}
	case info.Size() > MaxFileSize:
		return fileState{status: StatusTooLarge}
	}
	data, tooLarge, err := readCapped(file)
	switch {
	case err != nil:
		return fileState{status: StatusUnreadable, err: cause(err)}
	case tooLarge:
		return fileState{status: StatusTooLarge}
	}
	doc, err := apply.Parse(f, string(data))
	if err != nil {
		return fileState{status: StatusInvalid, err: parseCause(f, err)}
	}
	return fileState{status: StatusFound, doc: doc}
}

// readCapped reads r to its end, giving up past MaxFileSize bytes (a file that
// grew after its size was checked).
func readCapped(r io.Reader) (data []byte, tooLarge bool, err error) {
	data, err = io.ReadAll(io.LimitReader(r, MaxFileSize+1))
	if err != nil {
		return nil, false, fmt.Errorf("read file: %w", err)
	}
	return data, len(data) > MaxFileSize, nil
}

// missing reports whether err means the path does not exist.
func missing(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

var lineRe = regexp.MustCompile(`line (\d+)`)

// parseCause is the reason a document does not parse: a fixed message naming
// the format and, when the parser gives one, the line. Nothing else of the
// parser's text is kept, since it may quote a value of the file.
func parseCause(f apply.Format, err error) string {
	s := "does not parse as " + strings.ToUpper(f.String())
	if m := lineRe.FindStringSubmatch(err.Error()); m != nil {
		s += " (line " + m[1] + ")"
	}
	return s
}

// cause is a short, single-line reason for a read error err, without the
// file's path. A read error never carries file content.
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
		for _, k := range l.Keys {
			if slices.Contains(s.IgnoreKeys, k) {
				l.IgnoredKeys = append(l.IgnoredKeys, k)
			}
		}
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
