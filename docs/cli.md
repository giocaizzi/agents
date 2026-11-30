# CLI reference and runbook

`agents` configures every AI coding harness from one config file. This page lists the commands and the procedures to run them safely. Keys are in [config.md](config.md); the reasoning is in [design.md](design.md).

## Discover commands

```sh
agents                     # command list
agents help mcp add        # nested leaf: arguments, flags, defaults, example
agents apply --help        # same leaf help
```

Leaf help is built from the parser that runs the command, so it cannot drift from the accepted flags.

### Flags, streams and exit statuses

- Put options after the command path and before positional arguments: `agents apply -n`. Flags belong to their command; the only root aliases are `-h`/`--help` and `-v`/`--version`.
- Value flags accept `-file x` or `-file=x`. Booleans default to false and are given as `-n` or `-n=true`.
- Flags may come before, between or after positional arguments (`agents harness install claude -n`); a flag that takes a value consumes the next argument even when it starts with `-`. `--` ends the flags, and a lone `-` is a positional argument. `mcp add` keeps its own rule: options precede the server name, and everything after the executable is forwarded to the server unchanged, `--help` included.
- Commands that load the config share `-file <path>` (`.toml`, `.yaml` or `.yml`; `-` reads stdin), `-format toml|yaml` (stdin only, default `toml`), `-profile <name>` and `-harnesses a,b`. File, profile and harness flags override `AGENTS_CONFIG`, `AGENTS_PROFILE` and `AGENTS_HARNESSES`.

| Exit | Meaning |
|---|---|
| 0 | Success, or explicit help |
| 1 | Error findings, a refused target, a failed operation, or live file drift reported by `check -live` |
| 2 | Usage error: unknown command, bad or missing flag, wrong argument count |

