package cli

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/harness"
	"github.com/giocaizzi/agents/internal/pluginmgmt"
	"github.com/giocaizzi/agents/internal/term"
)

const (
	harnessAntigravity = "antigravity"
	harnessClaude      = "claude"
	harnessCodex       = "codex"
	harnessCopilot     = "copilot"
	harnessOMP         = "omp"
	harnessOpencode    = "opencode"
	harnessPi          = "pi"
	helpFlag           = "--help"
)

func (d Deps) runPlugins(ctx context.Context, args []string) int {
	if len(args) > 0 && (args[0] == "-h" || args[0] == helpFlag || args[0] == helpCmd) {
		return d.explicitHelp(ctx, append([]string{"plugins"}, args[1:]...))
	}
	subcmd := "list"
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		subcmd = args[0]
		rest = args[1:]
	}

	switch subcmd {
	case "list":
		return d.runPluginsList(ctx, rest)
	case verbUpdate:
		return d.runPluginsUpdate(ctx, rest)
	case "prune":
		return d.runPluginsPrune(ctx, rest)
	case commandShow:
		return d.runPluginsShow(ctx, rest)
	default:
		st := term.NewStyle(d.Stderr, d.Getenv)
		fmt.Fprintf(d.Stderr, "%sunknown plugins subcommand: %s%s\n", st.R, subcmd, st.O)
		d.printHelp(d.Stderr, "plugins", nil)
		return 2
	}
}

type pluginsCommonFlags struct {
	*configFlags

	harnessDir string
	harness    string
	dryRun     bool
	force      bool
	jsonOutput bool
	args       []string // positional arguments after the flags
}

func (d Deps) parsePluginsFlags(name string, args []string) (pluginsCommonFlags, error) {
	fs := d.newFlags(name)
	cf := addConfigFlags(fs)
	harnessDirFlag := fs.String("harness-dir", "", "registry checkout to use instead of the one under the data directory")
	harnessFlag := fs.String("harness", "", "target harness (antigravity, claude, codex, etc.)")
	dryRunFlag := fs.Bool("n", false, "dry-run mode (inspect only, do not modify)")
	dryRunLong := fs.Bool("dry-run", false, "dry-run mode")
	forceFlag := fs.Bool("f", false, "force mode")
	forceLong := fs.Bool("force", false, "force mode")
	jsonFlag := fs.Bool("json", false, "output JSON format")

	if err := fs.Parse(args); err != nil {
		d.parseFailure(fs, err)
		return pluginsCommonFlags{}, fmt.Errorf("parse %s flags: %w", name, err)
	}
	return pluginsCommonFlags{
		configFlags: cf,
		harnessDir:  *harnessDirFlag,
		harness:     *harnessFlag,
		dryRun:      *dryRunFlag || *dryRunLong,
		force:       *forceFlag || *forceLong,
		jsonOutput:  *jsonFlag,
		args:        fs.Args(),
	}, nil
}

// pluginSetup is the plugin manager with what it was built from.
type pluginSetup struct {
	mgr      pluginmgmt.Manager
	resolved *config.Resolved
	registry string // owner/repo, "" without a registry
	targets  []string
}

