package layers

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// dirPlaceholder is the element of a Spec.Servers path that stands for the
// project directory key.
const dirPlaceholder = "{dir}"

// Discover lists the layers of the named harnesses as seen from env.Cwd, in
// the order of harnesses, each harness's layers by ascending Rank. Fixed-path
// layers are listed whether or not the file exists; walked layers only where
// a file exists, plus the working directory's candidate when none does. A
// path that is the same as a user layer of the harness (a project inside the
// home directory at its root) is listed once, as the user layer.
func Discover(env Env, harnesses []string) []Layer {
	cwd := filepath.Clean(env.Cwd)
	root := ProjectRoot(cwd)
	rd := &reader{cache: map[string]fileState{}}
	out := make([]Layer, 0, len(harnesses)*8)
	for _, h := range harnesses {
		var ls []Layer
		seen := map[string]bool{}
		for _, s := range specs {
			if s.Harness != h {
				continue
			}
			for _, l := range rd.candidates(env, s, cwd, root) {
				key := l.Path + "\x00" + strings.Join(l.Under, "\x00")
				if seen[key] {
					continue
				}
				seen[key] = true
				ls = append(ls, l)
			}
		}
		slices.SortStableFunc(ls, func(a, b Layer) int { return a.Rank - b.Rank })
		out = append(out, ls...)
	}
	return out
}

// ProjectRoot is the nearest directory at or above cwd that holds a .git
// entry (directory or file), else cwd.
func ProjectRoot(cwd string) string {
	cwd = filepath.Clean(cwd)
	for dir := cwd; ; {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return cwd
		}
		dir = parent
	}
}

// candidates resolves one spec into its layers.
func (rd *reader) candidates(env Env, s Spec, cwd, root string) []Layer {
	switch s.Base {
	case Home:
		return rd.fixed(env, s, filepath.Join(env.Home, filepath.FromSlash(s.Path)), cwd, root)
	case VSCodeUser:
		return rd.fixed(env, s, filepath.Join(vscodeUserDir(env), filepath.FromSlash(s.Path)), cwd, root)
	case System:
		dir := env.SystemDirs[s.SystemKey]
		if dir == "" {
			return nil
		}
		return rd.fixed(env, s, filepath.Join(dir, filepath.FromSlash(s.Path)), cwd, root)
	case Root:
		return []Layer{rd.layer(env, s, filepath.Join(root, filepath.FromSlash(s.Path)), root, s.Rank, nil, s.Servers)}
	case Cwd:
		return []Layer{rd.layer(env, s, filepath.Join(cwd, filepath.FromSlash(s.Path)), cwd, s.Rank, nil, s.Servers)}
	case Walk:
		return rd.walk(env, s, cwd, root)
	}
	return nil
}

// fixed resolves a spec at a fixed path. A "{dir}" server table yields one
// layer per distinct project directory (the working directory, then the root).
func (rd *reader) fixed(env Env, s Spec, path, cwd, root string) []Layer {
	base := filepath.Dir(path)
	if !hasDirPlaceholder(s.Servers) {
		return []Layer{rd.layer(env, s, path, base, s.Rank, nil, s.Servers)}
	}
	dirs := []string{cwd}
	ranks := []int{s.Rank}
	if root != cwd {
		dirs = append(dirs, root)
		ranks = append(ranks, s.Rank-1)
	}
	out := make([]Layer, 0, len(dirs))
	for i, dir := range dirs {
		tables, under := resolveDir(s.Servers, dir)
		out = append(out, rd.layer(env, s, path, base, ranks[i], under, tables))
	}
	return out
}

// walk lists the files of s in every directory from root down to cwd.
func (rd *reader) walk(env Env, s Spec, cwd, root string) []Layer {
	dirs := []string{root}
	if rel, err := filepath.Rel(root, cwd); err == nil && rel != "." {
		dir := root
		for part := range strings.SplitSeq(rel, string(filepath.Separator)) {
			dir = filepath.Join(dir, part)
			dirs = append(dirs, dir)
		}
	}
	var out []Layer
	for depth, dir := range dirs {
		l := rd.layer(env, s, filepath.Join(dir, filepath.FromSlash(s.Path)), dir, s.Rank+10*depth, nil, s.Servers)
		if l.Status != StatusMissing {
			out = append(out, l)
		}
	}
	if len(out) == 0 {
		last := len(dirs) - 1
		out = append(out, rd.layer(env, s, filepath.Join(cwd, filepath.FromSlash(s.Path)), cwd, s.Rank+10*last, nil, s.Servers))
	}
	return out
}

func hasDirPlaceholder(tables [][]string) bool {
	return slices.ContainsFunc(tables, func(t []string) bool { return slices.Contains(t, dirPlaceholder) })
}

// resolveDir replaces the placeholder with dir and returns the key prefix up
// to and including it.
func resolveDir(tables [][]string, dir string) (resolved [][]string, under []string) {
	for _, t := range tables {
		r := make([]string, len(t))
		for i, e := range t {
			if e == dirPlaceholder {
				e = dir
				if under == nil {
					under = append(slices.Clone(r[:i]), dir)
				}
			}
			r[i] = e
		}
		resolved = append(resolved, r)
	}
	return resolved, under
}

// vscodeUserDir is VS Code's user directory on env.GOOS.
func vscodeUserDir(env Env) string {
	switch env.GOOS {
	case "darwin":
		return filepath.Join(env.Home, "Library", "Application Support", "Code", "User")
	case "windows":
		appData := ""
		if env.Getenv != nil {
			appData = env.Getenv("APPDATA")
		}
		if appData == "" {
			appData = filepath.Join(env.Home, "AppData", "Roaming")
		}
		return filepath.Join(appData, "Code", "User")
	}
	return filepath.Join(env.Home, ".config", "Code", "User")
}
