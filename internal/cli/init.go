package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/term"
)

// starterConfig is the starter file; the verbs are the schema id and the
// harnesses array.
const starterConfig = `#:schema %s
schema_version = 1
harnesses = %s

# Everything below is an example: uncomment and adapt.

# Select a profile (a machine fact) and give it instruction layers.
# profile = "work"
# [profiles.work]
# instructions = ["core"]

# Instruction layers are files in the instructions directory.
# [instructions.layers.core]
# file = "core.md"

# Model tiers hold one native model id per harness; assign tiers to agents.
# [models]
# default = "main"
# [models.tiers.main]
# claude = "claude-sonnet-4-5"
# [models.assign]
# "acme/*" = "main"

# MCP servers: exactly one of url or command.
# [mcp.servers.docs]
# url = "https://mcp.example.com/mcp"
`

const starterYAMLConfig = `# yaml-language-server: $schema=%s
schema_version: 1
harnesses: %s

# Everything below is an example: uncomment and adapt.

# Select a profile (a machine fact) and give it instruction layers.
# profile: "work"
# profiles:
#   work:
#     instructions: ["core"]

# Instruction layers are files in the instructions directory.
# instructions:
#   layers:
#     core:
#       file: "core.md"

# Model tiers hold one native model id per harness; assign tiers to agents.
# models:
#   default: "main"
#   tiers:
#     main:
#       claude: "claude-sonnet-4-5"
#   assign:
#     "acme/*": "main"

# MCP servers: exactly one of url or command.
# mcp:
#   servers:
#     docs:
#       url: "https://mcp.example.com/mcp"
`

func (d Deps) runInit(_ context.Context, args []string) int {
	flags := d.newFlags(commandConfig + " " + commandInit)
	cf := addConfigFlags(flags)
	flags.Lookup("format").Usage = "starter file format: toml or yaml (.yaml or .yml paths imply yaml)"
	force := flags.Bool("force", false, "overwrite an existing config file")
	printOnly := flags.Bool("print", false, "write the starter file to stdout and touch nothing")
	if err := flags.Parse(args); err != nil {
		return d.parseFailure(flags, err)
	}
	st := term.NewStyle(d.Stdout, d.Getenv)

	target, format, err := d.initTarget(cf)
	if err != nil {
		fmt.Fprintln(d.Stderr, err)
		return exitUsage
	}
	if !*printOnly {
		if conflictErr := initConflict(target); conflictErr != nil {
			fmt.Fprintln(d.Stderr, conflictErr)
			return exitFindings
		}
	}

	if !*printOnly && !*force {
		if _, statErr := os.Stat(target); statErr == nil {
			fmt.Fprintf(d.Stdout, "%s already exists; use -force to overwrite it\n", target)
			return exitOK
		}
	}

	hs, err := d.detectHarnesses(target)
	if err != nil {
		fmt.Fprintf(d.Stderr, "%s%v%s\n", st.R, err, st.O)
		return exitFindings
	}
	content := starterContent(hs, format)
	if *printOnly {
		fmt.Fprint(d.Stdout, content)
		return exitOK
	}

	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		fmt.Fprintf(d.Stderr, "%screate directory: %v%s\n", st.R, err, st.O)
		return exitFindings
	}
	if err := os.WriteFile(target, []byte(content), 0o600); err != nil {
		fmt.Fprintf(d.Stderr, "%swrite %s: %v%s\n", st.R, target, err, st.O)
		return exitFindings
	}
	st.Heading(d.Stdout, "config init", "wrote the starter config", "")
	harnesses := strings.Join(hs, ", ")
	if harnesses == "" {
		harnesses = "none detected"
	}
	st.KV(d.Stdout, [][2]string{
		{"config", st.M + sanitize(target) + st.O},
		{"harnesses", st.M + sanitize(harnesses) + st.O},
		{"format", format},
	})
	fmt.Fprintf(d.Stdout, "\n  %snext: agents check%s\n", st.C, st.O)
	return exitOK
}

// initTarget resolves the starter's path and format without reading a config.
func (d Deps) initTarget(cf *configFlags) (string, string, error) {
	switch cf.format {
	case configFormatTOML, configFormatYAML:
	default:
		return "", "", fmt.Errorf("config init: unknown format %q; want toml or yaml", cf.format)
	}
	target := d.Getenv("AGENTS_CONFIG")
	if cf.file != "" && cf.file != stdinPath {
		target = cf.file
	}
	format := cf.format
	switch strings.ToLower(filepath.Ext(target)) {
	case ".yaml", ".yml":
		format = configFormatYAML
	default:
		if target != "" && format == configFormatYAML {
			return "", "", fmt.Errorf("config init: -format yaml conflicts with path %q; use a .yaml or .yml extension", target)
		}
	}
	if target == "" {
		dirs := config.ResolveDirs(d.Getenv, d.GOOS, d.home())
		target = filepath.Join(dirs.Config, "config."+format)
	}
	return target, format, nil
}

// initConflict prevents creating ambiguous default config files, even with -force.
func initConflict(target string) error {
	for _, name := range []string{"config.toml", "config.yaml", "config.yml"} {
		other := filepath.Join(filepath.Dir(target), name)
		if other == filepath.Clean(target) {
			continue
		}
		if _, err := os.Stat(other); err == nil {
			return fmt.Errorf("config init: %s conflicts with %s; keep one", target, other)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("config init: inspect conflicting config: %w", err)
		}
	}
	return nil
}

// detectHarnesses lists the harnesses whose home exists, ignoring the target
// and default config files so that -force and -print detect afresh.
func (d Deps) detectHarnesses(target string) ([]string, error) {
	dirs := config.ResolveDirs(d.Getenv, d.GOOS, d.home())
	r, err := config.Load(config.Options{
		Getenv: func(k string) string {
			switch k {
			case "AGENTS_CONFIG", "AGENTS_HARNESSES", "AGENTS_PROFILE":
				return ""
			}
			return d.Getenv(k)
		},
		GOOS: d.GOOS,
		Home: d.home(),
		Stat: func(p string) (fs.FileInfo, error) {
			if p == target {
				return nil, fs.ErrNotExist
			}
			return os.Stat(p)
		},
		ReadFile: func(p string) ([]byte, error) {
			if p == target {
				return nil, fs.ErrNotExist
			}
			if filepath.Dir(p) == dirs.Config {
				switch filepath.Base(p) {
				case "config.toml", "config.yaml", "config.yml":
					return nil, fs.ErrNotExist
				}
			}
			return os.ReadFile(p) //nolint:gosec // config paths come from the user
		},
	})
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("detect harnesses: %w", err)
	}
	out := make([]string, 0, len(r.Harnesses))
	for _, h := range r.Harnesses {
		out = append(out, string(h))
	}
	return out, nil
}

func starterContent(hs []string, format string) string {
	quoted := make([]string, 0, len(hs))
	for _, h := range hs {
		quoted = append(quoted, strconv.Quote(h))
	}
	template := starterConfig
	if format == configFormatYAML {
		template = starterYAMLConfig
	}
	return fmt.Sprintf(template, config.SchemaID, "["+strings.Join(quoted, ", ")+"]")
}
