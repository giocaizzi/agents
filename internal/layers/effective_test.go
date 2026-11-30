package layers

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func serverLayer(h string, rank int, names ...string) Layer {
	l := Layer{Harness: h, Rank: rank, Status: StatusFound}
	for _, n := range names {
		l.Servers = append(l.Servers, Server{Name: n})
	}
	return l
}

func TestEffectiveServers(t *testing.T) {
	t.Parallel()
	ls := []Layer{
		serverLayer("claude", 10, "a", "b"),
		serverLayer("claude", 20, "b", "c"),
		serverLayer("claude", 30, "b"),
		{Harness: "claude", Rank: 99, Status: StatusMissing},
		{Harness: "claude", Rank: 98, Status: StatusInvalid, Servers: []Server{{Name: "ghost"}}},
		serverLayer("codex", 10, "z"),
		serverLayer("codex", 10, "z"),
	}
	want := []Origin{
		{Harness: "claude", Name: "a", Layer: 0},
		{Harness: "claude", Name: "b", Layer: 2, Also: []int{1, 0}},
		{Harness: "claude", Name: "c", Layer: 1},
		{Harness: "codex", Name: "z", Layer: 6, Also: []int{5}},
	}
	if diff := cmp.Diff(want, EffectiveServers(ls)); diff != "" {
		t.Errorf("EffectiveServers (-want +got):\n%s", diff)
	}
}

func TestEffectiveKeys(t *testing.T) {
	t.Parallel()
	ls := []Layer{
		{Harness: "claude", Rank: 10, Status: StatusFound, Settings: true, Keys: []string{"model", "theme"}},
		{Harness: "claude", Rank: 20, Status: StatusFound, Settings: true, Keys: []string{"model"}},
		serverLayer("claude", 30, "srv"),
	}
	want := []Origin{
		{Harness: "claude", Name: "model", Layer: 1, Also: []int{0}},
		{Harness: "claude", Name: "theme", Layer: 0},
	}
	if diff := cmp.Diff(want, EffectiveKeys(ls)); diff != "" {
		t.Errorf("EffectiveKeys (-want +got):\n%s", diff)
	}
}

// oh-my-pi takes the first definition of a name, which the ranks encode: the
// project native file beats the user file and other harnesses' files.
func TestEffectiveServersOMPFirstDefinitionWins(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	cwd := mkdir(t, t.TempDir())
	def := `{"mcpServers":{"x":{"command":"c"}}}`
	userFile := put(t, filepath.Join(home, ".omp", "agent", "mcp.json"), def)
	foreign := put(t, filepath.Join(cwd, ".mcp.json"), def)
	native := put(t, filepath.Join(cwd, ".omp", "mcp.json"), def)

	ls := Discover(testEnv(home, cwd), []string{"omp"})
	got := EffectiveServers(ls)
	if len(got) != 1 {
		t.Fatalf("origins = %+v, want one", got)
	}
	o := got[0]
	if ls[o.Layer].Path != native {
		t.Errorf("winner = %s, want %s", ls[o.Layer].Path, native)
	}
	also := make([]string, 0, len(o.Also))
	for _, i := range o.Also {
		also = append(also, ls[i].Path)
	}
	if diff := cmp.Diff([]string{userFile, foreign}, also); diff != "" {
		t.Errorf("shadowed (-want +got):\n%s", diff)
	}
}

func TestEffectiveServersClaudeLocalBeatsProjectBeatsUser(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	cwd := mkdir(t, t.TempDir())
	put(t, filepath.Join(home, ".claude.json"), claudeJSON(t, cwd))
	put(t, filepath.Join(cwd, ".mcp.json"), `{"mcpServers":{"s":{"command":"project"}}}`)

	ls := Discover(testEnv(home, cwd), []string{"claude"})
	got := EffectiveServers(ls)
	if len(got) != 1 {
		t.Fatalf("origins = %+v, want one", got)
	}
	if c := ls[got[0].Layer].Servers[0].Command; c != "local" {
		t.Errorf("winner command = %q, want local", c)
	}
	also := make([]string, 0, len(got[0].Also))
	for _, i := range got[0].Also {
		also = append(also, ls[i].Servers[0].Command)
	}
	if diff := cmp.Diff([]string{"project", "user"}, also); diff != "" {
		t.Errorf("shadowed (-want +got):\n%s", diff)
	}
}

func TestSecrets(t *testing.T) {
	t.Parallel()
	ls := []Layer{
		{Servers: []Server{
			{Env: map[string]string{"A": "one", "B": "two", "E": ""}, Headers: map[string]string{"H": "three"}, ClientID: "cid"},
			{Env: map[string]string{"A": "one"}, ClientID: "cid"},
		}},
		{Servers: []Server{{Headers: map[string]string{"H": "four"}}}},
	}
	want := []string{"one", "two", "three", "cid", "four"}
	if diff := cmp.Diff(want, Secrets(ls)); diff != "" {
		t.Errorf("Secrets (-want +got):\n%s", diff)
	}
	if got := Secrets(nil); len(got) != 0 {
		t.Errorf("Secrets(nil) = %v", got)
	}
}

func TestDefaultSystemDirs(t *testing.T) {
	t.Parallel()
	pd := func(k string) string {
		if k == "ProgramData" {
			return `C:\ProgramData`
		}
		return ""
	}
	for _, tc := range []struct {
		goos   string
		getenv func(string) string
		want   map[string]string
	}{
		{"darwin", nil, map[string]string{
			"claude": "/Library/Application Support/ClaudeCode", "codex": "/etc/codex", "opencode": "/Library/Application Support/opencode",
		}},
		{"linux", nil, map[string]string{"claude": "/etc/claude-code", "codex": "/etc/codex", "opencode": "/etc/opencode"}},
		{"freebsd", nil, map[string]string{"claude": "/etc/claude-code", "codex": "/etc/codex", "opencode": "/etc/opencode"}},
		{"windows", pd, map[string]string{"claude": `C:\Program Files\ClaudeCode`, "opencode": `C:\ProgramData\opencode`}},
		{"windows", func(string) string { return "" }, map[string]string{"claude": `C:\Program Files\ClaudeCode`}},
	} {
		if diff := cmp.Diff(tc.want, DefaultSystemDirs(tc.goos, tc.getenv)); diff != "" {
			t.Errorf("%s (-want +got):\n%s", tc.goos, diff)
		}
	}
}

func claudeJSON(t *testing.T, cwd string) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"mcpServers": map[string]any{"s": map[string]any{"command": "user"}},
		"projects":   map[string]any{cwd: map[string]any{"mcpServers": map[string]any{"s": map[string]any{"command": "local"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
