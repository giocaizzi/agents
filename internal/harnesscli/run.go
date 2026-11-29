package harnesscli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strings"
	"time"

	"github.com/giocaizzi/agents/internal/config"
)

// Result words, the first word of an action line.
const (
	WordInstall = "install"
	WordRemove  = "remove"
	WordDrift   = "drift"
	WordError   = "error"
	WordRefused = "refused"
	WordPresent = "present"
)

// Result is the outcome of one action.
type Result struct {
	Word    string
	Harness config.Harness
	Method  string
	Version string   // install: the installed version
	Source  string   // present: agents or user
	Lines   []string // dry run: the commands that would run
	Err     error    // set when Word is error
}

// Run executes actions in order against st. A failed action is reported and
// the rest still run. The state is saved after every action that changed it.
// A dry run runs no command that changes anything and writes no state.
func Run(ctx context.Context, ex Executor, in Inputs, st *State, actions []Action, dryRun bool, stderr io.Writer) []Result {
	now := in.Now
	if now == nil {
		now = time.Now
	}
	r := runner{ex: ex, env: in.Env(), st: st, dry: dryRun, stderr: stderr, now: now}
	results := make([]Result, 0, len(actions))
	for _, a := range actions {
		results = append(results, r.one(ctx, a))
	}
	return results
}

type runner struct {
	ex     Executor
	env    Env
	st     *State
	dry    bool
	stderr io.Writer
	now    func() time.Time
}

func (r *runner) one(ctx context.Context, a Action) Result {
	res := Result{Word: a.Kind, Harness: a.Harness, Method: a.Method, Source: a.Source}
	var err error
	switch a.Kind {
	case KindPresent:
		return res
	case KindRefused:
		res.Word = WordRefused
		return res
	case KindForget:
		res.Word = WordDrift
		err = r.forget(a.Harness)
	case KindInstall:
		res.Word = WordInstall
		err = r.install(ctx, a, &res)
	case KindRemove:
		res.Word = WordRemove
		err = r.remove(ctx, a, &res)
	default:
		err = fmt.Errorf("unknown action %q", a.Kind)
	}
	if err != nil {
		res.Word, res.Err = WordError, err
	}
	return res
}

func (r *runner) recipe(h config.Harness) (Recipe, error) {
	rec, ok := RecipeFor(h, r.env.GOOS)
	if !ok {
		return Recipe{}, fmt.Errorf("no recipe for %s on %s", h, r.env.GOOS)
	}
	return rec, nil
}

func (r *runner) forget(h config.Harness) error {
	delete(r.st.Harnesses, string(h))
	if r.dry {
		return nil
	}
	return r.st.Save()
}

func (r *runner) install(ctx context.Context, a Action, res *Result) error {
	rec, err := r.recipe(a.Harness)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, installTimeout)
	defer cancel()
	entry, err := r.installVia(ctx, rec, a.Method, res)
	if err != nil || r.dry {
		return err
	}
	res.Version = entry.Version
	r.st.Harnesses[string(a.Harness)] = entry
	return r.st.Save()
}

// installVia runs the install of one method. A dry run only fills res.Lines.
func (r *runner) installVia(ctx context.Context, rec Recipe, method string, res *Result) (Entry, error) {
	if method == config.MethodNative {
		if rec.Native == nil {
			return Entry{}, fmt.Errorf("%s has no native installer on %s", rec.Harness, r.env.GOOS)
		}
		if r.dry {
			res.Lines = []string{strings.Join(nativeArgv(rec.Native, "<"+rec.Native.URL+">"), " ")}
			return Entry{}, nil
		}
		return r.installNative(ctx, rec)
	}
	m, ok := rec.Method(method)
	if !ok {
		return Entry{}, fmt.Errorf("method %q is not offered for %s on %s", method, rec.Harness, r.env.GOOS)
	}
	if r.dry {
		res.Lines = []string{strings.Join(m.Install, " ")}
		return Entry{}, nil
	}
	return r.installPackage(ctx, rec, m)
}

func nativeArgv(n *Native, script string) []string {
	return slices.Concat(n.Interpreter, []string{script}, n.Args)
}

