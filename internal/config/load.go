package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Options are the inputs of Load. Everything the loader touches is injected.
type Options struct {
	// Getenv reads the environment. Required.
	Getenv func(string) string
	// GOOS selects the os overlay and the platform directories (default runtime.GOOS).
	GOOS string
	// Home is the user home (default os.UserHomeDir).
	Home string
	// ConfigPath is an explicit user config file; it must exist. A .yaml or
	// .yml extension selects YAML, anything else TOML; "-" uses Format.
	ConfigPath string
	// Format is the format of a config read from "-": "toml" (default when
	// empty) or "yaml". It does not affect files with a path.
	Format string
	// Profile is the -profile flag.
	Profile string
	// Harnesses is the -harnesses flag.
	Harnesses []string
	// Stat defaults to os.Stat.
	Stat func(string) (fs.FileInfo, error)
	// ReadFile defaults to os.ReadFile.
	ReadFile func(string) ([]byte, error)
}

// Resolved is the result of Load.
type Resolved struct {
	Config            Config
	Profile           string
	Harnesses         []Harness
	HarnessesDetected bool
	// Files are the config files read, lowest precedence first.
	Files []string
	// Origin maps every dotted leaf path of Config to the layer that set it.
	Origin map[string]string
	Dirs   Dirs
}

type loader struct {
	opts   Options
	merged map[string]any
	origin map[string]string
	files  []string
}

// Load resolves the configuration. Precedence, lowest first: defaults, user
// config, os overlay, selected profile overlay, env, flags.
// Tables merge recursively; scalars and arrays replace.
func Load(opts Options) (*Resolved, error) {
	if opts.Getenv == nil {
		return nil, errors.New("config: Options.Getenv is required")
	}
	switch opts.Format {
	case "", formatTOML, formatYAML:
	default:
		return nil, fmt.Errorf("config: unknown format %q; want toml or yaml", opts.Format)
	}
	if opts.GOOS == "" {
		opts.GOOS = runtime.GOOS
	}
	if opts.Home == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("find home: %w", err)
		}
		opts.Home = home
	}
	if opts.Stat == nil {
		opts.Stat = os.Stat
	}
	if opts.ReadFile == nil {
		opts.ReadFile = os.ReadFile
	}
	dirs := ResolveDirs(opts.Getenv, opts.GOOS, opts.Home)
	l := &loader{opts: opts, merged: map[string]any{}, origin: map[string]string{}}

	l.apply("default", map[string]any{
		"schema_version": int64(1),
		"instructions":   map[string]any{"dir": filepath.Join(dirs.Config, "instructions")},
		"install":        map[string]any{"enabled": true},
	})
	if err := l.loadUser(dirs); err != nil {
		return nil, err
	}
	l.applyOS()
	profile, err := l.applyProfile()
	if err != nil {
		return nil, err
	}
	l.applyEnvAndFlags()

	cfg, err := decodeStrict(l.merged)
	if err != nil {
		return nil, fmt.Errorf("decode merged config: %w", err)
	}
	r := &Resolved{Config: cfg, Profile: profile, Files: l.files, Dirs: dirs, Origin: l.finalOrigin()}
	// An absent key means auto-detect; an explicit list, empty included, is the
	// selection.
	if _, set := l.merged["harnesses"]; set {
		r.Harnesses = cfg.Harnesses
	} else {
		r.Harnesses = detect(opts)
		r.HarnessesDetected = true
		r.Origin["harnesses"] = "auto-detect"
	}
	return r, nil
}

func (l *loader) loadUser(dirs Dirs) error {
	path := l.opts.ConfigPath
	if path == "" {
		path = l.opts.Getenv("AGENTS_CONFIG")
	}
	if path != "" {
		data, err := l.opts.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read config: %w", err)
		}
		return l.loadData(path, data, l.formatOf(path))
	}
	return l.loadDefault(dirs.Config)
}

// defaultFiles are the file names of the default config directory, one format
// each.
func defaultFiles() []string { return []string{"config.toml", "config.yaml", "config.yml"} }

// loadDefault loads the one config file of dir; two or more are an error, none
// leaves the defaults.
func (l *loader) loadDefault(dir string) error {
	var names []string
	var data []byte
	for _, name := range defaultFiles() {
		b, err := l.opts.ReadFile(filepath.Join(dir, name))
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return fmt.Errorf("read config: %w", err)
		}
		names, data = append(names, name), b
	}
	switch len(names) {
	case 0:
		return nil
	case 1:
		path := filepath.Join(dir, names[0])
		return l.loadData(path, data, l.formatOf(path))
	default:
		return conflictError(dir, names)
	}
}

