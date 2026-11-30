package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const showRev = "0123456789abcdef0123456789abcdef01234567"

func showRunner(_ context.Context, name string, args ...string) ([]byte, error) {
	if name == gitBin && strings.Join(args[2:], " ") == "rev-parse HEAD" {
		return []byte(showRev + "\n"), nil
	}
	return nil, os.ErrNotExist
}

// showEnv is installedFixture with a pull stamp three hours before clock.
func showEnv(t *testing.T) pluginEnv {
	t.Helper()
	e := installedFixture(t)
	stamp := filepath.Join(e.root, "state", "agents", "registries", "acme", "harness.pulled")
	writeFile(t, stamp, "")
	at := clock.Add(-3 * time.Hour)
	if err := os.Chtimes(stamp, at, at); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e pluginEnv) show(t *testing.T, args ...string) (code int, out, errOut string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	argv := append([]string{"-file", e.cfg, "-harnesses", "antigravity,claude"}, args...)
	code = e.deps(&stdout, &stderr).pluginsShow(t.Context(), argv, showRunner, func() time.Time { return clock })
	return code, stdout.String(), stderr.String()
}

func TestScreenPluginsShow(t *testing.T) {
	t.Parallel()
	e := showEnv(t)
	code, out, errOut := e.show(t)
	if code != 0 {
		t.Fatalf("code = %d, stderr: %s", code, errOut)
	}
	assertGolden(t, "screen_plugins_show", strings.ReplaceAll(out, e.root, "<root>"))
}

func TestPluginsShowJSON(t *testing.T) {
	t.Parallel()
	e := showEnv(t)
	code, out, errOut := e.show(t, "-json")
	if code != 0 || errOut != "" {
		t.Fatalf("code = %d, stderr: %s", code, errOut)
	}
	if !json.Valid([]byte(out)) {
		t.Fatalf("invalid JSON:\n%s", out)
	}
	var doc pluginsShowView
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Registry.Source != "acme/harness" || doc.Registry.Revision != showRev || doc.Registry.LastPulledAt == nil {
		t.Errorf("registry = %+v", doc.Registry)
	}
	if doc.Config.Section != "plugins" || len(doc.Config.Keys) == 0 {
		t.Errorf("config = %+v", doc.Config)
	}
}

func TestPluginsShowNoRegistry(t *testing.T) {
	t.Parallel()
	e := newPluginEnv(t, "[plugins]\n")
	code, out, errOut := e.show(t, "-json")
	if code != 0 || errOut != "" {
		t.Fatalf("code = %d, stderr: %s", code, errOut)
	}
	var doc pluginsShowView
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Registry.LastPulledAt != nil || doc.Config.Keys == nil {
		t.Errorf("doc = %+v", doc)
	}
}

func TestPluginsShowNamed(t *testing.T) {
	t.Parallel()
	e := showEnv(t)
	code, out, errOut := e.show(t, "dev-tools")
	if code != 0 {
		t.Fatalf("code = %d, stderr: %s", code, errOut)
	}
	for _, want := range []string{"agents plugins show", "dev-tools", "1.53.0", "HARNESS", "antigravity", "enabled.dev-tools"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "enabled.foundations") {
		t.Errorf("config rows of another plugin shown:\n%s", out)
	}

	code, out, errOut = e.show(t, "-json", "dev-tools")
	if code != 0 || errOut != "" {
		t.Fatalf("code = %d, stderr: %s", code, errOut)
	}
	var doc pluginShowView
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Plugin.Name != "dev-tools" || doc.Plugin.UpstreamVersion != "1.53.0" || doc.Plugin.Installed["antigravity"] != "1.53.0" {
		t.Errorf("plugin = %+v", doc.Plugin)
	}
	if len(doc.Config.Keys) == 0 {
		t.Errorf("config = %+v", doc.Config)
	}
}

func TestPluginsShowUnknown(t *testing.T) {
	t.Parallel()
	e := showEnv(t)
	code, out, errOut := e.show(t, "-json", "nope")
	if code != 1 || out != "" {
		t.Fatalf("code = %d, stdout %q", code, out)
	}
	if !strings.Contains(errOut, "agents plugins list") {
		t.Errorf("stderr lacks the hint: %s", errOut)
	}
}

// TestPluginsShowTooManyNames: extra positional arguments are a usage error,
// as for mcp show.
func TestPluginsShowTooManyNames(t *testing.T) {
	t.Parallel()
	e := showEnv(t)
	code, out, errOut := e.show(t, "a", "b")
	if code != 2 || out != "" || !strings.Contains(errOut, "at most one plugin name") {
		t.Fatalf("code = %d, stdout %q, stderr %q", code, out, errOut)
	}
}
