package harnesscli

import (
	"bytes"
	"context"
	"slices"

	"github.com/giocaizzi/agents/internal/config"
)

// Sources of a CLI, as Status.Source reports them.
const (
	SourceAgents  = "agents"  // agents installed it (in state, ownership holds)
	SourceUser    = "user"    // found, but not installed by agents
	SourceApp     = "app"     // detect-only application
	SourceMissing = "missing" // not found
)

// Status is what is known about the CLI of one harness.
type Status struct {
	Harness    config.Harness
	Source     string
	Path       string // where it was found ("" when missing)
	Version    string // "unknown" when it cannot be read, "" when missing
	Recorded   string // method recorded in the state ("" without an entry)
	Configured string // method apply would use
	InState    bool   // the state has an entry
	Owned      bool   // the entry's ownership check holds
}

// Probe reports the status of every harness, in canonical order. It runs only
// read-only commands.
func Probe(ctx context.Context, ex Executor, in Inputs, st *State) []Status {
	env := in.Env()
	out := make([]Status, 0, len(config.All()))
	for _, h := range config.All() {
		out = append(out, probeOne(ctx, ex, env, in, st, h))
	}
	return out
}

func probeOne(ctx context.Context, ex Executor, env Env, in Inputs, st *State, h config.Harness) Status {
	s := Status{Harness: h, Source: SourceMissing, Configured: in.MethodFor(h)}
	rec, ok := RecipeFor(h, env.GOOS)
	if !ok {
		return s
	}
	path, app := resolve(ex, env, rec)
	if entry, has := st.Entry(h); has {
		s.InState, s.Recorded = true, entry.Method
		s.Owned = owned(ctx, ex, env, rec, entry)
		if s.Owned && path == "" {
			path = entry.Binary
		}
	}
	switch {
	case s.Owned:
		s.Source = SourceAgents
	case path == "":
		return s
	case app:
		s.Source = SourceApp
	default:
		s.Source = SourceUser
	}
	s.Path = path
	s.Version = versionUnknown
	if !app {
		s.Version = version(ctx, ex, rec, path)
	}
	return s
}

// resolve finds the CLI: PATH first, then where the vendor script puts it
// (it may not be on PATH), then the application locations.
func resolve(ex Executor, env Env, rec Recipe) (path string, app bool) {
	if p, err := ex.LookPath(rec.Binary); err == nil {
		return p, false
	}
	if rec.Native != nil {
		if p := env.Expand(rec.Native.Binary); exists(ex, p) {
			return p, false
		}
	}
	for _, tmpl := range rec.AppPaths {
		if p := env.Expand(tmpl); exists(ex, p) {
			return p, true
		}
	}
	return "", false
}

func exists(ex Executor, path string) bool {
	_, err := ex.Lstat(path)
	return err == nil
}

func version(ctx context.Context, ex Executor, rec Recipe, path string) string {
	out, err := ex.Output(ctx, append([]string{path}, rec.VersionArgs...))
	if err != nil {
		return versionUnknown
	}
	return ParseVersion(string(out))
}

// owned re-checks that what agents recorded is still what is installed:
// native compares the resolved binary and the recorded paths, a package
// method asks its manager.
func owned(ctx context.Context, ex Executor, env Env, rec Recipe, e Entry) bool {
	if e.Method == config.MethodNative {
		if rec.Native == nil || e.Binary == "" {
			return false
		}
		path, _ := resolve(ex, env, rec)
		if path == "" || !samePath(env.GOOS, path, e.Binary) {
			return false
		}
		return !slices.ContainsFunc(e.Paths, func(p string) bool { return !exists(ex, p) })
	}
	m, ok := rec.Method(e.Method)
	if !ok {
		return false
	}
	out, err := ex.Output(ctx, m.Check)
	return err == nil && (m.Contains == "" || bytes.Contains(out, []byte(m.Contains)))
}
