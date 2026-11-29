package config_test

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/pelletier/go-toml/v2"
	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v4"

	"github.com/giocaizzi/agents/internal/config"
)

// loadFile loads one explicit config path.
func loadFile(t *testing.T, path, goos, profile string) (*config.Resolved, error) {
	t.Helper()
	return config.Load(config.Options{
		Getenv:     env(nil),
		GOOS:       goos,
		Home:       p("home", "u"),
		ConfigPath: path,
		Profile:    profile,
	})
}

// sameModel fails unless a and b resolved to the same configuration; the
// origin labels naming each file are normalised.
func sameModel(t *testing.T, a, b *config.Resolved, fileA, fileB string) {
	t.Helper()
	norm := func(r *config.Resolved, file string) map[string]string {
		out := map[string]string{}
		for k, v := range r.Origin {
			if v == file {
				v = "FILE"
			}
			out[k] = v
		}
		return out
	}
	if d := cmp.Diff(a.Config, b.Config); d != "" {
		t.Errorf("Config differs (-toml +yaml):\n%s", d)
	}
	if d := cmp.Diff(a.Profile, b.Profile); d != "" {
		t.Errorf("Profile differs (-toml +yaml):\n%s", d)
	}
	if d := cmp.Diff(a.Harnesses, b.Harnesses); d != "" {
		t.Errorf("Harnesses differ (-toml +yaml):\n%s", d)
	}
	if a.HarnessesDetected != b.HarnessesDetected {
		t.Errorf("HarnessesDetected: toml %v, yaml %v", a.HarnessesDetected, b.HarnessesDetected)
	}
	if d := cmp.Diff(norm(a, fileA), norm(b, fileB)); d != "" {
		t.Errorf("Origin differs (-toml +yaml):\n%s", d)
	}
}

// yamlCopy writes the YAML form of the TOML fixture f to a temp config.yaml and
// returns its path with the profiles the fixture declares ("" first).
func yamlCopy(t *testing.T, f string) (string, []string) {
	t.Helper()
	raw, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if uerr := toml.Unmarshal(raw, &m); uerr != nil {
		t.Fatal(uerr)
	}
	out, err := yaml.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	if werr := os.WriteFile(path, out, 0o600); werr != nil {
		t.Fatal(werr)
	}
	profiles := []string{""}
	if pt, ok := m["profiles"].(map[string]any); ok {
		profiles = append(profiles, slices.Sorted(maps.Keys(pt))...)
	}
	return path, profiles
}

func TestYAMLMatchesTOML(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(filepath.Join("testdata", "valid", "*.toml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no TOML fixtures: %v", err)
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			t.Parallel()
			yamlPath, profiles := yamlCopy(t, f)
			for _, goos := range []string{"darwin", "linux", "windows"} {
				for _, profile := range profiles {
					want, err := loadFile(t, f, goos, profile)
					if err != nil {
						t.Fatalf("%s/%q toml: %v", goos, profile, err)
					}
					got, err := loadFile(t, yamlPath, goos, profile)
					if err != nil {
						t.Fatalf("%s/%q yaml: %v", goos, profile, err)
					}
					sameModel(t, want, got, f, yamlPath)
				}
			}
		})
	}
}

func TestYAMLFullMatchesTOML(t *testing.T) {
	t.Parallel()
	tomlPath := filepath.Join("testdata", "valid", "full.toml")
	yamlPath := filepath.Join("testdata", "valid", "full.yaml")
	for _, goos := range []string{"darwin", "linux", "windows"} {
		want, err := loadFile(t, tomlPath, goos, "")
		if err != nil {
			t.Fatal(err)
		}
		got, err := loadFile(t, yamlPath, goos, "")
		if err != nil {
			t.Fatal(err)
		}
		sameModel(t, want, got, tomlPath, yamlPath)
		if fs := config.Validate(got.Config); len(fs) != 0 {
			t.Errorf("findings: %v", fs)
		}
	}
}

func TestYAMLFixturesMatchSchema(t *testing.T) {
	t.Parallel()
	s := compile(t)
	files, err := filepath.Glob(filepath.Join("testdata", "valid", "*.yaml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no YAML fixtures: %v", err)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if uerr := yaml.Unmarshal(raw, &m); uerr != nil {
			t.Fatal(uerr)
		}
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		v, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Validate(v); err != nil {
			t.Errorf("%s: schema rejects a valid file: %v", f, err)
		}
	}
}

func TestYAMLInvalidFixtures(t *testing.T) {
	t.Parallel()
	tests := []struct {
		file string
		want []string
	}{
		{"unknown-key.yaml", []string{"unknown-key.yaml:4:", `unknown key "ui.colour"`}},
		{"non-string-key.yaml", []string{"non-string-key.yaml:4:", "mapping keys must be strings"}},
		{"two-documents.yaml", []string{"two-documents.yaml:", "one YAML document"}},
		{"timestamp.yaml", []string{"timestamp.yaml:4:", "quote the value"}},
		{"yes-bool.yaml", []string{"yes-bool.yaml:3:"}},
		{"wrong-type.yaml", []string{"wrong-type.yaml:4:"}},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			t.Parallel()
			_, err := loadFile(t, filepath.Join("testdata", "invalid", tt.file), "linux", "")
			if err == nil {
				t.Fatal("want an error")
			}
			for _, w := range tt.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("err = %v, want it to contain %q", err, w)
				}
			}
		})
	}
}