func conflictError(dir string, names []string) error {
	return fmt.Errorf("config: %s holds %s; keep one", dir, joinNames(names))
}

// File returns the path of the user config file Load would read: the
// explicit ConfigPath, else $AGENTS_CONFIG, else the one default file of the
// config directory. It returns "" when none exists and the conflict error when
// two default files exist. It reads nothing, so an unparsable file still has a
// path.
func File(opts Options) (string, error) {
	if opts.Getenv == nil {
		return "", errors.New("config: Options.Getenv is required")
	}
	if opts.ConfigPath != "" {
		return opts.ConfigPath, nil
	}
	if p := opts.Getenv("AGENTS_CONFIG"); p != "" {
		return p, nil
	}
	if opts.GOOS == "" {
		opts.GOOS = runtime.GOOS
	}
	if opts.Home == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("find home: %w", err)
		}
		opts.Home = home
	}
	if opts.Stat == nil {
		opts.Stat = os.Stat
	}
	dir := ResolveDirs(opts.Getenv, opts.GOOS, opts.Home).Config
	var names []string
	for _, name := range defaultFiles() {
		if _, err := opts.Stat(filepath.Join(dir, name)); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return "", fmt.Errorf("stat config: %w", err)
		}
		names = append(names, name)
	}
	switch len(names) {
	case 0:
		return "", nil
	case 1:
		return filepath.Join(dir, names[0]), nil
	default:
		return "", conflictError(dir, names)
	}
}

// joinNames renders "a", "a and b" or "a, b and c".
func joinNames(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// formatOf picks the format of path: -format for stdin ("-", default TOML),
// else the extension (.yaml and .yml are YAML, anything else TOML).
func (l *loader) formatOf(path string) string {
	if path == "-" {
		if l.opts.Format == "" {
			return formatTOML
		}
		return l.opts.Format
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".yaml", ".yml":
		return formatYAML
	default:
		return formatTOML
	}
}

// loadData decodes one config file strictly and layers it.
func (l *loader) loadData(path string, data []byte, format string) error {
	var m map[string]any
	var err error
	if format == formatYAML {
		m, err = decodeYAMLFile(path, data)
	} else {
		m, err = decodeTOMLFile(path, data)
	}
	if err != nil {
		return err
	}
	l.files = append(l.files, path)
	l.apply(path, m)
	return nil
}

// decodeError names the file, the key and the line of a strict decode failure.
func decodeError(path string, err error) error {
	if sm, ok := errors.AsType[*toml.StrictMissingError](err); ok {
		errs := make([]error, 0, len(sm.Errors))
		for i := range sm.Errors {
			row, _ := sm.Errors[i].Position()
			errs = append(errs, fmt.Errorf("%s:%d: unknown key %q", path, row, strings.Join(sm.Errors[i].Key(), ".")))
		}
		return errors.Join(errs...)
	}
	if de, ok := errors.AsType[*toml.DecodeError](err); ok {
		row, col := de.Position()
		return fmt.Errorf("%s:%d:%d: %s", path, row, col, strings.TrimPrefix(de.Error(), "toml: "))
	}
	return fmt.Errorf("%s: %w", path, err)
}

func (l *loader) applyOS() {
	osTable, _ := l.merged["os"].(map[string]any)
	ov, ok := osTable[l.opts.GOOS].(map[string]any)
	if !ok {
		return
	}
	l.apply("os "+l.opts.GOOS, overlay(ov))
}

// applyProfile picks the profile (flag, then env, then the merged key) and
// merges its overlay.
func (l *loader) applyProfile() (string, error) {
	name, _ := l.merged["profile"].(string)
	if v := l.opts.Getenv("AGENTS_PROFILE"); v != "" {
		name = v
	}
	if l.opts.Profile != "" {
		name = l.opts.Profile
	}
	if name == "" {
		return "", nil
	}
	profiles, _ := l.merged["profiles"].(map[string]any)
	p, ok := profiles[name].(map[string]any)
	if !ok {
		return "", fmt.Errorf("unknown profile %q (declared: %s)", name, strings.Join(slices.Sorted(maps.Keys(profiles)), ", "))
	}
	l.apply("profile "+name, overlay(p))
	return name, nil
}

func (l *loader) applyEnvAndFlags() {
	if v := l.opts.Getenv("AGENTS_PROFILE"); v != "" {
		l.apply("env AGENTS_PROFILE", map[string]any{"profile": v})
	}
	if v := l.opts.Getenv("AGENTS_HARNESSES"); v != "" {
		l.apply("env AGENTS_HARNESSES", map[string]any{"harnesses": splitList(v)})
	}
	if l.opts.Profile != "" {
		l.apply("flag -profile", map[string]any{"profile": l.opts.Profile})
	}
	if len(l.opts.Harnesses) > 0 {
		l.apply("flag -harnesses", map[string]any{"harnesses": splitList(strings.Join(l.opts.Harnesses, ","))})
	}
}

func splitList(s string) []any {
	var out []any
	for part := range strings.SplitSeq(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// overlay copies a profile or os table and drops the composition data: the
// top-level instructions list and every harness.<h>.instructions list.
func overlay(src map[string]any) map[string]any {
	out := deepCopy(src)
	delete(out, "instructions")
	if h, ok := out["harness"].(map[string]any); ok {
		for _, t := range h {
			if tm, ok := t.(map[string]any); ok {
				delete(tm, "instructions")
			}
		}
	}
	return out
}

// apply merges m into the result and records label as the origin of its leaves.
func (l *loader) apply(label string, m map[string]any) {
	merge(l.merged, m)
	for _, p := range leaves(m, "") {
		l.origin[p] = label
	}
}

// finalOrigin keeps the origins of the leaves that survived the merge.
func (l *loader) finalOrigin() map[string]string {
	out := map[string]string{}
	for _, p := range leaves(l.merged, "") {
		out[p] = l.origin[p]
	}
	return out
}

// merge merges src into dst: tables recursively, everything else replaces.
func merge(dst, src map[string]any) {
	for k, v := range src {
		if sm, ok := v.(map[string]any); ok {
			if dm, ok := dst[k].(map[string]any); ok {
				merge(dm, sm)
				continue
			}
		}
		dst[k] = deepCopyValue(v)
	}
}

func deepCopy(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = deepCopyValue(v)
	}
	return out
}

func deepCopyValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		return deepCopy(t)
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = deepCopyValue(e)
		}
		return out
	default:
		return v
	}
}

