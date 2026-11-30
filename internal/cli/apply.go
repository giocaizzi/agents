package cli

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/giocaizzi/agents/internal/apply"
	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/finding"
	"github.com/giocaizzi/agents/internal/harnesscli"
)

// runApply installs selected CLIs, writes native files, then prunes retired CLIs.
func (d Deps) runApply(ctx context.Context, args []string) int {
	fs := d.newFlags(commandApply)
	cf := addConfigFlags(fs)
	dry := fs.Bool("n", false, "dry run: print the diff and write nothing")
	prune := fs.Bool(commandPrune, false, "remove agents-installed CLIs the config file no longer selects (refused with -harnesses or AGENTS_HARNESSES)")
	asJSON := fs.Bool("json", false, "print the result as JSON")
	if err := parseInterspersed(fs, args); err != nil {
		return d.parseFailure(fs, err)
	}
	r, err := d.loadConfig(cf)
	if err != nil {
		return d.fail(fs.Name(), err)
	}
	if findings := d.validate(r); finding.HasErrors(findings) {
		return d.failFindings(commandApply, findings, *asJSON)
	}
	plan, err := d.renderPlan(r)
	for _, w := range plan.Warnings {
		fmt.Fprintf(d.Stderr, "warning: %s\n", w)
	}
	for _, n := range plan.Notes {
		fmt.Fprintf(d.Stderr, "note: %s\n", n)
	}
	if err != nil {
		return d.fail(fs.Name(), err)
	}

	installState, err := harnesscli.LoadState(filepath.Join(r.Dirs.State, harnesscli.StateFile))
	if err != nil {
		return d.fail(fs.Name(), err)
	}
	in, ex := d.installInputs(r), d.Installer
	in.Prune = in.Prune || *prune
	actions, findings := harnesscli.PlanApply(in, harnesscli.Probe(ctx, ex, in, installState), installState)
	view := applyView{Cmd: commandApply, Dry: *dry}
	view.Install = d.installFindingRows(findings)
	view.Install = append(view.Install, d.runInstallRows(ctx, ex, in, installState, harnesscli.Phase(actions, false), *dry)...)

	results, err := fileEngine(r, *dry).Run(plan.Targets)
	code := exitOK
	if err != nil {
		d.fail(fs.Name(), err)
		code = exitFindings
	}
	for _, res := range results {
		if res.Err != nil {
			fmt.Fprintf(d.Stderr, "%s: %v\n", res.Target.Path, res.Err)
		}
	}
	view.Results = results
	view.Install = append(view.Install, d.runInstallRows(ctx, ex, in, installState, harnesscli.Phase(actions, true), *dry)...)
	return max(code, d.emitApply(view, *asJSON))
}

// narrowedRun reports a run whose harnesses come from -harnesses or
// AGENTS_HARNESSES: a filter on the run, not a new selection. Only the config
// file and its OS and profile overlays select persistently.
func narrowedRun(r *config.Resolved) bool {
	switch r.Origin["harnesses"] {
	case "flag -harnesses", "env AGENTS_HARNESSES":
		return true
	}
	return false
}

// fileEngine is the apply engine for the native files of r. A narrowed run
// (-harnesses or AGENTS_HARNESSES) retires only the files of the harnesses it covers and leaves
// the others' files and manifest entries alone.
func fileEngine(r *config.Resolved, dry bool) apply.Engine {
	e := apply.Engine{StatePath: filepath.Join(r.Dirs.State, "apply.json"), DryRun: dry}
	if narrowedRun(r) {
		selected := r.Harnesses
		e.Retire = func(owner string) bool { return slices.Contains(selected, config.Harness(owner)) }
	}
	return e
}
