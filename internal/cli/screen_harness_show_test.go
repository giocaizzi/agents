package cli_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

const harnessShowConfig = `schema_version = 1
harnesses = ["claude", "pi"]

[install]
prune = true

[install.method]
claude = "npm"
pi = "bun"
`

// showEnv is a hermetic machine with claude and pi selected and a fake CLI;
// the config file lives in a temp dir, native files resolve under /home/acme.
func showEnv(t *testing.T) (*stdEnv, string) {
	t.Helper()
	e := newStdEnv(t, "")
	e.deps.Installer = &fakeInstaller{missing: true, paths: map[string]string{"copilot": "/tools/copilot"}}
	p := e.writeConfig(t, harnessShowConfig)
	e.deps.Getenv = func(k string) string { return map[string]string{"HOME": "/home/acme"}[k] }
	return e, p
}

// scrubConfig replaces the temp config directory in output so goldens are stable.
func scrubConfig(e *stdEnv) string {
	return strings.ReplaceAll(e.out.String(), e.home, "<cfg>")
}

func TestScreenHarnessShow(t *testing.T) {
	t.Parallel()
	e, p := showEnv(t)
	if code := e.run("harness", "show", "-file", p); code != 0 {
		t.Fatalf("exit=%d: %s", code, e.errOut)
	}
	assertScreenGolden(t, "screen_harness_show", scrubConfig(e))
}

func TestScreenHarnessShowName(t *testing.T) {
	t.Parallel()
	e, p := showEnv(t)
	if code := e.run("harness", "show", "-file", p, "claude"); code != 0 {
		t.Fatalf("exit=%d: %s", code, e.errOut)
	}
	assertScreenGolden(t, "screen_harness_show_claude", scrubConfig(e))
}

func TestScreenHarnessList(t *testing.T) {
	t.Parallel()
	e, p := showEnv(t)
	if code := e.run("harness", "list", "-file", p); code != 0 {
		t.Fatalf("exit=%d: %s", code, e.errOut)
	}
	assertScreenGolden(t, "screen_harness_list", scrubConfig(e))
}

func TestHarnessListIsStatus(t *testing.T) {
	t.Parallel()
	e, p := showEnv(t)
	var got [2]string
	for i, cmd := range []string{"status", "list"} {
		if code := e.run("harness", cmd, "-json", "-file", p); code != 0 {
			t.Fatalf("%s exit=%d: %s", cmd, code, e.errOut)
		}
		got[i] = e.out.String()
	}
	if got[0] != got[1] {
		t.Errorf("list differs from status:\n%s\n%s", got[1], got[0])
	}
}

func TestHarnessShowJSONName(t *testing.T) {
	t.Parallel()
	e, p := showEnv(t)
	if code := e.run("harness", "show", "-json", "-file", p, "pi"); code != 0 {
		t.Fatalf("exit=%d: %s", code, e.errOut)
	}
	if !json.Valid(e.out.Bytes()) || e.errOut.Len() != 0 {
		t.Fatalf("stdout %q stderr %q", e.out, e.errOut)
	}
	var doc struct {
		Harness string `json:"harness"`
		Config  struct {
			Keys []struct {
				Key string `json:"key"`
			} `json:"keys"`
		} `json:"config"`
		CLI struct {
			Name     string `json:"name"`
			Selected string `json:"selected"`
			Method   string `json:"method"`
		} `json:"cli"`
		Targets []struct {
			Path        string `json:"path"`
			Format      string `json:"format"`
			ManagedKeys int    `json:"managed_keys"`
		} `json:"targets"`
	}
	if err := json.Unmarshal(e.out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Harness != "pi" || doc.CLI.Name != "pi" || doc.CLI.Selected != "yes" || doc.CLI.Method != "bun" {
		t.Errorf("doc = %+v", doc)
	}
	keys := make([]string, 0, len(doc.Config.Keys))
	for _, k := range doc.Config.Keys {
		keys = append(keys, k.Key)
	}
	if !slices.Contains(keys, "install.method.pi") || slices.Contains(keys, "install.method.claude") {
		t.Errorf("config keys = %v", keys)
	}
	if len(doc.Targets) == 0 || doc.Targets[0].Path == "" || doc.Targets[0].Format == "" {
		t.Errorf("targets = %+v", doc.Targets)
	}
}

func TestHarnessShowJSONAllAndUnselected(t *testing.T) {
	t.Parallel()
	e, p := showEnv(t)
	if code := e.run("harness", "show", "-json", "-file", p); code != 0 {
		t.Fatalf("exit=%d: %s", code, e.errOut)
	}
	var all struct {
		Harnesses []struct {
			Harness string `json:"harness"`
		} `json:"harnesses"`
	}
	if err := json.Unmarshal(e.out.Bytes(), &all); err != nil || len(all.Harnesses) != 2 {
		t.Fatalf("all = %+v, err %v, out %s", all, err, e.out)
	}
	if code := e.run("harness", "show", "-json", "-file", p, "codex"); code != 0 {
		t.Fatalf("exit=%d: %s", code, e.errOut)
	}
	if !strings.Contains(e.out.String(), `"targets": []`) || strings.Contains(e.out.String(), "null") {
		t.Errorf("unselected harness output:\n%s", e.out)
	}
}

func TestHarnessShowUsage(t *testing.T) {
	t.Parallel()
	e, p := showEnv(t)
	if code := e.run("harness", "show", "-file", p, "nope"); code != 2 || e.out.Len() != 0 {
		t.Errorf("unknown: exit=%d out=%q err=%q", code, e.out, e.errOut)
	}
	if code := e.run("harness", "show", "-file", p, "claude", "pi"); code != 2 {
		t.Errorf("two names: exit=%d", code)
	}
}
