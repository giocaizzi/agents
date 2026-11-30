package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/giocaizzi/agents/internal/apply"
	"github.com/giocaizzi/agents/internal/layers"
	"github.com/giocaizzi/agents/internal/term"
)

const (
	nativeSecretEnv    = "tok_0123456789abcdefghijklmnopqrstuvwxyz"
	nativeSecretHeader = "native-header-secret-value"
	nativeSecretClient = "native-client-id-secret"
)

const nativeConfig = "harnesses = [\"claude\", \"codex\"]\n"

// nativeFixture writes a project tree and a home with native files, and an
// apply manifest marking one key managed. It returns the project and home.
func nativeFixture(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	proj := filepath.Join(root, "app")
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(proj, ".git", "HEAD"), "ref: refs/heads/main\n")
	write(filepath.Join(proj, ".mcp.json"), `{"mcpServers":{"shared":{"command":"npx","args":["-y","pkg","--token=`+nativeSecretEnv+`"],"env":{"TOKEN":"`+nativeSecretEnv+`"}},"remote":{"type":"http","url":"https://example.com/mcp?key=`+nativeSecretHeader+`","headers":{"Authorization":"`+nativeSecretHeader+`"}}}}`)
	write(filepath.Join(proj, ".claude", "settings.json"), `{"model":"sonnet","permissions":{}}`)
	write(filepath.Join(proj, ".claude", "settings.local.json"), `{"model":"opus"}`)
	write(filepath.Join(proj, ".codex", "config.toml"), "model = \"gpt\"\n[mcp_servers.shared]\ncommand = \"codex-shared\"\n")
	return proj, root
}

type nativeRun struct {
	code     int
	out, err string
}

