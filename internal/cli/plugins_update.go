package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/giocaizzi/agents/internal/pluginmgmt"
	"github.com/giocaizzi/agents/internal/term"
)

const (
	subPlugin      = "plugin"
	subMarketplace = "marketplace"
	verbUpdate     = "update"
	verbInstall    = "install"
	gitBin         = "git"
)

// cmdStep is one command to run.
type cmdStep struct {
	name string
	args []string
}

func (s cmdStep) String() string {
	return strings.Join(append([]string{s.name}, s.args...), " ")
}

// pluginChange is one plugin a harness is behind on; from is empty when the
// plugin is missing.
type pluginChange struct{ plugin, from, to string }

func (c pluginChange) String() string {
	to := c.to
	if to == "" {
		to = "latest"
	}
	from := c.from
	if from == "" {
		from = "missing"
	}
	return fmt.Sprintf("%s %s → %s", c.plugin, from, to)
}

// harnessPlan is what an update would do on one harness. A non-empty skip says
// why nothing runs.
type harnessPlan struct {
	harness string
	changes []pluginChange
	steps   []cmdStep
	skip    string
	note    string // shown after the changes when no command is needed
}

// harnessBinaries maps each supported harness to the CLI that updates it.
var harnessBinaries = map[string]string{ //nolint:gochecknoglobals // immutable lookup table
	harnessAntigravity: "agy",
	harnessClaude:      harnessClaude,
	harnessCodex:       harnessCodex,
	harnessCopilot:     harnessCopilot,
	harnessOMP:         harnessOMP,
	harnessOpencode:    harnessOpencode,
	harnessPi:          harnessPi,
}

// planUpdates decides, per harness, which commands bring the plugins that are
// behind up to date. It runs nothing.
func planUpdates(mgr pluginmgmt.Manager, list []pluginmgmt.PluginInfo, harnesses []string, lookPath func(string) (string, error)) []harnessPlan {
	plans := make([]harnessPlan, 0, len(harnesses))
	for _, h := range harnesses {
		plans = append(plans, planHarness(mgr, h, behindChanges(list, h), lookPath))
	}
	return plans
}

// behindChanges lists the registry plugins that are stale or missing on harness.
func behindChanges(list []pluginmgmt.PluginInfo, harness string) []pluginChange {
	var changes []pluginChange
	for _, p := range list {
		if p.IsStandalone || !p.Behind(harness) {
			continue
		}
		changes = append(changes, pluginChange{plugin: p.Name, from: p.Installed[harness], to: p.UpstreamVersion})
	}
	slices.SortFunc(changes, func(a, b pluginChange) int { return strings.Compare(a.plugin, b.plugin) })
	return changes
}

func planHarness(mgr pluginmgmt.Manager, harness string, changes []pluginChange, lookPath func(string) (string, error)) harnessPlan {
	plan := harnessPlan{harness: harness, changes: changes}
	bin, known := harnessBinaries[harness]
	switch {
	case len(changes) == 0:
		plan.skip = "up to date"
	case !known:
		plan.skip = "unsupported harness"
	default:
		if _, err := lookPath(bin); err != nil {
			plan.skip = fmt.Sprintf("`%s` not found on PATH", bin)
		} else {
			plan.steps, plan.skip = harnessSteps(mgr, harness, bin, changes)
			if harness == harnessPi && plan.skip == "" {
				plan.skip, plan.note = piPlan(changes)
			}
		}
	}
	return plan
}

// piPlan says how pi gets the changes. pi runs the registry checkout it loads
// as a package, so the checkout fast-forward updates every linked plugin; a
// missing plugin means the package is not linked, which only apply does.
func piPlan(changes []pluginChange) (skip, note string) {
	if slices.ContainsFunc(changes, func(c pluginChange) bool { return c.from == "" }) {
		return "checkout not linked as a pi package (`agents apply` links it)", ""
	}
	return "", "through the registry checkout"
}

