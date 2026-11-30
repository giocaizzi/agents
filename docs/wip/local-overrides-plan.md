# Plan: working-directory view of native harness files (local overrides)

Status: implemented in one PR. Kept as the record of the decisions; the reference moves to [cli.md](../cli.md), [design.md](../design.md) and [parity.md](../parity.md).

## Goal

`agents mcp list`, `agents mcp show` and `agents harness show` show, without a flag, what each selected harness actually reads from the current directory: every native file at managed, user, project and local level, its precedence, and for each MCP server and top-level setting which file wins, which are shadowed, and whether agents wrote it. The user can then see and control every local override.

## Constraint: "project config is not read"

The rule ([design.md](../design.md#project-config-is-not-read)) exists because `agents apply` writes into the home directory, so a cloned repository must not be able to steer what apply writes (permissions, commands, MCP servers). The proposal is consistent with it:

- The files are **native harness files**, never an `agents.toml`; nothing from them enters `config.Resolved`, the renderers or the apply engine.
- They are only **read for display**. No command writes them, and apply's targets are unchanged.
- The harness itself already reads these files from the same directory; showing them adds no trust the harness does not already grant. Showing them is what lets the user notice an override a repository brings.

Carve-out, documented in design.md as a new subsection "Native files are displayed, never read as config", and enforced in `internal/arch`:

1. `internal/layers` is imported only by `internal/cli` (no inner package: `config`, `harness`, `apply`, `instructions`, `mcpsync`, `harnesscli`, `feature`).
2. No non-test file of `internal/layers` calls a write API (`os.WriteFile`, `os.Create`, `os.OpenFile`, `os.Remove*`, `os.Rename`, `os.Mkdir*`, `os.Symlink`, `os.Chmod`).

The rule text stays; the carve-out says why reading native files for display is not a project config.

## Hierarchy per harness

Verified on 2026-11-30 against the vendors' docs (and source where the docs are silent). The table is `internal/layers/spec.go`; parity.md gets the reader-facing copy with sources.

| Harness | Low → high precedence | Discovery | Merge |
|---|---|---|---|
| Claude Code | user `~/.claude/settings.json`; project `.claude/settings.json`; local `.claude/settings.local.json` (git root since 2.1.211, legacy copy at the working directory); managed `managed-settings.json`. MCP: user `~/.claude.json` `mcpServers` < project `.mcp.json` < local `~/.claude.json` `projects["<dir>"].mcpServers` < managed `managed-mcp.json` | project files at the working directory (no walk) | settings per key, lists merged; an MCP entry wins whole |
| Codex | system `/etc/codex/config.toml` < user `~/.codex/config.toml` < every `.codex/config.toml` from the project root down to the working directory | walk root → cwd; root is the nearest `.git`; trusted projects only | closest wins per key |
| opencode | global `~/.config/opencode/opencode.json(c)` < project `opencode.json(c)` (walk, nearest wins) < `.opencode/opencode.json(c)` < system | walk root → cwd (opencode 2 also reads above the root) | deep merge; a server replaced whole |
| Copilot CLI | user `~/.copilot/settings.json` < repo `.github/copilot/settings.json` < local `.github/copilot/settings.local.json`. MCP: user `~/.copilot/mcp-config.json` < `.github/mcp.json` < `.mcp.json` in each directory root → cwd | walk for MCP, root for settings; folder trust | closer wins |
| VS Code | user `settings.json` < workspace `.vscode/settings.json`. MCP: user `mcp.json`, `~/.copilot/mcp-config.json` < root `.mcp.json` (experimental flag) < `.vscode/mcp.json` | root; workspace trust | settings per key; MCP precedence undocumented (workspace ranked higher, noted) |
| pi | `~/.pi/agent/settings.json` < `.pi/settings.json`; MCP `~/.pi/agent/mcp.json` < `.pi/mcp.json` | working directory only; project trust | deep merge; server by name |
| oh-my-pi | `~/.omp/agent/config.yml` < `.omp/settings.json` < `.omp/config.yml`. MCP first definition wins: `.omp/mcp.json`, `.omp/.mcp.json`, `~/.omp/agent/mcp.json`, `.mcp.json` there, then other harnesses' project files (`.claude/.mcp.json`, `.codex/config.toml`, `opencode.json`, root `.mcp.json`, `mcp.json`) | working directory (opencode at root) | deep merge; first definition wins |
| Antigravity | `~/.gemini/antigravity-cli/settings.json`; MCP `~/.gemini/config/mcp_config.json` < `.agents/mcp_config.json` | root | undocumented (workspace ranked higher, noted) |

User paths mirror what `agents apply` writes (home-based; `CODEX_HOME`, `COPILOT_HOME`, `CLAUDE_CONFIG_DIR` are not followed, as apply does not follow them). Not covered: command-line flags, environment variables, MDM/registry policy, remote/cloud-managed config, plugin- or extension-provided servers; the screens say "files only".

## Discovery

- Working directory: `Deps.Getwd` (production: `os.Getwd`), or `-dir <path>` on the three commands. Tests leave `Getwd` nil, so existing screens are unchanged without `-dir`.
- Project root: the nearest ancestor (inclusive) holding a `.git` entry; none means the working directory alone (Codex's rule). A walk never goes above the root, so no walk reaches the home directory unless the repository is there.
- A project or local path equal to a user layer's path (working at the home directory) is listed once, as the user layer.
- Each candidate is `Lstat`ed: a symlink is reported `symlink` and not read (as apply refuses it), a non-regular file `not a file`, over 4 MiB `too large`; parse errors are `invalid` with the cause. Reading never follows a link and never writes.
- Managed/system directories come from `layers.DefaultSystemDirs` (production only; tests pass none).

## Effective view and provenance

- **Servers:** per harness and name, the highest-ranked found layer wins, the others are shadowed (no harness merges fields across layers).
- **Settings:** per harness and top-level key, the highest-ranked layer wins; lower layers that set it are listed ("also set in"), since a harness may merge objects and lists. Values are not printed (a settings value can hold a secret outside the structural positions); keys and their provenance are.
- **Owner:** `agents` when the apply manifest (`<state>/apply.json`) or the sync manifest of the layer's directory (`<state>/mcp-sync/<hash>.json`) records a key of that entry; otherwise `user`. `apply.ManagedKeys` exposes the manifest read-only.
- **Status:** `effective` or `shadowed` (by the winning layer's scope and path).
- **Drift:** an `agents` entry may still differ from the config; `agents check -live` and `apply -n` remain the drift tools. A `user` entry is never touched by apply, and shadowing a managed entry with a local one is the user's override, shown, not reported as an error.

## Redaction

Env and header values and OAuth client ids never print (keys with `«redacted»`). Servers read from harness files are untrusted, so URLs and args print by allowlist (history: pattern redaction was replaced by the allowlist after review rounds 1-3):

- URL: only `scheme://host[:port]`, scheme in `http`, `https`, `ws`, `wss`, no token-like host label; anything else is `«redacted url»`.
- Args: double-dash flag names, a single-dash flag only when exactly one letter or listed, lowercase package and path words, plain numbers, and the values of `--port`, `-p`, `--timeout` (digits), `--host` (hostname or IP), `--transport`, `--log-level`, `--loglevel`, `--mode` (fixed sets). Everything else, and the arg after an unknown flag, is `«redacted»`. Token-like words (long letter and digit mixes, digit or hex runs) and known secrets are hidden.
- Command and transport type: the same word rule and a fixed set of types.
- Limit: a literal short secret given as a plain lowercase positional word cannot be detected; keep secrets in env or headers.

Settings values are never printed. `-json` carries the same redacted view.

## Commands

| Command | Working-directory view |
|---|---|
| `mcp list` | New section `Working directory <dir>`: one row per harness and server, `HARNESS NAME SCOPE STATUS OWNER COMMAND OR URL PATH`. `-json` adds `"workdir": {"dir", "root"}` and `"native": [...]` |
| `mcp show` (no name) | New section `Native MCP files`: each layer file with harness, scope, status, server count. `-json` adds `"native_files"` |
| `mcp show <name>` | New section `Native layers`: every layer defining the name, effective first. A name only in native files is shown from them (no longer "unknown"). `-json` adds `"native"` |
| `harness show <name>` | New sections `Layers` (scope, status, keys, agents keys, servers, path, note) and `Settings` (key, winning scope, owner, also set in). `-json` adds `"layers"` and `"settings"` |
| `harness show` (no name) | New section `Layers` across the selected harnesses; each `-json` harness object gains `"layers"` |
| `config show`, `models show`, `plugins show`, `harness status`/`list`, `prompt *`, `usage *` | Global only. `config show` is agents' own config (the rule). Session-model and plugin overrides in project files are visible as keys under `harness show <name>` |

`-dir <path>` is the one new flag (on `mcp list`, `mcp show`, `harness show`); there is no `-global`: the existing sections are unchanged and the new one is additive.

## Package and file split

- `internal/apply/inspect.go`: `Parse`, `Format.String`, `ManagedKeys` (read-only exports).
- `internal/layers/`: `spec.go` (the table), `layers.go` (types, API), discovery, reading and normalization, effective resolution, tests (hermetic temp trees, symlink and FIFO refusal, walk stop, dedupe, every shape, opencode legacy layout, Claude local scope, ranks).
- `internal/cli/`: `Deps.Getwd`/`SystemDirs`, `workdir.go` (resolve `-dir`, build `layers.Env` with manifests), `mcp_layers.go`, `harness_layers.go`, golden tests.
- `internal/arch`: the two carve-out tests.

## Tests

Unit tests in `internal/layers`; golden screens and `-json` for each new section; a no-secret assertion over every new output; arch tests; the existing goldens unchanged (Getwd nil).

## Docs

cli.md (commands, `-dir`, JSON fields, a runbook "Inspect local overrides"), design.md (carve-out), parity.md ("Local overrides" table with sources), AGENTS.md (package map), README only if it lists commands.

## Phasing

One PR: the feature is one deliverable and the parts are not useful alone. Follow-ups, not in this PR: a `-json` schema version bump is not needed (fields only added).

## Risks

- Vendor rules move (Claude's root rule changed in 2.1.211; opencode has two doc generations). Mitigation: one table, notes on unverified rows, sources in parity.md.
- Large or hostile files in a cloned repository: size cap, no symlinks, parse only, never executed or expanded.
- Secrets in settings files: values never printed.
- Slower `mcp list`: a few `Lstat`s and small reads.

## Decisions (taken as recommended; the run is unattended)

1. Scope of commands: `mcp list`, `mcp show`, `harness show`; others global only.
2. No `-global` flag; additive section, plus `-dir` to inspect another directory.
3. Walk stops at the git root; without one, the working directory only.
4. Settings shown as keys with provenance, never values.
5. Managed/system files shown (read-only); flags, env, MDM, remote config not.
6. Undocumented precedence (VS Code, Antigravity MCP) ranked workspace over user, with a note.
7. One PR.

## Review round 1

Corrections from the first review of the draft PR:

- An invalid layer's cause is a fixed message ("does not parse as YAML", plus the line when the parser names one); parser text, which can quote a value, is never shown.
- Claude Code `managed-mcp.json` is exclusive: other servers of the harness are shown as ignored and never win a name.
- Claude Code local settings follow the documented placement (main checkout root in a worktree, working directory on Windows, at a home-directory root and without git); the legacy working-directory file is read alongside.
- The VS Code root `.mcp.json` note no longer claims `chat.mcp.workspaceRootConfig.enabled` gates reading.
- Codex `/etc/codex/config.toml` has scope `system` (lowest); keys Codex ignores in a project config are shown as ignored.
- Files are opened without following symlinks or blocking, checked through the descriptor and read with a size cap, closing the gap between the check and the read.