Fatal errors print `✗ <command>: <message>` on stderr; with `-json` stdout stays empty. Streams, glyphs, colour and the `-json` conventions are in [Output](#output).

`models`, `doctor`, `usage` and `harness status` are advisory: they report and do not fail on a finding. Config load errors still fail config-reading commands. CLI ownership drift (`drift remove <harness>`) does not fail an operation.

## Output

Every command prints one of two forms: a pretty screen for people, or, where the command has `-json`, one JSON document for scripts.

- **Streams.** stdout carries the screen or exactly one JSON document and nothing else. Diagnostics, warnings and fatal errors go to stderr as text, in both forms. A failure before the document exists leaves stdout empty. Exit codes are the same in both forms (see the table above); findings are data inside the document and set exit 1 as in text mode.
- **Glyphs.** `✓` ok, `!` warning, `✗` error, `–` skipped, `i` info. A glyph is never the only signal: the words next to it say the same.
- **Colour.** One meaning per hue: blue for structure (headings, section titles), mauve for identifiers (names, accounts), green ok, yellow warning, red error, cyan for hints and next steps, dim for secondary text.
- **`NO_COLOR`** turns colour off and keeps the glyphs. **`TERM=dumb`** also switches to ASCII glyphs (`ok`, `!`, `x`, `-`). A non-terminal stdout (a pipe, a file) gets no colour.
- **Raw bodies stay raw.** `render`, `prompt show`, `config show`, `config schema` and `init -print` print file or document bodies; piped, their bytes are identical to what is written to disk. The header blocks of `render` appear on a terminal only.
- **Fatal errors** print `✗ <command>: <message>` on stderr.

### `-json`

`-json` is the same flag on every command that has it (`--json` also works). Conventions:

- The top level is an object, never a bare array, with named lists (`findings`, `servers`, `targets`).
- Keys are `snake_case`, indented two spaces, with a trailing newline. Empty lists are `[]`, never `null`.
- Timestamps are RFC 3339 in UTC; durations are integer seconds; percentages are numbers from 0 to 100.
- `usage`, `render`, `apply` and `mcp sync` carry an integer `schema_version`, because their payloads are persisted or parsed by other tools.
- The document carries exactly what text mode prints, nothing more. Values that can hold a secret (MCP `env` and `headers`, OAuth values, `${VAR}` expansions) are redacted in both forms; a secret is redacted at its position (always), and a literal one of at least 8 characters also inside the items of a server's `args` and inside its URL, in diffs, `render`, `mcp sync -n`, `mcp list` and `mcp show`; nothing else is rewritten (keys, commands, server names and paths stay), and the threshold counts characters, not bytes. Three marks stand in for a value and never reveal it: `«redacted»` (a secret that is unchanged, or the old side of one that changed), `«redacted, changed»` (the new side of a secret whose value changed, so a rotation shows the key in a diff) and `«removed»` (the old value of a key dropped from the config). `config show` is the exception: in every form (TOML, `-origin`, `-json`) it is the raw view of your config and prints literal values unredacted, as it always has.
- Before 1.0, fields are only added, never renamed or removed, as a convention rather than a promise; a breaking change is named in the release notes. Why one convention: [design.md](design.md#one-json-convention).

## Commands

### `check`

Validates the resolved config (schema version, harness names, declared layers and tiers, MCP server shape, OAuth values), the plugin registry and the model assignments, and renders every target to report warnings (skipped entries). A key set in the config that a selected harness ignores is reported once per key: info when the harness has no such setting, a warning when it has one that `agents` does not write yet ([feature matrix](features.md)). Findings are errors, warnings or info; only errors give exit 1. The screen is headed `agents check — <config path>`, with the findings grouped under Errors, Warnings and Notes and a summary line; a clean config shows `✓ config ok`.

| Flag | Meaning |
|---|---|
| `-live` | Also report native files that differ from what `apply` would write |
| `-v` | Say why a harness ignores a key (documentation evidence); the default lists only the harness names |
| `-json` | Print `{"findings": [...]}` with `where`, `message` and `severity`; always includes the evidence |

Install checks include an error for a method not offered for a harness on this OS, a warning for pruning without an explicit harness list or with a selection narrowed by `-harnesses` or `AGENTS_HARNESSES`, and info for a selected missing CLI when automatic installation is disabled or its method is `none`. A selected but missing VS Code application is also info; agents does not install it.

`agents check -file -` reads TOML from stdin; `agents check -file - -format yaml` reads YAML. An edit step can therefore check a rendered config before it is written.

### `config`

Bare `agents config` is `config show`.

| Command | Meaning |
|---|---|
| `config show [-json] [-origin]` | Print the resolved config as TOML (or JSON). `-origin` appends the layer that set each key (`default`, a file path, `os darwin`, `profile work`, `env AGENTS_PROFILE`, `flag -profile`, `auto-detect`) |
| `config list [-json]` | List the configuration layers, lowest precedence first: each config file read (path, format), then the OS overlay, profile, environment and flag layers that set keys, with the number of keys each contributed to the resolved config, plus the declared profiles (`✓` for the selected one). Headed `agents config list — layers`; without a config file it points to `agents config init` (exit 0). `-json` prints `{"layers": [{"layer", "kind", "path", "format", "keys"}], "profiles": [{"name", "selected"}]}`; `kind` is `file`, `os`, `profile`, `env` or `flag` |
| `config init [-format toml\|yaml] [-force] [-print] [-file path]` | Write a starter (mode `0600`) with the schema comment, schema version and detected harnesses, plus commented examples; it then prints the config path, harnesses and format and the next step, `agents check` (`-print` stays the raw starter). Default format is TOML (`config.toml`); `-format yaml` writes `config.yaml`, and a `.yaml`/`.yml` path in `-file` or `AGENTS_CONFIG` implies YAML. Existing files are kept unless `-force` is set; `-print` writes to stdout without touching disk |
| `config edit [-file path]` | Open the active config file (`-file`, else `AGENTS_CONFIG`, else the one default file) in your [editor](#editor), then run the validation of `agents check` on it and show the findings under `agents config edit — <path>` (exit 1 on errors). Fails with a hint to run `config init` when no file exists, and with the usual error when two default files conflict. A file that does not load still opens; the load error is shown afterwards. An editor that exits non-zero fails with its error and skips validation. agents never rewrites the file; interactive only, no `-json` |
| `config schema` | Print the JSON Schema generated from the running binary. The committed copy is [`schema/config.schema.json`](../schema/config.schema.json); a test fails when they differ |
| `config features [-harnesses a,b] [-json]` | Print the [feature matrix](features.md): one row per config key, one column per harness (`✓`, `-`, `planned`, coloured on a terminal, with a legend). Reads no configuration. `-json` prints `{"harnesses": [...], "features": [...]}` with the target or evidence of every cell |

`config init -format yaml` rejects a named path without a `.yaml` or `.yml` extension, including a path from `AGENTS_CONFIG`, so the starter is loadable by its filename. `config init` refuses to create a conflicting default config alongside another format in the config directory, including with `-force`; that flag only overwrites the same file. `config show` prints resolved TOML or JSON regardless of input format, and keeps its `# files:` header when piped. On a terminal it prints a heading, a block of the files, profile and harnesses, and the TOML body with syntax colours (table headers, keys, strings, comments, numbers); `-json` and `-origin` are unchanged. There is no `-yaml` output flag or conversion command.

#### Editor

`config edit` and `prompt edit` run `$VISUAL`, else `$EDITOR`, split on whitespace with the file path appended (for example `VISUAL="acme-edit --wait"`). With neither set it fails with a hint naming both. `prompt edit` first uses `instructions.edit_command` when set, which overrides both.

### `harness`

Bare `agents harness` is `harness status`.

| Command | Meaning |
|---|---|
| `harness status [-json]` | One row per harness: provider kind (`single`, or `mixed (n providers)`; see below), selection (`yes`, `no` or `detected`), source (`agents`, `user`, `app` or `missing`), path, version, configured/default method and recorded method. Config selection flags apply |
| `harness list [-json]` | Alias of `harness status` (same function, flags and `-json` document) |
| `harness show [-json] [-dir path] [harness]` | Without a name, the resolved `harness` and `install` config sections with their origin, then a `Layers` section across the selected harnesses, led by the working directory `dir` and `root` (see [Working-directory views](#working-directory-views)). With a name (any known harness; an unknown one is a usage error, exit 2): `Config` (`harness.<name>`, `install.method.<name>` and the install keys that are not per harness), `CLI` (the status row as key/value lines, `provider` first), `Native files` (path, format and managed key count of each file `render` would write for it, no content), for `omp`, `OMP roles` (every OMP model role: the value agents writes and its origin, or `unset` with what OMP falls back to, a note), then `Layers` (led by the working directory `dir` and `root`; every native file the harness reads from the working directory: scope, status, keys, agents keys, servers, path, note) and `Settings` (each top-level key, its status, the scope that wins, the owner, and the lower scopes that also set it; `ignored` ones are marked). `ignored_servers` is the reason a layer's servers do not load (`""` otherwise) and `ignored_keys` the keys the harness ignores in it (`[]` when none); the text view prints them as dim lines under the Layers table. `-json` prints `{"harness","provider_kind","providers":[],"config","cli","targets":[{"path","format","managed_keys"}],"omp_roles":[{"role","value","origin","falls_back_to","note"}],"workdir":{"dir","root"},"layers":[{"scope","path","key","format","status","error","note","rank","keys","managed_keys","servers","ignored_servers","ignored_keys"}],"settings":[{"key","status","scope","path","owner","also":[{"scope","path","ignored"}]}]}` for a name (`omp_roles` is `[]` for any other harness), `{"harnesses":[...],"workdir":{"dir","root"}}` (one such object per selected harness, each with `layers`) without. `harness.<name>.settings` (native settings passed through as-is) is shown as configured, unredacted; settings found in native files are shown as keys only. |
| `harness install [-n] [-method m] <harness>...` | Install named CLIs regardless of selection or `install.enabled`. `-method` overrides the configured method for this run; `-n` previews without installing or writing state |
| `harness remove [-n] <harness>...` | Remove only CLIs agents installed and still owns; `-n` previews without removing or writing state |

`status` prints a heading and an aligned table (`HARNESS PROVIDER SELECTED SOURCE VERSION METHOD PATH`, `—` for an empty cell, `✓` for a selected harness and a dim `–` row for an unselected one); a `RECORDED_METHOD` column appears only when a recorded method differs from the method. `status -json` prints `{"harnesses":[...]}`; each entry has `name`, `provider`, `selected`, `installable`, `source`, `path`, `version`, `method` and `recorded_method`. A version that cannot be read is `unknown`. Status is advisory; a missing CLI does not cause failure.

The provider kind says how many billing (account) providers serve a harness's models: a provider here is the account that pays for the model, not the lab that made it. `single`: `claude` (anthropic), `codex` (openai), `antigravity` (google), `copilot` and `vscode` (github-copilot, one account that serves models of several catalog providers). `mixed`: `opencode`, `pi` and `omp`, which run models of any provider; the label counts the distinct providers of the models configured for the harness (its tiers and session model, read from the catalog or a `<provider>/` prefix), and is plain `mixed` when none is configured. `show -json` lists them in `providers`.

`install` and `remove` print a heading, one line per action (`✓` done, `!` drift, `✗` error or refused, `[dry-run]` with `-n`, followed by the commands that would run) and a dim count line. They have no `-json`. `install` leaves a present CLI alone and prints `present <harness> user` or `present <harness> agents` (exit 0). `remove` refuses a user-installed CLI with `refused remove <harness>` (exit 1); a missing CLI with no state entry needs no action. An unknown name, or `vscode` passed to install/remove, is a usage error (exit 2). VS Code is an application agents only detects; `antigravity` refers to the Antigravity CLI, not its desktop application.

See [install.md](install.md) for OS defaults, allowed methods and removal paths. Native installers are fetched from fixed HTTPS vendor URLs and run as files, never shell pipelines, with empty stdin. Installer stdout and stderr go to agents' stderr; each action has a 15-minute timeout. Package-manager methods need the corresponding manager on `PATH`.

### `render`

Prints each target path with its owner and format and, on the next line, the top-level keys `agents` manages in it, without writing anything. `-full` prints the managed content of each target instead (secrets redacted). `-harness <name>` limits the output to one harness.

| Flag | Meaning |
|---|---|
| `-harness <name>` | Only the targets of this harness |
| `-full` | Print the managed content of each target (secrets redacted) |
| `-json` | Print `{"schema_version":1,"targets":[{"path","owner","format","check_only","managed_keys":[...],"content"}]}`. `content` is present only with `-full`, exactly the redacted text the text mode prints |

On a terminal each target gets a `── <path> ──` header with `owner`, `format` and `managed` lines (`mode  check only` for a check-only target), followed, with `-full`, by the raw body. When stdout is not a terminal the output is the plain one-line `# <path> (<owner>, <format>)` header, the summary line and the raw body, byte for byte as before, so pipes and redirects stay copy-pasteable. `NO_COLOR` removes colour only, not the header block.

For OMP, `autonomy.ask_timeout = "60s"` renders native `ask.timeout: 60`; fractional durations retain fractional seconds and `"0"` disables the timeout. An empty value leaves it unmanaged. A malformed duration fails rendering with an `autonomy.ask_timeout` error (exit 1), rather than silently ignoring it. Explicit native settings override a valid shared value; see the [configuration reference](config.md#autonomy) for details.

### `apply`

Installs missing CLIs for explicitly selected harnesses, writes native files, then removes deselected agents-installed CLIs when pruning is enabled. Existing CLIs are not reinstalled or adopted. Auto-detected harnesses never trigger an install.

| Flag | Meaning |
|---|---|
| `-n` | Preview installer/removal commands and native file diffs; change nothing and write no state |
| `-prune` | Enable `install.prune` for this run: remove agents-installed CLIs the config no longer selects |
| `-json` | Print one JSON document instead of the screen (below) |

Pruning requires an explicit `harnesses` list and is refused with `error prune` (exit 1) for auto-detection or when `-harnesses` or `AGENTS_HARNESSES` narrows the run. Install/file work still proceeds. Failures do not stop other harnesses or file targets; any `error` or `refused` result gives exit 1.

Stdout is one result screen, shared with `mcp sync`: a `Harness CLIs` section with one glyph row per CLI action (`✓ installed claude npm 2.1.0`, `i would install ...` with `-n` followed by the commands that would run, `! drift`, `✗ refused remove`, `✗ error install claude`), a `Native files` section with one row per target, and a count footer such as `2 changed · 1 unchanged · 1 refused`. With `-n` the heading carries a dim `dry run` and each changed target is followed by its diff. Warnings, error causes and installer output go to stderr.

| Native file row | Meaning |
|---|---|
| `+ created <path>`, `~ updated <path>`, `= unchanged <path>` | Native file created, changed or already current (a dim `N keys` counts the managed top-level keys) |
| `- deleted <path>` | A file agents made is no longer produced |
| `! drift <path>` | A check-only target differs, or an edited retired text file is kept and forgotten |
| `✗ refused <path>` | A symlinked file target is refused (exit 1) |
| `✗ error <path>` | Native file operation failed (exit 1) |

The diff of a dry run is the engine's text byte for byte when stdout is not a terminal; on a terminal it is indented, and with colour `+` lines are green and `-` lines red. A CLI whose ownership no longer matches reports `drift` and is forgotten, the CLI is left alone (exit 0). Present CLIs are not listed during `apply`; inspect them with `agents harness status`.

`-json` prints exactly what the screen prints, nothing more, because a diff can come from `${ENV}` expansion and stays redacted:

```json
{"schema_version":1,"dry_run":true,
 "targets":[{"path":"...","owner":"claude","status":"create","keys":["model"],"diff":"...","error":""}],
 "install":[{"harness":"claude","action":"install","status":"planned","error":"","commands":["..."]}],
 "summary":{"changed":1,"unchanged":0,"refused":0,"drift":0,"errors":0}}
```

`status` of a target is `create`, `update`, `delete`, `unchanged`, `drift`, `refused` or `error`; `diff` is set only with `-n`. `status` of an install entry is `done`, `planned`, `present`, `drift`, `refused` or `error`. Lists are `[]`, never `null`. The exit status is the same as in text mode; a failure before the document exists (config, validation) prints text on stderr and leaves stdout empty.

How apply treats files:

- **State manifest.** `agents` records the keys it wrote in each file in `<state>/apply.json`. Only keys listed there are ever removed: a key you dropped from the config disappears from the live file on the next apply, a key `agents` never wrote is never touched. A file `agents` created and no longer produces is deleted, unless you edited it (then it is reported as `drift`, left in place and forgotten by the manifest). Losing the manifest loses removals, not your files. A run narrowed by `-harnesses` or `AGENTS_HARNESSES` retires only the files of the harnesses it covers: the files and manifest entries of the others are left alone until a run whose persistent selection, the top-level `harnesses` key of the config file (or the file named by `AGENTS_CONFIG` or `-file`), leaves them out retires them.
- **CLI install state.** `<state>/install.json` records installations agents performed, separately from native file ownership. Prune considers only its entries; a user-installed CLI is never removed. Native removal deletes only recorded newly created paths and the Windows user PATH entries that installation added; symlinks and junctions are removed without following them. Package installs use the recorded manager's uninstall. Settings and instruction files keep their independent manifest lifecycle. See [design.md](design.md#install-state-only-removal).
- **One-time migration.** The first apply of a path that has no manifest entry also deletes the few keys an earlier tool wrote there (for example the local Claude marketplace entry of 0.2 and opencode `mcp.<name>` entries now written under `mcp.servers`). Every later deletion comes from the manifest.
- **Formats.** JSON, JSONC, TOML and YAML files are edited in place: comments, key order and unrelated formatting are preserved and new keys are appended. An unchanged file is not rewritten.
- **Diffs.** `-n` prints a unified diff in which values of keys `agents` does not manage show as `unmanaged` and every secret as `redacted`; a file that cannot be scanned prints "diff unavailable" rather than the raw text. The old value of a managed key removed from the config prints as `«removed»` on the `-` line that held it, whatever its path, because the manifest holds no values and the secret it held is no longer known.
- **Concurrent edits.** Each write is atomic and compares the file with what was read just before; if another program changed it meanwhile the write is refused with an error and nothing is overwritten. Re-run `agents apply`.
- **Permissions.** A new file is created with mode `0600`; an existing file keeps its mode, except one that receives a secret, which is tightened to `0600` before the write: an expanded `${VAR}` value (including `expand_env`), or a literal secret value from the config at an MCP server's `env`, `headers` or OAuth client id position. A file that only contains the same characters elsewhere keeps its mode. Symlinked targets are refused. On Windows `0600` is not enforced: chmod only clears the read-only attribute, so a file holding secrets relies on the user profile's ACLs, and a read-only file is made writable and overwritten.

The files per harness are in [parity.md](parity.md#what-each-harness-receives). The VS Code `settings.json` is a check-only target: `agents` compares it and reports `drift` but never writes it.

### `prompt`

Instruction layers; see [Editing instructions](#editing-instructions).

| Command | Meaning |
|---|---|
| `prompt edit <name>` | Open one layer: `instructions.edit_command` with `{name}` and `{file}` replaced, else `$VISUAL`, else `$EDITOR` ([editor resolution](#editor)) |
| `prompt show [-profile p] [-harness h]` | Print the composed text of one cell (default: the selected profile and the first selected harness). On a terminal a header block (profile, harness, layers, bytes) precedes the text; piped, only the raw text is printed |
| `prompt list [-json]` | List the declared layers: `NAME`, `FILE`, `EXISTS`, `BYTES` and `USED BY` (the `profile/harness` cells that compose it, `—` when unused), then the `instructions` config section with the layer that set each key. Layer files are only stat'ed, never read. `prompt show` prints one cell; `prompt list` lists the layers. `-json` prints `{"layers": [{"name", "file", "exists", "bytes", "used_by": [{"profile", "harness"}]}], "config": {"section", "keys"}}` |
| `prompt matrix [-json]` | One row per profile and harness with its layer list (`PROFILE` is omitted when no profile is declared). `-json` prints `{"cells": [{"profile", "harness", "layers"}]}` |
| `prompt check [-all] [-json]` | Render every cell and report problems on the `check` screen (errors, notes, summary), all on stdout. A missing layer file of another profile is "skipped (not on this machine)"; `-all` makes it an error. `-json` prints `{"cells": [{"profile", "harness", "status", "message"}]}` with status `ok`, `skipped` or `error` |

### `mcp`

| Command | Meaning |
|---|---|
| `mcp sync [-n] [-json] [-account id] [path]` | Without a path, write the MCP files of every configured workspace (`mcp.workspaces`). With a path, write that directory's native MCP files from its `.mcp.json` for the selected harnesses |
| `mcp add [-type t] [-env K=V] [-header 'H: V'] [-dir d] [-no-sync] [-account id] <name> <commandOrUrl> [args...]` | Add or update a server in `<dir>/.mcp.json`, then sync unless `-no-sync` |
| `mcp list [-json] [-dir path]` | List every server of the config (`mcp.servers`, scope `global`) and of each workspace (`mcp.workspaces.<name>.servers` and the workspace's `.mcp.json`, scope the workspace name): name, scope, transport, command (with args) or URL, the harnesses whose native file holds it and the workspace path. Then a section `Working directory <dir>` with one row per harness and server found in the native files that harness reads from there: `HARNESS NAME SCOPE STATUS OWNER COMMAND OR URL PATH` (see [Working-directory views](#working-directory-views)). `-json` prints `{"servers": [{name, scope, workspace, transport, command, args, url, env, headers, harnesses}], "workdir": {dir, root}, "native": [{harness, name, scope, path, key, status, owner, shadowed_by, shadowed_by_scope, shadowed_by_key, ignored_reason, transport, command, args, url, env, headers, note}]}`, `[]` when empty |
| `mcp show [-json] [-dir path] [name]` | Without a name, the resolved `mcp` config section with the layer of each key, then a `Native MCP files` section, led by the working directory `dir` and `root`: each native file the selected harnesses read from the working directory, with harness, scope, status and server count. With a name, the server (scope, transport, command or URL, env and header keys, OAuth client id, callback port) and a `Native files` table with the native MCP file of each harness and its dry-run status (`create`, `update`, `unchanged`, `refused`). A name defined in several scopes shows each, then a `Native layers` section lists every native file that defines the name, the effective one first. A name found only in native files is shown from them; a name found nowhere exits 1 and points to `mcp list`. `-json` prints `{"config": {section, keys}, "workdir": {dir, root}, "native_files": [{harness, scope, path, key, status, servers, note, error}]}` or `{"server": {...}, "targets": [{harness, path, status}], "also": [...], "workdir": {dir, root}, "native": [...]}` (`also` only for further scopes; `native` has the objects of `mcp list`) |

A workspace with `expand_env = true` gets expanded values (plaintext, `0600`) for every harness; `mcp sync` refuses it before writing when the workspace is inside a git work tree.

`mcp sync` prints the same result screen as `apply` (heading `agents mcp sync`, a `Native files` section, a count footer); `-json` prints the same document, `schema_version` 1, with `install` always `[]`. `mcp add` prints `✓ added server "<name>" to .mcp.json`, then that screen unless `-no-sync`; it has no `-json`.

`mcp list` and `mcp show` never print an env or header value or an OAuth client id: env and header keys carry `«redacted»` (text and `-json`), and the OAuth client id prints as `«redacted»`. The harness of a shared file (`.mcp.json` is read by Claude Code, Copilot and VS Code) is the first of them in canonical order. `mcp show` plans the writes without making them. The working-directory views (servers read from harness files) redact by an allowlist and show less detail by design: files from a repository are untrusted and the shapes a secret can take in a URL or an arg cannot be enumerated, so only what is known to be harmless prints. Env and header values and client ids never print; env and header names (the keys) print verbatim. A URL prints only as `scheme://host[:port]` with the scheme in `http`, `https`, `ws`, `wss`; any other form (user name or password, an opaque or one-slash form, a list of URLs, whitespace, another scheme, a known secret or a token-like label in the host) prints as `«redacted url»`, and the path, query and fragment never print. Args print only: double-dash flag names, a single-dash flag that is exactly one letter or a listed one (`-it`, `-y`), lowercase package and path words (up to 64 characters; scoped npm names), plain numbers, and the values of a few flags, each checked on its own (`--port`, `-p` and `--timeout` digits; `--host` a hostname or an IP address without an IPv6 zone, so a plain word after `--host` prints; `--transport`, `--log-level`, `--loglevel` and `--mode` a fixed set of words). A URL in an arg or in `--flag=URL` follows the URL rule. After a listed boolean flag (`-y`, `--yes`, `-q`, `--quiet`, `-v`, `--verbose`, `--stdio`, `--debug`, `--help`, `-h`, `--version`, `--no-color`, `--read-only`, `--readonly`, `-i`, `-t`, `-it`, `-d`, `--rm`, `--interactive`, `--tty`, `--detach`, `--init`) the next arg is judged as a positional word. Any other arg, and the arg after any other flag (whatever it looks like, even one starting with `-`), prints as `«redacted»`, as does any positional word with an upper-case letter (a double-dash flag name such as `--MyPassw0rd` still prints), a glued single-dash value (`-pSECRET`), a word that looks like a token (a letter and digit mix of 16 or more characters, six or more digits in a row in a word of 12 or more characters, a hex run of 20 or more) or one that contains a secret of 8 or more characters from the config or the discovered files (shorter secrets are not masked). Digits split into short groups (`1234-5678-9012-3456`) still print. Letters-only words of up to 64 characters with no segment of 32 or more characters, and letter and digit mixes under 16 characters, also still print. A container image with a tag or digest (`ghcr.io/acme/app:1.2`, `app@sha256:…`) prints as `«redacted»`. The command is checked like a positional word (a URL follows the URL rule) and the transport type must be a known one (`stdio`, `http`, `sse`, `streamable-http`, `local`, `remote`, ...), else both print as `«redacted»`. A literal short secret given as a plain lowercase positional word cannot be detected in general; keep secrets in env or headers. The rows of the config's own servers are not affected. Settings show keys, never values.

#### Working-directory views

`mcp list`, `mcp show` and `harness show` add sections for what each selected harness reads from the working directory, or from `-dir <path>`. The existing sections are unchanged. The files are native harness files, at managed, user, project and local level; they are read for display only and never written, and nothing from them enters the config or `apply` ([design.md](design.md#native-files-are-displayed-never-read-as-config)). The hierarchy of each harness and its sources are in [parity.md](parity.md#local-overrides).

- The project root is the nearest ancestor holding a `.git` entry; without one it is the working directory alone. A walk never goes above the root.
- Status of a server or key: `effective` (the highest-ranked layer that defines it wins), `shadowed` (a higher layer wins; `shadowed_by` names it) or `ignored` (the harness does not load it from that layer: Claude Code's `managed-mcp.json` takes exclusive control of MCP servers, and Codex ignores some keys in a project config). An ignored layer never wins and is never `shadowed`; when every layer that defines a name is ignored there is no effective row, and the settings view takes the highest-ranked layer with status `ignored`. A server row carries `ignored_reason` (empty otherwise) and a dim note `ignored: <path>: <reason>` follows the table. In `mcp show <name>` a name found only in ignored layers is shown from the first one, with scope `native <harness> <scope> (ignored)`. No harness merges the fields of a server across layers.
- Owner: `agents` when the apply manifest or the sync manifest of that directory records the entry, otherwise `user`. `apply` never touches a `user` entry.
- A layer that is part of a file (Claude Code's local scope, under `projects.<dir>` in `~/.claude.json`) shows its key after the path, as `path [key]`; in `-json` it is `key` (empty for a whole file), and `shadowed_by_key` for the layer that shadows.
- Layer status: `found`, `missing`, `symlink` (not followed), `not a file`, `too large` (over 4 MiB, not read), `unreadable` or `invalid` (with the parse error).
- Not shown: command-line flags, environment variables, managed policy from MDM or the registry, remote or cloud config, and servers that plugins or extensions provide. User paths follow what `apply` writes.

`mcp sync` only touches the harnesses currently selected in `harnesses`. It does not remove the workspace file of a harness you dropped; delete that file by hand.

`-account` (default `$MCP_CONNECTOR_ACCOUNT`) fills the account placeholder of a `.mcp.json` source. Workspace files go through the same apply engine as every other target, so they get the same diffs, symlink refusal and merge rules. If the sync of `mcp add` fails, `.mcp.json` has already changed; fix the error and run `agents mcp sync <dir>`.

A `.mcp.json` source may declare a pre-registered OAuth client in Claude Code's style (`"oauth": {"clientId", "callbackPort"}`) or Copilot CLI's (`"oauthClientId"`, `"oauthPublicClient"`, `"auth": {"redirectPort"}`); per field the nested value wins. A client secret is never accepted or written. In `config.toml` the same client is `oauth.client_id`, `oauth.callback_port` and `oauth.public_client`.

#### OAuth redirect hosts

A provider that matches redirect URIs exactly needs the redirect each harness actually sends to be registered:

| Harness | Redirect URI |
|---|---|
| Claude Code | `http://localhost:<port>/callback` |
| Codex | `http://127.0.0.1:<port>/callback` |
| pi | `http://127.0.0.1:<port>/callback` |
| oh-my-pi (`omp`) | `http://127.0.0.1:<port>/callback` |
| Antigravity | Fixed `https://antigravity.google/oauth-callback`; there is no port setting, so a configured port is left out with a warning |
| Copilot CLI | Not verified: `auth.redirectPort` is written, but it is not among the CLI's documented server fields |
| opencode | Not verified: only the client id is written |

Register both the `localhost` and the `127.0.0.1` form when one server is used from Claude Code and from Codex or pi. A confidential client (`public_client` false) gets its id written to Codex, pi and Antigravity without the secret; set the secret in each harness's own secret store, or the login fails at the token exchange.

### `plugins`

Bare `agents plugins` is `plugins list`. Plugins come from `[plugins]` in the config; the registry checkout is `<data>/registries/<repo>`.

| Command | Meaning |
|---|---|
| `plugins list [-json] [-harness h]` | Installed versus upstream versions per harness. `?` marks versions compared against the local checkout because the remote was unreachable |
| `plugins show [-json] [name]` | Without a name: the resolved `plugins` config keys with their origin, then the registry checkout (source, path, revision of `HEAD`, age of the last pull); no network request. With a name: that plugin's kind, source, upstream version, state and installed version per harness, and the config rows that name it (it reads upstream versions like `plugins list`). An unknown name exits 1 with a hint to run `agents plugins list`. `-json` prints `{config, registry:{source, checkout, revision, last_pulled_at}}` or `{plugin, config}`, where `plugin` has the fields of a `plugins list -json` entry. |
| `plugins update [-n] [-force] [-json] [-harness h]` | Pull the checkout at most once every 24 hours (`-force` pulls always), then update stale plugins and install missing ones through each harness's own CLI. When a selected harness is behind, the checkout is first fast-forwarded to the remote commit the plan was read from, even inside the 24 hours (no second fetch); a dirty or diverged checkout is left as is and the command exits 1. Each harness is reported updated only after its installed versions are read back and match the plan; a command that exits 0 without installing them counts as a failure (exit 1). It does not invoke cache pruning, but native managers may replace old cache directories; restart affected harness sessions after updating. `-json` prints one document `{dry_run, registry:{action: pulled\|skipped\|cloned, revision}, harnesses:[{harness, status, reason?, changes, error}], summary:{updated, would_update, up_to_date, skipped, failed}}` and no progress text; `status` is `updated`, `would_update`, `up_to_date`, `skipped` or `failed`, and the exit status is the same as in text mode. A failure before the document exists prints on stderr only |
| `plugins prune [-n] [-json]` | Remove superseded Claude, Codex and oh-my-pi cache versions and the obsolete Antigravity plugin. An oh-my-pi version that `installed_plugins.json` still points at is kept. `-json` prints `{dry_run, candidates:[{path, harness, reason}], removed:[...]}`, with `[]` for empty lists |

Shared flags: `-harness-dir <path>` uses another checkout; `-n` and `-dry-run` are the same. A behind harness whose CLI is not on `PATH` is skipped with a warning. pi counts as installed when its `packages` entry resolves to the checkout, and `update` brings it current by advancing the checkout; a pi without that entry is skipped until `agents apply` links it. oh-my-pi registers or updates the marketplace and installs or upgrades plugins via `omp plugin`; opencode gets copies made by the checkout's installer, re-run by `update`. With the remote unreachable, `update` changes nothing and exits 1.

### `models`

| Command | Meaning |
|---|---|
| `models [-file models.json] [-json]` | Screen of model tiers, costs and rankings from the catalog cache. `-json`: `{"synced_at", "tiers": [{"name", "models": [{"id", "name", "provider", "rank": {"text", "code"}, "price"}]}], "untiered": [{"id", "reason"}]}`; a rank of 0 means unranked, `price` is absent without a first-party price |
| `models list [-file models.json] [-json]` | Alias of bare `models`: same screen, flags and `-json` |
| `models show [config flags] [-json]` | The resolved `models` config with the layer that set each key (`Config`), the session model and effort per selected harness with where it comes from (`Session models`: `typed key`, `default tier` or `harness default`), and with omp selected its model roles (`OMP roles`: the value and origin of `default` and of each role set in `harness.omp.model_roles`; the others show unset with their fallback). `-json`: `{"config": {"section", "keys"}, "session": [{"harness", "model", "effort", "source"}], "omp_roles": [{"role", "value", "origin", "falls_back_to", "note"}]}`, `omp_roles` is `[]` without omp |
| `models tiers [-json]` | Matrix of what each tier gets per harness, then each assigned agent's tier and effective model per harness. `-json`: `{"harnesses", "default", "tiers", "agents"}`, empty lists as `[]` |
| `models sync [-file models.json] [-json]` | Fetch live model and benchmark data and write `<cache>/models.json`; prints `✓ synced N models`, with warnings under a `Warnings` section. `-json`: `{"models", "arena", "untiered": [{"id", "reason"}], "stale": []}` |

In `models tiers` a cell is the tier's model id, `plugin default` (the tier has no model for that harness), `session model` (written as the main session model) or `unsupported` (the harness has no per-agent setting, so the plugin's model applies).

### `usage` and `doctor`

`usage [-provider id] [-json]` queries every discovered provider account and rewrites the usage cache in `<cache>`; a provider that fails keeps its last values, marked stale. `-json` prints one document `{schema_version, generated_at, providers[]}` (per provider: account, plan, harnesses, status, stale, fetched_at, note and limits with used, remaining, cap, percent, resets_at); `-provider` filters both modes, and cache or fetch notes stay on stderr. Bare `usage` is the live query above. Two subcommands never touch the network:

| Command | Meaning |
|---|---|
| `usage list [-provider id] [-json]` | Table (`agents usage list — accounts`) of the discovered accounts: provider, account, plan, harnesses, credential source kind (`keychain`, `file`, `sqlite` or `env`; never a token or its content) and the age of the cached snapshot. `-json` prints `{"accounts": [{provider, account, plan, harnesses, source, cached, fetched_at}]}`, `[]` when none |
| `usage show [-json] [provider]` | The usage screen rendered from the cache, with a dim `cached <age>` next to the heading and stale markers. `-json` prints the same document as `usage -json`, built from the cache. With no cache it prints `run agents usage` and exits 0 |

`doctor [-q] [-json]` reads the config and that cache only (no network) and advises on model drift, capacity and accounts; `-q` prints nothing when there is nothing to report. Each harness group title shows the provider kind (`claude: single`, `pi: mixed (2 providers)`; see `harness`). A single harness is checked against its one provider's catalog and accounts; a mixed one against the provider of each configured model, and its suggestions are billed by the account of the suggested model's provider. With `omp` selected, doctor adds an info finding listing the OMP roles that are unset and so fall back (one finding), and a warning when `smol` or `commit` is unset while `default` is a model the catalog prices above the median of its priced models, since they inherit it (kind `omp-roles`).

`doctor -fix [-n] [-yes]` also applies the fixes that are unambiguous: a better-model finding with exactly one suggested model sets that one config key. It never picks among several candidates (those are listed under "Needs your choice") and touches no finding without a concrete key and value. The key is edited in the file its resolved origin names (for a profile or OS overlay, the same dotted path inside the file that holds it), keeping comments and layout; a key set by the environment, a flag or a default is skipped with the reason. Each fix shows its diff first, then asks `apply? [y/N]` on stderr when stdin and stderr are terminals; without a terminal nothing is written and each fix is reported as `not confirmed (no terminal)`. `-yes` applies every single-candidate fix without prompting, with or without a terminal, still printing each diff first (on stderr with `-json`); multi-candidate findings stay under "Needs your choice". `-yes` or `-n` without `-fix` is a usage error (exit 2). A fix whose config file changed between reading it and writing it (an edit while the prompt waits) is refused, not written, and the run exits 1; run `doctor -fix` again. `-n` shows the diffs and writes nothing, also with `-yes`. After applying, the checks run again and the remaining findings print. With `-json` the document gains `"fixes": {"applied": [{key, file, from, to}], "skipped": [{key, reason}], "needs_choice": [{kind, harness, tier, text}]}`, and diffs and prompts go to stderr.

Usage is grouped into separate account blocks: provider, plan and account on
the heading, harnesses on their own line, then limits labeled with percentages
used, remaining amounts and reset times. MCP OAuth credentials are not model
provider accounts and are excluded from usage discovery.

### `version` and `help`

`agents version [-json]` (or `-v`) prints the build version, `dev` when unavailable. `-json` prints `{"version", "commit", "go", "os", "arch"}`; `commit` is the VCS revision of the build, empty when unknown. `agents help [command...]` shows help for a path.

## Runbooks

### First setup

**When:** a new machine, or the first use of `agents`.
**Preconditions:** `agents` is on `PATH`; any package manager required by your chosen [install method](install.md) is available.

1. `agents config init` writes the TOML starter. For YAML, use `agents config init -format yaml` instead; `-print` previews the chosen format.
2. Edit the file (path printed by `config init`; keys in [config.md](config.md)). List the harnesses you want explicitly, including ones not yet installed; the starter detects existing homes only. Keep the format's schema comment for editor completion.
3. `agents check` and fix errors.
4. `agents apply -n` and read the install commands and file diffs.
5. `agents apply` installs missing selected CLIs, then writes native files.

**Verify:** `agents harness status` shows the expected CLIs and sources; `agents check -live` reports no errors (`config ok` when there are no findings).
**Rollback:** there is no automatic undo and previous managed-file content is not kept. Restore files from your backup or version control, or remove managed keys and apply again. To undo a CLI installation, follow [Remove a harness](#remove-a-harness).

### Everyday apply

Edit the TOML or YAML config, then `agents check`, `agents apply -n`, `agents apply`. Another tool (a dotfiles repository, a provisioning script) can declare the desired `harnesses` and render machine facts into the config, then run plain `agents apply`; agents owns CLI installation and removal.

### Preview a change

`agents apply -n` previews CLI actions and the unified diff of each target without changing anything; `agents render -harness claude` lists the managed keys of one harness. `agents config show -origin` shows which layer (user file, OS overlay, profile, environment, flag) set a value.

### Install harness CLIs

**When:** a new machine needs selected CLIs, or you want an explicit installation without changing selection.
**Preconditions:** `agents` and the chosen package manager (if any) are on `PATH`; review the methods in [install.md](install.md).

1. `agents harness status` identifies missing CLIs and the configured methods.
2. For declarative setup, list the desired names in `harnesses` and keep `install.enabled = true`, then run `agents check`.
3. `agents apply -n` previews the installs and native files; `agents apply` performs them.
4. Alternatively, `agents harness install -n codex` previews just that CLI and `agents harness install codex` installs it without changing selection. Use `agents harness install -method npm codex` to override its method for this run.

**Verify:** `agents harness status` reports source `agents` for a newly installed CLI; existing user CLIs retain source `user`. If warned that a binary is not on `PATH`, add its reported directory or start a new shell when the installer changed the Windows user PATH.
**Rollback:** deselect the newly installed harness (or set its install method to `none` to keep managing its files), then use the removal procedure below. No automatic downgrade or update command is provided.

### Remove a harness

**When:** an agents-installed CLI is no longer wanted; this does not delete its settings or instruction files.
**Preconditions:** retain `<state>/install.json`; user-installed CLIs cannot be removed by agents.

1. Remove the name from your explicit `harnesses` list. If you want to keep managing its files, keep it selected and set `install.method.<harness> = "none"` instead, so a later apply will not reinstall it.
2. `agents harness remove -n codex` previews the recorded removal; `agents harness remove codex` performs it.
3. For declarative removal of all deselected agents-installed CLIs instead, use `agents apply -n -prune`, then `agents apply -prune`. Do not pass `-harnesses` or set `AGENTS_HARNESSES` for a prune run. An explicit `harnesses = []` selects nothing and prunes all agents-installed CLIs, never user-installed ones.

**Verify:** `agents harness status` no longer reports source `agents` for the removed CLI. `refused remove codex` means it is user-installed; `drift remove codex` means ownership changed and only its record was forgotten.
**Rollback:** restore any install-method override first, then `agents harness install codex` reinstalls using the current configured/default method, not necessarily the previous version. Restore the selection if wanted. Removed binaries are not backed up; config homes are kept.

### Switch to YAML

**When:** you want YAML syntax without changing the resolved configuration.
**Preconditions:** back up the current TOML config outside the config directory; keep only one default config file after migration.

1. `agents config show -origin` identifies the active file and layers. Keep your source file: `show` prints a resolved view, not a conversion.
2. Translate the source into `config.yaml` (or `.yml`) in the same directory, preserving its overlays and profiles. Use `agents config init -format yaml -print` as a syntax example, not a converter; add the YAML schema header from [config.md](config.md#yaml-and-file-discovery).
3. `agents check -file <path-to-config.yaml>` checks the explicit new file while both files exist. Quote dates and numeric-looking strings; use `true`/`false`, not `yes`/`on`.
4. Move the old `config.toml` outside the config directory. If `AGENTS_CONFIG` is set, update it (and any scripts passing `-file`) to the YAML path.
5. `agents config show -origin`, `agents check`, then `agents apply -n` confirm the selected file and intended behavior before a real apply.

**Verify:** `config show` names the YAML path in `# files:` and validation reports no errors. The resolved output stays TOML (or `-json`). A “keep one” error means multiple default files remain.
**Rollback:** move the YAML file outside the config directory, restore the original TOML file and any explicit file paths, then run `agents check`.

### Inspect local overrides

**When:** a harness behaves differently in one project than `agents` configured it, or a cloned repository may bring its own MCP servers or settings.
**Preconditions:** the harnesses are selected; the project is the working directory (or pass `-dir`).

1. `cd` into the project. `agents mcp list` shows, under `Working directory`, which file each harness takes each server from, and whether it is `effective` or `shadowed`.
2. `agents harness show claude` (any harness name) shows its `Layers` and the `Settings` keys with the scope that wins.
3. A `shadowed` entry with owner `agents` means a project or local file overrides what `apply` wrote. Edit or delete that native file yourself; `agents` never writes it.
4. `agents mcp show <name>` lists every layer that defines one server. Use `-dir <path>` on any of the three commands to inspect another directory.

**Verify:** the entry is `effective` and the layer you removed is `missing`.
**Rollback:** none needed, the commands change nothing; restore an edited native file from version control or a backup.
Flags, environment variables and policy are not shown, so a value may still differ at run time.

### Recover from drift or a refused symlink

- `agents check -live` lists native files that differ from what `apply` would write. Review each, then run `agents apply -n` to see what would change. Keys that `agents` does not manage are never touched, so a difference there is not drift.
- `refused <path>` means the target is a symlink. `agents` does not write through symlinks, because the file would change in the place the link points to. Replace the link with a regular file (move the content, remove the link, `agents apply`), or stop managing that file with the tool that created the link. The exit status stays 1 until it is resolved.
- A text file (an instruction file) reported as `drift` was written by `agents`, is no longer produced and was edited since. It is yours now and is not deleted; remove it yourself if you do not want it.
- A write refused because the file changed during the apply means another program was writing it; re-run `agents apply`.
- Never edit `<state>/apply.json` by hand. Deleting it is safe: the next apply treats every file as new, removes nothing it wrote earlier and repeats the one-time migration.
- A check-only target (the VS Code `settings.json`) reports `drift` when its managed keys differ. Edit the file yourself; `agents` will not.
- An `error` result names the file and the cause (unreadable file, invalid JSON, a layer failing to render). Fix it and re-run; targets that succeeded are already recorded.

### Editing instructions

Instruction layers are Markdown files in `instructions.dir` (default `<config dir>/instructions`), rendered with Go `text/template`. Template data: `.harness`, `.profile`, `.os`, `.hostname` and `.vars.<name>` (from `instructions.vars`); a missing key is an error. A cell (profile, harness) is the profile's list, then the harness's list, then the cell's own list, deduplicated keeping the first occurrence.

1. `agents prompt matrix` shows which layers each cell uses.
2. `agents prompt edit <layer>` opens the file.
3. `agents prompt check` renders every cell. A layer file that belongs only to another profile is reported as "skipped (not on this machine)" unless you pass `-all`.
4. `agents prompt show -profile work -harness codex` previews one cell.
5. `agents apply`.

The composed text is written whole to `~/.claude/CLAUDE.md`, `~/.copilot/copilot-instructions.md`, `~/.codex/AGENTS.md`, `~/.config/opencode/AGENTS.md`, `~/.pi/agent/AGENTS.md`, `~/.omp/agent/AGENTS.md` and `~/.gemini/config/AGENTS.md`. An empty composition writes nothing.

### Inspect and update plugins

**When:** plugin versions are missing or stale, or caches need cleanup.
**Preconditions:** `plugins.registry` is set and the target harness CLIs are on `PATH`. `update` pulls the registry checkout and fast-forwards it to the upstream it compares against.

1. `agents plugins list`.
2. `agents plugins update -n`, then `agents plugins update`. Restart affected harness sessions afterward: native managers may replace cache directories that an older session still references.
3. Only after every session started before the update is closed: `agents plugins prune -n`, then `agents plugins prune`. A session that is still open may be loading a replaced version.

**Verify:** `update` exits 0 only when every acting harness reads back the planned versions; `agents plugins list` then shows no `↑`. A `?` means the upstream comparison was unavailable.
**If it fails:** `cannot fast-forward` means the registry checkout has local commits or changes; commit, stash or drop them there and re-run. `not at the planned version after the update` names the harness and plugins whose CLI exited 0 without installing them; update them with that harness's own tooling and re-run.
**Rollback:** none for updates or pruning; restore the checkout revision and reinstall with the harness's own tooling.

### Upgrading from 0.4

0.5 changes selection and apply behavior. Before the first real apply:

1. **Empty selection now means nothing selected.** `harnesses = []` (YAML: `harnesses: []`) no longer auto-detects. Remove the key to keep auto-detection, or list the intended harnesses explicitly. An empty list may retire previously managed files; with pruning it removes all agents-installed CLIs.
2. **Apply may install software.** `install.enabled` defaults to `true` for explicitly selected harnesses with missing CLIs. Set `enabled = false` in `[install]` (YAML: `install: {enabled: false}`) to preserve file-only apply behavior. `install.method.<harness> = "none"` opts out per harness. Auto-detection never installs, and pre-existing CLIs are never adopted.
3. **One default config only.** Any combination of `config.toml`, `config.yaml` and `config.yml` in the config directory now fails discovery. Keep just one; follow [Switch to YAML](#switch-to-yaml) when migrating.
4. Run `agents check`, `agents harness status`, then `agents apply -n` and inspect CLI actions as well as file diffs before `agents apply`. Pruning remains off by default; enable it only with an explicit desired selection and after reviewing `agents apply -n -prune`.

### Upgrading from 0.2

0.3 is a standalone tool. What changed and what to do:

1. **Config location.** The config is `$XDG_CONFIG_HOME/agents/config.toml` (`~/.config/agents/config.toml`; `%APPDATA%\agents\config.toml` on Windows). Run `agents config init -print` for a starter, move your settings over, then `agents check`. `AGENTS_CONFIG` or `-file` points at another file.
2. **No project config.** A project-level `agents.toml` is no longer read. Move what it set into the user config (a profile or `[os.<goos>]` overlay if it is machine-specific).
3. **Registry checkout.** The plugin registry is now checked out at `<data>/registries/<owner>/<repo>` (set `plugins.registry = "owner/repo"`). Run `agents plugins update` once to create it; the old location is not read and can be removed.
4. **Tiers replace role-based models.** Declare tiers under `[models.tiers.<name>]` with one model id per harness, name the main one in `models.default` and map agents with `[models.assign]`. See [config.md](config.md#models).
5. **First apply.** Run `agents apply -n`, read the diff, then `agents apply`. It records the manifest, then removes the keys 0.2 left behind that 0.3 no longer writes (the one-time migration described under [`apply`](#apply)). Everything else in your native files is kept.
6. **Secrets in workspace files.** Workspace MCP files keep `${VAR}` references instead of expanded values; re-run `agents mcp sync` and commit nothing that holds a token.
