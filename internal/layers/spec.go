// Package layers finds, reads and orders the native configuration files each
// harness reads at managed, user, project and local level, as seen from one
// working directory. It is display-only: nothing here writes a file, and no
// package that renders or applies the agents config may import it (an
// architecture test enforces both). The files it reads are never agents
// config; see docs/design.md "Native files are displayed, never read as
// config".
package layers

import "github.com/giocaizzi/agents/internal/apply"

// Scope is the level of a native file in a harness's hierarchy.
type Scope string

// Scopes, lowest to highest in the usual precedence (each harness's own order
// is its Rank).
const (
	// SystemScope is a machine-wide default below the user's own files
	// (Codex's /etc/codex/config.toml, the lowest layer).
	SystemScope Scope = "system"
	User        Scope = "user"    // the user's home: every project on this machine
	Project     Scope = "project" // inside the project, usually committed
	Local       Scope = "local"   // personal for one project, usually untracked
	Managed     Scope = "managed" // machine or organization policy
)

// Base says where a Spec's Path is resolved and how often it applies.
type Base int

// Bases.
const (
	// Home is a fixed path under the home directory.
	Home Base = iota
	// VSCodeUser is a fixed path under VS Code's user directory
	// (~/Library/Application Support/Code/User on macOS,
	// %APPDATA%\Code\User on Windows, ~/.config/Code/User elsewhere).
	VSCodeUser
	// System is a fixed path under the harness's managed/system directory
	// (Env.SystemDirs[SystemKey]); without one the spec is skipped.
	System
	// Root is the project root: the nearest directory at or above the
	// working directory that holds a .git entry, else the working directory.
	Root
	// MainRoot is where Claude Code reads .claude/settings.local.json: the
	// repository root, or in a git worktree the main checkout's root (found
	// through the worktree's .git file and the commondir file of its git
	// directory; the project root when that fails). With no git root, on
	// Windows, or when the repository root is the home directory, Claude reads
	// the working directory instead, so the spec yields no layer there (the
	// Cwd spec covers it). Claude also skips a root not owned by the user;
	// that ownership check is not implemented.
	MainRoot
	// Cwd is the working directory itself.
	Cwd
	// Walk is every directory from the project root down to the working
	// directory; a directory closer to the working directory ranks higher
	// (Rank + 10 per level below the root).
	Walk
)

// Spec is one file a harness reads.
type Spec struct {
	Harness   string
	Scope     Scope
	Base      Base
	Path      string // slash-separated, relative to the base
	SystemKey string // System only: the key of Env.SystemDirs
	Format    apply.Format
	// Rank orders the layers of one harness: a higher rank wins a conflict.
	// Settings and servers are ranked separately, so one number serves both.
	Rank int
	// Settings marks a file whose top-level keys are settings.
	Settings bool
	// Servers are the key paths of the file's MCP server tables. A "{dir}"
	// element stands for the project directory key (Claude Code's local scope
	// in ~/.claude.json, keyed by the absolute project path); such a spec
	// yields one layer for the working directory and, when different, one for
	// the project root.
	Servers [][]string
	// Exclusive marks a file that, when found, makes the harness load no
	// server from any other layer (Claude Code's managed-mcp.json).
	Exclusive bool
	// IgnoreKeys are top-level keys the harness ignores in this file.
	IgnoreKeys []string
	// Note is shown with the layer: a condition the harness applies (trust,
	// an experimental flag) or an unverified precedence.
	Note string
}

//nolint:gochecknoglobals // immutable tables
var (
	mcpServers = [][]string{{"mcpServers"}}
	codexMCP   = [][]string{{"mcp_servers"}}
	// opencode 2 nests servers under mcp.servers; the legacy layout put them
	// straight under mcp, which the reader also accepts.
	opencodeMCP = [][]string{{"mcp", "servers"}, {"mcp"}}
	vscodeMCP   = [][]string{{"servers"}}
	claudeLocal = [][]string{{"projects", "{dir}", "mcpServers"}}
	// codexProjectIgnored are the keys Codex ignores in a project
	// .codex/config.toml, as documented at
	// https://developers.openai.com/codex/config-advanced ("Project config
	// files"): they redirect credentials, change provider auth, select
	// profiles or run machine-local notification and telemetry commands.
	codexProjectIgnored = []string{
		"openai_base_url", "chatgpt_base_url", "apps_mcp_product_sku",
		"model_provider", "model_providers", "notify", "profile", "profiles",
		"experimental_realtime_ws_base_url", "otel",
	}
)

