<div align="center">

# agents

**One config file for every AI coding harness.**  
Write native settings, instructions, plugins, MCP servers and model tiers for Claude Code, Copilot CLI, VS Code, Codex, opencode, pi, oh-my-pi and Antigravity, and track provider usage.

[![Release](https://img.shields.io/github/v/release/giocaizzi/agents?sort=semver)](https://github.com/giocaizzi/agents/releases/latest)
[![CI](https://github.com/giocaizzi/agents/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/giocaizzi/agents/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

<p align="center">
  <img src="docs/assets/showcase.png" alt="agents showcase: multi-provider quota tracking and health diagnostics" width="880">
</p>

</div>

Each AI coding harness has its own settings format, permission syntax, instruction file, plugin mechanism and MCP wiring. `agents` is a standalone command-line tool: it reads one TOML or YAML file, installs missing explicitly selected harness CLIs, and writes the native settings, MCP servers, rules, instructions, plugins and model choices of every harness you use. It merges only the keys it manages, so the rest of each file stays yours, and it previews CLI actions and file diffs before changing anything.

## Highlights

- **One config**: permissions, models, UI, voice, telemetry, language servers, plugins and MCP servers in a single schema-checked TOML or YAML file, layered by OS and profile. See the [configuration reference](docs/config.md).
- **Safe apply**: only the keys `agents` wrote are ever removed, comments and key order are kept, `agents apply -n` diffs (secrets redacted), symlinked targets are refused, unchanged files are left alone.
- **Harness CLI lifecycle**: install missing selected CLIs and optionally prune only those agents installed. User-installed CLIs and harness config homes stay yours; VS Code is detect-only. See [install methods](docs/install.md).
- **Layered instructions**: Markdown templates composed per profile and harness.
- **Model tiers**: free-named tiers with one model id per harness, assigned to agents; plugins keep owning the agent roles.
- **Workspace MCP sync**: write each project's native MCP files, with pre-registered OAuth clients.
- **Usage and health**: live provider quota (`agents usage`) and advice on model drift and capacity (`agents doctor`).

Supported harnesses: Claude Code, Copilot CLI, VS Code, Codex, opencode, pi, oh-my-pi (`omp`) and Antigravity. What each one receives is in the [feature matrix](docs/features.md).

## Install

Download the binary for macOS, Linux or Windows from the [latest release](https://github.com/giocaizzi/agents/releases/latest) and put it on your `PATH`. Or build it:

```sh
go install github.com/giocaizzi/agents/cmd/agents@latest   # into $(go env GOPATH)/bin
make install                                               # from a clone: ~/.local/bin/agents
```

## Quickstart

```sh
agents config init   # starter config.toml; use -format yaml instead for config.yaml
# edit the printed path; list the harnesses you want, including missing ones
agents check         # validate the config
agents apply -n      # preview CLI installs and file diffs; change nothing
agents apply         # install missing selected CLIs, then write native files
agents harness status # inspect CLI sources, paths, versions and methods
```

A minimal `config.toml`:

```toml
#:schema https://raw.githubusercontent.com/giocaizzi/agents/main/schema/config.schema.json
schema_version = 1
harnesses = ["claude", "codex"]

[permissions]
deny_command_prefixes = ["sudo"]

[models]
default = "main"
[models.tiers.main]
claude = "claude-sonnet-4-5"
codex = "gpt-5"

[mcp.servers.docs]
url = "https://mcp.example.com/mcp"
```

The config lives in `$XDG_CONFIG_HOME/agents` (default `~/.config/agents`; `%APPDATA%\agents` on Windows). Keep one of `config.toml`, `config.yaml` or `config.yml`. Drop `harnesses` to auto-detect existing homes without installing CLIs; `harnesses = []` selects nothing. Set `enabled = false` in `[install]` to disable automatic CLI installation.

For YAML, start with `agents config init -format yaml` instead of the TOML starter:

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/giocaizzi/agents/main/schema/config.schema.json
schema_version: 1
harnesses: [claude, codex]
permissions:
  deny_command_prefixes: [sudo]
```

To install a CLI without changing selection, run `agents harness install -n codex`, then `agents harness install codex`. Choose methods per harness with `install.method.<harness>`; prerequisites and platform defaults are in [install.md](docs/install.md). Safe removal and pruning procedures are in the [CLI runbooks](docs/cli.md#remove-a-harness).

## Commands

| Command | Does |
|---|---|
| `check` | validate the config (`-live` also compares the native files) |
| `render`, `apply` | print native targets or install CLIs and write files (`apply -n` previews; `-prune` removes deselected agents-installed CLIs) |
| `config` | inspect (`show`), scaffold (`init`), JSON Schema (`schema`) and feature matrix (`features`) |
| `harness` | CLI status, explicit install and install-state-only removal; `show` also lists the native files and settings a harness reads from the current directory |
| `prompt` | edit, show and check instruction layers |
| `mcp sync`, `mcp add` | write workspace MCP files |
| `mcp list`, `mcp show` | list MCP servers, including the native files each harness reads from the current directory and which one wins |
| `plugins` | list, update and prune plugins |
| `models`, `usage`, `doctor` | model tiers and catalog, provider quota, advice |

`agents help <command>` shows the arguments and flags of each; the runbooks are in [docs/cli.md](docs/cli.md).

## Documentation

- [Documentation index](docs/README.md)
- [CLI reference and runbooks](docs/cli.md): commands, setup, installing/removing CLIs, switching to YAML, recovering from drift, upgrading from 0.4 or 0.2
- [Configuration reference](docs/config.md): every key, precedence, directories
- [Feature matrix](docs/features.md): which key each harness supports
- [Design](docs/design.md): the decisions behind the tool

## License

[MIT](LICENSE) © Giorgio Caizzi