func (r *runner) installPackage(ctx context.Context, rec Recipe, m Method) (Entry, error) {
	if err := r.ex.Run(ctx, m.Install, strings.NewReader(""), r.stderr, r.stderr); err != nil {
		return Entry{}, fmt.Errorf("%s: %w", strings.Join(m.Install, " "), err)
	}
	e := Entry{Method: m.Name, Package: m.Package, InstalledAt: r.now().UTC().Format(time.RFC3339)}
	if p, err := r.ex.LookPath(rec.Binary); err == nil {
		e.Binary = p
		e.Version = version(ctx, r.ex, rec, p)
	} else {
		e.Version = versionUnknown
	}
	return e, nil
}

// installNative runs the vendor script and records only what it added: the
// recipe paths that did not exist before and the user PATH entries that were
// not there before.
func (r *runner) installNative(ctx context.Context, rec Recipe) (Entry, error) {
	n := rec.Native
	paths := make([]string, len(n.Paths))
	before := make([]bool, len(n.Paths))
	for i, tmpl := range n.Paths {
		paths[i] = r.env.Expand(tmpl)
		before[i] = exists(r.ex, paths[i])
	}
	binary := r.env.Expand(n.Binary)
	userBefore, err := r.userPath()
	if err != nil {
		return Entry{}, err
	}
	script, err := r.ex.Fetch(ctx, n.URL)
	if err != nil {
		return Entry{}, fmt.Errorf("fetch %s: %w", n.URL, err)
	}
	file, err := r.ex.WriteTemp("agents-install-*"+n.Ext, script)
	if err != nil {
		return Entry{}, fmt.Errorf("write installer script: %w", err)
	}
	defer func() { _ = r.ex.Remove(file) }()
	argv := nativeArgv(n, file)
	if rerr := r.ex.Run(ctx, argv, strings.NewReader(""), r.stderr, r.stderr); rerr != nil {
		return Entry{}, fmt.Errorf("%s installer: %w", rec.Binary, rerr)
	}
	if !exists(r.ex, binary) {
		return Entry{}, fmt.Errorf("the installer finished but %s does not exist", binary)
	}
	e := Entry{Method: config.MethodNative, Binary: binary, InstalledAt: r.now().UTC().Format(time.RFC3339)}
	for i, p := range paths {
		if !before[i] && exists(r.ex, p) {
			e.Paths = append(e.Paths, p)
		}
	}
	if !slices.ContainsFunc(e.Paths, func(p string) bool { return covers(r.env.GOOS, p, binary) }) {
		return Entry{}, fmt.Errorf("%s existed before the install; agents records only what the installer added", binary)
	}
	userAfter, err := r.userPath()
	if err != nil {
		return Entry{}, err
	}
	for _, p := range userAfter {
		if !r.hasEntry(userBefore, p) {
			e.PathEntries = append(e.PathEntries, p)
		}
	}
	if p, lerr := r.ex.LookPath(rec.Binary); lerr != nil || !samePath(r.env.GOOS, p, binary) {
		fmt.Fprintf(r.stderr, "warning: %s is not on PATH\n", binary)
	}
	e.Version = version(ctx, r.ex, rec, binary)
	return e, nil
}

// covers reports whether child is p or lies inside it.
func covers(goos, p, child string) bool {
	np, nc := norm(goos, p), norm(goos, child)
	return np == nc || strings.HasPrefix(nc, np+"/")
}

// userPath reads the persistent user PATH where the vendor scripts edit it.
func (r *runner) userPath() ([]string, error) {
	if r.env.GOOS != Windows {
		return nil, nil
	}
	p, err := r.ex.UserPath()
	if err != nil {
		return nil, fmt.Errorf("read user PATH: %w", err)
	}
	return p, nil
}

func (r *runner) hasEntry(list []string, p string) bool {
	return slices.ContainsFunc(list, func(q string) bool { return samePath(r.env.GOOS, p, q) })
}