// Notes shown with layers whose effect depends on the harness.
const (
	noteClaudeProjectMCP = "servers need approval in an interactive session"
	noteCodexTrust       = "loaded only for a trusted project"
	notePiTrust          = "loaded only after project trust"
	noteCopilotTrust     = "loaded after folder trust"
	noteVSCodeTrust      = "needs workspace trust; precedence over the user file is not documented"
	noteVSCodeRootMCP    = "read with workspace trust; precedence over .vscode/mcp.json is not documented"
	noteAntigravity      = "precedence over the user file is not documented"
	noteOMPForeign       = "read by omp from another harness's file; first definition wins"
	noteOpenCodeWalk     = "opencode 2 also reads files above the project root"
)

// specs is the hierarchy of every harness, verified against each vendor's
// documentation (sources in docs/parity.md, "Local overrides"). User paths
// match the files agents writes (internal/harness), so a home override such as
// CODEX_HOME is not followed, as apply does not follow it.
//
//nolint:gochecknoglobals,goconst // immutable table; harness and path names repeat by design
var specs = []Spec{
	// Claude Code: user < project < local < managed; MCP by name: user <
	// project < local, a whole entry wins, fields are not merged.
	{Harness: "claude", Scope: User, Base: Home, Path: ".claude/settings.json", Format: apply.JSON, Rank: 10, Settings: true},
	{Harness: "claude", Scope: User, Base: Home, Path: ".claude.json", Format: apply.JSON, Rank: 10, Servers: mcpServers},
	{Harness: "claude", Scope: Project, Base: Cwd, Path: ".claude/settings.json", Format: apply.JSON, Rank: 20, Settings: true},
	{Harness: "claude", Scope: Project, Base: Cwd, Path: ".mcp.json", Format: apply.JSON, Rank: 20, Servers: mcpServers, Note: noteClaudeProjectMCP},
	// The repository-root file is listed first so that, when it is the
	// working directory too, the one layer keeps the higher rank. The legacy
	// working-directory file is read alongside; the root file wins a key.
	{Harness: "claude", Scope: Local, Base: MainRoot, Path: ".claude/settings.local.json", Format: apply.JSON, Rank: 30, Settings: true},
	{Harness: "claude", Scope: Local, Base: Cwd, Path: ".claude/settings.local.json", Format: apply.JSON, Rank: 29, Settings: true},
	{Harness: "claude", Scope: Local, Base: Home, Path: ".claude.json", Format: apply.JSON, Rank: 30, Servers: claudeLocal},
	{Harness: "claude", Scope: Managed, Base: System, SystemKey: "claude", Path: "managed-settings.json", Format: apply.JSON, Rank: 90, Settings: true},
	{Harness: "claude", Scope: Managed, Base: System, SystemKey: "claude", Path: "managed-mcp.json", Format: apply.JSON, Rank: 90, Servers: mcpServers, Exclusive: true},

	// Codex: system (lowest) < user < project (every .codex/config.toml from the root
	// down to the working directory, closest wins; trusted projects only).
	{Harness: "codex", Scope: SystemScope, Base: System, SystemKey: "codex", Path: "config.toml", Format: apply.TOML, Rank: 5, Settings: true, Servers: codexMCP},
	{Harness: "codex", Scope: User, Base: Home, Path: ".codex/config.toml", Format: apply.TOML, Rank: 10, Settings: true, Servers: codexMCP},
	{Harness: "codex", Scope: Project, Base: Walk, Path: ".codex/config.toml", Format: apply.TOML, Rank: 20, Settings: true, Servers: codexMCP, Note: noteCodexTrust, IgnoreKeys: codexProjectIgnored},

	// opencode: global < project files (walk, nearest wins) < .opencode
	// files < system; a server entry is replaced whole.
	{Harness: "opencode", Scope: User, Base: Home, Path: ".config/opencode/opencode.json", Format: apply.JSONC, Rank: 10, Settings: true, Servers: opencodeMCP},
	{Harness: "opencode", Scope: User, Base: Home, Path: ".config/opencode/opencode.jsonc", Format: apply.JSONC, Rank: 11, Settings: true, Servers: opencodeMCP},
	{Harness: "opencode", Scope: Project, Base: Walk, Path: "opencode.json", Format: apply.JSONC, Rank: 20, Settings: true, Servers: opencodeMCP, Note: noteOpenCodeWalk},
	{Harness: "opencode", Scope: Project, Base: Walk, Path: "opencode.jsonc", Format: apply.JSONC, Rank: 21, Settings: true, Servers: opencodeMCP, Note: noteOpenCodeWalk},
	{Harness: "opencode", Scope: Project, Base: Walk, Path: ".opencode/opencode.json", Format: apply.JSONC, Rank: 500, Settings: true, Servers: opencodeMCP},
	{Harness: "opencode", Scope: Project, Base: Walk, Path: ".opencode/opencode.jsonc", Format: apply.JSONC, Rank: 501, Settings: true, Servers: opencodeMCP},
	{Harness: "opencode", Scope: Managed, Base: System, SystemKey: "opencode", Path: "opencode.json", Format: apply.JSONC, Rank: 900, Settings: true, Servers: opencodeMCP},
	{Harness: "opencode", Scope: Managed, Base: System, SystemKey: "opencode", Path: "opencode.jsonc", Format: apply.JSONC, Rank: 901, Settings: true, Servers: opencodeMCP},

	// Copilot CLI: user < repo < local settings; MCP user < project files
	// from the root down to the working directory (closer wins; in one
	// directory .mcp.json beats .github/mcp.json).
	{Harness: "copilot", Scope: User, Base: Home, Path: ".copilot/settings.json", Format: apply.JSON, Rank: 10, Settings: true},
	{Harness: "copilot", Scope: User, Base: Home, Path: ".copilot/mcp-config.json", Format: apply.JSON, Rank: 10, Servers: mcpServers},
	{Harness: "copilot", Scope: Project, Base: Root, Path: ".github/copilot/settings.json", Format: apply.JSON, Rank: 20, Settings: true},
	{Harness: "copilot", Scope: Local, Base: Root, Path: ".github/copilot/settings.local.json", Format: apply.JSON, Rank: 30, Settings: true},
	{Harness: "copilot", Scope: Project, Base: Walk, Path: ".github/mcp.json", Format: apply.JSON, Rank: 20, Servers: mcpServers, Note: noteCopilotTrust},
	{Harness: "copilot", Scope: Project, Base: Walk, Path: ".mcp.json", Format: apply.JSON, Rank: 21, Servers: mcpServers, Note: noteCopilotTrust},

	// VS Code: user < workspace settings. MCP precedence between the user
	// and workspace files is not documented; workspace is ranked higher.
	{Harness: "vscode", Scope: User, Base: VSCodeUser, Path: "settings.json", Format: apply.JSONC, Rank: 10, Settings: true},
	{Harness: "vscode", Scope: User, Base: VSCodeUser, Path: "mcp.json", Format: apply.JSONC, Rank: 10, Servers: vscodeMCP},
	{Harness: "vscode", Scope: User, Base: Home, Path: ".copilot/mcp-config.json", Format: apply.JSON, Rank: 11, Servers: mcpServers},
	{Harness: "vscode", Scope: Project, Base: Root, Path: ".vscode/settings.json", Format: apply.JSONC, Rank: 20, Settings: true},
	{Harness: "vscode", Scope: Project, Base: Root, Path: ".mcp.json", Format: apply.JSON, Rank: 20, Servers: mcpServers, Note: noteVSCodeRootMCP},
	{Harness: "vscode", Scope: Project, Base: Root, Path: ".vscode/mcp.json", Format: apply.JSONC, Rank: 21, Servers: vscodeMCP, Note: noteVSCodeTrust},

	// pi: user < project (working directory only, after trust); deep merge,
	// a project server replaces the user one of the same name.
	{Harness: "pi", Scope: User, Base: Home, Path: ".pi/agent/settings.json", Format: apply.JSON, Rank: 10, Settings: true},
	{Harness: "pi", Scope: User, Base: Home, Path: ".pi/agent/mcp.json", Format: apply.JSON, Rank: 10, Servers: mcpServers},
	{Harness: "pi", Scope: Project, Base: Cwd, Path: ".pi/settings.json", Format: apply.JSON, Rank: 20, Settings: true, Note: notePiTrust},
	{Harness: "pi", Scope: Project, Base: Cwd, Path: ".pi/mcp.json", Format: apply.JSON, Rank: 20, Servers: mcpServers, Note: notePiTrust},

	// oh-my-pi: user < project settings (config.yml over settings.json). MCP
	// sources are tried in a fixed order and the first definition of a name
	// wins: project native, user native, then other harnesses' project files.
	{Harness: "omp", Scope: User, Base: Home, Path: ".omp/agent/config.yml", Format: apply.YAML, Rank: 10, Settings: true},
	{Harness: "omp", Scope: Project, Base: Cwd, Path: ".omp/settings.json", Format: apply.JSON, Rank: 20, Settings: true},
	{Harness: "omp", Scope: Project, Base: Cwd, Path: ".omp/config.yml", Format: apply.YAML, Rank: 21, Settings: true},
	{Harness: "omp", Scope: Project, Base: Cwd, Path: ".omp/mcp.json", Format: apply.JSON, Rank: 100, Servers: mcpServers},
	{Harness: "omp", Scope: Project, Base: Cwd, Path: ".omp/.mcp.json", Format: apply.JSON, Rank: 99, Servers: mcpServers},
	{Harness: "omp", Scope: User, Base: Home, Path: ".omp/agent/mcp.json", Format: apply.JSON, Rank: 90, Servers: mcpServers},
	{Harness: "omp", Scope: User, Base: Home, Path: ".omp/agent/.mcp.json", Format: apply.JSON, Rank: 89, Servers: mcpServers},
	{Harness: "omp", Scope: Project, Base: Cwd, Path: ".claude/.mcp.json", Format: apply.JSON, Rank: 70, Servers: mcpServers, Note: noteOMPForeign},
	{Harness: "omp", Scope: Project, Base: Cwd, Path: ".claude/mcp.json", Format: apply.JSON, Rank: 69, Servers: mcpServers, Note: noteOMPForeign},
	{Harness: "omp", Scope: Project, Base: Cwd, Path: ".codex/config.toml", Format: apply.TOML, Rank: 50, Servers: codexMCP, Note: noteOMPForeign},
	{Harness: "omp", Scope: Project, Base: Root, Path: "opencode.json", Format: apply.JSONC, Rank: 40, Servers: opencodeMCP, Note: noteOMPForeign},
	{Harness: "omp", Scope: Project, Base: Root, Path: "opencode.jsonc", Format: apply.JSONC, Rank: 39, Servers: opencodeMCP, Note: noteOMPForeign},
	{Harness: "omp", Scope: Project, Base: Cwd, Path: ".mcp.json", Format: apply.JSON, Rank: 30, Servers: mcpServers, Note: noteOMPForeign},
	{Harness: "omp", Scope: Project, Base: Cwd, Path: "mcp.json", Format: apply.JSON, Rank: 29, Servers: mcpServers, Note: noteOMPForeign},

	// Antigravity: user settings; MCP user < workspace (not documented).
	{Harness: "antigravity", Scope: User, Base: Home, Path: ".gemini/antigravity-cli/settings.json", Format: apply.JSON, Rank: 10, Settings: true},
	{Harness: "antigravity", Scope: User, Base: Home, Path: ".gemini/config/mcp_config.json", Format: apply.JSON, Rank: 10, Servers: mcpServers},
	{Harness: "antigravity", Scope: Project, Base: Root, Path: ".agents/mcp_config.json", Format: apply.JSON, Rank: 20, Servers: mcpServers, Note: noteAntigravity},
}

// Specs returns a copy of every harness's hierarchy, in table order.
func Specs() []Spec {
	out := make([]Spec, len(specs))
	copy(out, specs)
	return out
}
