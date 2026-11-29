package cli

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/finding"
	"github.com/giocaizzi/agents/internal/harnesscli"
	"github.com/giocaizzi/agents/internal/term"
)

func (d Deps) installInputs(r *config.Resolved) harnesscli.Inputs {
	return harnesscli.Inputs{
		Selected: r.Harnesses, Detected: r.HarnessesDetected,
		FromFlag: r.Origin["harnesses"] == "flag -harnesses",
		Enabled:  r.Config.Install.InstallsMissing(), Prune: r.Config.Install.Prune,
		Methods: r.Config.Install.Method.ByHarness(), GOOS: d.GOOS, Home: d.home(), Getenv: d.Getenv,
	}
}

func (d Deps) runHarness(ctx context.Context, args []string) int {
	command := commandStatus
	if len(args) > 0 {
		switch args[0] {
		case helpCmd, helpFlag, "-h":
			d.printHelp(d.Stdout, commandHarness, nil)
			return exitOK
		case commandStatus, commandInstall, commandRemove:
			command, args = args[0], args[1:]
		default:
			if !strings.HasPrefix(args[0], "-") {
				fmt.Fprintf(d.Stderr, "unknown harness command: %s\n\n", args[0])
				d.printHelp(d.Stderr, commandHarness, nil)
				return exitUsage
			}
		}
	}
	if command == commandStatus {
		return d.runHarnessStatus(ctx, args)
	}
	return d.runHarnessAction(ctx, command, args)
}

// selectedDetected marks a harness chosen by auto-detection.
const selectedDetected = "detected"

type harnessStatusRow struct {
	Name           config.Harness `json:"name"`
	Selected       string         `json:"selected"`
	Installable    bool           `json:"installable"`
	Source         string         `json:"source"`
	Path           string         `json:"path"`
	Version        string         `json:"version"`
	Method         string         `json:"method"`
	RecordedMethod string         `json:"recorded_method"`
}

func (d Deps) runHarnessStatus(ctx context.Context, args []string) int {
	fs := d.newFlags(commandHarness + " " + commandStatus)
	cf := addConfigFlags(fs)
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return d.parseFailure(fs, err)
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(d.Stderr, "harness status takes no arguments")
		return exitUsage
	}
	r, err := d.loadConfig(cf)
	if err != nil {
		fmt.Fprintln(d.Stderr, err)
		return exitFindings
	}
	st, err := harnesscli.LoadState(filepath.Join(r.Dirs.State, harnesscli.StateFile))
	if err != nil {
		fmt.Fprintln(d.Stderr, err)
		return exitFindings
	}
	rows := make([]harnessStatusRow, 0, len(config.All()))
	for _, s := range harnesscli.Probe(ctx, d.Installer, d.installInputs(r), st) {
		selected := "no"
		if slices.Contains(r.Harnesses, s.Harness) {
			selected = "yes"
			if r.HarnessesDetected {
				selected = selectedDetected
			}
		}
		rows = append(rows, harnessStatusRow{
			Name: s.Harness, Selected: selected, Installable: harnesscli.Installable(s.Harness),
			Source: s.Source, Path: s.Path, Version: s.Version, Method: s.Configured, RecordedMethod: s.Recorded,
		})
	}
	if *asJSON {
		if err := writeJSON(d.Stdout, struct {
			Harnesses []harnessStatusRow `json:"harnesses"`
		}{nonNil(rows)}); err != nil {
			fmt.Fprintf(d.Stderr, "harness status: %v\n", err)
			return exitFindings
		}
		return exitOK
	}
	d.renderHarnessStatus(rows)
	return exitOK
}

// renderHarnessStatus prints the status table. RECORDED_METHOD shows only when
// some row's recorded method differs from its method; unselected rows are dim.
func (d Deps) renderHarnessStatus(rows []harnessStatusRow) {
	st := term.NewStyle(d.Stdout, d.Getenv)
	showRecorded := slices.ContainsFunc(rows, func(r harnessStatusRow) bool {
		return r.RecordedMethod != "" && r.RecordedMethod != r.Method
	})
	header := []string{"HARNESS", "SELECTED", "SOURCE", "VERSION", "METHOD"}
	if showRecorded {
		header = append(header, "RECORDED_METHOD")
	}
	header = append(header, "PATH")
	table := make([][]string, 0, len(rows))
	for _, r := range rows {
		selected := r.Selected != "no"
		cell := func(v string) string {
			v = sanitize(v)
			if v == "" {
				v = "—"
			}
			if !selected {
				return st.D + v + st.O
			}
			return v
		}
		mark := st.Glyph(term.Skip)
		if selected {
			mark = st.Glyph(term.OK)
			if r.Selected == selectedDetected {
				mark += " detected"
			}
		}
		cells := []string{cell(string(r.Name)), mark, cell(r.Source), cell(r.Version), cell(r.Method)}
		if showRecorded {
			cells = append(cells, cell(r.RecordedMethod))
		}
		table = append(table, append(cells, cell(r.Path)))
	}
	st.Heading(d.Stdout, "harness", "CLI status", "")
	st.Table(d.Stdout, header, table)
}

