package harness

import (
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/giocaizzi/agents/internal/apply"
	"github.com/giocaizzi/agents/internal/config"
)

func TestRenderOMPSharedSettings(t *testing.T) {
	t.Parallel()
	c := &config.Config{}
	c.Autonomy.ExecutionMode = config.ExecutionAuto
	c.Autonomy.SubagentDepth = 3
	c.Models.DefaultEffortLevel = "medium"
	c.Models.ShowThinkingSummaries = true
	c.Models.Default = "main"
	c.Models.Tiers = map[string]config.Tier{
		"main":  {OMP: "openai-codex/gpt-5.4", Effort: "high"},
		"cheap": {OMP: "anthropic/claude-haiku-4-5", Effort: "low"},
	}
	c.Models.Assign = map[string]string{"dev-tools:scout": "cheap"}
	c.Context.AutoCompact = true
	c.Context.AutoCompactWindow = 200000
	c.UI.Theme = "titanium"
	c.Voice = config.Voice{Enabled: true, Language: "en"}
	c.Telemetry.Enabled = true
	c.Permissions = config.Permissions{
		AllowCommands:       []string{"git *"},
		DenyCommandExact:    []string{"env"},
		DenyCommandPrefixes: []string{"pip"},
		AskCommandPrefixes:  []string{"bw"},
	}
	c.LSP = config.LSP{
		Enabled: true,
		Servers: map[string]config.LSPServer{
			"gopls": {Command: []string{"gopls", "serve"}, Extensions: map[string]string{".go": "go"}, Format: true},
		},
	}
	c.MCP.Servers = map[string]config.MCPServer{
		"docs":   {URL: "https://docs.example.com/mcp", OAuth: config.OAuth{ClientID: "id", CallbackPort: 8765}},
		"legacy": {Type: "sse", URL: "https://legacy.example.com/sse"},
		"local":  {Command: "example-mcp", Args: []string{"serve"}},
	}
	c.Harness.OMP.Extensions = []string{"npm:example"}

	b := newTestBuilder(c)
	b.env.LookPath = func(name string) (string, error) { return "/usr/bin/" + name, nil }
	if err := renderOMP(c, b); err != nil {
		t.Fatal(err)
	}

	cfgTarget := targetAt(t, b, "/home/u/.omp/agent/config.yml")
	if cfgTarget.Format != apply.YAML {
		t.Errorf("format = %v, want YAML", cfgTarget.Format)
	}
	wantCfg := map[string]any{
		"modelRoles":           map[string]any{"default": "openai-codex/gpt-5.4"},
		"defaultThinkingLevel": "high",
		"hideThinkingBlock":    false,
		"task": map[string]any{
			"agentModelOverrides": map[string]any{"scout": "anthropic/claude-haiku-4-5:low"},
			"maxRecursionDepth":   3,
		},
		"tools": map[string]any{"approvalMode": "write"},
		"bash": map[string]any{
			"patterns": []any{
				map[string]any{"match": "env", "approval": "deny"},
				map[string]any{"match": "pip", "approval": "deny"},
				map[string]any{"match": "pip *", "approval": "deny"},
				map[string]any{"match": "bw", "approval": "prompt"},
				map[string]any{"match": "bw *", "approval": "prompt"},
				map[string]any{"match": "git *", "approval": "allow"},
			},
		},
		"compaction": map[string]any{"enabled": true, "thresholdTokens": 200000},
		"theme":      map[string]any{"dark": "titanium"},
		"stt":        map[string]any{"enabled": true, "language": "en"},
		"telemetry":  map[string]any{"otlpExportEnabled": true},
		"lsp":        map[string]any{"enabled": true, "formatOnWrite": true},
		"extensions": []any{"npm:example"},
	}
	if diff := cmp.Diff(wantCfg, cfgTarget.Managed); diff != "" {
		t.Errorf("config.yml (-want +got):\n%s", diff)
	}

	lspTarget := targetAt(t, b, "/home/u/.omp/agent/lsp.json")
	wantLSP := map[string]any{
		"servers": map[string]any{
			"gopls": map[string]any{
				"command":     "gopls",
				"args":        []any{"serve"},
				"fileTypes":   []any{".go"},
				"rootMarkers": []any{".git"},
				"isLinter":    true,
			},
		},
	}
	if diff := cmp.Diff(wantLSP, lspTarget.Managed); diff != "" {
		t.Errorf("lsp.json (-want +got):\n%s", diff)
	}

	mcpTarget := targetAt(t, b, "/home/u/.omp/agent/mcp.json")
	wantMCP := map[string]any{
		"mcpServers": map[string]any{
			"docs": map[string]any{
				"type":  "http",
				"url":   "https://docs.example.com/mcp",
				"oauth": map[string]any{"clientId": "id", "callbackPort": 8765},
			},
			"legacy": map[string]any{"type": "sse", "url": "https://legacy.example.com/sse"},
			"local":  map[string]any{"command": "example-mcp", "args": []any{"serve"}},
		},
	}
	if diff := cmp.Diff(wantMCP, mcpTarget.Managed); diff != "" {
		t.Errorf("mcp.json (-want +got):\n%s", diff)
	}
}

func TestRenderOMPTypedPrecedence(t *testing.T) {
	t.Parallel()
	c := &config.Config{}
	c.Models.Default = "main"
	c.Models.Tiers = map[string]config.Tier{"main": {OMP: "acme/tier-model", Effort: "high"}}
	c.Harness.OMP.DefaultModel = "acme/typed-model"
	c.Harness.OMP.DefaultThinkingLevel = "low"
	b := newTestBuilder(c)
	if err := renderOMP(c, b); err != nil {
		t.Fatal(err)
	}
	tg := targetAt(t, b, filepath.Join("/home/u", ".omp", "agent", "config.yml"))
	want := map[string]any{
		"modelRoles":           map[string]any{"default": "acme/typed-model"},
		"defaultThinkingLevel": "low",
	}
	if diff := cmp.Diff(want, tg.Managed); diff != "" {
		t.Errorf("config.yml (-want +got):\n%s", diff)
	}
}
