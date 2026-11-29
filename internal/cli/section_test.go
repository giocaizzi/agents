package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/giocaizzi/agents/internal/apply"
	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/term"
)

func sectionResolved() *config.Resolved {
	cfg := config.Config{}
	cfg.Models.Default = "main"
	cfg.Models.Tiers = map[string]config.Tier{"main": {Claude: "m1"}}
	cfg.MCP.Servers = map[string]config.MCPServer{
		"acme": {
			URL:     "https://example.com/mcp",
			Headers: map[string]string{"Authorization": "Bearer token-1"},
			Env:     map[string]string{"API_KEY": "key-1"},
			OAuth:   config.OAuth{ClientID: "client-1"},
		},
	}
	cfg.MCP.Workspaces = map[string]config.Workspace{
		"app": {Servers: map[string]config.MCPServer{"s": {Env: map[string]string{"TOKEN": "tok-1"}}}},
	}
	return &config.Resolved{
		Config:    cfg,
		Harnesses: []config.Harness{"pi"},
		Origin: map[string]string{
			"models.default":                                  "/etc/a.toml",
			"models.tiers.main.claude":                        "/etc/a.toml",
			"mcp.servers.acme.url":                            "/etc/b.toml",
			"mcp.servers.acme.headers.Authorization":          "/etc/b.toml",
			"mcp.servers.acme.env.API_KEY":                    "/etc/b.toml",
			"mcp.servers.acme.oauth.client_id":                "/etc/b.toml",
			"mcp.workspaces.app.servers.s.env.TOKEN":          "/etc/b.toml",
			"harnesses":                                       "detected",
			"models.default_other":                            "/etc/a.toml",
			"mcp.servers.acme.not_in_config_tree_is_dropped_": "x",
		},
	}
}

func TestSectionRows_PrefixSortedOrigin(t *testing.T) {
	t.Parallel()
	rows, err := sectionRows(sectionResolved(), "models.tiers", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Key != "models.tiers.main.claude" ||
		string(rows[0].Value) != `"m1"` || rows[0].Origin != "/etc/a.toml" {
		t.Fatalf("rows = %+v", rows)
	}
	// "models.default" must not match "models.default_other" as a prefix of a
	// longer key segment, but must match itself.
	rows, err = sectionRows(sectionResolved(), "models.default", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Key != "models.default" {
		t.Fatalf("rows = %+v", rows)
	}
	all, err := sectionRows(sectionResolved(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(all); i++ {
		if all[i-1].Key >= all[i].Key {
			t.Errorf("not sorted: %s before %s", all[i-1].Key, all[i].Key)
		}
	}
	for _, r := range all {
		if r.Key == "harnesses" && string(r.Value) != `["pi"]` {
			t.Errorf("detected harnesses = %s", r.Value)
		}
	}
}

func TestSectionRows_Redaction(t *testing.T) {
	t.Parallel()
	rows, err := sectionRows(sectionResolved(), "mcp", mcpSecret)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) == 0 {
		t.Fatal("no rows")
	}
	want := `"` + apply.RedactedMark + `"`
	for _, r := range rows {
		if mcpSecret(r.Key) != (string(r.Value) == want) {
			t.Errorf("%s = %s", r.Key, r.Value)
		}
	}
	var text bytes.Buffer
	renderSection(&text, term.Style{}, "mcp", rows, "mcp")
	var js bytes.Buffer
	if err := writeJSON(&js, newSectionView("mcp", rows)); err != nil {
		t.Fatal(err)
	}
	for _, out := range []string{text.String(), js.String()} {
		for _, secret := range []string{"token-1", "key-1", "client-1", "tok-1"} {
			if strings.Contains(out, secret) {
				t.Errorf("secret %q leaked in:\n%s", secret, out)
			}
		}
		if !strings.Contains(out, apply.RedactedMark) {
			t.Errorf("no redacted mark in:\n%s", out)
		}
	}
	if !strings.Contains(text.String(), "https://example.com/mcp") {
		t.Errorf("url hidden:\n%s", text.String())
	}
}

func TestMCPSecret(t *testing.T) {
	t.Parallel()
	for key, want := range map[string]bool{
		"mcp.servers.a.env.X":                        true,
		"mcp.servers.a.headers.Authorization":        true,
		"mcp.servers.a.oauth.client_id":              true,
		"mcp.servers.a.oauth.callback_port":          false,
		"mcp.servers.a.url":                          false,
		"mcp.workspaces.w.servers.a.env.X":           true,
		"mcp.workspaces.w.servers.a.headers.H":       true,
		"mcp.workspaces.w.servers.a.oauth.client_id": true,
		"mcp.workspaces.w.path":                      false,
		"models.default":                             false,
	} {
		if got := mcpSecret(key); got != want {
			t.Errorf("mcpSecret(%q) = %v, want %v", key, got, want)
		}
	}
}

func TestOriginLines_MatchesRows(t *testing.T) {
	t.Parallel()
	r := sectionResolved()
	out, err := originLines(r)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := sectionRows(r, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != len(rows) {
		t.Fatalf("%d lines, %d rows", len(lines), len(rows))
	}
	for i, row := range rows {
		if want := row.Key + " = " + string(row.Value) + "  # " + row.Origin; lines[i] != want {
			t.Errorf("line %d = %q, want %q", i, lines[i], want)
		}
	}
}

func TestSectionView_JSON(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	if err := writeJSON(&b, newSectionView("x", nil)); err != nil {
		t.Fatal(err)
	}
	if !json.Valid(b.Bytes()) || !strings.Contains(b.String(), `"keys": []`) {
		t.Errorf("json = %s", b.String())
	}
}

func TestSectionRender_Golden(t *testing.T) {
	t.Parallel()
	rows, err := sectionRows(sectionResolved(), "models", nil)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	renderSection(&b, term.Style{}, "models", rows, "models")
	b.WriteString("\n")
	renderSection(&b, term.Style{}, "install", nil, "install")
	assertGolden(t, "section_render", b.String())
}
