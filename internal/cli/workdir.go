package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/giocaizzi/agents/internal/apply"
	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/harness"
	"github.com/giocaizzi/agents/internal/layers"
)

const dirFlagUsage = "inspect the native files seen from this directory instead of the working directory"

// Status and owner words of a native server or settings key.
const (
	nativeEffective = "effective"
	nativeShadowed  = "shadowed"
	nativeIgnored   = "ignored"
	ownerAgents     = "agents"
	ownerUser       = "user"
)

// workdirView is the working directory a native view was built for.
type workdirView struct {
	Dir  string `json:"dir"`
	Root string `json:"root"`
}

// nativeView is the native layers seen from one directory.
type nativeView struct {
	dir     string
	layers  []layers.Layer
	secrets apply.SecretSet
}

func (v *nativeView) workdir() *workdirView {
	return &workdirView{Dir: sanitize(v.dir), Root: sanitize(layers.ProjectRoot(v.dir))}
}

// workdir resolves the directory of the native view: the -dir flag, else the
// working directory. With neither there is no view.
func (d Deps) workdir(dirFlag string) (string, bool, error) {
	if dirFlag != "" {
		abs, err := filepath.Abs(dirFlag)
		if err != nil {
			return "", false, fmt.Errorf("resolve %s: %w", dirFlag, err)
		}
		info, err := os.Stat(abs)
		if err != nil {
			return "", false, fmt.Errorf("-dir: %w", err)
		}
		if !info.IsDir() {
			return "", false, fmt.Errorf("-dir: %s is not a directory", abs)
		}
		return abs, true, nil
	}
	if d.Getwd == nil {
		return "", false, nil
	}
	wd, err := d.Getwd()
	if err != nil {
		return "", false, fmt.Errorf("working directory: %w", err)
	}
	return wd, true, nil
}

// nativeLayers discovers the layers of the selected harnesses seen from dir.
func (d Deps) nativeLayers(r *config.Resolved, dir string) []layers.Layer {
	return d.discoverLayers(r, dir, harness.Selected(r.Harnesses))
}

// discoverLayers discovers the layers of hs, in the order given.
func (d Deps) discoverLayers(r *config.Resolved, dir string, hs []config.Harness) []layers.Layer {
	names := make([]string, len(hs))
	for i, h := range hs {
		names[i] = string(h)
	}
	return layers.Discover(layers.Env{
		Home: d.home(), Cwd: dir, GOOS: d.GOOS, Getenv: d.Getenv, SystemDirs: d.SystemDirs,
		Managed: d.managedKeysFunc(r),
	}, names)
}

// managedKeysFunc returns the keys agents wrote in a file: the apply manifest
// and the manifest of the directory the layer was resolved from. A manifest
// that cannot be read is reported once on stderr and counts as none.
func (d Deps) managedKeysFunc(r *config.Resolved) func(path, base string) [][]string {
	var once sync.Once
	warn := func(err error) {
		once.Do(func() { fmt.Fprintf(d.Stderr, "warning: read manifest: %v\n", err) })
	}
	return func(path, base string) [][]string {
		var out [][]string
		for _, state := range []string{filepath.Join(r.Dirs.State, "apply.json"), syncManifestPath(r.Dirs.State, base)} {
			keys, err := apply.ManagedKeys(state, path)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				warn(err)
			}
			for _, k := range keys {
				if !slices.ContainsFunc(out, func(o []string) bool { return slices.Equal(o, k) }) {
					out = append(out, k)
				}
			}
		}
		return out
	}
}

// nativeView builds the native view of dirFlag, or nil when there is none.
func (d Deps) nativeView(r *config.Resolved, dirFlag string, hs []config.Harness) (*nativeView, error) {
	dir, ok, err := d.workdir(dirFlag)
	if err != nil || !ok {
		return nil, err
	}
	var ls []layers.Layer
	if hs != nil {
		ls = d.discoverLayers(r, dir, hs)
	} else {
		ls = d.nativeLayers(r, dir)
	}
	secrets := append(config.Secrets(&r.Config), layers.Secrets(ls)...)
	return &nativeView{dir: dir, layers: ls, secrets: apply.NewSecretSet(secrets)}, nil
}

// scopeWord is a layer scope as printed.
func scopeWord(s layers.Scope) string { return sanitize(string(s)) }
