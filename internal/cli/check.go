package cli

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/giocaizzi/agents/internal/apply"
	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/finding"
	"github.com/giocaizzi/agents/internal/harnesscli"
	"github.com/giocaizzi/agents/internal/term"
)

func (d Deps) runCheck(ctx context.Context, args []string) int {
	fs := d.newFlags(commandCheck)
	cf := addConfigFlags(fs)
	live := fs.Bool("live", false, "also report native files that differ from what apply would write")
	asJSON := fs.Bool("json", false, "print JSON")
	verbose := fs.Bool("v", false, "explain why a harness ignores a key (always on with -json)")
	if err := parseInterspersed(fs, args); err != nil {
		return d.parseFailure(fs, err)
	}
	r, err := d.loadConfig(cf)
	if err != nil {
		return d.fail(fs.Name(), err)
	}

	findings := d.checkFindings(ctx, r, *verbose || *asJSON, *live)

	if *asJSON {
		if err := writeFindingsJSON(d, findings); err != nil {
			return d.fail(fs.Name(), err)
		}
	} else {
		renderFindings(d.Stdout, term.NewStyle(d.Stdout, d.Getenv), findings, commandCheck, configSubtitle(r), "config ok", 0)
	}
	if finding.HasErrors(findings) {
		return exitFindings
	}
	return exitOK
}

// checkFindings is the validation shared by check and config edit: config,
// install, plugins, models, features and the render plan, plus the native
// files that differ when live is set. Sorted.
func (d Deps) checkFindings(ctx context.Context, r *config.Resolved, verbose, live bool) []finding.Finding {
	findings := d.validate(r)
	findings = append(findings, d.installFindings(ctx, r)...)
	findings = append(findings, d.pluginFindings(ctx, r)...)
	findings = append(findings, d.modelFindings(r)...)
	findings = append(findings, d.featureFindings(r, verbose)...)
	plan, err := d.renderPlan(r)
	if err != nil {
		findings = append(findings, finding.New("render", "%v", err))
	}
	for _, w := range plan.Warnings {
		findings = append(findings, finding.Warn("render", "%s", w))
	}
	for _, n := range plan.Notes {
		findings = append(findings, finding.Note("render", "%s", n))
	}
	if live {
		findings = append(findings, liveFindings(r, plan.Targets)...)
	}
	sortFindings(findings)
	return findings
}

// liveFindings compares the native files with what apply would write.
func liveFindings(r *config.Resolved, targets []apply.Target) []finding.Finding {
	results, err := fileEngine(r, true).Run(targets)
	if err != nil {
		return []finding.Finding{finding.New("apply", "%v", err)}
	}
	var out []finding.Finding
	for _, res := range results {
		switch {
		case res.Err != nil:
			out = append(out, finding.New(res.Target.Path, "%v", res.Err))
		case res.Status != apply.StatusUnchanged:
			out = append(out, finding.New(res.Target.Path, "differs from what apply would write (%s)", res.Status))
		}
	}
	return out
}

func sortFindings(fs []finding.Finding) {
	slices.SortStableFunc(fs, func(a, b finding.Finding) int {
		if a.Severity != b.Severity {
			return int(a.Severity) - int(b.Severity)
		}
		return strings.Compare(a.String(), b.String())
	})
}

// renderFindings writes the findings screen: the heading "agents <cmd> —
// <subtitle>", then the findings grouped under Errors, Warnings and Notes
// (where in mauve), then a dim summary; a clean run shows the clean message
// (e.g. "config ok"). ok is
// the count of clean items the summary reports. check, prompt check and
// config edit share it.
func renderFindings(w io.Writer, st term.Style, fs []finding.Finding, cmd, subtitle, clean string, ok int) {
	st.Heading(w, cmd, subtitle, "")
	if len(fs) == 0 {
		st.Empty(w, clean)
		return
	}
	groups := []struct {
		title string
		sev   finding.Severity
		kind  term.Kind
	}{
		{"Errors", finding.Error, term.Err},
		{"Warnings", finding.Warning, term.Warn},
		{"Notes", finding.Info, term.Info},
	}
	var counts [3]int
	first := true
	for i, g := range groups {
		var lines []string
		for _, f := range fs {
			if f.Severity != g.sev {
				continue
			}
			line := "    " + st.Glyph(g.kind) + " "
			if f.Where != "" {
				line += st.M + sanitize(f.Where) + st.O + "  "
			}
			lines = append(lines, line+sanitize(f.Message))
		}
		counts[i] = len(lines)
		if len(lines) == 0 {
			continue
		}
		if !first {
			fmt.Fprintln(w)
		}
		first = false
		st.Section(w, g.title)
		for _, l := range lines {
			fmt.Fprintln(w, l)
		}
	}
	fmt.Fprintln(w)
	st.Summary(w, ok, counts[1], counts[0])
}

func writeFindingsJSON(d Deps, fs []finding.Finding) error {
	type jsonFinding struct {
		Where    string `json:"where"`
		Message  string `json:"message"`
		Severity string `json:"severity"`
	}
	out := struct {
		Findings []jsonFinding `json:"findings"`
	}{Findings: []jsonFinding{}}
	for _, f := range fs {
		sev := sevError
		switch f.Severity {
		case finding.Warning:
			sev = "warning"
		case finding.Info:
			sev = "info"
		case finding.Error:
		}
		out.Findings = append(out.Findings, jsonFinding{Where: f.Where, Message: f.Message, Severity: sev})
	}
	return writeJSON(d.Stdout, out)
}

func (d Deps) installFindings(ctx context.Context, r *config.Resolved) []finding.Finding {
	in := d.installInputs(r)
	var out []finding.Finding
	for _, h := range config.All() {
		method := in.MethodFor(h)
		if method != "" && !slices.Contains(harnesscli.Allowed(h, d.GOOS), method) {
			out = append(out, finding.New("install.method."+string(h), "method %q is not offered for %s on %s (want one of %s)",
				method, h, d.GOOS, strings.Join(harnesscli.Allowed(h, d.GOOS), ", ")))
		}
	}
	if in.Prune && in.Detected {
		out = append(out, finding.Warn("install.prune", "prune needs an explicit harnesses list"))
	}
	if in.Prune && in.Narrowed {
		out = append(out, finding.Warn("install.prune", "prune is refused when -harnesses or AGENTS_HARNESSES narrows the run"))
	}
	st, err := harnesscli.LoadState(filepath.Join(r.Dirs.State, harnesscli.StateFile))
	if err != nil {
		return append(out, finding.New("install", "%v", err))
	}
	for _, s := range harnesscli.Probe(ctx, d.Installer, in, st) {
		if !slices.Contains(in.Selected, s.Harness) || s.Source != harnesscli.SourceMissing {
			continue
		}
		switch {
		case !harnesscli.Installable(s.Harness):
			out = append(out, finding.Note(string(s.Harness), "%s is an application agents only detects; install it yourself", s.Harness))
		case !in.Enabled:
			out = append(out, finding.Note(string(s.Harness), "%s CLI is missing and install.enabled is false", s.Harness))
		case s.Configured == config.MethodNone:
			out = append(out, finding.Note(string(s.Harness), "%s CLI is missing and its install method is none", s.Harness))
		}
	}
	return out
}

// configSubtitle names the config files of r for a heading.
func configSubtitle(r *config.Resolved) string {
	if len(r.Files) == 0 {
		return "no config file"
	}
	return strings.Join(r.Files, ", ")
}
