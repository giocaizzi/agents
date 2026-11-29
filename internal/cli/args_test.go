package cli

import (
	"errors"
	"flag"
	"io"
	"slices"
	"strings"
	"testing"
	"time"
)

func argsTestFlags() (*flag.FlagSet, *bool, *string, *bool) {
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	n := fs.Bool("n", false, "")
	file := fs.String("file", "", "")
	j := fs.Bool("json", false, "")
	return fs, n, file, j
}

func TestParseInterspersed(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		args    []string
		n       bool
		file    string
		json    bool
		pos     []string
		wantErr bool
	}{
		{name: "flags first", args: []string{"-n", "a", "b"}, n: true, pos: []string{"a", "b"}},
		{name: "bool flag after positional", args: []string{"a", "-n"}, n: true, pos: []string{"a"}},
		{name: "bool flag between positionals", args: []string{"a", "-n", "b"}, n: true, pos: []string{"a", "b"}},
		{name: "value flag after positional", args: []string{"a", "-file", "f.toml"}, file: "f.toml", pos: []string{"a"}},
		{name: "dash-leading value", args: []string{"a", "-file", "-x"}, file: "-x", pos: []string{"a"}},
		{name: "equals form", args: []string{"a", "-file=f.toml", "--json"}, file: "f.toml", json: true, pos: []string{"a"}},
		{name: "equals value starting with dash", args: []string{"a", "-file=--help"}, file: "--help", pos: []string{"a"}},
		{name: "double dash ends flags", args: []string{"-n", "--", "-json", "a"}, n: true, pos: []string{"-json", "a"}},
		{name: "flag after double dash is positional", args: []string{"a", "--", "-n"}, pos: []string{"a", "-n"}},
		{name: "lone dash is positional", args: []string{"-file", "-", "-"}, file: "-", pos: []string{"-"}},
		{name: "positional order kept", args: []string{"c", "-n", "a", "-json", "b"}, n: true, json: true, pos: []string{"c", "a", "b"}},
		{name: "no args"},
		{name: "unknown flag after positional", args: []string{"a", "-bogus"}, wantErr: true},
		{name: "value flag without value", args: []string{"a", "-file"}, wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fs, n, file, j := argsTestFlags()
			err := parseInterspersed(fs, tt.args)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if *n != tt.n || *file != tt.file || *j != tt.json {
				t.Errorf("n=%v file=%q json=%v, want %v %q %v", *n, *file, *j, tt.n, tt.file, tt.json)
			}
			if !slices.Equal(fs.Args(), tt.pos) {
				t.Errorf("Args = %q, want %q", fs.Args(), tt.pos)
			}
		})
	}
}

func TestParseInterspersedHelpAfterPositional(t *testing.T) {
	t.Parallel()
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	if err := parseInterspersed(fs, []string{"a", "--help"}); !errors.Is(err, flag.ErrHelp) {
		t.Errorf("err = %v, want flag.ErrHelp", err)
	}
}

func TestUnknownFlagAfterPositionalExitsUsage(t *testing.T) {
	t.Parallel()
	d, _, errb, _ := usageDeps(t)
	if code := d.runUsageShowWith([]string{"anthropic", "-bogus"}, testFetcher(t, nil)); code != 2 {
		t.Errorf("code = %d, want 2; stderr %q", code, errb)
	}
}

// Flags after the positional argument behave like flags before it.
func TestFlagsAfterPositionalUsageShow(t *testing.T) {
	t.Parallel()
	run := func(args ...string) (int, string) {
		d, out, _, path := usageDeps(t)
		if err := writeUsageCache(path, sampleSnapshots(), usageNow.Add(-12*time.Minute)); err != nil {
			t.Fatal(err)
		}
		return d.runUsageShowWith(args, testFetcher(t, nil)), out.String()
	}
	c1, o1 := run("-json", "anthropic")
	c2, o2 := run("anthropic", "-json")
	if c1 != 0 || c2 != 0 || o1 == "" || o1 != o2 {
		t.Errorf("codes %d %d\nbefore: %s\nafter: %s", c1, c2, o1, o2)
	}
}

func TestFlagsAfterPositionalMCPShow(t *testing.T) {
	t.Parallel()
	a := runMCPShowCmd(t, mcpShowConfig, "mcp", "show", "-json", "docs")
	b := runMCPShowCmd(t, mcpShowConfig, "mcp", "show", "docs", "-json")
	if a.code != 0 || b.code != 0 || a.out != b.out {
		t.Errorf("codes %d %d\nbefore: %s\nafter: %s", a.code, b.code, a.out, b.out)
	}
}

func TestFlagsAfterPositionalPluginsShow(t *testing.T) {
	t.Parallel()
	e := showEnv(t)
	c1, o1, _ := e.show(t, "-json", "nosuchplugin")
	c2, o2, _ := e.show(t, "nosuchplugin", "-json")
	if c1 != c2 || o1 != o2 {
		t.Errorf("codes %d %d\nbefore: %s\nafter: %s", c1, c2, o1, o2)
	}
}

func TestFlagsAfterPositionalPromptShow(t *testing.T) {
	t.Parallel()
	e := newPromptEnv(t, promptLayers, allLayerFiles)
	c1, o1, _ := e.run(t, "prompt", "show", "-harness", "claude", "-profile", "work")
	c2, o2, _ := e.run(t, "prompt", "show", "-profile", "work", "-harness", "claude")
	if c1 != 0 || o1 == "" || c1 != c2 || o1 != o2 {
		t.Errorf("codes %d %d, %q vs %q", c1, c2, o1, o2)
	}
}

func TestFlagsAfterPositionalPromptEdit(t *testing.T) {
	t.Parallel()
	layers := strings.Replace(promptLayers, "[instructions.vars]", "edit_command = [\"ed\", \"{name}\"]\n[instructions.vars]", 1)
	e := newPromptEnv(t, layers, allLayerFiles)
	if code, _, errOut := e.run(t, "prompt", "edit", "core", "-profile", "work"); code != 0 {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	if len(e.ran) != 1 || !slices.Equal(e.ran[0], []string{"ed", "core"}) {
		t.Errorf("ran = %v", e.ran)
	}
}

func TestFlagsAfterPositionalConfigEdit(t *testing.T) {
	t.Parallel()
	e := newEditEnv(t, editValidCfg)
	e.env["EDITOR"] = e.editor(t, "ed", "true")
	if code, out, errOut := e.run(t, "-file", e.cfg); code != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
}

func TestFlagsAfterNothingRender(t *testing.T) {
	t.Parallel()
	d, out, _, _ := hermeticEnv(t, "")
	if code := d.Run(t.Context(), []string{"render", "-harness", "claude", "-json"}); code != 0 {
		t.Fatalf("code=%d", code)
	}
	first := out.String()
	out.Reset()
	if code := d.Run(t.Context(), []string{"render", "-json", "-harness", "claude"}); code != 0 || out.String() != first {
		t.Errorf("code=%d, output differs", code)
	}
}