func TestYAMLDiscovery(t *testing.T) {
	t.Parallel()
	dir := p("home", "u", ".config", "agents")
	toml := filepath.Join(dir, "config.toml")
	yml := filepath.Join(dir, "config.yaml")
	yml2 := filepath.Join(dir, "config.yml")
	const yamlCfg = "ui:\n  theme: y\n"
	const tomlCfg = "[ui]\ntheme = \"t\"\n"

	t.Run("config.yaml alone", func(t *testing.T) {
		t.Parallel()
		r, err := load(t, newFS(map[string]string{yml: yamlCfg}), nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if r.Config.UI.Theme != "y" || !slices.Equal(r.Files, []string{yml}) {
			t.Errorf("theme=%q files=%v", r.Config.UI.Theme, r.Files)
		}
	})
	t.Run("config.yml alone", func(t *testing.T) {
		t.Parallel()
		r, err := load(t, newFS(map[string]string{yml2: yamlCfg}), nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if r.Config.UI.Theme != "y" {
			t.Errorf("theme = %q", r.Config.UI.Theme)
		}
	})
	for _, tt := range []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"toml and yaml", map[string]string{toml: tomlCfg, yml: yamlCfg}, "config: " + dir + " holds config.toml and config.yaml; keep one"},
		{"yaml and yml", map[string]string{yml: yamlCfg, yml2: yamlCfg}, "holds config.yaml and config.yml; keep one"},
		{"all three", map[string]string{toml: tomlCfg, yml: yamlCfg, yml2: yamlCfg}, "holds config.toml, config.yaml and config.yml; keep one"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := load(t, newFS(tt.files), nil, nil)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want it to contain %q", err, tt.want)
			}
		})
	}
	t.Run("explicit path ignores the conflict", func(t *testing.T) {
		t.Parallel()
		fsys := newFS(map[string]string{toml: tomlCfg, yml: yamlCfg})
		r, err := load(t, fsys, func(o *config.Options) { o.ConfigPath = yml }, nil)
		if err != nil {
			t.Fatal(err)
		}
		if r.Config.UI.Theme != "y" {
			t.Errorf("theme = %q", r.Config.UI.Theme)
		}
	})
}

func TestYAMLExplicitFormat(t *testing.T) {
	t.Parallel()
	const yamlCfg = "ui:\n  theme: y\n"
	const tomlCfg = "[ui]\ntheme = \"t\"\n"
	tests := []struct {
		name      string
		path      string
		body      string
		format    string
		env       map[string]string
		wantTheme string
		wantErr   string
	}{
		{name: ".yaml", path: p("c.yaml"), body: yamlCfg, wantTheme: "y"},
		{name: ".yml", path: p("c.yml"), body: yamlCfg, wantTheme: "y"},
		{name: "upper-case extension", path: p("c.YAML"), body: yamlCfg, wantTheme: "y"},
		{name: "other extension is TOML", path: p("c.conf"), body: tomlCfg, wantTheme: "t"},
		{name: "format is ignored for a path", path: p("c.yaml"), body: yamlCfg, format: "toml", wantTheme: "y"},
		{name: "stdin defaults to TOML", path: "-", body: tomlCfg, wantTheme: "t"},
		{name: "stdin yaml", path: "-", body: yamlCfg, format: "yaml", wantTheme: "y"},
		{name: "stdin toml explicit", path: "-", body: tomlCfg, format: "toml", wantTheme: "t"},
		{name: "stdin yaml read as TOML fails", path: "-", body: yamlCfg, wantErr: "-:"},
		{name: "unknown format", path: "-", body: tomlCfg, format: "json", wantErr: `unknown format "json"`},
		{name: "unknown format with a path", path: p("c.toml"), body: tomlCfg, format: "ini", wantErr: `unknown format "ini"`},
		{name: "AGENTS_CONFIG yaml", env: map[string]string{"AGENTS_CONFIG": p("e.yml")}, path: p("e.yml"), body: yamlCfg, wantTheme: "y"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fsys := newFS(map[string]string{tt.path: tt.body})
			r, err := load(t, fsys, func(o *config.Options) {
				o.Format = tt.format
				if tt.env == nil {
					o.ConfigPath = tt.path
				}
			}, tt.env)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if r.Config.UI.Theme != tt.wantTheme {
				t.Errorf("theme = %q, want %q", r.Config.UI.Theme, tt.wantTheme)
			}
		})
	}
}

type yamlConversionCase struct {
	name    string
	yaml    string
	check   func(t *testing.T, r *config.Resolved)
	wantErr string
}

