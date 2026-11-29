package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/giocaizzi/agents/internal/apply"
	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/finding"
	"github.com/giocaizzi/agents/internal/harness"
	"github.com/giocaizzi/agents/internal/mcpsync"
	"github.com/giocaizzi/agents/internal/term"
)

type stringListFlag []string

func (s *stringListFlag) String() string {
	return strings.Join(*s, ", ")
}

func (s *stringListFlag) Set(val string) error {
	*s = append(*s, val)
	return nil
}

func (d Deps) runMCP(ctx context.Context, args []string) int {
	if len(args) == 0 {
		return d.usageFail("mcp", errors.New("missing subcommand (e.g. sync, add)"), "mcp", nil)
	}

	sub := args[0]
	rest := args[1:]

	switch sub {
	case "sync":
		return d.runMCPSync(ctx, rest)
	case commandAdd:
		return d.runMCPAdd(ctx, rest)
	case commandList:
		return d.runMCPList(ctx, rest)
	case commandShow:
		return d.runMCPShow(ctx, rest)
	case "help", "--help", "-h":
		return d.explicitHelp(ctx, append([]string{"mcp"}, rest...))
	default:
		return d.usageFail("mcp", fmt.Errorf("unknown subcommand: %s", sub), "mcp", nil)
	}
}

func (d Deps) runMCPSync(_ context.Context, args []string) int {
	fs := d.newFlags("mcp sync")
	cf := addConfigFlags(fs)
	dryRun := fs.Bool("n", false, "dry run: print the diff and write nothing")
	accountFlag := fs.String("account", "", "hostname account identifier; defaults to MCP_CONNECTOR_ACCOUNT")
	asJSON := fs.Bool("json", false, "print the result as JSON")

	if err := parseInterspersed(fs, args); err != nil {
		return d.parseFailure(fs, err)
	}
	if fs.NArg() > 1 {
		return d.usageFail("mcp sync", fmt.Errorf("takes at most one path, got %d", fs.NArg()), "mcp sync", fs)
	}

	r, err := d.loadConfig(cf)
	if err != nil {
		return d.mcpFailure("mcp sync", err)
	}
	if fs.NArg() == 1 {
		return d.syncMCPDir(r, fs.Arg(0), *accountFlag, *dryRun, *asJSON)
	}

	if findings := config.ValidateWorkspaces(r.Config, d.home(), d.Getenv, os.Stat); finding.HasErrors(findings) {
		return d.failFindings("mcp sync", findings, *asJSON)
	}
	plan, err := harness.RenderWorkspaces(r, d.harnessEnv(r))
	if err != nil {
		return d.mcpFailure("mcp sync", err)
	}
	return d.applyMCP(filepath.Join(r.Dirs.State, "apply.json"), plan.Targets, plan.Warnings, *dryRun, *asJSON)
}

// syncMCPDir writes the native MCP files of the harnesses selected in r from
// the .mcp.json in dir.
func (d Deps) syncMCPDir(r *config.Resolved, dir, account string, dryRun, asJSON bool) int {
	root, err := filepath.Abs(dir)
	if err != nil {
		return d.mcpFailure("mcp sync", fmt.Errorf("resolve %s: %w", dir, err))
	}
	if account == "" {
		account = d.Getenv("MCP_CONNECTOR_ACCOUNT")
	}
	f, err := os.Open(filepath.Join(root, mcpsync.SourceFilename)) //nolint:gosec // the directory comes from the user
	if err != nil {
		return d.mcpFailure("mcp sync", fmt.Errorf("open %s: %w", mcpsync.SourceFilename, err))
	}
	defer f.Close()
	src, err := mcpsync.ParseAndValidate(f, account)
	if err != nil {
		return d.mcpFailure("mcp sync", err)
	}

	selected := harness.Selected(r.Harnesses)
	names := make([]string, len(selected))
	for i, h := range selected {
		names[i] = string(h)
	}
	targets, warnings := harness.WorkspaceTargets(root, src.MCPServers, names, true)
	for i, w := range warnings {
		warnings[i] = root + ": " + w
	}
	return d.applyMCP(syncManifestPath(r.Dirs.State, root), targets, warnings, dryRun, asJSON)
}

// syncManifestPath is the manifest of one synced directory. It is separate
// from the apply manifest, so a full apply never retires what sync wrote.
func syncManifestPath(state, root string) string {
	sum := sha256.Sum256([]byte(root))
	return filepath.Join(state, "mcp-sync", hex.EncodeToString(sum[:])[:16]+".json")
}

// applyMCP applies targets through the apply engine and prints the shared
// result screen (or its -json document), with the diff on a dry run.
func (d Deps) applyMCP(statePath string, targets []apply.Target, warnings []string, dryRun, asJSON bool) int {
	d.printMCPWarnings(warnings)
	engine := apply.Engine{StatePath: statePath, DryRun: dryRun, Partial: true}
	results, err := engine.Run(targets)
	code := exitOK
	if err != nil {
		code = d.mcpFailure("mcp sync", err)
	}
	for _, res := range results {
		if res.Err != nil {
			d.mcpFailure("mcp sync", fmt.Errorf("%s: %w", res.Target.Path, res.Err))
		}
	}
	return max(code, d.emitApply(applyView{Cmd: "mcp sync", Dry: dryRun, Results: results}, asJSON))
}

