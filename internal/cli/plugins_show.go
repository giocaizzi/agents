package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/giocaizzi/agents/internal/pluginmgmt"
	"github.com/giocaizzi/agents/internal/term"
	usg "github.com/giocaizzi/agents/internal/usage"
)

// pluginsRegistryView is the registry checkout in the plugins show -json document.
type pluginsRegistryView struct {
	Source       string     `json:"source"`
	Checkout     string     `json:"checkout"`
	Revision     string     `json:"revision"`
	LastPulledAt *time.Time `json:"last_pulled_at"`
}

// pluginsShowView is the -json document of plugins show without a name.
type pluginsShowView struct {
	Config   sectionView         `json:"config"`
	Registry pluginsRegistryView `json:"registry"`
}

// pluginShowView is the -json document of plugins show with a name; plugin has
// the fields of its plugins list -json entry.
type pluginShowView struct {
	Plugin pluginmgmt.PluginInfo `json:"plugin"`
	Config sectionView           `json:"config"`
}

func (d Deps) runPluginsShow(ctx context.Context, args []string) int {
	return d.pluginsShow(ctx, args, execRunner, time.Now)
}

// pluginsShow is runPluginsShow with the command runner and the clock injected.
func (d Deps) pluginsShow(ctx context.Context, args []string, run runner, now func() time.Time) int {
	const cmd = "plugins show"
	flags, err := d.parsePluginsFlags(cmd, args)
	if err != nil {
		return d.flagFail(err)
	}
	if len(flags.args) > 1 {
		return d.failCode(cmd, fmt.Errorf("takes at most one plugin name, got %d", len(flags.args)), exitUsage)
	}
	setup, err := d.loadPluginSetup(flags)
	if err != nil {
		return d.fail(cmd, err)
	}
	rows, err := sectionRows(setup.resolved, "plugins", nil)
	if err != nil {
		return d.fail(cmd, err)
	}
	st := term.NewStyle(d.Stdout, d.Getenv)

	if len(flags.args) == 1 {
		return d.showPlugin(ctx, st, setup, flags, flags.args[0], rows)
	}

	reg := pluginsRegistryView{Source: setup.registry, Checkout: setup.mgr.HarnessDir}
	if reg.Checkout != "" {
		if _, statErr := os.Stat(reg.Checkout); statErr == nil {
			if out, runErr := run(ctx, gitBin, "-C", reg.Checkout, "rev-parse", "HEAD"); runErr == nil {
				reg.Revision = strings.TrimSpace(string(out))
			}
		}
	}
	if setup.registry != "" {
		stamp := filepath.Join(setup.resolved.Dirs.State, "registries", filepath.FromSlash(setup.registry)+".pulled")
		if info, statErr := os.Stat(stamp); statErr == nil {
			t := info.ModTime().UTC()
			reg.LastPulledAt = &t
		}
	}

	if flags.jsonOutput {
		if err := writeJSON(d.Stdout, pluginsShowView{Config: newSectionView("plugins", rows), Registry: reg}); err != nil {
			return d.fail(cmd, err)
		}
		return 0
	}

	st.Heading(d.Stdout, cmd, "plugin configuration and registry checkout", "")
	renderSection(d.Stdout, st, "Config", rows, "plugins")
	fmt.Fprintln(d.Stdout)
	st.Section(d.Stdout, "Registry")
	pull := "never"
	if reg.LastPulledAt != nil {
		pull = usg.HumanDuration(now().Sub(*reg.LastPulledAt)) + " ago"
	}
	indent(d.Stdout, func(w io.Writer) {
		st.KV(w, [][2]string{
			{kvSource, dashDim(st, reg.Source)},
			{"checkout", dashDim(st, sanitize(reg.Checkout))},
			{"revision", dashDim(st, sanitize(reg.Revision))},
			{"last pull", pull},
		})
	})
	return 0
}

// showPlugin renders the detail of one plugin: what plugins list shows for it
// and the config rows that name it.
func (d Deps) showPlugin(ctx context.Context, st term.Style, setup pluginSetup, flags pluginsCommonFlags, name string, rows []sectionRow) int {
	const cmd = "plugins show"
	list := setup.mgr.ListPlugins(ctx)
	i := slices.IndexFunc(list, func(p pluginmgmt.PluginInfo) bool { return p.Name == name })
	if i < 0 {
		return d.fail(cmd, fmt.Errorf("unknown plugin %q: run `agents plugins list` to see the configured plugins", sanitize(name)))
	}
	p := list[i]
	mine := make([]sectionRow, 0, len(rows))
	for _, r := range rows {
		if slices.Contains(strings.Split(r.Key, "."), name) {
			mine = append(mine, r)
		}
	}

	if flags.jsonOutput {
		if err := writeJSON(d.Stdout, pluginShowView{Plugin: p, Config: newSectionView("plugins", mine)}); err != nil {
			return d.fail(cmd, err)
		}
		return 0
	}

	kind := "registry"
	if p.IsStandalone {
		kind = "standalone"
	}
	upstream := dashDim(st, p.UpstreamVersion)
	if p.UpstreamStale {
		upstream += " ?"
	}
	st.Heading(d.Stdout, cmd, sanitize(p.Name), "")
	st.Section(d.Stdout, "Plugin")
	indent(d.Stdout, func(w io.Writer) {
		st.KV(w, [][2]string{
			{"kind", kind},
			{kvSource, dashDim(st, sanitize(p.Source))},
			{"upstream", upstream},
		})
	})
	fmt.Fprintln(d.Stdout)
	st.Section(d.Stdout, "Harnesses")
	trows := make([][]string, 0, len(setup.targets))
	for _, h := range setup.targets {
		state, installed := "disabled", "—"
		switch p.State(h) {
		case pluginmgmt.StateOK:
			state = st.Glyph(term.OK) + " ok"
		case pluginmgmt.StateStale:
			state = "↑ stale"
		case pluginmgmt.StateMissing:
			state = st.Glyph(term.Err) + " missing"
		case pluginmgmt.StateDisabled:
		}
		if v := p.Installed[h]; v != "" {
			installed = sanitize(v)
		}
		trows = append(trows, []string{h, state, installed})
	}
	tiersTable(d.Stdout, st, []string{strings.ToUpper(commandHarness), "STATE", "INSTALLED"}, trows)
	fmt.Fprintln(d.Stdout)
	renderSection(d.Stdout, st, "Config", mine, "plugins")
	return 0
}
