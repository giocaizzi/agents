# Harness parity matrix

What `agents apply` writes for each config key on each harness. Derived from `internal/harness`, not from other docs. Keys are described in [config.md](config.md); [features.md](features.md) is the generated per-key support matrix with evidence, and this page adds the translation details.

## Reading the matrix

| Cell | Meaning |
|---|---|
| a native key or file | `agents apply` writes it (merged into the live file; only managed keys are touched) |
| check-only | compared by `apply` and `check -live`, never written |
| **—** | not written. `n/a:` means the harness has no such feature; `GAP:` means the harness supports it and `agents` does not cover it; `unverified:` means the evidence is missing |

Every harness also gets `harness.<name>.settings`, merged as-is into its native settings file, and the composed instruction layers.

## What each harness receives

| Harness | Files |
|---|---|
| Claude Code | `~/.claude/settings.json`, `~/.claude.json` (MCP servers), `~/.claude/CLAUDE.md`; with language servers, a local plugin under `<data>/claude-plugins` (marketplace `agents`, plugin `lsp@agents`) |
| Copilot CLI | `~/.copilot/settings.json`, `lsp-config.json`, `mcp-config.json`, `copilot-instructions.md` |
| VS Code | `settings.json` in the user directory (check-only); VS Code's agent chat reads `~/.copilot`, so it gets the Copilot files too. When `copilot` is also selected, `copilot` owns them |
| Codex | `~/.codex/config.toml`, `~/.codex/rules/agents.rules`, `~/.codex/AGENTS.md` |
| opencode | `~/.config/opencode/opencode.jsonc`, `~/.config/opencode/AGENTS.md` |
| pi | `~/.pi/agent/settings.json`, `mcp.json`, `AGENTS.md` |
| oh-my-pi (`omp`) | `~/.omp/agent/config.yml`, `lsp.json`, `mcp.json`, `AGENTS.md` |
| Antigravity | `~/.gemini/antigravity-cli/settings.json`, `~/.gemini/config/mcp_config.json`, `~/.gemini/config/AGENTS.md` |

