package cli_test

import (
	"encoding/json"
	"strings"
	"testing"
)

const harnessOMPConfig = `schema_version = 1
harnesses = ["omp", "pi", "claude"]

[models.tiers.fast]
pi = "acme/small-1"
omp = "acme/small-1"

[models.tiers.big]
pi = "example/large-2"

[harness.omp]
default_model = "acme/large-9"

[harness.omp.model_roles]
smol = "acme/small-1:low"
`

func ompEnv(t *testing.T) (*stdEnv, string) {
	t.Helper()
	e := newStdEnv(t, "")
	e.deps.Installer = &fakeInstaller{missing: true}
	p := e.writeConfig(t, harnessOMPConfig)
	e.deps.Getenv = func(k string) string { return map[string]string{"HOME": "/home/acme"}[k] }
	return e, p
}

func TestScreenHarnessShowOMP(t *testing.T) {
	t.Parallel()
	e, p := ompEnv(t)
	if code := e.run("harness", "show", "-file", p, "omp"); code != 0 {
		t.Fatalf("exit=%d: %s", code, e.errOut)
	}
	out := scrubConfig(e)
	for _, want := range []string{"provider         mixed (1 provider)", "OMP roles", "acme/large-9", "unset"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	assertScreenGolden(t, "screen_harness_show_omp", out)
}

func TestHarnessShowOMPJSON(t *testing.T) {
	t.Parallel()
	e, p := ompEnv(t)
	if code := e.run("harness", "show", "-json", "-file", p); code != 0 {
		t.Fatalf("exit=%d: %s", code, e.errOut)
	}
	if !json.Valid(e.out.Bytes()) || e.errOut.Len() != 0 {
		t.Fatalf("stdout %q stderr %q", e.out, e.errOut)
	}
	var all struct {
		Harnesses []struct {
			Harness      string   `json:"harness"`
			ProviderKind string   `json:"provider_kind"`
			Providers    []string `json:"providers"`
			CLI          struct {
				Provider string `json:"provider"`
			} `json:"cli"`
			OMPRoles []struct {
				Role  string `json:"role"`
				Value string `json:"value"`
			} `json:"omp_roles"`
		} `json:"harnesses"`
	}
	if err := json.Unmarshal(e.out.Bytes(), &all); err != nil {
		t.Fatal(err)
	}
	type want struct {
		kind, label string
		providers   []string
		roles       bool
	}
	wants := map[string]want{
		"omp":    {"mixed", "mixed (1 provider)", []string{"acme"}, true},
		"pi":     {"mixed", "mixed (2 providers)", []string{"acme", "example"}, false},
		"claude": {"single", "single", []string{"anthropic"}, false},
	}
	if len(all.Harnesses) != len(wants) {
		t.Fatalf("harnesses = %d, want %d", len(all.Harnesses), len(wants))
	}
	for _, h := range all.Harnesses {
		w := wants[h.Harness]
		if h.ProviderKind != w.kind || h.CLI.Provider != w.label || strings.Join(h.Providers, ",") != strings.Join(w.providers, ",") {
			t.Errorf("%s: kind %q label %q providers %v, want %+v", h.Harness, h.ProviderKind, h.CLI.Provider, h.Providers, w)
		}
		if h.OMPRoles == nil || (len(h.OMPRoles) > 0) != w.roles {
			t.Errorf("%s: omp_roles = %v, want non-null and filled only for omp", h.Harness, h.OMPRoles)
		}
		if w.roles && (h.OMPRoles[0].Role != "default" || h.OMPRoles[0].Value != "acme/large-9") {
			t.Errorf("omp roles[0] = %+v", h.OMPRoles[0])
		}
	}
}

func TestHarnessStatusMixedWithoutModels(t *testing.T) {
	t.Parallel()
	e, p := showEnv(t)
	if code := e.run("harness", "status", "-json", "-file", p); code != 0 {
		t.Fatalf("exit=%d: %s", code, e.errOut)
	}
	var doc struct {
		Harnesses []struct {
			Name     string `json:"name"`
			Provider string `json:"provider"`
		} `json:"harnesses"`
	}
	if err := json.Unmarshal(e.out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, h := range doc.Harnesses {
		got[h.Name] = h.Provider
	}
	for name, want := range map[string]string{"pi": "mixed", "omp": "mixed", "opencode": "mixed", "claude": "single", "copilot": "single", "codex": "single", "antigravity": "single"} {
		if got[name] != want {
			t.Errorf("%s provider = %q, want %q", name, got[name], want)
		}
	}
}