// harnessSteps returns the commands for a supported harness, or why there are none.
func harnessSteps(mgr pluginmgmt.Manager, harness, bin string, changes []pluginChange) ([]cmdStep, string) {
	ns := mgr.EffectiveNamespace()
	installer := installerStep(mgr, harness)
	switch harness {
	case harnessClaude, harnessCopilot:
		steps := make([]cmdStep, 0, 1+len(changes))
		steps = append(steps, cmdStep{bin, []string{subPlugin, subMarketplace, verbUpdate, ns}})
		for _, c := range changes {
			verb := verbUpdate
			if c.from == "" {
				verb = verbInstall
			}
			steps = append(steps, cmdStep{bin, []string{subPlugin, verb, c.plugin + "@" + ns}})
		}
		return steps, ""
	case harnessCodex:
		steps := []cmdStep{{bin, []string{subPlugin, subMarketplace, "upgrade", ns}}}
		for _, c := range changes {
			steps = append(steps, cmdStep{bin, []string{subPlugin, commandAdd, c.plugin + "@" + ns}})
		}
		return append(steps, installer...), ""
	case harnessAntigravity:
		var steps []cmdStep
		for _, c := range changes {
			dir := filepath.Join(mgr.HarnessDir, "plugins", c.plugin)
			if _, err := os.Stat(dir); err == nil {
				steps = append(steps, cmdStep{bin, []string{subPlugin, verbInstall, dir}})
			}
		}
		steps = append(steps, installer...)
		if len(steps) == 0 {
			return nil, "no plugin directory in the checkout"
		}
		return steps, ""
	case harnessOMP:
		return ompSteps(mgr, bin, ns, changes)
	case harnessOpencode:
		if len(installer) == 0 {
			return nil, "no installer in the checkout"
		}
		return installer, ""
	default: // harnessPi
		return piSteps(mgr)
	}
}

// ompSteps registers or refreshes the marketplace and installs or upgrades each
// behind plugin through the omp CLI.
func ompSteps(mgr pluginmgmt.Manager, bin, ns string, changes []pluginChange) ([]cmdStep, string) {
	steps := make([]cmdStep, 0, 1+len(changes))
	if ompHasMarketplace(mgr.HomeDir, ns) {
		steps = append(steps, cmdStep{bin, []string{subPlugin, subMarketplace, verbUpdate, ns}})
	} else {
		if mgr.HarnessDir == "" {
			return nil, "no checkout"
		}
		steps = append(steps, cmdStep{bin, []string{subPlugin, subMarketplace, commandAdd, mgr.HarnessDir}})
	}
	for _, c := range changes {
		verb := "upgrade"
		if c.from == "" {
			verb = verbInstall
		}
		steps = append(steps, cmdStep{bin, []string{subPlugin, verb, c.plugin + "@" + ns}})
	}
	return steps, ""
}

// ompHasMarketplace reports whether ns is already listed in ~/.omp/marketplaces.json.
func ompHasMarketplace(homeDir, ns string) bool {
	if homeDir == "" {
		return false
	}
	data, err := os.ReadFile(filepath.Clean(filepath.Join(homeDir, ".omp", "marketplaces.json")))
	if err != nil {
		return false
	}
	var reg struct {
		Marketplaces []struct {
			Name string `json:"name"`
		} `json:"marketplaces"`
	}
	if err := json.Unmarshal(data, &reg); err != nil {
		return false
	}
	for _, m := range reg.Marketplaces {
		if m.Name == ns {
			return true
		}
	}
	return false
}

// piSteps has no command: pi loads the registry checkout as a package, which
// apply links into the pi settings, and update advances the checkout in place.
func piSteps(mgr pluginmgmt.Manager) ([]cmdStep, string) {
	if mgr.HarnessDir == "" {
		return nil, "no checkout"
	}
	return nil, ""
}

// installerStep returns the checkout's install script step for harness, or nothing
// when the script does not exist.
func installerStep(mgr pluginmgmt.Manager, harness string) []cmdStep {
	script := filepath.Join(mgr.HarnessDir, "scripts", "install.mjs")
	if mgr.HarnessDir == "" {
		return nil
	}
	if _, err := os.Stat(script); err != nil {
		return nil
	}
	return []cmdStep{{"node", []string{script, harness}}}
}

