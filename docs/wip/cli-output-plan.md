# CLI output plan: pretty screens and `-json`

Status: implemented; the conventions now live in [docs/cli.md](../cli.md#output). This plan is kept as the record of the decisions. Scope: every command of `agents` gets a consistent human screen; `-json` where the data is worth scripting.

## 1. Inventory (observed on a temp XDG tree, `NO_COLOR=1`; `usage`, `plugins update` and `models sync` read from code, as they use network or credentials)

Legend: **pretty** = heading, colour, alignment; **semi** = colour but ad hoc; **plain** = bare text; JSON = `-json` exists today.

| Command | Today | JSON | Notes |
|---|---|---|---|
| `check` | semi: `✓ config ok` or one `mark finding` line per finding | yes (`{"findings"}`) | no heading, no summary count |
| `render` | semi: `# path (owner, format)` blue header, dim summary, raw body | no | output is file content by design; `-json` useful |
| `apply` / `apply -n` | semi: status + path per target, raw diff, install actions | no | exit code carries failure; no summary line |
| `harness` / `harness status` | **plain**: one space-joined header line, rows not aligned | yes | worst table in the tool |
| `harness install` / `remove` | plain progress lines to stdout/stderr | no | |
| `config show` | plain TOML with `#` comment header (correct: it is a file view) | yes (`-json`) | keep raw; only the header comments change |
| `config init` | semi: `✓ Detected harnesses`, `✓ Wrote` | no | `-print` is raw by design |
| `config schema` | raw JSON by design | n/a | leave |
| `config features` | plain tab-aligned matrix, no colour | yes | glyph colours (✓ green, - dim, planned yellow) missing |
| `prompt show` | raw text by design | no | leave |
| `prompt matrix` | plain `%-*s` rows, no header | no | table candidate, `-json` useful |
| `prompt check` | plain `✓`/`x`/`-` lines, no colour | no | share check renderer |
| `prompt edit` | interactive | n/a | leave |
| `mcp sync` | plain `status path` lines + diff | no | share apply renderer |
| `mcp add` | semi: `✓ added server` | no | |
| `models` (show) | pretty-ish: `catalog.WriteTerminal` (internal/catalog) | **no** | the user's example; needs JSON |
| `models tiers` | **plain**: tab-aligned, no colour, no heading | yes | |
| `models sync` | semi: `✓ synced`, `!` warnings | no | |
| `plugins` / `plugins list` | pretty (heading, glyphs, dim notes) | yes | reference style |
| `plugins update` | pretty, dry-run/✓/✗ steps | no | |
| `plugins prune` | pretty | no | |
| `usage` | pretty (heading, provider groups, bars) | **no** | the user's example; needs JSON |
| `doctor` | pretty (heading, grouped findings, suggestions) | yes | reference style |
| `version` / `help` | plain / pretty help tree | no | `version -json` cheap |

Summary: 3 already pretty (`plugins*`, `usage`, `doctor`), 2 raw-by-design groups to leave alone (`config show/schema`, `prompt show`, `render` body), the rest semi or plain. `-json` exists on 7 commands; missing and valuable on `usage`, `models`, `render`, `apply`, `mcp sync`, `prompt matrix/check`, `plugins update/prune`, `version`.

Observed inconsistencies to fix: headings exist on only some commands; three different glyph vocabularies (`✓/!/x/-`, `✓/✗/–`, status words); errors go to stderr as `err`, `error:` or `cmd: err`; empty states differ (`models tiers` prints a bare `TIER`); flag docs say `-json` in one place and `--json` elsewhere (Go `flag` accepts both).

## 2. Shared design (`internal/term`)

Today: `Style{B,M,R,G,Y,C,D,O}` escapes (empty when not a TTY, `NO_COLOR` or `TERM=dumb`), `Width`, `Pad`, `Table`, `Bar`, `Warn`. Keep all; extend, do not replace.

New, small, all pure functions writing to an `io.Writer` (testable with a hand-built `Style`):

- `Heading(w, title, meta)`: `agents <cmd> — <subtitle>` bold blue, dim meta on the right, blank line after. Replaces six hand-rolled copies.
- `Section(w, title)`: bold blue title, content indented two spaces; one blank line between sections.
- `KV(w, [][2]string)`: aligned `key  value` block with dim keys.
- `Table`: existing; add `TableOpts{MaxWidth, Align}` only if needed by `models`; truncate the last text column with `…` when wider than the terminal.
- Status glyphs, one vocabulary: `Style.OK` `✓` green, `Style.Warn` `!` yellow, `Style.Err` `✗` red, `Style.Skip` `–` dim, `Style.Info` `i` cyan. With colour off the glyph is unchanged (glyphs are not colour-only information). `NO_COLOR`: plain glyphs. ASCII fallback (`ok`, `!`, `x`, `-`) when `TERM=dumb` or the locale is not UTF-8: decision Q4.
- Width: `term.Cols(w, getenv)`: the real TTY width via `golang.org/x/term` (new dependency, decision 3) when `w` is a terminal, else `COLUMNS` when set, else 80; used only to truncate, never to wrap.
- Empty state: `Empty(w, "nothing to report")` renders `  ✓ nothing to report` or dim `  none`.
- Summary footer: `Summary(w, ok, warn, err)` `3 ok · 1 warning · 0 errors`, dim.

Rules for every pretty screen:

1. Heading, blank line, sections; at most two indentation levels.
2. Exactly one colour meaning per hue: blue structure, mauve identifiers (names, accounts), green ok, yellow warning, red error, cyan hint (the `· agents usage` next-step suffix), dim secondary.
3. Pretty output goes to stdout; diagnostics (warnings, errors) to stderr, unchanged. Strings from providers, cache or files keep passing through `sanitize`.
4. Raw-by-design outputs (`config show`, `config schema`, `prompt show`, `render` bodies, `init -print`) stay byte-stable.
5. Golden-file test per screen with `Style{}` (colour off) so tests read like the screen; one shared colour test per primitive in `internal/term` with a tagged `Style`.

## 3. `-json` convention

- Flag: `-json` boolean (matches the seven existing flags and the documented single-dash convention; `--json` works for free because Go `flag` accepts both). Same name everywhere, never `-format json`.
- stdout carries exactly one JSON document and nothing else: no colour, no prose, no progress. Indented 2 spaces, trailing newline, keys stable and `snake_case`. Diagnostics and warnings stay on stderr as text.
- Shape: an object, never a bare array, so fields can be added. Top-level lists are named (`findings`, `providers`, `harnesses`); additive changes only; a `schema_version` integer only where the payload is persisted or large (`usage`, `render`) and therefore likely parsed by other tools.
- Empty is `[]`, never `null` (`models tiers -json` prints `"harnesses": null` today: fix with a shared `nonNil` slice helper).
- Timestamps RFC 3339 UTC; durations as integer seconds; percentages as numbers 0-100; amounts as `{"value":…, "unit":…}`.
- Errors in `-json` mode: the process still fails with the same exit code (0 ok, 1 findings or failed operation, 2 usage error). A failure that stops the command before a document exists prints the text message on stderr only; stdout stays empty (decision 6). Findings are data, not errors: they appear inside the document and set exit 1 exactly as in text mode.
- Implementation: one helper `writeJSON(w io.Writer, v any) error` in `internal/cli/output.go` (indent, no HTML escaping, newline). Commands that already emit JSON move onto it without changing their shape (tests keep passing).
- Where JSON is not useful, the flag is not added: `help`, `prompt show/edit`, `config schema/show`-body, `harness install/remove` (progress), `mcp add`.

## 4. Per command: target screen and JSON

Sketches are colour-off. `⟨…⟩` marks dim text.

### `usage` (adds `-json`)

Screen unchanged except: heading via `Heading`, glyphs via the shared set, `Summary` omitted. JSON:

```json
{"schema_version":1,"generated_at":"…","providers":[
  {"provider":"anthropic","account":"…","plan":{"name":"Max","kind":"subscription"},
   "harnesses":["claude"],"status":"ok","stale":false,"fetched_at":"…","note":"",
   "limits":[{"name":"5h","scope":"account","used":{"value":42,"unit":"%"},"remaining":null,"cap":null,
              "percent":42,"resets_at":"…","hidden":false,"disabled":false,"note":""}]}]}
```

Built from `usg.Snapshot` after `sanitized`; the cache file already stores snapshots, so JSON reuses its model rather than a new one (struct tags on a view type in `internal/cli`, not on the cache type, to keep the cache format free). `-provider` applies to both modes. Cache and fetch notes go to stderr as today.

### `models` (adds `-json`), `models sync`, `models tiers`

```
agents models — tier list   ⟨catalog 2026-11-20 · arena 2026-11-18⟩

  frontier
    1  GPT-6 Luna            #12 text  #3 code   $15/M
    …
  ! untiered: …
```

Keep the existing `catalog.WriteTerminal` content; move its heading/section to `term`. JSON: `{"synced_at":…,"tiers":[{"name":"frontier","models":[{"id","name","provider","rank":{"text":12,"code":3},"price":{…}}]}],"untiered":[{"id","reason"}]}`. `models tiers`: add heading, colour tier names (mauve), `unsupported`/`session model` dim, wrap the agent table in a section; `-json` shape kept, empty slices fixed. `models sync`: sections `✓ synced 98 models`, warnings listed under `Warnings`; `-json`: `{"models":98,"arena":"…","untiered":[…],"stale":[…]}`.

### `harness status` (pretty; `-json` exists), `install`, `remove`

```
agents harness — CLI status

  HARNESS   SELECTED  SOURCE    VERSION  METHOD  PATH
  claude    ✓         detected  2.1.0    npm     /usr/local/bin/claude
  codex     –         —
```

Use `Table` (aligned, `—` for empty), green ✓ selected, dim for unselected rows; RECORDED_METHOD column only when it differs from METHOD (otherwise it is noise). Install/remove: per action a `✓/✗/[dry-run]` line like `plugins update`, ending with a count. No `-json` for install/remove.

### `apply`, `mcp sync` (adds `-json` to both), `render` (adds `-json`)

Shared result renderer used by `apply` and `mcp sync` (today two code paths):

```
agents apply   ⟨dry run⟩

  Harness CLIs
    ✓ claude 2.1.0 already installed
  Native files
    ~ updated   ~/.claude/settings.json      ⟨3 keys⟩
    + created   ~/.codex/config.toml
    = unchanged ~/.gemini/settings.json
    ✗ refused   ~/.x (symlink)
  ⟨diff, indented, + green / - red⟩

  2 changed · 1 unchanged · 1 refused
```

JSON: `{"dry_run":true,"targets":[{"path","owner","status","keys":[…],"diff":"…","error":""}],"install":[{"harness","action","status","error"}],"summary":{…}}`. `render -json`: `{"targets":[{"path","owner","format","managed_keys":[…],"content":"…"}]}` (content only with `-full`). Text diff colouring applies only when the style is on.

### `check` (pretty; `-json` exists), `prompt check`, `prompt matrix`

`check`: heading `agents check — <config path>`; findings grouped by severity under sections (`Errors`, `Warnings`, `Notes`) with `where` in mauve; footer `Summary`; `✓ config ok` stays for the clean case. Same renderer for `prompt check` (adds `-json`: `{"cells":[{"profile","harness","status","message"}]}`). `prompt matrix`: `Table` with header `PROFILE HARNESS LAYERS` (adds `-json`: `{"cells":[{"profile","harness","layers":[…]}]}`).

### `config features` (pretty; `-json` exists), `config init`

Features: keep matrix, add colour to cells (✓ green, `-` dim, `planned` yellow), dim header, a one-line legend. `config init`: `Heading`, then `KV` (`config`, `harnesses`, `format`) and a hint line `next: agents check`. `config show`: header comment lines only get `KV`-style alignment; body untouched. No JSON added (`show -json` exists).

### `plugins list` (reference), `plugins update`, `plugins prune` (add `-json`)

Move to the shared helpers without visible change, except: `update`/`prune` JSON `{"dry_run":…,"registry":{"action":"pulled|skipped|cloned","revision":"…"},"harnesses":[{"harness","status","changes":[…],"error":""}],"summary":{…}}` and `{"dry_run":…,"candidates":[{"path","harness","reason"}],"removed":[…]}`.

### `doctor` (reference), `version`, `help`

`doctor` moves onto `Heading`/`Section` helpers; output identical (its golden test is the regression guard). `version -json`: `{"version","commit","go","os","arch"}`. `help` untouched.

### Errors and usage messages

All fatal messages use `term.Style.Err` glyph form `✗ <cmd>: <message>` on stderr, one helper `d.fail(cmd, err)`; usage errors (exit 2) keep printing the help leaf. Single wording per class: `error:` prefix retired in favour of the glyph form. This touches many tests that assert stderr text; see risks.

## 5. Work split (one PR, one worktree, stacked commits; branch `feat/cli-output`)

Groundwork (committed first, by a worker, becomes the base for the rest): **U0**.

| Unit | Files (disjoint) | Depends | Checks |
|---|---|---|---|
| U0 groundwork | `internal/term/{heading,section,kv,glyph,width}.go` + tests; `internal/cli/output.go` (`writeJSON`, `nonNil`, `d.fail`) + `output_test.go`; golden helper `internal/cli/golden_test.go` (`-update` flag, `testdata/*.golden`) | none | `go test ./internal/term ./internal/cli` |
| U1 usage | `usage.go`, `usage_render.go`, `usage_render_test.go`, `usage_test.go`, `testdata/usage*.golden` | U0 | goldens, JSON test with `sanitize` regression (control chars absent in JSON strings) |
| U2 models | `models.go`, `models_tiers.go`, `internal/catalog/terminal*.go`, their tests | U0 | goldens, JSON empty-slice test |
| U3 harness | `harness.go`, `harness_test.go` | U0 | goldens |
| U4 apply/mcp/render | `apply.go`, `mcp.go`, `render.go`, their tests, shared `apply_render.go` | U0 | goldens for create/update/unchanged/refused, dry-run diff; JSON tests |
| U5 plugins | `plugins.go`, `plugins_update.go`, `plugins_check.go`, tests | U0 | existing tests stay green; new JSON tests |
| U6 check/prompt/config/version | `check.go`, `prompt.go`, `features.go`, `config_cmd.go`, `init.go`, `cli.go`, tests | U0 | goldens; JSON tests |
| U7 doctor | `doctor_render.go`, `doctor.go`, tests | U0 | doctor goldens unchanged (pure refactor) |
| U8 docs and help (last, after U1-U7) | `help.go`, `help_test.go`, `docs/cli.md`, `docs/README.md` if needed | U1-U7 | `help_test` drift, docs links |

U1-U7 touch disjoint files so they run in parallel, each in its own worktree from the U0 branch; U8 is serial because `help.go` and `docs/cli.md` are shared. The driver merges, runs `make check-fast` after every merge and `make check` once before ready. Order of value: U0, U1, U2 first (the user's examples); the rest follow in any order. If the PR is too large to review, cut after U2 and let the rest stack on top of it (each layer based on the one below) rather than splitting: all units share U0.

Tests:
- Pretty: golden file per screen with `Style{}` (colour off) and a fixed `now`; `-update` regenerates; tests also assert the same golden has no escape bytes.
- Colour: one test per `term` primitive with a tagged `Style` (as `TestWarn`/`TestTable` already do); one test that `NO_COLOR`, `TERM=dumb` and non-TTY writers give the empty `Style`.
- JSON: per command `json.Valid`, decode into the view type, assert stdout contains only that document, assert `[]` not `null`, assert exit code. A fitness test in `internal/arch` lists every command that registers a `-json` flag and requires a `docs/cli.md` mention (extends the "doc in the same commit" rule).
- Width: table truncation test at `COLUMNS=40`.

Docs (same commit as each unit, per AGENTS.md): `docs/cli.md` gets a new "Output" section (pretty vs `-json`, stdout/stderr, glyph meanings, `NO_COLOR`, JSON conventions of section 3) and a `-json` row per command; `docs/design.md` gets the "why one JSON convention" rationale; help leaf text mentions `-json` (leaf help is built from the parser, so it follows the flag definition). `docs/features.md` and the schema are untouched (no config key is added).

Risks:
- Changing error wording touches many stderr assertions; keep the error-format change as its own commit (end of U0 consumers) so it can be dropped.
- `render`/`apply` JSON carries file content and diffs, which may include secrets from `${ENV}` expansion: JSON follows exactly what text mode prints, nothing more; document it.
- `-json` payloads become a public contract: pre-1.0 per `semver` so additive-only is a convention, not a promise; say so in `docs/cli.md`.

## 5b. Scope addition: `render`, `prompt`, `config show` and the console audit

**TTY-only decoration.** `render`, `prompt show`, `prompt matrix`, `prompt check` and the `config show` header become clear screens when stdout is a terminal: a styled metadata block (blue heading, `KV` lines such as `owner`, `format`, `managed keys`, `profile`, `harness`, layers) and a section header above each raw body. When stdout is not a terminal (`Style` empty and writer not a TTY) the output is byte-identical to today's body-only output, so pipes and redirects stay copy-pasteable. The decision uses one new predicate `term.IsTTY(w)`; `NO_COLOR` alone removes colour but keeps the metadata block (only a non-TTY removes decoration). Bodies are never indented, coloured or wrapped. `-json` on `render` carries the metadata and the body as fields.

- `render`: per target `── <path> ──` header block (`owner`, `format`, managed-key summary), then the raw body.
- `prompt show`: header block (`profile`, `harness`, `layers` composed, byte count), then the raw text.
- `prompt matrix` / `prompt check`: heading, `Table` / grouped `✓ ! ✗` list, summary line (these are pure display, decorated on any writer like other tables).
- `config show`: the `# files/profile/harnesses` comment lines are already TOML-safe comments; on a TTY they become the `KV` block, off a TTY they stay as the same `#` lines (still a valid TOML file when piped).

**Console audit.** `grep fmt.Fprint*/Print*, os.Stdout/Stderr` over non-test code gives these owners; each is assigned to a unit or deliberately left raw.

| Owner | Disposition |
|---|---|
| `internal/cli/{models,models_tiers,plugins,plugins_update,harness,mcp,apply,render,prompt,init,config_cmd,check,features,usage,doctor,doctor_render,cli,usage_render}.go` | user-facing display: routed through `term` by U1-U7 as listed in section 5 |
| `internal/cli/help.go` | already a styled help tree; adopts `Heading`/`Section` only if it removes duplication (U8), output unchanged |
| `internal/catalog/{render,tier,catalog}.go` | `WriteTerminal` is display (U2); `tier.go`/`catalog.go` hits are `Errorf`/string building, left |
| `internal/doctor/*`, `internal/provider/provider.go`, `internal/harnesscli/*`, `internal/harness/codex.go`, `internal/apply/{diff,tomlspan}.go`, `internal/mcpsync`, `internal/pluginmgmt` | `fmt.Fprint*` here writes to builders, hashes or diff text, or returns errors, not to the console: the unit that owns the caller checks each hit and either moves the printing up into `internal/cli` (a package below `cli` must not import `term` styling decisions, `internal/arch`) or leaves it. U0 lists the verdict per file in the plan table |
| `internal/feature/markdown.go` | generates `docs/features.md`, machine output: left raw |
| `internal/apply/diff.go` | produces the diff text; colouring of `+`/`-` lines is done by the caller (U4) on a TTY only |
| `internal/term/*` | the helpers themselves |
| `cmd/agents` | no printing |

Deliberately raw (never decorated): `config schema`, `config init -print`, `-json` documents, the body of `render` and `prompt show`, `internal/feature/markdown.go`, diff text when not a TTY. A new `internal/arch` test fails when a non-test file under `internal/cli` writes to `d.Stdout`/`d.Stderr` with a hand-built ANSI escape instead of the `term` helpers.

Unit impact: U0 adds `term.IsTTY` and the arch test; U4 owns `render` header blocks; U6 owns `prompt` screens and `config show` header; U0 or the unit owning each package confirms the audit table rows marked "checks each hit".

## 6. Decisions (taken by the user)

1. Flag spelling: keep `-json` (`--json` also works).
2. Unify errors as `✗ cmd: msg`, as a separate commit.
3. Add `golang.org/x/term` for the terminal width (not the original recommendation).
4. ASCII glyphs only when `TERM=dumb`.
5. `schema_version` only on `usage`, `render` and `apply`.
6. No `{"error"}` on stdout: stderr text only (not the original recommendation).
7. `harness status` shows `RECORDED_METHOD` only when it differs; same for `prompt matrix` columns that carry no information.
8. One PR, commits per unit.
