package cli

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

// listLayers adds an unused layer to promptLayers; home.md is not written.
const listLayers = promptLayers + "[instructions.layers.extra]\n"

func TestScreenPromptList(t *testing.T) {
	t.Parallel()
	e := newPromptEnv(t, listLayers, map[string]string{"core.md": "core\n", "work.md": "work\n", "extra.md": "x\n"})
	code, stdout, stderr := e.run(t, "prompt", "list")
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
	// Temp paths vary in length: mask them and collapse the padding.
	got := stdout
	for _, m := range [][2]string{{e.cfg, "<cfg>"}, {e.dir, "<dir>"}} {
		path, mark := m[0], m[1]
		got = strings.ReplaceAll(got, path, mark)
		// The Config section prints values as JSON, escaping a Windows \.
		got = strings.ReplaceAll(got, strings.ReplaceAll(path, `\`, `\\`), mark)
	}
	assertGolden(t, "screen_prompt_list", regexp.MustCompile(` {2,}`).ReplaceAllString(got, "  "))
}

func TestPromptListJSON(t *testing.T) {
	t.Parallel()
	e := newPromptEnv(t, listLayers, map[string]string{"core.md": "core\n", "work.md": "work\n"})
	code, stdout, stderr := e.run(t, "prompt", "list", "-json")
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
	if !json.Valid([]byte(stdout)) {
		t.Fatalf("invalid JSON:\n%s", stdout)
	}
	var doc promptListDoc
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	byName := map[string]layerView{}
	for _, l := range doc.Layers {
		byName[l.Name] = l
	}
	if len(doc.Layers) != 4 {
		t.Fatalf("layers = %+v", doc.Layers)
	}
	if c := byName["core"]; !c.Exists || c.Bytes != 5 || len(c.UsedBy) != 4 {
		t.Errorf("core = %+v", c)
	}
	if h := byName["home"]; h.Exists || h.Bytes != 0 || len(h.UsedBy) != 2 {
		t.Errorf("home = %+v", h)
	}
	if x := byName["extra"]; x.Exists || x.UsedBy == nil || len(x.UsedBy) != 0 || !strings.Contains(stdout, `"used_by": []`) && !strings.Contains(stdout, `"used_by":[]`) {
		t.Errorf("extra = %+v", x)
	}
	if doc.Config.Section != "instructions" || len(doc.Config.Keys) == 0 {
		t.Errorf("config = %+v", doc.Config)
	}
}

func TestPromptListEmpty(t *testing.T) {
	t.Parallel()
	e := newPromptEnv(t, "[profiles.work]\n", nil)
	code, stdout, stderr := e.run(t, "prompt", "list")
	if code != 0 || stderr != "" || !strings.Contains(stdout, "  none\n") {
		t.Errorf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	code, stdout, _ = e.run(t, "prompt", "list", "-json")
	var doc promptListDoc
	if code != 0 || json.Unmarshal([]byte(stdout), &doc) != nil || doc.Layers == nil || len(doc.Layers) != 0 {
		t.Errorf("code=%d stdout=%q", code, stdout)
	}
}
