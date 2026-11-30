// Package cli implements the agents command line interface.
package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"

	"github.com/giocaizzi/agents/internal/harnesscli"
	"github.com/giocaizzi/agents/internal/layers"
)

// Deps holds the injected dependencies for the CLI.
type Deps struct {
	Stdin   io.Reader
	Stdout  io.Writer
	Stderr  io.Writer
	Getenv  func(string) string
	GOOS    string
	Version string
	// LookPath finds executables (default exec.LookPath).
	LookPath func(string) (string, error)
	// Installer executes harness CLI operations (default harnesscli.System).
	Installer harnesscli.Executor
	// Hostname names this machine (default os.Hostname).
	Hostname func() (string, error)
	// RunCommand runs an external command with the given streams (default
	// os/exec).
	RunCommand func(ctx context.Context, argv []string, stdin io.Reader, stdout, stderr io.Writer) error
	// IsTTY reports whether a writer is a terminal (default term.IsTTY); it
	// decides the TTY-only decoration of raw-body screens.
	IsTTY func(io.Writer) bool
	// Getwd returns the working directory whose native harness files the
	// list and show screens display (default os.Getwd in Run). Nil skips the
	// working-directory view unless a command's -dir names one.
	Getwd func() (string, error)
	// SystemDirs maps a harness to its managed/system settings directory for
	// that view (default layers.DefaultSystemDirs in Run); nil reads none.
	SystemDirs map[string]string
}

// Run dispatches subcommands with standard OS dependencies.
func Run(ctx context.Context, args []string, version string) int {
	d := Deps{
		Stdin:      os.Stdin,
		Stdout:     os.Stdout,
		Stderr:     os.Stderr,
		Getenv:     os.Getenv,
		GOOS:       runtime.GOOS,
		Version:    version,
		Getwd:      os.Getwd,
		SystemDirs: layers.DefaultSystemDirs(runtime.GOOS, os.Getenv),
	}
	return d.Run(ctx, args)
}

// Run executes the command line application and returns an exit code.
func (d Deps) Run(ctx context.Context, args []string) int {
	if d.GOOS == "" {
		d.GOOS = runtime.GOOS
	}
	if d.Stdin == nil {
		d.Stdin = os.Stdin
	}
	if d.Stdout == nil {
		d.Stdout = os.Stdout
	}
	if d.Stderr == nil {
		d.Stderr = os.Stderr
	}
	if d.Getenv == nil {
		fmt.Fprintln(d.Stderr, "agents: internal error: Deps.Getenv is nil")
		return 2
	}
	if d.Installer == nil {
		d.Installer = harnesscli.System{}
	}

	if len(args) == 0 {
		d.printHelp(d.Stdout, "", nil)
		return 0
	}

	cmd := args[0]
	rest := args[1:]
	if cmd == helpCmd {
		fs := d.newFlags("help")
		if err := parseInterspersed(fs, rest); err != nil {
			return d.parseFailure(fs, err)
		}
		return d.explicitHelp(ctx, fs.Args())
	}

	switch cmd {
	case commandCheck:
		return d.runCheck(ctx, rest)
	case commandConfig:
		return d.runConfig(ctx, rest)
	case commandRender:
		return d.runRender(ctx, rest)
	case commandApply:
		return d.runApply(ctx, rest)
	case commandHarness:
		return d.runHarness(ctx, rest)
	case commandPrompt:
		return d.runPrompt(ctx, rest)
	case commandMCP:
		return d.runMCP(ctx, rest)
	case commandModels:
		return d.runModels(ctx, rest)
	case "usage":
		return d.runUsage(ctx, rest)
	case "doctor":
		return d.runDoctor(rest)
	case commandPlugins:
		return d.runPlugins(ctx, rest)
	case commandVersion, "--version", "-v":
		fs := d.newFlags(commandVersion)
		asJSON := fs.Bool("json", false, "print JSON")
		if err := parseInterspersed(fs, rest); err != nil {
			return d.parseFailure(fs, err)
		}
		return d.printVersion(*asJSON)
	case helpFlag, "-h":
		d.printHelp(d.Stdout, "", nil)
		return 0
	default:
		return d.usageFail("agents", fmt.Errorf("unknown command: %s", cmd), "", nil)
	}
}

func newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

// printVersion prints "agents <version>", or with asJSON the version, the VCS
// commit (empty when unknown), the Go version and the platform.
func (d Deps) printVersion(asJSON bool) int {
	v := d.Version
	if v == "" {
		v = "dev"
	}
	if !asJSON {
		fmt.Fprintf(d.Stdout, "agents %s\n", v)
		return exitOK
	}
	out := struct {
		Version string `json:"version"`
		Commit  string `json:"commit"`
		Go      string `json:"go"`
		OS      string `json:"os"`
		Arch    string `json:"arch"`
	}{Version: v, Go: runtime.Version(), OS: d.GOOS, Arch: runtime.GOARCH}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" {
				out.Commit = s.Value
			}
		}
	}
	if err := writeJSON(d.Stdout, out); err != nil {
		return d.fail(commandVersion, err)
	}
	return exitOK
}