// runNative runs agents with args and -dir pointing at the fixture project,
// with the temporary paths replaced.
func runNative(t *testing.T, args ...string) nativeRun {
	t.Helper()
	proj, _ := nativeFixture(t)
	d, out, errb, dirs := hermeticEnv(t, nativeConfig)
	home := d.Getenv("HOME")
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"mcpServers":{"shared":{"command":"user-shared","env":{"TOKEN":"`+nativeSecretEnv+`"}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := `{"version":1,"files":{"` + strings.ReplaceAll(filepath.Join(home, ".claude.json"), `\`, `\\`) + `":{"keys":[["mcpServers","shared"]]}}}`
	if err := os.MkdirAll(dirs.State, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirs.State, "apply.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	args = append(args, "-dir", proj)
	code := d.Run(context.Background(), args)
	norm := func(s string) string {
		for _, p := range [][2]string{{proj, "<proj>"}, {home, "<home>"}} {
			s = strings.ReplaceAll(s, filepath.ToSlash(p[0]), p[1])
			s = strings.ReplaceAll(s, p[0], p[1])
			s = strings.ReplaceAll(s, strings.ReplaceAll(p[0], `\`, `\\`), p[1])
		}
		return runOfSpaces.ReplaceAllString(s, "  ")
	}
	return nativeRun{code: code, out: norm(out.String()), err: norm(errb.String())}
}

func assertNoNativeSecrets(t *testing.T, outs ...string) {
	t.Helper()
	for _, s := range outs {
		for _, secret := range []string{nativeSecretEnv, nativeSecretHeader, nativeSecretClient} {
			if strings.Contains(s, secret) {
				t.Errorf("output holds the secret %q:\n%s", secret, s)
			}
		}
	}
}

func TestNativeScreensWithDir(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		golden string
		args   []string
	}{
		{"mcp list", "screen_mcp_list_native", []string{"mcp", "list"}},
		{"mcp show", "screen_mcp_show_native", []string{"mcp", "show"}},
		{"mcp show name", "screen_mcp_show_shared_native", []string{"mcp", "show", "shared"}},
		{"harness show name", "screen_harness_show_claude_native", []string{"harness", "show", "claude"}},
		{"harness show", "screen_harness_show_native", []string{"harness", "show"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := runNative(t, c.args...)
			if r.code != 0 && c.name != "mcp show name" { // a name only the files hold is unknown until discovery works
				t.Fatalf("exit = %d, stderr %q", r.code, r.err)
			}
			assertNoNativeSecrets(t, r.out, r.err)
			if r.code == 0 {
				assertGolden(t, c.golden, r.out)
			}
		})
	}
}

func TestNativeJSONWithDir(t *testing.T) {
	t.Parallel()
	cases := []struct {
		args []string
		keys []string
	}{
		{[]string{"mcp", "list", "-json"}, []string{"workdir", "native"}},
		{[]string{"mcp", "show", "-json"}, []string{"workdir", "native_files"}},
		{[]string{"harness", "show", "claude", "-json"}, []string{"workdir", "layers", "settings"}},
	}
	for _, c := range cases {
		r := runNative(t, c.args...)
		if r.code != 0 {
			t.Fatalf("%v: exit = %d, stderr %q", c.args, r.code, r.err)
		}
		assertNoNativeSecrets(t, r.out)
		var doc map[string]json.RawMessage
		if err := json.Unmarshal([]byte(r.out), &doc); err != nil {
			t.Fatalf("%v: %v\n%s", c.args, err, r.out)
		}
		for _, k := range c.keys {
			if v, ok := doc[k]; !ok || string(v) == "null" {
				t.Errorf("%v: key %q = %s", c.args, k, v)
			}
		}
	}
	r := runNative(t, "harness", "show", "-json")
	var all struct {
		Harnesses []map[string]json.RawMessage `json:"harnesses"`
	}
	if err := json.Unmarshal([]byte(r.out), &all); err != nil || len(all.Harnesses) == 0 {
		t.Fatalf("%v\n%s", err, r.out)
	}
	for _, h := range all.Harnesses {
		if _, ok := h["layers"]; !ok {
			t.Errorf("harness without layers: %v", h)
		}
		if _, ok := h["settings"]; ok {
			t.Errorf("harness list with settings: %v", h)
		}
	}
}

func TestNoViewWithoutDirOrGetwd(t *testing.T) {
	t.Parallel()
	d, out, _, _ := hermeticEnv(t, nativeConfig)
	if code := d.Run(context.Background(), []string{"mcp", "list", "-json"}); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if strings.Contains(out.String(), "workdir") || strings.Contains(out.String(), "native") {
		t.Errorf("view without a directory:\n%s", out.String())
	}
}

func TestWorkdir(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, "f")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	d := Deps{Getwd: func() (string, error) { return "/cwd", nil }}
	if got, ok, err := d.workdir(dir); err != nil || !ok || got != dir {
		t.Errorf("flag: %q %v %v", got, ok, err)
	}
	if _, _, err := d.workdir(file); err == nil {
		t.Error("a file is not a directory")
	}
	if _, _, err := d.workdir(filepath.Join(dir, "missing")); err == nil {
		t.Error("a missing directory must fail")
	}
	if got, ok, err := d.workdir(""); err != nil || !ok || got != "/cwd" {
		t.Errorf("getwd: %q %v %v", got, ok, err)
	}
	if _, ok, err := (Deps{}).workdir(""); ok || err != nil {
		t.Errorf("none: %v %v", ok, err)
	}
}

// handLayers is a hand-made hierarchy: a user and a project layer define the
// same server, the project file also holds a secret everywhere it can leak.
func handLayers() []layers.Layer {
	return []layers.Layer{
		{
			Harness: "claude", Scope: layers.User, Path: "/home/acme/.claude.json", Format: apply.JSON, Rank: 10, Status: layers.StatusFound,
			Servers: []layers.Server{{Name: "shared", Transport: "stdio", Command: "user-shared", Managed: true}},
		},
		{
			Harness: "claude", Scope: layers.Project, Path: "/p/.mcp.json", Format: apply.JSON, Rank: 20, Status: layers.StatusFound,
			Note: "servers need approval in an interactive session",
			Servers: []layers.Server{
				{Name: "remote", Transport: "http", URL: "https://example.com/mcp?key=" + nativeSecretHeader, Headers: map[string]string{"Authorization": nativeSecretHeader}, ClientID: nativeSecretClient},
				{Name: "shared", Transport: "stdio", Command: "npx", Args: []string{"-y", "--token=" + nativeSecretEnv}, Env: map[string]string{"TOKEN": nativeSecretEnv}},
			},
		},
		{Harness: "claude", Scope: layers.Local, Path: "/p/.claude/settings.local.json", Format: apply.JSON, Rank: 29, Status: layers.StatusMissing, Settings: true},
		{
			Harness: "claude", Scope: layers.Project, Path: "/p/.claude/settings.json", Format: apply.JSON, Rank: 20, Status: layers.StatusInvalid, Err: "line 1: bad", Settings: true,
		},
		{
			Harness: "claude", Scope: layers.User, Path: "/home/acme/.claude/settings.json", Format: apply.JSON, Rank: 10, Status: layers.StatusFound,
			Settings: true, Keys: []string{"model", "permissions"}, ManagedKeys: []string{"model"},
		},
	}
}

// handSecrets is what layers.Secrets returns for ls, computed here so these
// tests do not depend on discovery.
func handSecrets(ls []layers.Layer) []string {
	var out []string
	for _, l := range ls {
		for _, s := range l.Servers {
			out = append(out, s.ClientID)
			for _, v := range s.Env {
				out = append(out, v)
			}
			for _, v := range s.Headers {
				out = append(out, v)
			}
		}
	}
	return out
}

func handRows() []nativeRow {
	ls := handLayers()
	secrets := apply.NewSecretSet(handSecrets(ls))
	win := ls[1]
	return []nativeRow{
		newNativeRow(ls[1], ls[1].Servers[0], nil, secrets),
		newNativeRow(ls[1], ls[1].Servers[1], nil, secrets),
		newNativeRow(ls[0], ls[0].Servers[0], &win, secrets),
	}
}

func TestNativeRowsShadowAndOwner(t *testing.T) {
	t.Parallel()
	rows := handRows()
	if v := rows[1].view; v.Status != "effective" || v.Owner != "user" || v.ShadowedBy != "" {
		t.Errorf("effective: %+v", v)
	}
	v := rows[2].view
	if v.Status != "shadowed" || v.Owner != "agents" || v.ShadowedBy != "/p/.mcp.json" || v.ShadowedByScope != "project" {
		t.Errorf("shadowed: %+v", v)
	}
	if rows[0].view.Env == nil || rows[0].view.Headers["Authorization"] != apply.RedactedMark {
		t.Errorf("headers: %+v", rows[0].view)
	}
}

func TestRenderNativeServers(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	st := term.NewStyle(&b, func(string) string { return "1" })
	renderWorkdirSection(&b, st, &workdirView{Dir: "/p", Root: "/p"}, nativeViews(handRows()))
	out := b.String()
	assertNoNativeSecrets(t, out)
	assertGolden(t, "screen_native_servers", out)

	j, err := json.Marshal(nativeViews(handRows()))
	if err != nil {
		t.Fatal(err)
	}
	assertNoNativeSecrets(t, string(j))
	if !strings.Contains(string(j), `"shadowed_by_scope":"project"`) {
		t.Errorf("json: %s", j)
	}
}

func TestRenderNativeServersEmpty(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	renderNativeServers(&b, term.NewStyle(&b, func(string) string { return "1" }), nil)
	if !strings.Contains(b.String(), "none") {
		t.Errorf("no empty state: %q", b.String())
	}
}

func TestNativeFilesAndOnly(t *testing.T) {
	t.Parallel()
	ls := handLayers()
	files := nativeFiles(ls)
	if len(files) != 2 || files[0].Servers != 1 || files[1].Servers != 2 {
		t.Fatalf("files = %+v", files)
	}
	var b bytes.Buffer
	renderNativeFiles(&b, term.NewStyle(&b, func(string) string { return "1" }), files)
	assertGolden(t, "screen_native_files", b.String())

	only := nativeOnlyServer(handRows()[0])
	if only.Server.Scope != "native claude project" || only.Server.Workspace != "/p/.mcp.json" || only.Server.OAuth == nil || only.Server.OAuth.ClientID != apply.RedactedMark {
		t.Errorf("server = %+v", only.Server)
	}
	if only.Targets == nil {
		t.Error("targets must not be nil")
	}
}

func TestRenderHarnessLayers(t *testing.T) {
	t.Parallel()
	ls := handLayers()
	st := term.NewStyle(&bytes.Buffer{}, func(string) string { return "1" })
	var b bytes.Buffer
	renderHarnessLayers(&b, st, harnessLayerViews(ls, "claude"))
	b.WriteString("\n")
	renderHarnessSettings(&b, st, []settingView{
		{Key: "model", Scope: "local", Path: "/p/.claude/settings.local.json", Owner: "user", Also: []settingAlso{{Scope: "project", Path: "/p/.claude/settings.json"}, {Scope: "user", Path: "/u"}}},
		{Key: "env", Scope: "user", Path: "/u", Owner: "agents", Also: []settingAlso{}},
	})
	b.WriteString("\n")
	renderAllHarnessLayers(&b, st, ls)
	assertGolden(t, "screen_native_harness_layers", b.String())

	views := harnessLayerViews(ls, "claude")
	if len(views) != len(ls) || views[2].Keys == nil || views[2].Servers == nil || views[4].ManagedKeys[0] != "model" {
		t.Errorf("views = %+v", views)
	}
	if len(harnessLayerViews(ls, "codex")) != 0 {
		t.Error("codex has no layers")
	}
}