// runner runs one command and returns its combined output.
type runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// execRunner runs commands for real, with git prompts disabled.
func execRunner(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("run %s: %w", name, err)
	}
	return out, nil
}

// What happened to the registry checkout, as -json reports it.
const (
	actionPulled  = "pulled"
	actionSkipped = "skipped"
	actionCloned  = "cloned"
)

// pullInterval is how long a successful pull of the registry checkout lasts.
const pullInterval = 24 * time.Hour

func (d Deps) runPluginsUpdate(ctx context.Context, args []string) int {
	return d.pluginsUpdate(ctx, args, execRunner, time.Now)
}

// pluginsUpdate is runPluginsUpdate with the command runner and the clock injected.
func (d Deps) pluginsUpdate(ctx context.Context, args []string, run runner, now func() time.Time) int {
	flags, err := d.parsePluginsFlags("plugins update", args)
	if err != nil {
		return d.flagFail(err)
	}

	setup, err := d.loadPluginSetup(flags)
	if err != nil {
		return d.fail("plugins update", err)
	}
	mgr := setup.mgr
	if mgr.HarnessDir == "" {
		return d.fail("plugins update", errors.New("no plugin registry configured; set [plugins] registry or pass -harness-dir"))
	}

	// In -json mode the screen goes nowhere: stdout holds only the document.
	out := d
	if flags.jsonOutput {
		out.Stdout = io.Discard
	}
	st := term.NewStyle(out.Stdout, d.Getenv)
	st.Heading(out.Stdout, "plugins update", "sync and lifecycle across harnesses", "")

	stamp := ""
	if setup.registry != "" {
		stamp = filepath.Join(setup.resolved.Dirs.State, "registries", filepath.FromSlash(setup.registry)+".pulled")
	}
	warnOut := d.Stdout
	if flags.jsonOutput {
		warnOut = d.Stderr
	}
	sync := checkoutSync{warnOut: warnOut, run: run, now: now, registry: setup.registry, dir: mgr.HarnessDir, stamp: stamp, dryRun: flags.dryRun, force: flags.force}
	action, err := out.syncCheckout(ctx, st, sync)
	if err != nil {
		return d.fail("plugins update", err)
	}

	list, rev := mgr.Inspect(ctx)
	if slices.ContainsFunc(list, func(p pluginmgmt.PluginInfo) bool { return p.UpstreamStale }) {
		warnOut := d.Stdout
		if flags.jsonOutput {
			warnOut = d.Stderr
		}
		st.Warn(warnOut, "upstream unreachable: cannot tell which plugins are behind; nothing updated")
		return 1
	}

	targets := setup.targets
	out.printPluginMatrix(st, list, targets)

	if slices.ContainsFunc(targets, func(h string) bool { return len(behindChanges(list, h)) > 0 }) {
		if err := out.advanceCheckout(ctx, st, sync, rev); err != nil {
			return d.fail("plugins update", err)
		}
	}

	lookPath := d.LookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	plans := planUpdates(mgr, list, targets, lookPath)
	out.reportSkips(st, plans)
	results := out.applyPlans(ctx, st, mgr, plans, flags.dryRun, run)
	failed := 0
	for _, r := range results {
		if r.status == statusFailed {
			failed++
		}
	}

	code := out.printUpdateSummary(st, plans, failed, flags.dryRun)
	if flags.jsonOutput {
		if err := writeJSON(d.Stdout, newUpdateView(flags.dryRun, action, rev, results)); err != nil {
			return d.fail("plugins update", err)
		}
	}
	return code
}

// The per-harness outcomes of plugins update, as -json reports them.
const (
	statusUpToDate   = "up_to_date"
	statusSkipped    = "skipped"
	statusUpdated    = "updated"
	statusWouldApply = "would_update"
	statusFailed     = "failed"
)

// harnessResult is what an update did on one harness.
type harnessResult struct {
	plan   harnessPlan
	status string
	err    string
}

type registryView struct {
	Action   string `json:"action"`
	Revision string `json:"revision"`
}

type harnessView struct {
	Harness string   `json:"harness"`
	Status  string   `json:"status"`
	Reason  string   `json:"reason,omitempty"`
	Changes []string `json:"changes"`
	Error   string   `json:"error"`
}