// leaves lists the dotted paths of every non-table value, sorted.
func leaves(m map[string]any, prefix string) []string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(m)) {
		p := prefix + k
		if sub, ok := m[k].(map[string]any); ok {
			out = append(out, leaves(sub, p+".")...)
			continue
		}
		out = append(out, p)
	}
	return out
}

func decodeStrict(m map[string]any) (Config, error) {
	var cfg Config
	b, err := toml.Marshal(m)
	if err != nil {
		return cfg, fmt.Errorf("encode: %w", err)
	}
	dec := toml.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return cfg, fmt.Errorf("decode: %w", err)
	}
	return cfg, nil
}

// detect selects the harnesses whose home exists.
func detect(opts Options) []Harness {
	homes := map[Harness]string{
		Claude:      filepath.Join(opts.Home, ".claude"),
		Copilot:     filepath.Join(opts.Home, ".copilot"),
		VSCode:      vscodeUserDir(opts),
		Codex:       filepath.Join(opts.Home, ".codex"),
		OpenCode:    filepath.Join(opts.Home, ".config", "opencode"),
		Pi:          filepath.Join(opts.Home, ".pi"),
		OMP:         filepath.Join(opts.Home, ".omp"),
		Antigravity: filepath.Join(opts.Home, ".gemini", "antigravity-cli"),
	}
	var out []Harness
	for _, h := range All() {
		if _, err := opts.Stat(homes[h]); err == nil {
			out = append(out, h)
		}
	}
	return out
}

func vscodeUserDir(opts Options) string {
	switch opts.GOOS {
	case "darwin":
		return filepath.Join(opts.Home, "Library", "Application Support", "Code", "User")
	case "windows":
		appdata := opts.Getenv("APPDATA")
		if appdata == "" {
			appdata = filepath.Join(opts.Home, "AppData", "Roaming")
		}
		return filepath.Join(appdata, "Code", "User")
	default:
		return filepath.Join(opts.Home, ".config", "Code", "User")
	}
}

// decodeTOMLFile strictly decodes a TOML config file into its map.
func decodeTOMLFile(path string, data []byte) (map[string]any, error) {
	var cfg Config
	dec := toml.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return nil, decodeError(path, err)
	}
	var m map[string]any
	if err := toml.Unmarshal(data, &m); err != nil {
		return nil, decodeError(path, err)
	}
	return m, nil
}

// decodeYAMLFile strictly decodes a YAML config file into the map a TOML file
// would give.
func decodeYAMLFile(path string, data []byte) (map[string]any, error) {
	m, lines, err := parseYAML(path, data)
	if err != nil {
		return nil, err
	}
	if err := decodeYAMLStrict(path, m, lines); err != nil {
		return nil, err
	}
	return m, nil
}