func yamlConversionCases() []yamlConversionCase {
	return []yamlConversionCase{
		{name: "empty file", yaml: ""},
		{name: "comments only", yaml: "# nothing\n"},
		{name: "null document", yaml: "~\n"},
		{
			name: "null is unset",
			yaml: "ui:\n  theme: ~\n  output_style:\nmodels:\n",
			check: func(t *testing.T, r *config.Resolved) {
				t.Helper()
				if r.Config.UI.Theme != "" || r.Config.UI.OutputStyle != "" {
					t.Errorf("ui = %+v", r.Config.UI)
				}
				if _, ok := r.Origin["ui.theme"]; ok {
					t.Error("a null leaf must not appear in Origin")
				}
			},
		},
		{
			name: "merge key and anchor",
			yaml: "x-base: &base\n  claude: acme-small\n  effort: low\n",
			// unknown top-level key: proves the strict check runs on the converted map
			wantErr: `unknown key "x-base"`,
		},
		{
			name: "merge key",
			yaml: "models:\n  tiers:\n    fast: &fast\n      claude: acme-small\n      effort: low\n    deep:\n      <<: *fast\n      effort: high\n",
			check: func(t *testing.T, r *config.Resolved) {
				t.Helper()
				deep := r.Config.Models.Tiers["deep"]
				if deep.Claude != "acme-small" || deep.Effort != "high" {
					t.Errorf("deep = %+v", deep)
				}
			},
		},
		{
			name: "merge list, earliest wins, explicit overrides",
			yaml: "models:\n  tiers:\n    a: &a {claude: one, effort: low}\n    b: &b {claude: two, effort: high, copilot: two}\n    c:\n      <<: [*a, *b]\n      copilot: own\n",
			check: func(t *testing.T, r *config.Resolved) {
				t.Helper()
				c := r.Config.Models.Tiers["c"]
				if c.Claude != "one" || c.Effort != "low" || c.Copilot != "own" {
					t.Errorf("c = %+v", c)
				}
			},
		},
		{
			name: "explicit empty list selects nothing",
			yaml: "harnesses: []\n",
			check: func(t *testing.T, r *config.Resolved) {
				t.Helper()
				if len(r.Harnesses) != 0 || r.HarnessesDetected {
					t.Errorf("harnesses=%v detected=%v", r.Harnesses, r.HarnessesDetected)
				}
			},
		},
		{
			name: "numbers keep their type",
			yaml: "context:\n  max_tokens: 0x10\n  auto_compact_window: 1_000\n",
			check: func(t *testing.T, r *config.Resolved) {
				t.Helper()
				if r.Config.Context.MaxTokens != 16 || r.Config.Context.AutoCompactWindow != 1000 {
					t.Errorf("context = %+v", r.Config.Context)
				}
			},
		},
		{name: "duplicate key", yaml: "ui:\n  theme: a\n  theme: b\n", wantErr: "config.yaml:3:"},
		{name: "null in a list", yaml: "harnesses: [claude, ~]\n", wantErr: "config.yaml:1: null is not allowed"},
		{name: "top level list", yaml: "- a\n", wantErr: "config.yaml:1: the top level must be a mapping"},
		{name: "top level scalar", yaml: "just text\n", wantErr: "the top level must be a mapping"},
		{name: "timestamp in a list", yaml: "plugins:\n  disabled: [2026-01-01]\n", wantErr: "config.yaml:2: "},
		{name: "float into a string", yaml: "ui:\n  theme: 1.5\n", wantErr: "config.yaml:2:"},
		{name: "yes is a string", yaml: "ui:\n  progress_bar: yes\n", wantErr: "config.yaml:2:"},
		{name: "syntax error", yaml: "ui: [\n", wantErr: "config.yaml"},
		{name: "second document", yaml: "ui: {theme: a}\n---\nui: {theme: b}\n", wantErr: "one YAML document"},
		{name: "merge of a scalar", yaml: "ui:\n  <<: 3\n", wantErr: "merge key needs a mapping"},
		{name: "huge integer", yaml: "context:\n  max_tokens: 18446744073709551615\n", wantErr: "does not fit"},
	}
}

func (tt yamlConversionCase) run(t *testing.T) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(tt.yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := loadFile(t, path, "linux", "")
	if tt.wantErr != "" {
		want := strings.Replace(tt.wantErr, "config.yaml", path, 1)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to contain %q", err, want)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if tt.check != nil {
		tt.check(t, r)
	}
}

func TestYAMLConversion(t *testing.T) {
	t.Parallel()
	for _, tt := range yamlConversionCases() {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.run(t)
		})
	}
}

func FuzzYAMLToMap(f *testing.F) {
	for _, s := range []string{"", "a: 1", "a: &x [1]\nb: *x", "<<: {a: 1}", "- a", "1: 2", "a: 2026-01-01", "---\na: 1\n---\nb: 2"} {
		f.Add(s)
	}
	dir := f.TempDir()
	f.Fuzz(func(t *testing.T, s string) {
		path := filepath.Join(dir, "config.yaml")
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		_, _ = config.Load(config.Options{Getenv: env(nil), GOOS: "linux", Home: dir, ConfigPath: path})
	})
}