type updateSummaryView struct {
	Updated    int `json:"updated"`
	WouldApply int `json:"would_update"`
	UpToDate   int `json:"up_to_date"`
	Skipped    int `json:"skipped"`
	Failed     int `json:"failed"`
}

// updateView is the -json document of plugins update.
type updateView struct {
	DryRun    bool              `json:"dry_run"`
	Registry  registryView      `json:"registry"`
	Harnesses []harnessView     `json:"harnesses"`
	Summary   updateSummaryView `json:"summary"`
}

func newUpdateView(dryRun bool, action, revision string, results []harnessResult) updateView {
	v := updateView{DryRun: dryRun, Registry: registryView{Action: action, Revision: revision}, Harnesses: []harnessView{}}
	for _, r := range results {
		changes := make([]string, len(r.plan.changes))
		for i, c := range r.plan.changes {
			changes[i] = c.String()
		}
		hv := harnessView{Harness: r.plan.harness, Status: r.status, Changes: changes, Error: r.err}
		if r.status == statusSkipped || r.status == statusUpToDate {
			hv.Reason = r.plan.skip
		}
		v.Harnesses = append(v.Harnesses, hv)
		switch r.status {
		case statusUpdated:
			v.Summary.Updated++
		case statusWouldApply:
			v.Summary.WouldApply++
		case statusUpToDate:
			v.Summary.UpToDate++
		case statusSkipped:
			v.Summary.Skipped++
		case statusFailed:
			v.Summary.Failed++
		}
	}
	return v
}

// checkoutSync describes how to bring the registry checkout up to date.
type checkoutSync struct {
	run      runner
	now      func() time.Time
	registry string // owner/repo; "" when only a -harness-dir is known
	dir      string
	stamp    string // file whose mtime is the last successful pull; "" without a registry
	dryRun   bool
	force    bool
	warnOut  io.Writer // where a failed pull is reported; stderr in -json mode
}

// syncCheckout clones the checkout when it is missing and otherwise pulls it
// when the last successful pull is older than pullInterval (or on force). A
// directory that is not a git checkout is left alone. A failed pull is a
// warning; a failed clone is an error.
func (d Deps) syncCheckout(ctx context.Context, st term.Style, sc checkoutSync) (string, error) {
	if _, err := os.Stat(sc.dir); errors.Is(err, fs.ErrNotExist) {
		if sc.registry == "" {
			return actionSkipped, nil
		}
		step := cmdStep{gitBin, []string{"clone", "https://github.com/" + sc.registry, sc.dir}}
		if sc.dryRun {
			fmt.Fprintf(d.Stdout, "  %s[dry-run]%s would run %s\n", st.D, st.O, step)
			return actionCloned, nil
		}
		if err := os.MkdirAll(filepath.Dir(sc.dir), 0o750); err != nil {
			return "", fmt.Errorf("create checkout parent: %w", err)
		}
		if out, err := sc.run(ctx, step.name, step.args...); err != nil {
			return "", fmt.Errorf("%s failed: %s", step, failureDetail(string(out), err))
		}
		fmt.Fprintf(d.Stdout, "  %s cloned the registry checkout to %s\n", st.Glyph(term.OK), sc.dir)
		return actionCloned, sc.touchStamp()
	}
	if _, err := os.Stat(filepath.Join(sc.dir, ".git")); err != nil {
		return actionSkipped, nil //nolint:nilerr // a plain directory is not ours to pull
	}
	if !sc.force && sc.stamp != "" {
		if info, err := os.Stat(sc.stamp); err == nil && sc.now().Sub(info.ModTime()) < pullInterval {
			fmt.Fprintf(d.Stdout, "  %s %sregistry checkout pulled less than 24h ago, skipped (-force pulls)%s\n", st.Glyph(term.Skip), st.D, st.O)
			return actionSkipped, nil
		}
	}
	step := cmdStep{gitBin, []string{"-C", sc.dir, "pull", "--ff-only"}}
	if sc.dryRun {
		fmt.Fprintf(d.Stdout, "  %s[dry-run]%s would run %s\n", st.D, st.O, step)
		return actionPulled, nil
	}
	if out, err := sc.run(ctx, step.name, step.args...); err != nil {
		st.Warn(sc.warnOut, fmt.Sprintf("registry checkout pull failed (%s)", failureDetail(string(out), err)))
		return actionSkipped, nil
	}
	fmt.Fprintf(d.Stdout, "  %s registry checkout updated\n", st.Glyph(term.OK))
	return actionPulled, sc.touchStamp()
}

