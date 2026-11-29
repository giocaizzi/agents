package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	toml "github.com/pelletier/go-toml/v2"

	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/term"
)

// runConfig dispatches the config subcommands. Without a subcommand, it runs
// show.
func (d Deps) runConfig(ctx context.Context, args []string) int {
	if len(args) > 0 && (args[0] == "-h" || args[0] == helpFlag || args[0] == helpCmd) {
		return d.explicitHelp(ctx, append([]string{commandConfig}, args[1:]...))
	}
	subcmd := commandShow
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		subcmd = args[0]
		rest = args[1:]
	}
	switch subcmd {
	case commandShow:
		return d.runConfigShow(rest)
	case commandInit:
		return d.runInit(ctx, rest)
	case commandSchema:
		return d.runSchema(ctx, rest)
	case commandFeatures:
		return d.runFeatures(ctx, rest)
	default:
		fmt.Fprintf(d.Stderr, "config: unknown subcommand %q (want show, init, schema, features)\n\n", subcmd)
		d.printHelp(d.Stderr, commandConfig, nil)
		return exitUsage
	}
}

func (d Deps) runConfigShow(args []string) int {
	fs := d.newFlags(commandConfig + " " + commandShow)
	cf := addConfigFlags(fs)
	asJSON := fs.Bool("json", false, "print JSON")
	origin := fs.Bool("origin", false, "name the layer that set each key")
	if err := fs.Parse(args); err != nil {
		return d.parseFailure(fs, err)
	}
	r, err := d.loadConfig(cf)
	if err != nil {
		fmt.Fprintln(d.Stderr, err)
		return exitFindings
	}

	var out string
	switch {
	case *origin:
		out, err = originLines(r)
	case *asJSON:
		var b []byte
		b, err = json.MarshalIndent(r.Config, "", "  ")
		out = string(b) + "\n"
	default:
		var b []byte
		b, err = toml.Marshal(r.Config)
		if err == nil && d.tty(d.Stdout) {
			d.renderConfigShow(r, string(b))
			return exitOK
		}
		out = configHeader(r) + string(b)
	}
	if err != nil {
		fmt.Fprintf(d.Stderr, "config show: %v\n", err)
		return exitFindings
	}
	fmt.Fprint(d.Stdout, out)
	return exitOK
}

// renderConfigShow is the TTY screen of config show: a heading, the inputs of
// the resolved config as a key-value block, then the TOML body coloured.
func (d Deps) renderConfigShow(r *config.Resolved, body string) {
	st := term.NewStyle(d.Stdout, d.Getenv)
	files, profile, harnesses, how := configInputs(r)
	st.Heading(d.Stdout, "config show", "", "")
	st.KV(d.Stdout, [][2]string{
		{"files", st.M + sanitize(files) + st.O},
		{"profile", st.M + sanitize(profile) + st.O},
		{"harnesses (" + how + ")", st.M + sanitize(harnesses) + st.O},
	})
	fmt.Fprintln(d.Stdout)
	st.HighlightTOML(d.Stdout, body)
}

// configInputs describes the inputs of the resolved config for display.
func configInputs(r *config.Resolved) (files, profile, harnesses, how string) {
	files = noneValue
	if len(r.Files) > 0 {
		files = strings.Join(r.Files, ", ")
	}
	profile = r.Profile
	if profile == "" {
		profile = noneValue
	}
	names := make([]string, 0, len(r.Harnesses))
	for _, h := range r.Harnesses {
		names = append(names, string(h))
	}
	how = "configured"
	if r.HarnessesDetected {
		how = "detected"
	}
	return files, profile, strings.Join(names, ", "), how
}

// configHeader names the inputs of the resolved config as TOML comments.
func configHeader(r *config.Resolved) string {
	files, profile, harnesses, how := configInputs(r)
	return fmt.Sprintf("# files: %s\n# profile: %s\n# harnesses (%s): %s\n\n", files, profile, how, harnesses)
}

// originLines prints one "key = value  # origin" line per leaf, sorted by key.
func originLines(r *config.Resolved) (string, error) {
	raw, err := json.Marshal(r.Config)
	if err != nil {
		return "", fmt.Errorf("marshal config: %w", err)
	}
	var tree map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&tree); err != nil {
		return "", fmt.Errorf("decode config: %w", err)
	}
	if len(r.Config.Harnesses) == 0 {
		names := make([]any, 0, len(r.Harnesses))
		for _, h := range r.Harnesses {
			names = append(names, string(h))
		}
		tree["harnesses"] = names
	}
	var b strings.Builder
	for _, key := range slices.Sorted(maps.Keys(r.Origin)) {
		v, ok := lookup(tree, key)
		if !ok {
			continue
		}
		val, err := json.Marshal(v)
		if err != nil {
			return "", fmt.Errorf("format %s: %w", key, err)
		}
		fmt.Fprintf(&b, "%s = %s  # %s\n", key, val, r.Origin[key])
	}
	return b.String(), nil
}

// lookup follows a dotted key through nested maps, joining segments that hold
// dots themselves (the loader's leaf keys are dotted paths).
func lookup(m map[string]any, key string) (any, bool) {
	if v, ok := m[key]; ok {
		return v, true
	}
	for i := range len(key) {
		if key[i] != '.' {
			continue
		}
		sub, ok := m[key[:i]].(map[string]any)
		if !ok {
			continue
		}
		if v, ok := lookup(sub, key[i+1:]); ok {
			return v, true
		}
	}
	return nil, false
}

// runSchema prints the JSON Schema of the configuration.
func (d Deps) runSchema(_ context.Context, args []string) int {
	fs := d.newFlags(commandConfig + " " + commandSchema)
	if err := fs.Parse(args); err != nil {
		return d.parseFailure(fs, err)
	}
	b, err := config.Schema()
	if err != nil {
		fmt.Fprintf(d.Stderr, "config schema: %v\n", err)
		return exitFindings
	}
	if _, err := d.Stdout.Write(b); err != nil {
		fmt.Fprintf(d.Stderr, "config schema: %v\n", err)
		return exitFindings
	}
	return exitOK
}