// loadPluginSetup builds the plugin manager from the resolved configuration.
// The checkout is the registry directory under the data directory unless
// -harness-dir names another.
func (d Deps) loadPluginSetup(flags pluginsCommonFlags) (pluginSetup, error) {
	r, err := d.loadConfig(flags.configFlags)
	if err != nil {
		return pluginSetup{}, err
	}
	c := &r.Config
	checkout := flags.harnessDir
	if checkout == "" {
		checkout = harness.RegistryDir(c, r.Dirs)
	}

	plugins := make(map[string][]string, len(c.Plugins.Enabled))
	for name := range c.Plugins.Enabled {
		plugins[name] = nil
	}
	for _, h := range r.Harnesses {
		for name, on := range harness.PluginStates(c, h) {
			if on {
				plugins[name] = append(plugins[name], string(h))
			}
		}
	}
	standalone := make(map[string]pluginmgmt.Standalone, len(c.Plugins.Standalone)+len(c.Plugins.External))
	for _, table := range []map[string]config.StandalonePlugin{c.Plugins.Standalone, c.Plugins.External} {
		for name, sp := range table {
			standalone[name] = pluginmgmt.Standalone{Source: sp.Source, Path: sp.Path, Harnesses: sp.Harnesses, Version: sp.Version}
		}
	}

	targets := make([]string, 0, len(r.Harnesses))
	for _, h := range r.Harnesses {
		if slices.Contains(pluginmgmt.DefaultHarnessOrder(), string(h)) {
			targets = append(targets, string(h))
		}
	}
	targets = pluginmgmt.SortHarnesses(targets)
	if flags.harness != "" {
		targets = []string{flags.harness}
	}

	return pluginSetup{
		mgr: pluginmgmt.Manager{
			HarnessDir: checkout,
			HomeDir:    d.home(),
			ConfigHome: d.Getenv("XDG_CONFIG_HOME"),
			Namespace:  harness.MarketplaceName(c),
			Plugins:    plugins,
			Standalone: standalone,
		},
		resolved: r,
		registry: c.Plugins.Registry,
		targets:  targets,
	}, nil
}

func buildPluginRow(p pluginmgmt.PluginInfo, harnesses []string, st term.Style) ([]string, bool, bool) {
	up := p.UpstreamVersion
	if up == "" {
		up = "—"
	}
	nameStr := st.M + p.Name + st.O
	if p.IsStandalone {
		nameStr += st.D + " *" + st.O
	}
	upCell := st.D + up
	if p.UpstreamStale {
		upCell += " ?"
	}
	row := []string{nameStr, upCell + st.O}
	isStale := false
	isMissing := false
	for _, h := range harnesses {
		state := p.State(h)
		v := p.Installed[h]
		switch state {
		case pluginmgmt.StateOK:
			row = append(row, st.Glyph(term.OK)+" "+st.G+v+st.O)
		case pluginmgmt.StateStale:
			isStale = true
			row = append(row, st.Y+"↑ "+v+st.O)
		case pluginmgmt.StateMissing:
			isMissing = true
			row = append(row, st.Glyph(term.Err)+" "+st.R+"missing"+st.O)
		case pluginmgmt.StateDisabled:
			row = append(row, st.D+"—"+st.O)
		}
	}
	return row, isStale, isMissing
}

func (d Deps) runPluginsList(ctx context.Context, args []string) int {
	st := term.NewStyle(d.Stdout, d.Getenv)
	flags, err := d.parsePluginsFlags("plugins list", args)
	if err != nil {
		return d.flagFail(err)
	}

	setup, err := d.loadPluginSetup(flags)
	if err != nil {
		fmt.Fprintf(d.Stderr, "plugins: %v\n", err)
		return 1
	}
	mgr := setup.mgr

	list := mgr.ListPlugins(ctx)

	if flags.jsonOutput {
		if encodeErr := writeJSON(d.Stdout, nonNil(list)); encodeErr != nil {
			fmt.Fprintf(d.Stderr, "json encode: %v\n", encodeErr)
			return 1
		}
		return 0
	}

	st.Heading(d.Stdout, "plugins", "harness plugin status and lifecycle", "")

	harnesses := setup.targets

	upstreamStale := slices.ContainsFunc(list, func(p pluginmgmt.PluginInfo) bool { return p.UpstreamStale })
	staleCount, missingCount := d.printPluginMatrix(st, list, harnesses)

	if staleCount > 0 || missingCount > 0 {
		st.Warn(d.Stdout, fmt.Sprintf("%d plugin(s) stale or missing: run `agents plugins update`", staleCount+missingCount))
	}
	if upstreamStale {
		st.Warn(d.Stdout, fmt.Sprintf("upstream unreachable: versions read from the local checkout at %s may be out of date", mgr.HarnessDir))
	}
	if staleCount == 0 && missingCount == 0 {
		d.printUpToDate(st, len(list), len(harnesses), upstreamStale)
	}

	return 0
}