func (d Deps) runHarnessAction(ctx context.Context, command string, args []string) int {
	fs := d.newFlags(commandHarness + " " + command)
	cf := addConfigFlags(fs)
	dry := fs.Bool("n", false, "dry run: print commands and change nothing")
	method := ""
	if command == commandInstall {
		fs.StringVar(&method, "method", "", "installation method override")
	}
	if err := fs.Parse(args); err != nil {
		return d.parseFailure(fs, err)
	}
	if fs.NArg() == 0 {
		fmt.Fprintf(d.Stderr, "harness %s needs at least one harness\n", command)
		return exitUsage
	}
	names := make([]config.Harness, 0, fs.NArg())
	for _, name := range fs.Args() {
		h := config.Harness(name)
		if !h.Valid() || !harnesscli.Installable(h) {
			fmt.Fprintf(d.Stderr, "harness %s: %q is not an installable harness\n", command, name)
			return exitUsage
		}
		names = append(names, h)
	}
	r, err := d.loadConfig(cf)
	if err != nil {
		fmt.Fprintln(d.Stderr, err)
		return exitFindings
	}
	st, err := harnesscli.LoadState(filepath.Join(r.Dirs.State, harnesscli.StateFile))
	if err != nil {
		fmt.Fprintln(d.Stderr, err)
		return exitFindings
	}
	in, ex := d.installInputs(r), d.Installer
	probes := harnesscli.Probe(ctx, ex, in, st)
	var actions []harnesscli.Action
	var findings []finding.Finding
	if command == commandInstall {
		actions, findings = harnesscli.PlanInstall(in, probes, names, method)
	} else {
		actions, findings = harnesscli.PlanRemove(probes, names)
	}
	return d.runHarnessScreen(ctx, ex, in, st, command, actions, findings, *dry)
}

// runHarnessScreen runs the planned actions and prints one line per action
// under the command heading, then a dim count line. Installer progress and the
// finding messages stay on stderr.
func (d Deps) runHarnessScreen(ctx context.Context, ex harnesscli.Executor, in harnesscli.Inputs, st *harnesscli.State, command string, actions []harnesscli.Action, findings []finding.Finding, dry bool) int {
	style := term.NewStyle(d.Stdout, d.Getenv)
	meta := ""
	if dry {
		meta = "dry run"
	}
	style.Heading(d.Stdout, commandHarness+" "+command, "", meta)
	done, failed := 0, 0
	line := func(kind term.Kind, text string, commands []string) {
		if kind == term.Err {
			failed++
		} else {
			done++
		}
		mark := style.Glyph(kind)
		if dry && kind == term.OK {
			mark = style.D + "[dry-run]" + style.O
		}
		fmt.Fprintf(d.Stdout, "  %s %s\n", mark, text)
		for _, c := range commands {
			fmt.Fprintf(d.Stdout, "      %s%s%s\n", style.D, sanitize(c), style.O)
		}
	}
	for _, f := range findings {
		if f.Severity == finding.Error {
			line(term.Err, installFailureLine(f), nil)
			done--
		}
		fmt.Fprintf(d.Stderr, "%s: %s: %s\n", findingLabel(f.Severity), f.Where, f.Message)
	}
	for i, res := range harnesscli.Run(ctx, ex, in, st, actions, dry, d.Stderr) {
		kind, text := actionLine(res, actions[i])
		line(kind, text, res.Lines)
		if res.Err != nil {
			fmt.Fprintf(d.Stderr, "%s: %v\n", res.Harness, res.Err)
		}
	}
	fmt.Fprintf(d.Stdout, "\n  %s%s%s\n", style.D, countLine(done, failed, dry), style.O)
	if failed > 0 {
		return exitFindings
	}
	return exitOK
}

