package cli_test

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRender(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	p := e.writeConfig(t, "schema_version = 1\nharnesses = [\"claude\", \"codex\"]\n")

	if code := e.run("render", "-file", p); code != 0 {
		t.Fatalf("exit = %d, err = %s", code, e.errOut)
	}
	all := e.out.String()
	if !strings.Contains(all, "(claude, json") || !strings.Contains(all, "(codex, toml") {
		t.Fatalf("expected claude and codex targets:\n%s", all)
	}

	if code := e.run("render", "-harness", "codex", "-file", p); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	only := e.out.String()
	if strings.Contains(only, "(claude,") || !strings.Contains(only, "(codex,") {
		t.Errorf("-harness codex did not filter:\n%s", only)
	}
	if !strings.HasPrefix(only, "# "+e.home) {
		t.Errorf("header does not name an absolute path under home:\n%s", only)
	}
}

func TestRenderJSON(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	p := e.writeConfig(t, "schema_version = 1\nharnesses = [\"omp\"]\n[autonomy]\nexecution_mode = \"auto\"\nask_timeout = \"60s\"\n")
	type doc struct {
		SchemaVersion int `json:"schema_version"`
		Targets       []struct {
			Path        string   `json:"path"`
			Owner       string   `json:"owner"`
			Format      string   `json:"format"`
			ManagedKeys []string `json:"managed_keys"`
			Content     *string  `json:"content"`
		} `json:"targets"`
	}
	decode := func(args ...string) doc {
		t.Helper()
		if code := e.run(append([]string{"render", "-json", "-file", p}, args...)...); code != 0 {
			t.Fatalf("exit = %d, err = %s", code, e.errOut)
		}
		if !json.Valid(e.out.Bytes()) {
			t.Fatalf("stdout is not one JSON document:\n%s", e.out)
		}
		var d doc
		if err := json.Unmarshal(e.out.Bytes(), &d); err != nil {
			t.Fatal(err)
		}
		return d
	}

	d := decode()
	if d.SchemaVersion != 1 || len(d.Targets) != 1 || d.Targets[0].Owner != "omp" || d.Targets[0].Format != "yaml" ||
		strings.Join(d.Targets[0].ManagedKeys, ",") != "ask,tools" || d.Targets[0].Content != nil {
		t.Errorf("summary doc = %+v", d)
	}
	if strings.Contains(e.out.String(), `"content"`) {
		t.Errorf("content printed without -full:\n%s", e.out)
	}

	d = decode("-full")
	if d.Targets[0].Content == nil || !strings.Contains(*d.Targets[0].Content, "approvalMode: write") {
		t.Errorf("-full doc lacks the body: %+v", d)
	}

	d = decode("-harness", "codex")
	if d.Targets == nil || len(d.Targets) != 0 || !strings.Contains(e.out.String(), `"targets": []`) {
		t.Errorf("no match must print an empty list:\n%s", e.out)
	}
}

func TestRenderJSONRedactsSensitiveValues(t *testing.T) {
	t.Parallel()
	const secret = "expanded-header-value"
	e := newStdEnv(t, "")
	env := map[string]string{"HOME": e.home, "DOCS_TOKEN": secret}
	e.deps.Getenv = func(k string) string { return env[k] }
	p := e.writeConfig(t, claudeConfig+"[mcp.servers.docs]\nurl = \"https://mcp.example.com/mcp\"\nheaders = { Authorization = \"Bearer ${DOCS_TOKEN}\" }\n")
	if code := e.run("render", "-json", "-full", "-file", p); code != 0 {
		t.Fatalf("exit = %d, err = %s", code, e.errOut)
	}
	if strings.Contains(e.out.String(), secret) {
		t.Errorf("render -json printed the secret:\n%s", e.out)
	}
}

func TestRenderJSONLoadErrorLeavesStdoutEmpty(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	p := e.writeConfig(t, "bogus = 1\n")
	if code := e.run("render", "-json", "-file", p); code != 1 || e.out.Len() != 0 {
		t.Fatalf("exit = %d, stdout = %q", code, e.out)
	}
}

func TestRenderLoadError(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	p := e.writeConfig(t, "bogus = 1\n")
	if code := e.run("render", "-file", p); code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
}

func TestRenderRedactsSensitiveValues(t *testing.T) {
	t.Parallel()
	const secret = "expanded-header-value"
	e := newStdEnv(t, "")
	env := map[string]string{"HOME": e.home, "DOCS_TOKEN": secret}
	e.deps.Getenv = func(k string) string { return env[k] }
	p := e.writeConfig(t, claudeConfig+"[mcp.servers.docs]\nurl = \"https://mcp.example.com/mcp\"\nheaders = { Authorization = \"Bearer ${DOCS_TOKEN}\" }\n")
	if code := e.run("render", "-file", p); code != 0 {
		t.Fatalf("exit = %d, err = %s", code, e.errOut)
	}
	if strings.Contains(e.out.String(), secret) {
		t.Errorf("render printed the secret:\n%s", e.out)
	}
}

func TestRenderSummaryAndFull(t *testing.T) {
	t.Parallel()
	e := newStdEnv(t, "")
	p := e.writeConfig(t, "schema_version = 1\nharnesses = [\"omp\"]\n[autonomy]\nexecution_mode = \"auto\"\nask_timeout = \"60s\"\n")

	if code := e.run("render", "-file", p); code != 0 {
		t.Fatalf("exit = %d, err = %s", code, e.errOut)
	}
	got := e.out.String()
	if !strings.Contains(got, "(omp, yaml)") || !strings.Contains(got, "keys: ask, tools") || strings.Contains(got, "approvalMode") {
		t.Errorf("summary mode:\n%s", got)
	}

	if code := e.run("render", "-full", "-file", p); code != 0 {
		t.Fatalf("full exit = %d, err = %s", code, e.errOut)
	}
	if !strings.Contains(e.out.String(), "approvalMode: write") || !strings.Contains(e.out.String(), "ask:\n") ||
		!strings.Contains(e.out.String(), "timeout: 60") {
		t.Errorf("full mode lacks the YAML body:\n%s", e.out)
	}
}
