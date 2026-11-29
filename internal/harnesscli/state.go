package harnesscli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/giocaizzi/agents/internal/config"
)

const stateVersion = 1

// StateFile is the name of the install state inside the state directory.
const StateFile = "install.json"

// Entry records one CLI agents installed.
type Entry struct {
	Method            string            `json:"method"`
	Binary            string            `json:"binary"`
	Paths             []string          `json:"paths"`        // native: exactly what removal deletes
	PathEntries       []string          `json:"path_entries"` // user PATH entries the install added
	Package           string            `json:"package"`
	Version           string            `json:"version"`
	InstalledAt       string            `json:"installed_at"`
	BinaryIdentity    string            `json:"binary_identity,omitempty"`
	PathIdentities    map[string]string `json:"path_identities,omitempty"`
	Manager           string            `json:"manager,omitempty"`
	ManagerIdentity   string            `json:"manager_identity,omitempty"`
	Context           string            `json:"context,omitempty"`
	Removing          bool              `json:"removing,omitempty"`
	PathCleanupBefore []string          `json:"path_cleanup_before,omitempty"`
	PathCleanupAfter  []string          `json:"path_cleanup_after,omitempty"`
	PathCleanupReady  bool              `json:"path_cleanup_ready,omitempty"`
	PathOccurrences   []int             `json:"path_occurrences,omitempty"`
	PathTotals        []int             `json:"path_totals,omitempty"`
	PathSnapshot      []string          `json:"path_snapshot,omitempty"`
}

// State is install.json. It remembers the bytes it was loaded from so that a
// save fails, instead of overwriting, when another process changed the file
// in between.
type State struct {
	Version   int              `json:"version"`
	Harnesses map[string]Entry `json:"harnesses"`
	path      string
	loaded    []byte // nil when the file did not exist
}

// LoadState reads path. A missing file is an empty state; a corrupt or
// unsupported one is an error, and nothing may run against it.
func LoadState(path string) (*State, error) {
	st := &State{Version: stateVersion, Harnesses: map[string]Entry{}, path: path}
	data, err := os.ReadFile(filepath.Clean(path))
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read install state: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var disk State
	if err := dec.Decode(&disk); err != nil {
		return nil, fmt.Errorf("install state %s is corrupt (fix or delete it): %w", path, err)
	}
	if dec.More() {
		return nil, fmt.Errorf("install state %s is corrupt (fix or delete it): trailing data", path)
	}
	if disk.Version != stateVersion {
		return nil, fmt.Errorf("install state %s has version %d, this agents reads %d", path, disk.Version, stateVersion)
	}
	for name := range disk.Harnesses {
		if !config.Harness(name).Valid() {
			return nil, fmt.Errorf("install state %s names unknown harness %q (fix or delete it)", path, name)
		}
	}
	st.Harnesses = disk.Harnesses
	if st.Harnesses == nil {
		st.Harnesses = map[string]Entry{}
	}
	st.loaded = data
	return st, nil
}

// Entry returns the record of h.
func (s *State) Entry(h config.Harness) (Entry, bool) {
	e, ok := s.Harnesses[string(h)]
	return e, ok
}

// Recorded lists the harnesses with an entry, in canonical order.
func (s *State) Recorded() []config.Harness {
	var out []config.Harness
	for _, h := range config.All() {
		if _, ok := s.Harnesses[string(h)]; ok {
			out = append(out, h)
		}
	}
	return out
}

// Save writes the state atomically (temp file in the same directory, then
// rename). It fails when the file changed since it was loaded or last saved.
func (s *State) Save() error {
	cur, err := os.ReadFile(filepath.Clean(s.path))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		cur = nil
	case err != nil:
		return fmt.Errorf("read install state: %w", err)
	}
	if !bytes.Equal(cur, s.loaded) {
		return fmt.Errorf("install state %s changed while agents ran; rerun", s.path)
	}
	for name, e := range s.Harnesses {
		e.Paths = nonNil(e.Paths)
		e.PathEntries = nonNil(e.PathEntries)
		s.Harnesses[name] = e
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("encode install state: %w", err)
	}
	data = append(data, '\n')
	dir := filepath.Dir(s.path)
	if merr := os.MkdirAll(dir, 0o700); merr != nil {
		return fmt.Errorf("create state dir: %w", merr)
	}
	tmp, err := os.CreateTemp(dir, ".install-*.tmp")
	if err != nil {
		return fmt.Errorf("write install state: %w", err)
	}
	_, werr := tmp.Write(data)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), s.path)
	}
	if werr != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("write install state: %w", werr)
	}
	s.loaded = data
	return nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return slices.Clone(s)
}