// advanceCheckout fast-forwards the checkout to rev, the fetched remote tip the
// plan was read from, when the checkout does not contain it yet: the pull
// window may have skipped the pull, and the harnesses that install from the
// checkout would otherwise reinstall the old revision. It reuses the fetched
// commit and never fetches. Local commits that diverge from rev, or local
// changes the fast-forward would overwrite, make it an error.
func (d Deps) advanceCheckout(ctx context.Context, st term.Style, sc checkoutSync, rev string) error {
	if rev == "" {
		return nil
	}
	if _, err := sc.run(ctx, gitBin, "-C", sc.dir, "merge-base", "--is-ancestor", rev, "HEAD"); err == nil {
		return nil
	}
	short := rev[:min(len(rev), 12)]
	step := cmdStep{gitBin, []string{"-C", sc.dir, "merge", "--ff-only", "--quiet", rev}}
	if sc.dryRun {
		fmt.Fprintf(d.Stdout, "  %s[dry-run]%s would fast-forward the registry checkout to %s\n", st.D, st.O, short)
		return nil
	}
	if out, err := sc.run(ctx, step.name, step.args...); err != nil {
		return fmt.Errorf("registry checkout %s cannot fast-forward to the fetched upstream %s (%s); commit, stash or drop the local changes there, then re-run",
			sc.dir, short, failureDetail(string(out), err))
	}
	fmt.Fprintf(d.Stdout, "  %s registry checkout fast-forwarded to %s\n", st.Glyph(term.OK), short)
	return sc.touchStamp()
}

// touchStamp records a successful pull now.
func (sc checkoutSync) touchStamp() error {
	if sc.stamp == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(sc.stamp), 0o750); err != nil {
		return fmt.Errorf("create stamp directory: %w", err)
	}
	if err := os.WriteFile(sc.stamp, nil, 0o600); err != nil {
		return fmt.Errorf("write pull stamp: %w", err)
	}
	t := sc.now()
	if err := os.Chtimes(sc.stamp, t, t); err != nil {
		return fmt.Errorf("touch pull stamp: %w", err)
	}
	return nil
}

// reportSkips prints one line per harness that has nothing to run.
func (d Deps) reportSkips(st term.Style, plans []harnessPlan) {
	for _, p := range plans {
		if p.skip != "" {
			fmt.Fprintf(d.Stdout, "  %s %s%s: %s, skipped%s\n", st.Glyph(term.Skip), st.D, p.harness, p.skip, st.O)
		}
	}
}

// applyPlans prints or runs every plan that has steps, then checks what each
// harness actually installed, and returns the outcome of every harness.
func (d Deps) applyPlans(ctx context.Context, st term.Style, mgr pluginmgmt.Manager, plans []harnessPlan, dryRun bool, run runner) []harnessResult {
	results := make([]harnessResult, 0, len(plans))
	for _, p := range plans {
		r := harnessResult{plan: p, status: statusUpdated}
		switch {
		case p.skip != "" && len(p.changes) == 0:
			r.status = statusUpToDate
		case p.skip != "":
			r.status = statusSkipped
		case dryRun:
			r.status = statusWouldApply
			changes := joinChanges(p.changes)
			if p.note != "" {
				changes += " (" + p.note + ")"
			}
			fmt.Fprintf(d.Stdout, "  %s[dry-run]%s %s: would update %s\n", st.D, st.O, p.harness, changes)
			for _, s := range p.steps {
				fmt.Fprintf(d.Stdout, "%s      %s%s\n", st.D, s, st.O)
			}
		default:
			if step, out, err := runSteps(ctx, run, p.steps); err != nil {
				r.status = statusFailed
				r.err = fmt.Sprintf("%s failed: %s", step, failureDetail(out, err))
				fmt.Fprintf(d.Stdout, "  %s %s: %s\n", st.Glyph(term.Err), p.harness, r.err)
			} else if msg := d.verifyPlan(st, mgr, p); msg != "" {
				r.status = statusFailed
				r.err = msg
			}
		}
		results = append(results, r)
	}
	return results
}

