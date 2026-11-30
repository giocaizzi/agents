# Design: standalone config and the component split

Status: accepted.

## Context

`agents` first ran as a plugin of a dotfiles manager. The manager rendered harness settings from templates and `agents` only printed or checked them, so the knowledge of what each harness wants was split between templates and Go code, and `agents` could not run on a machine without that manager. Two problems followed: the harness settings were hard to verify (they were the output of templates, not of a typed model), and every other user had to adopt the same manager.

## Decision

### Three components, one owner each

| Component | Owns | Does not know |
|---|---|---|
| Another tool (a dotfiles repository or provisioning script) | Machine identity, secrets, encryption and deployment. It renders machine facts (profile, `harnesses`, host-specific values) into the TOML or YAML config and deploys the private instruction layer; it only lists the desired harnesses, not their install recipes | What any harness's native file or CLI installer looks like |
| `agents` | Everything agent-related: the config model, instruction layers, models and tiers, plugins, MCP, native files, and installation/removal of harness CLIs | Any dotfiles manager. An architecture test (`internal/arch`) enforces it: no tracked file names one and no code reads its environment |
| A generic edit registry tool | Editing and checking components from a registry of names. For the agents config its check pipes the rendered config to `agents check -file -` (with `-format yaml` for YAML) and runs `agents prompt check` | What the components mean |

Another tool calls plain `agents apply` after any prerequisites (for example npm) are available. Agents installs missing explicitly selected CLIs, writes their native files, then optionally prunes deselected CLIs it installed. Nothing else couples the tools: the config file and instruction directory are the whole interface.

### One typed config, written by one engine

- One TOML or YAML file in `$XDG_CONFIG_HOME/agents` (`config.toml`, `config.yaml` or `config.yml`), with one JSON Schema, strict decoding and the layering described in [config.md](config.md). Default discovery refuses multiple config files rather than silently picking one. Both formats resolve to the same typed model; per-harness differences live in `harness.<name>` and in the renderers.
- Every native file is a target of the apply engine (`internal/apply`). The engine merges only the keys `agents` manages into the live file and keeps comments and key order in JSON, JSONC, TOML and YAML; it does not rewrite an unchanged file, refuses symlinked targets, writes atomically with a compare-and-swap against concurrent edits, and supports a dry run. A file an application also writes (settings, MCP lists) therefore keeps everything `agents` does not own.

### Feature registry: one table for support

Which harness supports which key, where `agents` writes it and why it does not is one table, `internal/feature/table.go`. The schema descriptions, `agents check`, `agents config features` and the generated [features.md](features.md) all read it. Tests make it the only list: completeness (every config key has a row and every row a key), coverage (every managed key a renderer writes is declared by a rendered cell of that harness) and drift (features.md and the schema are regenerated, never edited). Adding a key is a model field, a table row, a renderer and a regenerate; forgetting any one fails a test.

### Manifest-only deletion

`agents` records the keys it writes in `<state>/apply.json` and removes only keys listed there. A key `agents` never wrote is never deleted, whatever its name. The one exception is a short per-target legacy list of keys an earlier tool wrote, deleted once on the first apply of a path (no manifest entry yet), so an upgrade cleans up after itself without a standing deletion rule. A run narrowed by `-harnesses` or `AGENTS_HARNESSES` is a filter, not a new selection: it retires nothing owned by a harness it leaves out, and keeps those manifest entries. Only the top-level `harnesses` key of the config file (or the file named by `AGENTS_CONFIG` or `-file`) selects persistently.

### Install-state-only removal

`internal/harnesscli` owns CLI recipes, probing, pure action planning and execution. It records an entry in `<state>/install.json` only when agents installed a previously missing CLI. A pre-existing CLI is user-owned: it is never overwritten, adopted or removed by agents. VS Code is detect-only; Antigravity installation covers its CLI, not the desktop application.

Like manifest-only file deletion, removal has no candidate outside its state. `harness remove` and apply pruning re-check ownership before removing anything. If the recorded binary path or package-manager check no longer matches, agents forgets the entry and reports `drift remove <harness>` instead of deleting the replacement. Pruning needs an explicit desired selection; an auto-detected list or a `-harnesses` or `AGENTS_HARNESSES` filter is not authority to uninstall other CLIs.

Native installs record only recipe paths newly created by that install and Windows user PATH entries it added. Removal deletes exactly those recorded paths and PATH entries, without following symlinks or junctions. Package-manager installs use the recorded manager's uninstall. In particular, native omp removal deletes the recorded binary rather than running the vendor uninstall, which could also remove installations agents does not own. Harness config homes and the native files agents writes are not CLI removal targets; file retirement keeps its separate `apply.json` lifecycle. Per-harness methods and paths are generated in [install.md](install.md).

