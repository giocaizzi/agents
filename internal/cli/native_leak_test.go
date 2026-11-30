package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/giocaizzi/agents/internal/apply"
	"github.com/giocaizzi/agents/internal/layers"
	"github.com/giocaizzi/agents/internal/term"
)

// leakSecrets are values that must never reach the output of a native view.
var leakSecrets = []string{
	"userinfo-password-0001", "query-api-key-0002", "flag-token-0003", "flag-key-0004",
	"env-value-0005", "header-value-0006", "client-id-0007", "fragment-secret-0008",
	"pct-pass-0010", "space-pass-0011", "ipv6-pass-0012", "opaque-pass-0013", "bare-query-0014",
	"arg-query-0015", "arg-userinfo-0016", "inline-url-0017", "docker-env-0018", "auth-header-0019",
	"apikey-header-0020", "joined-flag-0021",
}

// leakTree is a project with native MCP files that carry a secret in every
// place discovery reads.
func leakTree(t *testing.T) string {
	t.Helper()
	return writeTree(t, t.TempDir(), map[string]string{
		".git/HEAD": "ref: refs/heads/main\n",
		".mcp.json": `{"mcpServers":{
			"remote":{"type":"http","url":"https://user:userinfo-password-0001@mcp.example.com/mcp?api_key=query-api-key-0002&v=1#fragment-secret-0008",
				"headers":{"Authorization":"header-value-0006"}},
			"local":{"command":"npx","args":["-y","pkg","--token=flag-token-0003","--key","flag-key-0004"],"env":{"TOKEN":"env-value-0005"}},
			"u1":{"url":"https://user:50%off-pct-pass-0010@mcp.example.com/mcp"},
			"u2":{"url":"https://user:pa ss-space-pass-0011@mcp.example.com/mcp"},
			"u3":{"url":"https://user:ipv6-pass-0012@[::1/mcp"},
			"u4":{"url":"https:user:opaque-pass-0013@mcp.example.com/mcp"},
			"u5":{"url":"https://mcp.example.com/mcp?bare-query-0014&a=1"},
			"bridge":{"command":"npx","args":["-y","mcp-remote","https://mcp.example.com/sse?api_key=arg-query-0015","https://user:arg-userinfo-0016@mcp.example.com/sse","--url=https://mcp.example.com/sse?token=inline-url-0017","-e","GITHUB_PERSONAL_ACCESS_TOKEN=docker-env-0018","--header","Authorization: Bearer auth-header-0019","-H","X-Api-Key: apikey-header-0020","--token joined-flag-0021"]}}}`,
		".codex/config.toml":      "[mcp_servers.cx]\nurl = \"https://mcp.example.com/x?token=query-api-key-0002\"\n[mcp_servers.cx.http_headers]\nAuthorization = \"header-value-0006\"\n",
		".opencode/opencode.json": `{"mcp":{"oc":{"type":"remote","url":"https://mcp.example.com/y","oauth":{"clientId":"client-id-0007"}}}}`,
	})
}

func TestNativeCredentialsDoNotLeak(t *testing.T) {
	t.Parallel()
	proj := leakTree(t)
	for _, args := range [][]string{
		{"mcp", "list", "-dir", proj},
		{"mcp", "list", "-json", "-dir", proj},
		{"mcp", "show", "remote", "-dir", proj},
		{"mcp", "show", "remote", "-json", "-dir", proj},
		{"mcp", "show", "local", "-dir", proj},
		{"mcp", "show", "local", "-json", "-dir", proj},
		{"mcp", "show", "cx", "-dir", proj},
		{"mcp", "show", "cx", "-json", "-dir", proj},
		{"mcp", "show", "oc", "-dir", proj},
		{"mcp", "show", "oc", "-json", "-dir", proj},
		{"mcp", "show", "-dir", proj},
		{"mcp", "show", "-json", "-dir", proj},
		{"mcp", "show", "bridge", "-dir", proj},
		{"mcp", "show", "bridge", "-json", "-dir", proj},
		{"mcp", "show", "u1", "-dir", proj},
		{"mcp", "show", "u1", "-json", "-dir", proj},
		{"mcp", "show", "u2", "-json", "-dir", proj},
		{"mcp", "show", "u3", "-json", "-dir", proj},
		{"mcp", "show", "u4", "-json", "-dir", proj},
		{"mcp", "show", "u5", "-json", "-dir", proj},
	} {
		d, out, errb, _ := hermeticEnv(t, "harnesses = [\"claude\", \"copilot\", \"codex\", \"opencode\"]\n")
		if code := d.Run(context.Background(), args); code != 0 {
			t.Fatalf("%v: exit = %d, stderr %q", args, code, errb.String())
		}
		for _, s := range leakSecrets {
			if strings.Contains(out.String(), s) || strings.Contains(errb.String(), s) {
				t.Errorf("%v prints %q:\n%s%s", args, s, out.String(), errb.String())
			}
		}
		if args[1] == "list" && !strings.Contains(out.String(), "mcp.example.com") {
			t.Errorf("%v lost the host:\n%s", args, out.String())
		}
	}
}

// A settings value that fails to parse as its YAML tag must not be quoted in
// the error shown for the layer.
func TestNativeYAMLErrorDoesNotLeak(t *testing.T) {
	t.Parallel()
	const secret = "sk-yaml-secret-value-0009"
	proj := writeTree(t, t.TempDir(), map[string]string{
		".git/HEAD":       "ref: refs/heads/main\n",
		".omp/config.yml": "apiKey: !!bool " + secret + "\n",
	})
	var leaked bool
	for _, args := range [][]string{
		{"harness", "show", "omp", "-dir", proj},
		{"harness", "show", "omp", "-json", "-dir", proj},
	} {
		d, out, errb, _ := hermeticEnv(t, "harnesses = [\"claude\", \"omp\"]\n")
		d.Run(context.Background(), args)
		leaked = leaked || strings.Contains(out.String()+errb.String(), secret)
	}
	if leaked {
		t.Error("harness show omp printed the value quoted by a YAML parse error")
	}
}