// verifyPlan re-reads, from local state only, the installed version of every
// change in p and reports the ones that reached their planned version. A
// harness whose commands exited 0 without installing that version failed; the
// returned message says what is missing, and is empty on success.
func (d Deps) verifyPlan(st term.Style, mgr pluginmgmt.Manager, p harnessPlan) string {
	var done []pluginChange
	var notDone []string
	for _, c := range p.changes {
		got := mgr.InstalledVersion(c.plugin, p.harness)
		check := pluginmgmt.PluginInfo{
			UpstreamVersion: c.to,
			Enabled:         map[string]bool{p.harness: true},
			Installed:       map[string]string{p.harness: got},
		}
		if !check.Behind(p.harness) {
			done = append(done, pluginChange{plugin: c.plugin, from: c.from, to: got})
			continue
		}
		want := c.to
		if want == "" {
			want = "an install"
		}
		if got == "" {
			got = "missing"
		}
		notDone = append(notDone, fmt.Sprintf("%s is still %s, want %s", c.plugin, got, want))
	}
	if len(done) > 0 {
		changes := joinChanges(done)
		if p.note != "" && len(notDone) == 0 {
			changes += " (" + p.note + ")"
		}
		fmt.Fprintf(d.Stdout, "  %s %s: %s\n", st.Glyph(term.OK), p.harness, changes)
	}
	if len(notDone) > 0 {
		msg := "not at the planned version after the update: " + strings.Join(notDone, "; ")
		fmt.Fprintf(d.Stdout, "  %s %s: %s\n", st.Glyph(term.Err), p.harness, msg)
		return msg
	}
	return ""
}

func joinChanges(changes []pluginChange) string {
	parts := make([]string, len(changes))
	for i, c := range changes {
		parts[i] = c.String()
	}
	return strings.Join(parts, ", ")
}

// runSteps runs steps in order and stops at the first failure, returning that
// step and its combined output.
func runSteps(ctx context.Context, run runner, steps []cmdStep) (cmdStep, string, error) {
	for _, s := range steps {
		out, err := run(ctx, s.name, s.args...)
		if err != nil {
			return s, string(out), err
		}
	}
	return cmdStep{}, "", nil
}

func failureDetail(out string, err error) string {
	if trimmed := strings.TrimSpace(out); trimmed != "" {
		return trimmed
	}
	return err.Error()
}

// printUpdateSummary closes the run and returns the exit code.
func (d Deps) printUpdateSummary(st term.Style, plans []harnessPlan, failed int, dryRun bool) int {
	acting, behindSkipped := 0, 0
	anyChange := false
	for _, p := range plans {
		anyChange = anyChange || len(p.changes) > 0
		switch {
		case p.skip == "":
			acting++
		case len(p.changes) > 0:
			behindSkipped++
		}
	}
	switch {
	case !anyChange:
		fmt.Fprintf(d.Stdout, "\n  %s nothing to update across %d harness(es)\n", st.Glyph(term.OK), len(plans))
	case acting == 0:
		fmt.Fprintf(d.Stdout, "\n  nothing updated\n")
	case dryRun:
		fmt.Fprintf(d.Stdout, "\n  would update %d harness(es)\n", acting)
	default:
		fmt.Fprintf(d.Stdout, "\n  %s updated %d harness(es)\n", st.Glyph(term.OK), acting-failed)
	}
	if behindSkipped > 0 {
		st.Warn(d.Stdout, fmt.Sprintf("%d harness(es) behind but skipped (see above)", behindSkipped))
	}
	if failed > 0 {
		st.Warn(d.Stdout, fmt.Sprintf("%d harness(es) failed to update", failed))
		return 1
	}
	return 0
}