// mcpFailure prints err for command cmd on stderr and returns the failure exit code.
func (d Deps) mcpFailure(cmd string, err error) int {
	return d.fail(cmd, err)
}

// printMCPWarnings reports, on stderr, settings a native target cannot represent.
func (d Deps) printMCPWarnings(warnings []string) {
	if len(warnings) == 0 {
		return
	}
	st := term.NewStyle(d.Stderr, d.Getenv)
	for _, w := range warnings {
		fmt.Fprintf(d.Stderr, "%swarning:%s %s\n", st.Y, st.O, w)
	}
}

func parseEnvFlags(envFlags []string) (map[string]string, error) {
	envMap := make(map[string]string)
	for _, e := range envFlags {
		k, v, found := strings.Cut(e, "=")
		if !found || k == "" {
			return nil, fmt.Errorf("invalid env format %q: expected KEY=value", e)
		}
		envMap[k] = v
	}
	return envMap, nil
}

func parseHeaderFlags(headerFlags []string) (map[string]string, error) {
	headerMap := make(map[string]string)
	for _, h := range headerFlags {
		k, v, found := strings.Cut(h, ":")
		if !found || strings.TrimSpace(k) == "" {
			return nil, fmt.Errorf("invalid header format %q: expected 'Header: Value'", h)
		}
		headerMap[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	return headerMap, nil
}

func buildAddOptions(name, cmdOrURL, typeFlag string, extraArgs []string, envMap, headerMap map[string]string) (mcpsync.AddOptions, error) {
	opts := mcpsync.AddOptions{
		Name:    name,
		Type:    typeFlag,
		Headers: headerMap,
		Env:     envMap,
	}

	switch typeFlag {
	case mcpsync.TransportHTTP:
		if len(extraArgs) > 0 {
			return opts, errors.New("unexpected extra arguments for HTTP server")
		}
		opts.URL = cmdOrURL
	case mcpsync.TransportStdio:
		opts.Command = cmdOrURL
		opts.Args = extraArgs
	default:
		if strings.HasPrefix(cmdOrURL, "http://") || strings.HasPrefix(cmdOrURL, "https://") {
			if len(extraArgs) > 0 {
				return opts, errors.New("unexpected extra arguments for HTTP server")
			}
			opts.Type = mcpsync.TransportHTTP
			opts.URL = cmdOrURL
		} else {
			opts.Type = mcpsync.TransportStdio
			opts.Command = cmdOrURL
			opts.Args = extraArgs
		}
	}

	return opts, nil
}

// writeAddedServer is the line mcp add prints once the source file changed.
func writeAddedServer(w io.Writer, st term.Style, name string) {
	fmt.Fprintf(w, "%s added server %q to %s\n", st.Glyph(term.OK), name, mcpsync.SourceFilename)
}

func (d Deps) runMCPAdd(_ context.Context, args []string) int {
	fs := d.newFlags("mcp add")
	typeFlag := fs.String("type", "", "transport type: stdio or http (auto-detected if omitted)")
	fs.StringVar(typeFlag, "t", "", "transport type alias")

	var envFlags stringListFlag
	fs.Var(&envFlags, "env", "environment variable in KEY=value format (repeatable)")
	fs.Var(&envFlags, "e", "env alias")

	var headerFlags stringListFlag
	fs.Var(&headerFlags, "header", "HTTP header in 'Header: Value' format (repeatable)")
	fs.Var(&headerFlags, "H", "header alias")

	dirFlag := fs.String("dir", ".", "workspace directory containing .mcp.json")
	noSyncFlag := fs.Bool("no-sync", false, "skip synchronizing native harness configuration files")
	accountFlag := fs.String("account", "", "account identifier for placeholder replacement")

	if err := fs.Parse(args); err != nil {
		return d.parseFailure(fs, err)
	}

	if fs.NArg() < 2 {
		return d.usageFail("mcp add", errors.New("requires <name> and <commandOrUrl>"), "mcp add", fs)
	}

	name := fs.Arg(0)
	cmdOrURL := fs.Arg(1)
	extraArgs := fs.Args()[2:]

	envMap, envErr := parseEnvFlags(envFlags)
	if envErr != nil {
		return d.failCode("mcp add", envErr, exitUsage)
	}

	headerMap, hdrErr := parseHeaderFlags(headerFlags)
	if hdrErr != nil {
		return d.failCode("mcp add", hdrErr, exitUsage)
	}

	opts, optErr := buildAddOptions(name, cmdOrURL, *typeFlag, extraArgs, envMap, headerMap)
	if optErr != nil {
		return d.failCode("mcp add", optErr, exitUsage)
	}

	if addErr := mcpsync.AddServer(*dirFlag, opts); addErr != nil {
		return d.fail("mcp add", addErr)
	}

	writeAddedServer(d.Stdout, term.NewStyle(d.Stdout, d.Getenv), name)
	if *noSyncFlag {
		return 0
	}
	fmt.Fprintln(d.Stdout)

	r, cfgErr := d.loadConfig(&configFlags{})
	if cfgErr != nil {
		return d.mcpFailure("mcp add", cfgErr)
	}
	return d.syncMCPDir(r, *dirFlag, *accountFlag, false, false)
}