JSON, JSONC, TOML and YAML targets keep the live key order and comments and append new keys; an unchanged target is not rewritten; a symlinked target is refused. Keys an earlier tool wrote and `agents` no longer writes (the old local Claude marketplace entry, opencode `mcp.<name>` servers) are removed once, on the first apply of the file; see [cli.md](cli.md#apply).

## Dimensions

| Config | Claude Code | Copilot CLI | VS Code | Codex | opencode | pi | oh-my-pi (`omp`) | Antigravity |
|---|---|---|---|---|---|---|---|---|
| `permissions` | `permissions` allow, deny and ask rules in Claude syntax; `defaultMode` from `harness.claude.default_mode` (default `auto`); `PowerShell(...)` deny rules on Windows | `allowedUrls` (union with the live list) | `chat.tools.terminal.autoApprove`, `chat.tools.urls.autoApprove` (check-only) | `rules/agents.rules`: `prefix_rule` for allow and deny patterns that are literal prefixes; others are skipped with a warning. Codex matches prefixes only, so a deny or ask with a wildcard before its last word (`git push * HEAD:main`) cannot be written; an allow prefix is then skipped too, with a warning naming both, when it could cover a command that pattern matches. A `*` spans words, so the allow overlaps when it agrees with the pattern's literal words before its first `*` word over their common length: `git`, `gh` and `git push --force-with-lease origin` overlap `git push * HEAD:main` and `gh pr merge * --admin*` (the lease allow matches `git push --force-with-lease origin HEAD:main`), `make` and `gh pr view` do not) | `permissions` (allow and ask rules, including `shell` from `allow_commands`, `webfetch` from `allowed_urls`, MCP tool patterns from `allowed_mcp` and `external_directory` from `allow_non_workspace_access`) and `policies` (deny) arrays, merged with the live ones | — (GAP: pi has no permission file) | `bash.patterns` (ordered `deny`, `prompt`, `allow` rules in `config.yml`) | `permissions` allow, ask and deny in Antigravity syntax; patterns with an inner `*` are skipped |
| `autonomy` | `askUserQuestionTimeout` from `ask_timeout`; `permissions.defaultMode` from `execution_mode` (unless `harness.claude.default_mode`), `sandbox.enabled` (plus `sandbox.autoAllowBashIfSandboxed = false` unless `execution_mode` is `auto` or `full`) from `sandbox_mode` | `defaultPermissionMode` from `execution_mode`, `sandbox.enabled` from `sandbox_mode` | `chat.permissions.default` from `execution_mode`, `chat.agent.sandbox.enabled` from `sandbox_mode` (check-only), plus the Copilot CLI keys in `~/.copilot` | `approval_policy` and `sandbox_mode` (from the shared modes unless `harness.codex.*` is set) | `experimental.subagent_depth`, `permissions` `external_directory` | — | `tools.approvalMode` (`always-ask`, `write`, `yolo`) from `execution_mode`, `task.maxRecursionDepth` from `subagent_depth`, `ask.timeout` in seconds from `ask_timeout` | `agentMode`, `toolPermission` (`always-proceed` for `full` when `agent_mode` is unset) and `enableTerminalSandbox` (from the shared modes unless set), `allowNonWorkspaceAccess` |
| `models.default` (session) | `model`, `effortLevel` | `model` | n/a: no session setting | `model`, `model_reasoning_effort` | `model` | `defaultModel`, `defaultThinkingLevel` | `modelRoles.default` (plus `modelRoles.<role>` from `harness.omp.model_roles`), `defaultThinkingLevel`, `hideThinkingBlock` | n/a: no session setting |
| `ui` | `theme`, `tui`, `viewMode`, `outputStyle`, `showTurnDuration`, `terminalProgressBarEnabled`, `timeFormat` | — | `workbench.colorTheme` (check-only) | — | — | — | `theme.dark` | — |
| `context` | `autoCompactWindow`, `promptCacheTtl`, `subagentPromptCacheTtl` | — | — | — | `compaction.auto` | — | `compaction.enabled`, `compaction.thresholdTokens` | — |
| `notifications` | `preferredNotifChannel` | `beep` | — | `tui.notifications` with `bel` | — | — | — | — |
| `voice` | `voice` object ([voice.md](voice.md)) | `voice.enabled` | `dictation.enabled`, `agents.voice.language` (check-only) | n/a | n/a | n/a | `stt.enabled`, `stt.language` ([voice.md](voice.md)) | — (no documented key) |
| `telemetry` | `env` OpenTelemetry keys; removed when off | — | — | `otel` exporters (OTLP over HTTP) | — | — | `telemetry.otlpExportEnabled` | — |
| `lsp` | local `lsp@agents` plugin | `lsp-config.json` | — | — | `lsp` | — | `lsp.enabled`, `lsp.formatOnWrite` in `config.yml`, servers in `lsp.json` | — |
| `mcp.servers` | `~/.claude.json` `mcpServers` | `mcp-config.json` | via the Copilot files | `mcp_servers` | `mcp.servers` | `mcp.json` | `mcp.json` | `mcp_config.json` |
| `plugins` | `enabledPlugins`, `extraKnownMarketplaces` | `enabledPlugins`, `extraKnownMarketplaces` | via the Copilot files | — (plugins are installed by `agents plugins`) | — (installer from the registry checkout) | `packages` (registry checkout plus `harness.pi.packages`) | — (marketplace and plugins managed by `agents plugins`; extra `harness.omp.extensions` in `config.yml`) | — |

A harness's own keys (`harness.<name>.*`) are written where the harness has a matching setting; see the typed keys in [config.md](config.md#harnessname).

### OMP question timeouts

OMP's native `ask.timeout` is a number of seconds, including fractions; zero disables it. `autonomy.ask_timeout` is converted from a duration string, unless an explicit native settings override wins ([configuration](config.md#autonomy)).

On timeout, OMP submits the ask form's current or preselected answers. A required field that is still invalid or unanswered remains unanswered; OMP reports a timed-out unanswered result rather than inventing an answer. Plan mode disables the question timeout. The same setting also bounds `cfg://` configuration approval prompts, but an unanswered approval times out to **deny**, never to approval.

Sources: pinned OMP v19.2.1 [setting and conversion](https://github.com/can1357/oh-my-pi/blob/v19.2.1/packages/coding-agent/src/modes/settings.ts#L1471-L1500) and [ask behavior](https://github.com/can1357/oh-my-pi/blob/v19.2.1/packages/coding-agent/src/tools/ask.ts#L536-L627).

### MCP OAuth clients

| Harness | Written for `oauth.*` |
|---|---|
| Claude Code | `oauth.clientId`, `oauth.callbackPort` (the secret stays in the keychain) |
| Copilot CLI | `oauthClientId`, `oauthPublicClient`, `auth.redirectPort`. unverified: `auth.redirectPort` is not among the documented remote-server fields of the Copilot CLI reference |
| Codex | `oauth.client_id`, `oauth.callback_port` |
| pi | `oauth.clientId`, `oauth.callbackPort` |
| oh-my-pi (`omp`) | `oauth.clientId`, `oauth.callbackPort` |
| Antigravity | `oauth.clientId`; no port setting, a configured port is left out with a warning |
| opencode | `oauth.client_id`, `oauth.callback_port` |

The redirect host each harness sends is in [cli.md](cli.md#oauth-redirect-hosts).

OMP user-level remote MCP entries always include a transport type: a URL without
an explicit type renders as `http`, while an explicit `sse` is preserved.
OMP's OAuth reauthorization requires the explicit remote transport; a URL alone
can be treated as `stdio`.

### Workspaces

`agents mcp sync` (and `agents apply`, for configured workspaces) writes MCP files under a workspace root: `.mcp.json` for Claude Code, Copilot CLI and VS Code (shared, with both OAuth styles), `.codex/config.toml`, `.pi/mcp.json`, `.omp/mcp.json`, `opencode.json` (opencode 2 layout: `mcp.servers.<name>`, OAuth as `oauth.client_id` and `oauth.callback_port`) and `.agents/mcp_config.json`. In Codex's user config each workspace path is also marked `trust_level = "trusted"`.

## Local overrides

The native files each harness reads, as `mcp list`, `mcp show` and `harness show` display them from the working directory ([cli.md](cli.md#working-directory-views), [design.md](design.md#native-files-are-displayed-never-read-as-config)). The table is `internal/layers/spec.go`. User paths follow what `apply` writes; home overrides such as `CODEX_HOME` are not followed. Flags, environment variables, managed policy and remote config are not covered. Checked 2026-11-30.

| Harness | Files, low to high precedence | Discovery | Merge | Sources |
|---|---|---|---|---|
| Claude Code | Settings: user `~/.claude/settings.json`, project `.claude/settings.json`, local `.claude/settings.local.json` (placement below), managed `managed-settings.json`. MCP: user `~/.claude.json`, project `.mcp.json`, local `~/.claude.json` `projects["<dir>"].mcpServers`, managed `managed-mcp.json` (exclusive: when present, no other server loads) | Project files at the working directory, no walk | Settings per key, lists merged; an MCP entry wins whole | [settings](https://code.claude.com/docs/en/settings), [mcp](https://code.claude.com/docs/en/mcp) |
| Codex | System `/etc/codex/config.toml` (lowest, scope `system`), user `~/.codex/config.toml`, every `.codex/config.toml` from the project root down to the working directory | Walk root to working directory; trusted projects only | Closest wins per key; some keys are ignored in a project file (below) | [config](https://learn.chatgpt.com/docs/config-file/config-advanced), [mcp](https://learn.chatgpt.com/docs/extend/mcp) |
| opencode | Global `~/.config/opencode/opencode.json(c)`, project `opencode.json(c)` (nearest wins), `.opencode/opencode.json(c)`, system | Walk root to working directory (opencode 2 also reads above the root) | Deep merge; a server is replaced whole | [config](https://opencode.ai/docs/config/), [mcp](https://opencode.ai/docs/mcp-servers/) |
| Copilot CLI | Settings: user `~/.copilot/settings.json`, repo `.github/copilot/settings.json`, local `.github/copilot/settings.local.json`. MCP: user `~/.copilot/mcp-config.json`, `.github/mcp.json`, `.mcp.json` in each directory from the root down | Walk for MCP, root for settings; folder trust | Closer wins | [config dir](https://docs.github.com/en/copilot/reference/copilot-cli-reference/cli-config-dir-reference), [mcp](https://docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/add-mcp-servers) |
| VS Code | Settings: user `settings.json`, workspace `.vscode/settings.json`. MCP: user `mcp.json` and `~/.copilot/mcp-config.json`, root `.mcp.json` (read with workspace trust; precedence over `.vscode/mcp.json` not documented), `.vscode/mcp.json` | Project root; workspace trust | Settings per key. MCP user vs workspace: not documented: workspace ranked higher | [settings](https://code.visualstudio.com/docs/configure/settings), [mcp](https://code.visualstudio.com/docs/agents/reference/mcp-configuration) |
| pi | Settings: `~/.pi/agent/settings.json`, `.pi/settings.json`. MCP: `~/.pi/agent/mcp.json`, `.pi/mcp.json` | Working directory only; project trust | Deep merge; a server by name | [settings](https://github.com/badlogic/pi-mono/blob/main/packages/coding-agent/docs/settings.md), [mcp](https://github.com/badlogic/pi-mono/blob/main/packages/coding-agent/docs/mcp.md) |
| oh-my-pi (`omp`) | Settings: `~/.omp/agent/config.yml`, `.omp/settings.json`, `.omp/config.yml`. MCP, first definition wins: `.omp/mcp.json`, `.omp/.mcp.json`, `~/.omp/agent/mcp.json`, `~/.omp/agent/.mcp.json`, then other harnesses' project files (`.claude/.mcp.json`, `.claude/mcp.json`, `.codex/config.toml`, `opencode.json(c)`, `.mcp.json`, `mcp.json`) | Working directory (opencode files at the root) | Deep merge; first definition wins | [config](https://github.com/can1357/oh-my-pi/blob/main/docs/config-usage.md), [mcp](https://github.com/can1357/oh-my-pi/blob/main/docs/mcp-config.md) |
| Antigravity | Settings: `~/.gemini/antigravity-cli/settings.json`. MCP: `~/.gemini/config/mcp_config.json`, `.agents/mcp_config.json` | Project root | MCP user vs workspace: not documented: workspace ranked higher | [mcp](https://antigravity.google/docs/mcp) |

Rules the table cannot hold:

- **Claude Code local settings placement** ([settings](https://code.claude.com/docs/en/settings), "Keep personal settings out of a repository"). Since v2.1.211 Claude reads `.claude/settings.local.json` at the repository root; in a git worktree, at the main checkout's root (found through the worktree's `.git` file and the `commondir` file of its git directory). It reads the working directory's file instead on Windows, when the repository root is the home directory, and when there is no git root. The legacy working-directory file is still read alongside; where both set a key the root file wins. Claude also skips a root not owned by the user; that ownership check is not implemented.
- **Claude Code `managed-mcp.json` is exclusive** ([managed MCP](https://code.claude.com/docs/en/managed-mcp), "Exclusive control with managed-mcp.json"). When it is present, user, project and local servers do not load; they are shown as ignored, and only its servers are effective.
- **Codex ignores keys in a project `.codex/config.toml`** ([config advanced](https://developers.openai.com/codex/config-advanced), "Project config files"): `openai_base_url`, `chatgpt_base_url`, `apps_mcp_product_sku`, `model_provider`, `model_providers`, `notify`, `profile`, `profiles`, `experimental_realtime_ws_base_url` and `otel`. They are shown as ignored and never resolve to the project file.
- **Scopes.** `/etc/codex/config.toml` is Codex's system config, the lowest layer (scope `system`), not a policy tier. Claude's `managed-settings.json` and `managed-mcp.json`, and opencode's system files (documented above the project files), are scope `managed`.

## Models

`agents` never edits plugin files. A per-agent model is written only through a harness's own user-level setting; where a harness has none, the plugin's model applies.

| Harness | Per agent (`models.assign`) | Session (`models.default`) |
|---|---|---|
| Claude Code | n/a: no settings-level per-subagent override; the plugin's frontmatter model applies | `model`, `effortLevel` |
| Copilot CLI | `subagents.agents."<plugin>:<agent>"` = `{model, effortLevel}` in `~/.copilot/settings.json` | `model` |
| opencode | `agents.<agent>.model` in `opencode.jsonc` (the bare agent name; no effort field) | `model` |
| oh-my-pi (`omp`) | `task.agentModelOverrides.<agent>` = `"<model>[:<effort>]"` in `config.yml` (the bare agent name) | `modelRoles.default`, `defaultThinkingLevel`; `modelRoles.<role>` from `harness.omp.model_roles` |
| Codex | n/a: would mean rewriting plugin-generated files | `model`, `model_reasoning_effort` |
| pi | n/a: same | `defaultModel`, `defaultThinkingLevel` |
| VS Code, Antigravity | n/a | n/a |

A tier names one native model id per harness. A harness without an id for a tier keeps its plugin or session default; there is no translation between model namespaces. Typed harness keys (`harness.codex.model`, `harness.pi.default_model`, `harness.omp.default_model`, `harness.omp.model_roles.default`) win over the default tier. Only oh-my-pi has per-role models (`harness.omp.model_roles`, see [config.md](config.md#harnessname)); the other harnesses have no per-role model setting. Setting `smol` or `commit` there changes what oh-my-pi uses today, since both inherit `default` while unset (oh-my-pi v19.3.0: `docs/models.md` lines 872-890, `packages/coding-agent/src/config/model-resolver.ts` lines 1331-1364, `packages/coding-agent/src/commit/model-selection.ts` line 46). `agents models tiers` prints the effective result; `agents check` reports an unknown tier as an error, an assignment matching no installed agent as a warning, and an assignment a harness cannot honour as info.
