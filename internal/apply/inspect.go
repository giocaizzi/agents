package apply

import "slices"

// Read-only access for callers that display native files without writing
// them: the same decoder apply uses for a live file, and the key paths the
// manifest records as written by agents.

// Parse decodes the text of a JSON, JSONC, TOML or YAML file into an ordered
// document, exactly as apply reads a live file. Empty text is an empty
// document; Text has no document and fails.
func Parse(f Format, text string) (*Object, error) {
	return parseLive(f, text)
}

// String is the manifest name of the format: json, jsonc, toml, yaml or text.
func (f Format) String() string { return formatName(f) }

// ManagedKeys returns the key paths that the manifest at statePath records as
// written by agents in the file at path, sorted. A missing manifest, an
// unknown version or an unrecorded path gives none.
func ManagedKeys(statePath, path string) ([][]string, error) {
	m, err := loadManifest(statePath)
	if err != nil {
		return nil, err
	}
	keys := slices.Clone(m.Files[path].Keys)
	slices.SortFunc(keys, func(a, b []string) int { return slices.Compare(a, b) })
	return keys, nil
}
