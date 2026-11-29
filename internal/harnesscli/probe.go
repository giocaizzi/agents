package harnesscli

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"slices"
	"strings"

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
	Removing   bool   // remaining cleanup exists; not proof of executable presence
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
		s.Removing = entry.Removing
		s.Owned = owned(ctx, ex, env, rec, entry)
		if s.Owned && path == "" && !s.Removing {
			path = entry.Binary
		}
	}
	switch {
	case path == "":
		return s
	case s.Owned:
		s.Source = SourceAgents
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

// owned fails closed when identity, recipe boundaries or manager context drift.
func owned(ctx context.Context, ex Executor, env Env, rec Recipe, e Entry) bool {
	if e.Method == config.MethodNative {
		return ownedNative(ex, env, rec, e)
	}
	m, ok := rec.Method(e.Method)
	if !ok || e.Package != m.Package || e.Removing || len(e.Paths)+len(e.PathEntries) != 0 {
		return false
	}
	p, err := ex.LookPath(rec.Binary)
	if err != nil || !samePath(env.GOOS, p, e.Binary) || !matchesIdentity(ex, p, e.BinaryIdentity) {
		return false
	}
	manager, identity, context, err := packageContext(ctx, ex, m)
	if err != nil || manager != e.Manager || identity != e.ManagerIdentity || context != e.Context {
		return false
	}
	out, err := ex.Output(ctx, m.Check)
	return err == nil && (m.Contains == "" || bytes.Contains(out, []byte(m.Contains)))
}

func ownedNative(ex Executor, env Env, rec Recipe, e Entry) bool {
	if !validNative(env, rec, e) || !ownedPathEntries(ex, e) {
		return false
	}
	for _, p := range e.Paths {
		if !nativeAncestors(ex, env, p) {
			return false
		}
		id, err := ex.Fingerprint(p)
		if e.Removing && errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || id != e.PathIdentities[p] {
			return false
		}
	}
	return ownedNativeBinary(ex, env, rec, e)
}

func ownedNativeBinary(ex Executor, env Env, rec Recipe, e Entry) bool {
	if e.Removing {
		if !slices.ContainsFunc(e.Paths, func(p string) bool { return covers(env.GOOS, p, e.Binary) }) {
			return !exists(ex, e.Binary)
		}
		if !exists(ex, e.Binary) {
			return true
		}
	} else {
		p, _ := resolve(ex, env, rec)
		if !samePath(env.GOOS, p, e.Binary) {
			return false
		}
	}
	if id, ok := e.PathIdentities[e.Binary]; ok {
		return id == e.BinaryIdentity
	}
	return matchesIdentity(ex, e.Binary, e.BinaryIdentity)
}

func ownedPathEntries(ex Executor, e Entry) bool {
	if len(e.PathEntries) == 0 {
		return true
	}
	cur, err := ex.UserPath()
	if err != nil {
		return false
	}
	if e.PathCleanupReady {
		return slices.Equal(cur, e.PathCleanupBefore) || slices.Equal(cur, e.PathCleanupAfter)
	}
	return pathSnapshotMatches(cur, e)
}

func pathTotalsMatch(cur []string, e Entry) bool {
	for i, p := range e.PathEntries {
		count := 0
		for _, q := range cur {
			if p == q {
				count++
			}
		}
		if count != e.PathTotals[i] {
			return false
		}
	}
	return true
}

// A duplicate occurrence has no individual identity: only an unchanged full
// snapshot proves its position. For unique entries, an unchanged snapshot
// prefix permits later unrelated appends without inferring shifted ownership.
func pathSnapshotMatches(cur []string, e Entry) bool {
	if len(e.PathEntries) == 0 {
		return true
	}
	if len(e.PathSnapshot) == 0 || len(cur) < len(e.PathSnapshot) ||
		!slices.Equal(cur[:len(e.PathSnapshot)], e.PathSnapshot) || !pathTotalsMatch(cur, e) {
		return false
	}
	for _, total := range e.PathTotals {
		if total > 1 {
			return slices.Equal(cur, e.PathSnapshot)
		}
	}
	return true
}

func matchesIdentity(ex Executor, p, expected string) bool {
	if expected == "" {
		return false
	}
	id, err := ex.Fingerprint(p)
	return err == nil && id == expected
}

func packageContext(ctx context.Context, ex Executor, m Method) (manager, identity, prefix string, err error) {
	manager, err = ex.LookPath(m.Install[0])
	if err != nil {
		return "", "", "", err
	}
	identity, err = ex.Fingerprint(manager)
	if err != nil {
		return "", "", "", err
	}
	var args []string
	switch m.Name {
	case config.MethodNPM:
		args = []string{cmdNPM, "prefix", "-g"}
	case config.MethodBun:
		args = []string{cmdBun, "pm", "bin", "-g"}
	case config.MethodBrew:
		args = []string{config.MethodBrew, "--prefix"}
	case config.MethodWinget:
		args = []string{cmdWinget, "--info"}
	}
	out, err := ex.Output(ctx, args)
	prefix = strings.TrimSpace(string(out))
	if err == nil && prefix == "" {
		err = errNotFoundContext
	}
	return manager, identity, prefix, err
}