State is saved atomically after each completed action and refuses to overwrite a concurrent state change. Corrupt install state blocks operations until repaired or deleted. Deleting `install.json` loses removals, not CLIs: existing CLIs are then treated as user-installed and left alone. Keep the state to retain agents' ability to remove what it installed.

### Doctor fixes only single candidates, never silently

`doctor -fix` is the one place agents edits a config it did not create, so it is narrow. It applies only a finding with exactly one suggested value for one key; with several candidates the choice is the user's and the finding is listed, not guessed. Every fix is shown as a diff and confirmed per key (`-yes` confirms them all, diffs still shown), and without a terminal and without `-yes` nothing is written. The edit keeps comments and layout, targets the file the key's origin names, and is not recorded in the apply manifest: the file stays the user's, so apply never treats the key as managed.

### Project config is not read

0.2 searched the working directory for an `agents.toml`. 0.3 does not: `agents apply` writes into the home directory, including permission rules and commands, so letting a cloned repository change those would let untrusted content widen an agent's permissions. Everything comes from the user's own file, `[os.<goos>]` and profile overlays, and the environment. Per-project MCP servers are an explicit user decision instead: `mcp.workspaces` in the user config.

### Native files are displayed, never read as config

`mcp list`, `mcp show` and `harness show` read the native files that every selected harness reads from the working directory up to the project root, for display only. Nothing from them enters the resolved config, the renderers or apply, and they are never written. The harness already reads these files from the same directory, so showing them grants no trust; it lets the user see an override a repository brings (a project `.mcp.json`, a local settings file). This is why it is not the project config the section above refuses: that rule keeps a repository from steering what `apply` writes, and nothing here steers it.

Two tests in `internal/arch` enforce the boundary: `internal/layers` is imported only by `internal/cli`, and no non-test file of `internal/layers` calls a file-writing API. A symlink is reported and not followed, a file over 4 MiB is not read, and settings values are never printed (keys and their source file only). The hierarchy of each harness and its sources are in [parity.md](parity.md#local-overrides); the commands are in [cli.md](cli.md#mcp).

### Workspace files keep references

Workspace MCP files are written inside repositories and usually committed, so they never hold an expanded `${VAR}`. The reference stays where the harness expands it itself; for a harness that does not, the server is skipped with a warning. User-level files get expanded values, created `0600`, and diffs redact them.

### One JSON convention

Seven commands had a `-json` flag with seven shapes; scripts that parse one could not reuse the parser for another, and several printed `null` for an empty list. Every `-json` now follows one convention (an object at the top level, named lists, `snake_case`, `[]` never `null`, RFC 3339 UTC times, a `schema_version` where the payload is persisted or parsed by other tools), written by one helper so a command cannot drift. The document carries exactly what the text screen prints, so redaction is decided once, in the view, and `-json` is never a way around it. stdout holds only the document and diagnostics stay on stderr, so `agents ... -json | jq` works with the same exit codes as text mode. Fields are only added before 1.0, but that is a convention, not a promise. Reference: [cli.md](cli.md#output).

### Model ownership split

- **Plugins own** agent roles (the agent files) and Claude's frontmatter model default.
- **The agents config owns** free-named tiers (a native model id per harness, an effort, optional per-harness efforts), `models.default` (the tier of the main session model) and `models.assign`, the only join between agent ids or globs and tiers.
- **Tiers replace roles.** A tier is a free name for a kind of work; it holds no role semantics, so users define as many as they want and plugins keep owning what an agent is.
- `agents` never edits plugin files. A per-agent model is written only through a harness's own user-level setting; where a harness has none, the plugin's own model applies and `agents models tiers` says so. See [parity.md](parity.md#models) for the table.
- `check` is strict about the config (an unknown tier is an error) and lenient about the installed set (an assignment matching no installed agent is a warning; one a harness cannot honour is an info). `models` and `doctor` are advisory.

## Consequences

- Any machine works with `agents config init` (or `-format yaml`), an editor and `agents apply`; another tool may only render machine facts into the config and call `agents apply`. Automatic CLI installation can be disabled with `install.enabled = false`.
- A new harness or key is a typed field, a feature row and a renderer; there is no second list to update in another repository.
- Secrets never enter the config: `${VAR}` references expand at apply time and an unset one skips the entry with a warning. OAuth client secrets live only in the harness's keyring.
- The dotfiles repository can stay public: it carries machine facts, while the private instruction layer is deployed encrypted and read by `agents` as plain files.
- `agents` owns more files than before, so a symlinked target (a file the dotfiles manager links into place) is refused rather than written through. The owner of the link and the owner of the content must agree; see the recovery steps in [cli.md](cli.md#recover-from-drift-or-a-refused-symlink).