func (r *runner) remove(ctx context.Context, a Action, res *Result) error {
	entry, ok := r.st.Entry(a.Harness)
	if !ok {
		return fmt.Errorf("%s is not in the install state", a.Harness)
	}
	rec, err := r.recipe(a.Harness)
	if err != nil {
		return err
	}
	res.Method = entry.Method
	if !owned(ctx, r.ex, r.env, rec, entry) { // the user changed it since: forget, never remove
		res.Word = WordDrift
		return r.forget(a.Harness)
	}
	ctx, cancel := context.WithTimeout(ctx, installTimeout)
	defer cancel()
	if entry.Method != config.MethodNative {
		m, ok := rec.Method(entry.Method)
		if !ok {
			return fmt.Errorf("method %q is not offered for %s on %s", entry.Method, a.Harness, r.env.GOOS)
		}
		if r.dry {
			res.Lines = []string{strings.Join(m.Remove, " ")}
			return nil
		}
		if err := r.ex.Run(ctx, m.Remove, strings.NewReader(""), r.stderr, r.stderr); err != nil {
			return fmt.Errorf("%s: %w", strings.Join(m.Remove, " "), err)
		}
		return r.forget(a.Harness)
	}
	return r.removeNative(a.Harness, entry, res)
}

// removeNative deletes exactly the recorded paths and the recorded user PATH
// entries. A path that fails stays in the entry so that a rerun finishes it.
func (r *runner) removeNative(h config.Harness, entry Entry, res *Result) error {
	if r.dry {
		for _, p := range entry.Paths {
			res.Lines = append(res.Lines, "delete "+p)
		}
		for _, p := range entry.PathEntries {
			res.Lines = append(res.Lines, "remove "+p+" from the user PATH")
		}
		return nil
	}
	remaining := slices.Clone(entry.Paths)
	for _, p := range entry.Paths {
		if err := r.removePath(p); err != nil {
			entry.Paths = remaining
			r.st.Harnesses[string(h)] = entry
			return errors.Join(err, r.st.Save())
		}
		remaining = remaining[1:]
	}
	entry.Paths = nil
	if len(entry.PathEntries) > 0 {
		if err := r.removeUserPath(entry.PathEntries); err != nil {
			r.st.Harnesses[string(h)] = entry
			return errors.Join(err, r.st.Save())
		}
	}
	return r.forget(h)
}

func (r *runner) removeUserPath(drop []string) error {
	cur, err := r.userPath()
	if err != nil {
		return err
	}
	kept := slices.DeleteFunc(slices.Clone(cur), func(p string) bool { return r.hasEntry(drop, p) })
	if len(kept) == len(cur) {
		return nil
	}
	if err := r.ex.SetUserPath(kept); err != nil {
		return fmt.Errorf("write user PATH: %w", err)
	}
	return nil
}

// removePath deletes one recorded path. A symlink or junction is removed
// itself, never followed. The home of a harness configuration is never
// deleted, whatever the state says.
func (r *runner) removePath(p string) error {
	if protected(r.env, p) {
		return fmt.Errorf("refusing to delete %s: it is or holds harness configuration", p)
	}
	fi, err := r.ex.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 || !fi.IsDir() {
		return r.ex.Remove(p)
	}
	return r.ex.RemoveAll(p)
}

// configHomes are the directories the harnesses keep their configuration in.
func configHomes(env Env) []string {
	return []string{
		env.Home,
		env.Expand("~/.claude"),
		env.Expand("{CODEX_HOME|~/.codex}"),
		env.Expand("~/.pi"),
		env.Expand("~/.omp"),
		env.Expand("~/.gemini"),
	}
}

// protected reports whether deleting p would delete a configuration home, a
// parent of one, or anything inside one but the codex standalone releases.
func protected(env Env, p string) bool {
	np := norm(env.GOOS, p)
	homes := configHomes(env)
	standalone := norm(env.GOOS, env.Expand("{CODEX_HOME|~/.codex}/packages/standalone"))
	for i, h := range homes {
		nh := norm(env.GOOS, h)
		switch {
		case np == nh, strings.HasPrefix(nh, np+"/"): // the home itself or a parent
			return true
		case i > 0 && strings.HasPrefix(np, nh+"/"):
			if np != standalone && !strings.HasPrefix(np, standalone+"/") {
				return true
			}
		}
	}
	return false
}
