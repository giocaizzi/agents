package harness

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/giocaizzi/agents/internal/apply"
	"github.com/giocaizzi/agents/internal/config"
)

// renderOMP adds the omp (oh-my-pi) targets: config.yml, lsp.json, mcp.json
// and instructions (AGENTS.md).
func renderOMP(c *config.Config, b *builder) error {
	o := c.Harness.OMP
	tierModel, tierEffort := sessionModel(c, config.OMP)
	defaultModel := valueOr(valueOr(o.ModelRoles["default"], o.DefaultModel), tierModel)
	thinkingLevel := valueOr(valueOr(o.DefaultThinkingLevel, tierEffort), c.Models.DefaultEffortLevel)

	settings := map[string]any{}
	roles := map[string]any{}
	setIf(roles, "default", defaultModel)
	for role, selector := range o.ModelRoles {
		setIf(roles, role, selector)
	}
	setIfAny(settings, "modelRoles", roles)
	setIf(settings, "defaultThinkingLevel", thinkingLevel)
	if c.Models.ShowThinkingSummaries {
		settings["hideThinkingBlock"] = false
	}

	task := map[string]any{}
	if overrides := ompAgentModels(c, b.env.Agents); len(overrides) > 0 {
		task["agentModelOverrides"] = overrides
	}
	if c.Autonomy.SubagentDepth > 0 {
		task["maxRecursionDepth"] = c.Autonomy.SubagentDepth
	}
	setIfAny(settings, "task", task)

	if mode := b.nativeMode(keyExecution, c.Autonomy.ExecutionMode, "omp", "tools.approvalMode", ompExecution()); mode != "" {
		settings["tools"] = map[string]any{"approvalMode": mode}
	}
	if patterns := ompBashPatterns(c.Permissions); len(patterns) > 0 {
		settings["bash"] = map[string]any{"patterns": patterns}
	}

	compaction := map[string]any{}
	if c.Context.AutoCompact {
		compaction[keyEnabled] = true
	}
	if c.Context.AutoCompactWindow > 0 {
		compaction["thresholdTokens"] = c.Context.AutoCompactWindow
	}
	setIfAny(settings, "compaction", compaction)

	if c.UI.Theme != "" {
		settings["theme"] = map[string]any{"dark": c.UI.Theme}
	}
	if c.Voice != (config.Voice{}) {
		stt := map[string]any{keyEnabled: c.Voice.Enabled}
		setIf(stt, "language", c.Voice.Language)
		settings["stt"] = stt
	}
	if c.Telemetry.Exports(config.OMP) {
		settings["telemetry"] = map[string]any{"otlpExportEnabled": true}
	}

	servers := b.lspServers()
	if c.LSP.Enabled {
		lsp := map[string]any{keyEnabled: true}
		if slices.ContainsFunc(servers, func(s LSPServer) bool { return s.Format }) {
			lsp["formatOnWrite"] = true
		}
		settings["lsp"] = lsp
	}

	var union [][]string
	if len(o.Extensions) > 0 {
		settings["extensions"] = toAnySlice(slices.Compact(slices.Clone(o.Extensions)))
		union = [][]string{{"extensions"}}
	}
	if c.Autonomy.AskTimeout != "" {
		duration, err := time.ParseDuration(c.Autonomy.AskTimeout)
		if err != nil {
			return fmt.Errorf("autonomy.ask_timeout: %w", err)
		}
		settings["ask"] = map[string]any{"timeout": duration.Seconds()}
	}
	deepMerge(settings, b.expandSettings("harness.omp.settings", o.Settings))

	base := b.home(".omp", "agent")
	b.add(apply.Target{
		Owner: string(config.OMP), Path: filepath.Join(base, "config.yml"), Format: apply.YAML,
		Managed: settings, Union: union, Mode: 0o600,
	})
	if len(servers) > 0 {
		b.add(apply.Target{
			Owner: string(config.OMP), Path: filepath.Join(base, "lsp.json"), Format: apply.JSON,
			Managed: map[string]any{"servers": ompLSP(servers)}, Mode: 0o600,
		})
	}
	if mcp := b.mcpServers(); len(mcp) > 0 {
		b.add(apply.Target{
			Owner: string(config.OMP), Path: filepath.Join(base, "mcp.json"), Format: apply.JSON,
			Managed: map[string]any{keyMCPServers: ompMCPJSON(mcp)}, Mode: 0o600,
		})
	}
	b.instructions(config.OMP, filepath.Join(base, "AGENTS.md"))
	return nil
}

func ompMCPJSON(servers map[string]config.MCPServer) map[string]any {
	out := make(map[string]any, len(servers))
	for name, s := range servers {
		if s.Type == "" && s.URL != "" {
			s.Type = "http"
		}
		out[name] = mcpJSONServer(s, true)
	}
	return out
}

// ompAgentModels maps each assigned agent's bare name to its omp selector,
// appending ":<effort>" when the tier specifies an effort and the selector
// does not already carry one.
func ompAgentModels(c *config.Config, agents []string) map[string]any {
	tiers := agentTiers(c, config.OMP, agents)
	out := make(map[string]any, len(tiers))
	for _, id := range slices.Sorted(maps.Keys(tiers)) {
		t := tiers[id]
		m := t.Model(config.OMP)
		if e := t.EffortFor(config.OMP); e != "" && !strings.Contains(m, ":") {
			m += ":" + e
		}
		out[openCodeAgentName(id)] = m
	}
	return out
}

// ompBashPatterns converts the shared command permission lists to omp's
// ordered bash.patterns rules: deny first, then prompt, then allow (first
// matching rule wins in omp).
func ompBashPatterns(p config.Permissions) []any {
	var out []any
	add := func(match, approval string) {
		out = append(out, map[string]any{"match": match, "approval": approval})
	}
	for _, pat := range p.DenyCommandPatterns {
		add(pat, "deny")
	}
	for _, cmd := range p.DenyCommandExact {
		add(cmd, "deny")
	}
	for _, pfx := range p.DenyCommandPrefixes {
		add(pfx, "deny")
		add(pfx+" *", "deny")
	}
	for _, pfx := range p.AskCommandPrefixes {
		add(pfx, "prompt")
		add(pfx+" *", "prompt")
	}
	for _, pat := range slices.Concat(p.AllowCommandPatterns, p.AllowCommands) {
		add(pat, "allow")
	}
	return out
}

// ompLSP renders the servers map of ~/.omp/agent/lsp.json.
func ompLSP(servers []LSPServer) map[string]any {
	out := make(map[string]any, len(servers))
	for _, s := range servers {
		entry := map[string]any{
			copilotKeyCommand: s.Command[0],
			"rootMarkers":     []any{".git"},
		}
		if len(s.Command) > 1 {
			entry[keyArgs] = toAnySlice(s.Command[1:])
		}
		fileTypes := slices.Sorted(maps.Keys(s.Extensions))
		if len(fileTypes) == 0 {
			fileTypes = s.Filetypes
		}
		if len(fileTypes) > 0 {
			entry["fileTypes"] = toAnySlice(fileTypes)
		}
		if s.Format {
			entry["isLinter"] = true
		}
		out[s.Name] = entry
	}
	return out
}
