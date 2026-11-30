package apply

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestYAMLCreateUpdateRetireAndDiff(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yml")
	state := filepath.Join(dir, "state.json")

	// Seed an existing YAML file with user comments and unmanaged keys.
	seed := `# user comment
modelRoles:
  speech: local/phonon-31m
symbolPreset: nerd
setupVersion: 3
`
	if err := os.WriteFile(path, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}

	// Apply managed keys: should merge into modelRoles, keep speech, comments,
	// symbolPreset and setupVersion, and mask unmanaged values in the diff.
	eng := Engine{StatePath: state, Diff: true}
	res, err := eng.Run([]Target{{
		Owner:  "omp",
		Path:   path,
		Format: YAML,
		Managed: map[string]any{
			"modelRoles":           map[string]any{"default": "openai-codex/gpt-5.4"},
			"defaultThinkingLevel": "high",
			"extensions":           []any{"npm:ext-a"},
		},
		Union: [][]string{{"extensions"}},
		Mode:  0o600,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || res[0].Err != nil || res[0].Status != StatusUpdate {
		t.Fatalf("res = %+v", res)
	}
	if strings.Contains(res[0].Diff, "nerd") || strings.Contains(res[0].Diff, "phonon-31m") {
		t.Errorf("diff leaked unmanaged values:\n%s", res[0].Diff)
	}
	if !strings.Contains(res[0].Diff, "openai-codex/gpt-5.4") {
		t.Errorf("diff missing managed key:\n%s", res[0].Diff)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(raw)
	for _, want := range []string{"# user comment", "speech: local/phonon-31m", "symbolPreset: nerd", "setupVersion: 3", "default: openai-codex/gpt-5.4", "defaultThinkingLevel: high"} {
		if !strings.Contains(got, want) {
			t.Errorf("config.yml missing %q:\n%s", want, got)
		}
	}

	// Second run is unchanged.
	res, err = eng.Run([]Target{{
		Owner:  "omp",
		Path:   path,
		Format: YAML,
		Managed: map[string]any{
			"modelRoles":           map[string]any{"default": "openai-codex/gpt-5.4"},
			"defaultThinkingLevel": "high",
			"extensions":           []any{"npm:ext-a"},
		},
		Union: [][]string{{"extensions"}},
		Mode:  0o600,
	}})
	if err != nil || len(res) != 1 || res[0].Status != StatusUnchanged {
		t.Fatalf("second run = %+v, err = %v", res, err)
	}

	// Retiring a managed key removes only that key and keeps unmanaged siblings.
	res, err = eng.Run([]Target{{
		Owner:   "omp",
		Path:    path,
		Format:  YAML,
		Managed: map[string]any{"defaultThinkingLevel": "medium"},
		Mode:    0o600,
	}})
	if err != nil || len(res) != 1 || res[0].Err != nil || res[0].Status != StatusUpdate {
		t.Fatalf("retire run = %+v, err = %v", res, err)
	}
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got = string(raw)
	if strings.Contains(got, "openai-codex/gpt-5.4") || strings.Contains(got, "npm:ext-a") {
		t.Errorf("retired keys still present:\n%s", got)
	}
	if !strings.Contains(got, "speech: local/phonon-31m") || !strings.Contains(got, "defaultThinkingLevel: medium") {
		t.Errorf("unmanaged or updated keys missing:\n%s", got)
	}
}

// YAML writes the special floats as .inf, -.inf and .nan (the YAML 1.2 core
// schema); +Inf, NaN or inf under a !!float tag are rejected by other parsers
// (js-yaml: "cannot resolve a node with !!float explicit tag"). A live .inf
// equal to a managed +Inf is unchanged, and a live .inf kept in a union array
// is written back as .inf. Today a managed inf writes "!!float inf" and the
// YAML decoder yields "+Inf"/"NaN", which do not equal "inf"/"nan".
func TestYAMLSpecialFloats(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, live string
		managed    map[string]any
		union      [][]string
		want       []string
		unchanged  bool
	}{
		{"managed", "a: 1\n", map[string]any{"p": math.Inf(1), "n": math.Inf(-1), "q": math.NaN()}, nil, []string{"p: .inf", "n: -.inf", "q: .nan"}, false},
		{"live equals managed", "x: .inf\n", map[string]any{"x": math.Inf(1)}, nil, []string{"x: .inf\n"}, true},
		{"live kept in union", "x: [.inf, -.inf, .nan]\n", map[string]any{"x": []any{"b"}}, [][]string{{"x"}}, []string{"- .inf", "- -.inf", "- .nan"}, false},
	}
	for _, tc := range cases {
		t.Run("xfail: "+tc.name, func(t *testing.T) {
			t.Parallel()
			t.Skip("xfail: yamlspan.go has no YAML form for inf and nan")
			dir := t.TempDir()
			path := filepath.Join(dir, "c.yaml")
			if err := os.WriteFile(path, []byte(tc.live), 0o600); err != nil {
				t.Fatal(err)
			}
			res := runOne(t, engineIn(dir), Target{Path: path, Format: YAML, Managed: tc.managed, Union: tc.union})
			if res.Err != nil {
				t.Fatal(res.Err)
			}
			if tc.unchanged && res.Status != StatusUnchanged {
				t.Errorf("status = %s, want unchanged", res.Status)
			}
			checkYAMLFloats(t, readFileT(t, path), tc.want)
		})
	}
}

// checkYAMLFloats fails unless got holds every want and no explicit !!float tag.
func checkYAMLFloats(t *testing.T, got string, want []string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in:\n%s", w, got)
		}
	}
	if strings.Contains(got, "!!float") {
		t.Errorf("explicit !!float tag in:\n%s", got)
	}
}