// installFailureLine is the failure line of an error finding.
func installFailureLine(f finding.Finding) string {
	if f.Where == commandPrune {
		return "error prune"
	}
	return "error install " + strings.TrimPrefix(f.Where, "install.method.")
}

// countLine is the dim footer of an install or remove screen.
func countLine(done, failed int, dry bool) string {
	count := fmt.Sprintf("%d done", done)
	if dry {
		count = fmt.Sprintf("%d planned", done)
	}
	if failed > 0 {
		count += fmt.Sprintf(" · %d failed", failed)
	}
	return count
}

// actionLine returns the glyph kind and text of one action result.
func actionLine(res harnesscli.Result, act harnesscli.Action) (term.Kind, string) {
	switch res.Word {
	case harnesscli.WordInstall:
		text := fmt.Sprintf("install %s %s", res.Harness, res.Method)
		if res.Version != "" {
			text += " " + sanitize(res.Version)
		}
		return term.OK, text
	case harnesscli.WordRemove:
		return term.OK, fmt.Sprintf("remove %s %s", res.Harness, res.Method)
	case harnesscli.WordDrift:
		return term.Warn, fmt.Sprintf("drift remove %s", res.Harness)
	case harnesscli.WordRefused:
		return term.Err, fmt.Sprintf("refused remove %s", res.Harness)
	case harnesscli.WordError:
		verb := act.Kind
		if verb == harnesscli.KindForget {
			verb = harnesscli.KindRemove
		}
		return term.Err, fmt.Sprintf("error %s %s", verb, res.Harness)
	case harnesscli.WordPresent:
		return term.OK, fmt.Sprintf("present %s %s", res.Harness, res.Source)
	}
	return term.OK, string(res.Harness)
}

// findingLabel is the stderr prefix of a finding of severity sev.
func findingLabel(sev finding.Severity) string {
	switch sev {
	case finding.Error:
		return "error"
	case finding.Warning:
		return "warning"
	case finding.Info:
	}
	return "note"
}

func (d Deps) printInstallFindings(findings []finding.Finding) int {
	code := exitOK
	for _, f := range findings {
		if f.Severity == finding.Error {
			if f.Where == commandPrune {
				fmt.Fprintln(d.Stdout, "error prune")
			} else {
				fmt.Fprintf(d.Stdout, "error install %s\n", strings.TrimPrefix(f.Where, "install.method."))
			}
			code = exitFindings
		}
		fmt.Fprintf(d.Stderr, "%s: %s: %s\n", findingLabel(f.Severity), f.Where, f.Message)
	}
	return code
}

func (d Deps) runInstallActions(ctx context.Context, ex harnesscli.Executor, in harnesscli.Inputs, st *harnesscli.State, actions []harnesscli.Action, dry bool) int {
	style := term.NewStyle(d.Stdout, d.Getenv)
	code := exitOK
	for i, res := range harnesscli.Run(ctx, ex, in, st, actions, dry, d.Stderr) {
		line, color := "", style.G
		switch res.Word {
		case harnesscli.WordInstall:
			line = fmt.Sprintf("install %s %s", res.Harness, res.Method)
			if res.Version != "" {
				line += " " + res.Version
			}
		case harnesscli.WordRemove:
			line = fmt.Sprintf("remove %s %s", res.Harness, res.Method)
		case harnesscli.WordDrift:
			line, color = fmt.Sprintf("drift remove %s", res.Harness), style.Y
		case harnesscli.WordRefused:
			line, color, code = fmt.Sprintf("refused remove %s", res.Harness), style.R, exitFindings
		case harnesscli.WordError:
			kind := actions[i].Kind
			if kind == harnesscli.KindForget {
				kind = harnesscli.KindRemove
			}
			line, color, code = fmt.Sprintf("error %s %s", kind, res.Harness), style.R, exitFindings
		case harnesscli.WordPresent:
			line = fmt.Sprintf("present %s %s", res.Harness, res.Source)
		}
		fmt.Fprintf(d.Stdout, "%s%s%s\n", color, line, style.O)
		for _, command := range res.Lines {
			fmt.Fprintln(d.Stdout, command)
		}
		if res.Err != nil {
			fmt.Fprintf(d.Stderr, "%s: %v\n", res.Harness, res.Err)
		}
	}
	return code
}
