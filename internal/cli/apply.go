package cli

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/giocaizzi/agents/internal/apply"
	"github.com/giocaizzi/agents/internal/finding"
	"github.com/giocaizzi/agents/internal/harnesscli"
)

// runApply installs selected CLIs, writes native files, then prunes retired CLIs.
func (d Deps) runApply(ctx context.Context, args []string) int {
	fs := d.newFlags(commandApply)
	cf := addConfigFlags(fs)
	dry := fs.Bool("n", false, "dry run: print the diff and write nothing")
	prune := fs.Bool(commandPrune, false, "remove agents-installed CLIs no longer selected")
	asJSON := fs.Bool("json", false, "print the result as JSON")
	if err := fs.Parse(args); err != nil {
		return d.parseFailure(fs, err)
	}
	r, err := d.loadConfig(cf)
	if err != nil {
		fmt.Fprintln(d.Stderr, err)
		return exitFindings
	}
	if findings := d.validate(r); finding.HasErrors(findings) {
		return d.failFindings(findings, *asJSON)
	}
	plan, err := d.renderPlan(r)
	for _, w := range plan.Warnings {
		fmt.Fprintf(d.Stderr, "warning: %s\n", w)
	}
	for _, n := range plan.Notes {
		fmt.Fprintf(d.Stderr, "note: %s\n", n)
	}
	if err != nil {
		fmt.Fprintln(d.Stderr, err)
		return exitFindings
	}

	installState, err := harnesscli.LoadState(filepath.Join(r.Dirs.State, harnesscli.StateFile))
	if err != nil {
		fmt.Fprintln(d.Stderr, err)
		return exitFindings
	}
	in, ex := d.installInputs(r), d.Installer
	in.Prune = in.Prune || *prune
	actions, findings := harnesscli.PlanApply(in, harnesscli.Probe(ctx, ex, in, installState), installState)
	view := applyView{Cmd: commandApply, Dry: *dry}
	view.Install = d.installFindingRows(findings)
	view.Install = append(view.Install, d.runInstallRows(ctx, ex, in, installState, harnesscli.Phase(actions, false), *dry)...)

	results, err := apply.Engine{StatePath: filepath.Join(r.Dirs.State, "apply.json"), DryRun: *dry}.Run(plan.Targets)
	code := exitOK
	if err != nil {
		fmt.Fprintf(d.Stderr, "apply: %v\n", err)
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