func ignoredLayers() []layers.Layer {
	return []layers.Layer{
		{
			Harness: "claude", Scope: layers.Project, Path: "/p/.mcp.json", Format: apply.JSON, Rank: 20, Status: layers.StatusFound,
			Servers: []layers.Server{{Name: "both", Command: "project-both"}, {Name: "repo", Command: "repo-server"}},
		},
		{
			Harness: "claude", Scope: layers.Managed, Path: "/etc/managed-mcp.json", Format: apply.JSON, Rank: 90, Status: layers.StatusFound,
			IgnoredServers: "managed-mcp.json takes exclusive control",
			Servers:        []layers.Server{{Name: "both", Command: "managed-both"}},
		},
		{
			Harness: "codex", Scope: layers.Project, Path: "/p/.codex/config.toml", Format: apply.TOML, Rank: 20, Status: layers.StatusFound,
			Settings: true, Keys: []string{"model", "notify"}, IgnoredKeys: []string{"notify"},
		},
		{
			Harness: "codex", Scope: layers.User, Path: "/u/.codex/config.toml", Format: apply.TOML, Rank: 10, Status: layers.StatusFound,
			Settings: true, Keys: []string{"model", "notify"}, ManagedKeys: []string{"notify"},
		},
	}
}

func TestNativeIgnoredServerRows(t *testing.T) {
	t.Parallel()
	ls := ignoredLayers()
	secrets := apply.NewSecretSet(nil)
	origins := []layers.Origin{
		// every defining layer is ignored: no effective row
		{Harness: "claude", Name: "both", Layer: -1, Also: []int{1}},
		// the project layer wins and the ignored managed layer is listed
		{Harness: "claude", Name: "repo", Layer: 0},
	}
	rows := nativeServerRowsOf(ls, origins, secrets)
	if len(rows) != 2 || rows[0].view.Status != nativeIgnored || rows[0].view.ShadowedBy != "" || rows[1].view.Status != nativeEffective {
		t.Fatalf("rows = %+v", rows)
	}
	if got := nativeOnlyServer(firstEffective(rows[:1])); got.Server.Scope != "native claude managed (ignored)" || got.Server.Command != "managed-both" {
		t.Errorf("server = %+v", got.Server)
	}
	if got := nativeOnlyServer(firstEffective(rows)); got.Server.Scope != "native claude project" {
		t.Errorf("scope = %q", got.Server.Scope)
	}

	// A winner with an ignored layer below: the ignored row is never shadowed.
	rows = nativeServerRowsOf(ls, []layers.Origin{{Harness: "claude", Name: "both", Layer: 0, Also: []int{1}}}, secrets)
	if len(rows) != 2 || rows[1].view.Status != nativeIgnored || rows[1].view.ShadowedBy != "" {
		t.Fatalf("rows = %+v", rows)
	}
	var b strings.Builder
	renderNativeServers(&b, term.NewStyle(&b, func(string) string { return "1" }), nativeViews(rows))
	if !strings.Contains(b.String(), "ignored: /etc/managed-mcp.json: managed-mcp.json takes exclusive control") {
		t.Errorf("no ignored note:\n%s", b.String())
	}
	assertGolden(t, "screen_native_ignored_servers", b.String())
}

func TestNativeIgnoredSettingsAndLayers(t *testing.T) {
	t.Parallel()
	ls := ignoredLayers()
	origins := []layers.Origin{
		{Harness: "codex", Name: "model", Layer: 3, Also: []int{2}},
		{Harness: "codex", Name: "notify", Layer: -1, Also: []int{2, 3}},
	}
	views := settingViewsOf(ls, origins, "codex")
	if len(views) != 2 {
		t.Fatalf("views = %+v", views)
	}
	if v := views[0]; v.Status != "effective" || v.Scope != "user" || len(v.Also) != 1 || v.Also[0].Ignored {
		t.Errorf("model = %+v", v)
	}
	if v := views[1]; v.Status != "ignored" || v.Scope != "project" || v.Path != "/p/.codex/config.toml" || len(v.Also) != 1 || v.Also[0].Scope != "user" || v.Also[0].Ignored {
		t.Errorf("notify = %+v", v)
	}
	// A winner above an ignored layer lists it as ignored.
	if v := settingViewsOf(ls, []layers.Origin{{Harness: "codex", Name: "notify", Layer: 3, Also: []int{2}}}, "codex")[0]; !v.Also[0].Ignored {
		t.Errorf("also = %+v", v.Also)
	}

	var b strings.Builder
	st := term.NewStyle(&b, func(string) string { return "1" })
	renderHarnessLayers(&b, st, nil, harnessLayerViews(ls, "codex"))
	b.WriteString("\n")
	renderHarnessSettings(&b, st, append(views, settingViewsOf(ls, []layers.Origin{{Harness: "codex", Name: "notify", Layer: 3, Also: []int{2}}}, "codex")...))
	assertGolden(t, "screen_native_ignored_settings", b.String())
	if cl := harnessLayerViews(ls, "claude"); cl[1].IgnoredServers == "" || cl[0].IgnoredKeys == nil || len(cl[0].IgnoredKeys) != 0 {
		t.Errorf("claude layers = %+v", cl)
	}
}
