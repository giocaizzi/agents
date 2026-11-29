package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/giocaizzi/agents/internal/term"
)

func TestScreenConfigList(t *testing.T) {
	t.Parallel()
	doc := configListDoc{
		Layers: []configLayer{
			{Layer: "/home/acme/.config/agents/config.toml", Kind: "file", Path: "/home/acme/.config/agents/config.toml", Format: "toml", Keys: 7},
			{Layer: "os linux", Kind: "os", Keys: 1},
			{Layer: "profile work", Kind: "profile", Keys: 2},
			{Layer: "env AGENTS_PROFILE", Kind: "env", Keys: 1},
			{Layer: "flag -harnesses", Kind: "flag", Keys: 1},
		},
		Profiles: []configProfile{{Name: "home"}, {Name: "work", Selected: true}},
	}
	var b bytes.Buffer
	renderConfigList(&b, term.Style{}, doc, true)
	assertGolden(t, "screen_config_list", b.String())
}

func TestScreenConfigListEmpty(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	renderConfigList(&b, term.Style{}, configListDoc{}, false)
	if !strings.Contains(b.String(), "agents config init") {
		t.Errorf("empty state lacks hint: %q", b.String())
	}
}

func configListRun(t *testing.T, content string, env map[string]string, args ...string) (int, string, string) {
	t.Helper()
	dir := t.TempDir()
	var out, errb bytes.Buffer
	d := Deps{Stdout: &out, Stderr: &errb, GOOS: runtime.GOOS, Getenv: hermeticGetenv(t, env)}
	full := append([]string{"config", "list"}, args...)
	if content != "" {
		p := filepath.Join(dir, "config.toml")
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		full = append(full, "-file", p)
	}
	code := d.Run(t.Context(), full)
	return code, out.String(), errb.String()
}

func TestConfigListJSON(t *testing.T) {
	t.Parallel()
	cfg := "schema_version = 1\nharnesses = [\"claude\"]\n[profiles.work]\n[profiles.home]\n"
	code, out, errb := configListRun(t, cfg, map[string]string{"AGENTS_PROFILE": "work"}, "-json")
	if code != 0 {
		t.Fatalf("exit = %d, stderr %q", code, errb)
	}
	if !json.Valid([]byte(out)) {
		t.Fatalf("invalid JSON: %q", out)
	}
	var doc configListDoc
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Layers) < 2 || doc.Layers[0].Kind != "file" || doc.Layers[0].Format != "toml" || doc.Layers[0].Keys == 0 {
		t.Errorf("layers = %+v", doc.Layers)
	}
	if last := doc.Layers[len(doc.Layers)-1]; last.Kind != "env" || last.Layer != "env AGENTS_PROFILE" {
		t.Errorf("last layer = %+v", last)
	}
	want := []configProfile{{Name: "home"}, {Name: "work", Selected: true}}
	if len(doc.Profiles) != 2 || doc.Profiles[0] != want[0] || doc.Profiles[1] != want[1] {
		t.Errorf("profiles = %+v", doc.Profiles)
	}
}

func TestConfigListNoFile(t *testing.T) {
	t.Parallel()
	code, out, _ := configListRun(t, "", nil, "-json")
	if code != 0 || !strings.Contains(out, `"layers": []`) || !strings.Contains(out, `"profiles": []`) {
		t.Errorf("exit = %d, out %q", code, out)
	}
	code, out, _ = configListRun(t, "", nil)
	if code != 0 || !strings.Contains(out, "agents config init") {
		t.Errorf("exit = %d, out %q", code, out)
	}
}
