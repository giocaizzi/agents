package cli

import (
	"context"
	"encoding/json"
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
				selected = "detected"
			}
		}
		rows = append(rows, harnessStatusRow{
			Name: s.Harness, Selected: selected, Installable: harnesscli.Installable(s.Harness),
			Source: s.Source, Path: s.Path, Version: s.Version, Method: s.Configured, RecordedMethod: s.Recorded,
		})
	}
	if *asJSON {
		enc := json.NewEncoder(d.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(struct {
			Harnesses []harnessStatusRow `json:"harnesses"`
		}{rows}); err != nil {
			fmt.Fprintf(d.Stderr, "harness status: %v\n", err)
			return exitFindings
		}
		return exitOK
	}
	fmt.Fprintln(d.Stdout, "HARNESS SELECTED SOURCE PATH VERSION METHOD RECORDED_METHOD")
	for _, row := range rows {
		fmt.Fprintf(d.Stdout, "%s %s %s %s %s %s %s\n", row.Name, row.Selected, row.Source,
			statusValue(row.Path), statusValue(row.Version), statusValue(row.Method), statusValue(row.RecordedMethod))
	}
	return exitOK
}

func statusValue(s string) string {
	if s == "" {
		return "-"
	}
	return s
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
	code := d.printInstallFindings(findings)
	return max(code, d.runInstallActions(ctx, ex, in, st, actions, *dry))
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
		label := "note"
		switch f.Severity {
		case finding.Error:
			label = "error"
		case finding.Warning:
			label = "warning"
		case finding.Info:
		}
		fmt.Fprintf(d.Stderr, "%s: %s: %s\n", label, f.Where, f.Message)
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