// printPluginMatrix renders the plugin by harness table and returns how many
// plugins are stale and how many are missing on at least one harness.
func (d Deps) printPluginMatrix(st term.Style, list []pluginmgmt.PluginInfo, harnesses []string) (stale, missing int) {
	headers := make([]string, 0, 2+len(harnesses))
	headers = append(headers, "PLUGIN", "UPSTREAM")
	for _, h := range harnesses {
		headers = append(headers, strings.ToUpper(h))
	}

	rows := make([][]string, 0, len(list))
	for _, p := range list {
		row, isStale, isMissing := buildPluginRow(p, harnesses, st)
		if isStale {
			stale++
		}
		if isMissing {
			missing++
		}
		rows = append(rows, row)
	}

	st.Table(d.Stdout, headers, rows)
	fmt.Fprintln(d.Stdout)
	if slices.ContainsFunc(list, func(p pluginmgmt.PluginInfo) bool { return p.IsStandalone }) {
		fmt.Fprintf(d.Stdout, "  %s* standalone external plugin%s\n\n", st.D, st.O)
	}
	return stale, missing
}

// printUpToDate reports that nothing is stale or missing. When upstream was
// unreachable it cannot claim the plugins are current, so the line is neutral.
func (d Deps) printUpToDate(st term.Style, plugins, harnesses int, upstreamStale bool) {
	if upstreamStale {
		fmt.Fprintf(d.Stdout, "  %sno newer version found in the local checkout%s\n", st.D, st.O)
		return
	}
	fmt.Fprintf(d.Stdout, "  %s all %d plugins up to date across %d configured harnesses\n", st.Glyph(term.OK), plugins, harnesses)
}

// pruneCandidateView is one prune candidate in the -json document.
type pruneCandidateView struct {
	Path    string `json:"path"`
	Harness string `json:"harness"`
	Reason  string `json:"reason"`
}

// pruneView is the -json document of plugins prune.
type pruneView struct {
	DryRun     bool                 `json:"dry_run"`
	Candidates []pruneCandidateView `json:"candidates"`
	Removed    []string             `json:"removed"`
}

func (d Deps) runPluginsPrune(_ context.Context, args []string) int {
	flags, err := d.parsePluginsFlags("plugins prune", args)
	if err != nil {
		return d.flagFail(err)
	}

	setup, err := d.loadPluginSetup(flags)
	if err != nil {
		fmt.Fprintf(d.Stderr, "plugins: %v\n", err)
		return 1
	}
	mgr := setup.mgr

	candidates, err := mgr.FindPruneCandidates()
	if err != nil {
		fmt.Fprintf(d.Stderr, "prune search: %v\n", err)
		return 1
	}

	// In -json mode the screen goes nowhere: stdout holds only the document.
	out := d
	if flags.jsonOutput {
		out.Stdout = io.Discard
	}
	st := term.NewStyle(out.Stdout, d.Getenv)
	st.Heading(out.Stdout, "plugins prune", "clean obsolete plugin caches", "")

	var removed []string
	switch {
	case len(candidates) == 0:
		st.Empty(out.Stdout, "nothing to prune")
	case flags.dryRun:
		for _, c := range candidates {
			fmt.Fprintf(out.Stdout, "  %s[dry-run]%s would remove %s (%s, %s)\n", st.D, st.O, c.Path, c.Harness, c.Reason)
		}
		fmt.Fprintf(out.Stdout, "\n  %s found %d prune candidate(s) (dry-run, no changes made)\n", st.Glyph(term.Warn), len(candidates))
	default:
		removed, err = mgr.Prune(candidates)
		if err != nil {
			fmt.Fprintf(d.Stderr, "prune error: %v\n", err)
			return 1
		}
		for _, p := range removed {
			fmt.Fprintf(out.Stdout, "  %s removed %s\n", st.Glyph(term.OK), p)
		}
		fmt.Fprintf(out.Stdout, "\n  %s pruned %d obsolete plugin cache(s)\n", st.Glyph(term.OK), len(removed))
	}

	if flags.jsonOutput {
		view := pruneView{DryRun: flags.dryRun, Candidates: []pruneCandidateView{}, Removed: nonNil(removed)}
		for _, c := range candidates {
			view.Candidates = append(view.Candidates, pruneCandidateView{Path: c.Path, Harness: c.Harness, Reason: c.Reason})
		}
		if err := writeJSON(d.Stdout, view); err != nil {
			return d.fail("plugins prune", err)
		}
	}
	return 0
}
