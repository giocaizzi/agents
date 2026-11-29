package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	toml "github.com/pelletier/go-toml/v2"
	"go.yaml.in/yaml/v4"

	"github.com/giocaizzi/agents/internal/apply"
	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/harness"
	"github.com/giocaizzi/agents/internal/term"
)

// renderPlan renders the native files of r on this machine.
func (d Deps) renderPlan(r *config.Resolved) (harness.Plan, error) {
	plan, err := harness.Render(r, d.harnessEnv(r))
	if err != nil {
		return plan, fmt.Errorf("render: %w", err)
	}
	return plan, nil
}

func (d Deps) runRender(_ context.Context, args []string) int {
	fs := d.newFlags(commandRender)
	cf := addConfigFlags(fs)
	only := fs.String("harness", "", "print only the targets of this harness")
	full := fs.Bool("full", false, "print the managed content of each target, not only its keys")
	asJSON := fs.Bool("json", false, "print the targets as JSON")
	if err := fs.Parse(args); err != nil {
		return d.parseFailure(fs, err)
	}
	r, err := d.loadConfig(cf)
	if err != nil {
		fmt.Fprintln(d.Stderr, err)
		return exitFindings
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
	want := strings.ToLower(strings.TrimSpace(*only))
	var targets []apply.Target
	for _, t := range plan.Targets {
		if want == "" || t.Owner == want {
			targets = append(targets, t)
		}
	}
	if *asJSON {
		return d.renderJSON(targets, *full)
	}
	return d.renderText(targets, *full)
}

// renderJSON prints the -json document; nothing reaches stdout when a body
// cannot be built.
func (d Deps) renderJSON(targets []apply.Target, full bool) int {
	docs := make([]renderTargetDoc, 0, len(targets))
	for _, t := range targets {
		doc, err := buildRenderDoc(t, full)
		if err != nil {
			fmt.Fprintf(d.Stderr, "%s: %v\n", t.Path, err)
			return exitFindings
		}
		docs = append(docs, doc)
	}
	if err := writeJSON(d.Stdout, renderDoc{SchemaVersion: 1, Targets: docs}); err != nil {
		return d.fail(commandRender, err)
	}
	return exitOK
}

// renderText prints each target: a decorated header block on a terminal, the
// plain one-line header otherwise, then the summary or, with full, the raw body.
func (d Deps) renderText(targets []apply.Target, full bool) int {
	st := term.NewStyle(d.Stdout, d.Getenv)
	decorate := d.tty(d.Stdout)
	for i, t := range targets {
		writeRenderHeader(d.Stdout, st, t, decorate, i > 0)
		if !full {
			if !decorate {
				fmt.Fprintf(d.Stdout, "  %s%s%s\n", st.D, managedSummary(t), st.O)
			}
			continue
		}
		body, err := renderBody(t)
		if err != nil {
			fmt.Fprintf(d.Stderr, "%s: %v\n", t.Path, err)
			return exitFindings
		}
		if decorate {
			fmt.Fprintln(d.Stdout)
		}
		fmt.Fprint(d.Stdout, body)
		if !strings.HasSuffix(body, "\n") {
			fmt.Fprintln(d.Stdout)
		}
	}
	return exitOK
}

// writeRenderHeader prints the header of one target: the decorated block on a
// terminal (after a blank line when it is not the first), else the plain
// one-line header.
func writeRenderHeader(w io.Writer, st term.Style, t apply.Target, decorate, notFirst bool) {
	if decorate {
		if notFirst {
			fmt.Fprintln(w)
		}
		writeRenderBlock(w, st, t)
		return
	}
	note := ""
	if t.CheckOnly {
		note = ", check only"
	}
	fmt.Fprintf(w, "%s# %s%s (%s, %s%s)\n", st.B, t.Path, st.O, t.Owner, formatName(t.Format), note)
}

// renderBody is the managed content of t with its secrets redacted.
func renderBody(t apply.Target) (string, error) {
	body, err := managedText(t)
	if err != nil {
		return "", err
	}
	return apply.Redact(body, t.Sensitive), nil
}

// writeRenderBlock prints the decorated header of one target on a terminal.
func writeRenderBlock(w io.Writer, st term.Style, t apply.Target) {
	fmt.Fprintf(w, "%s── %s ──%s\n", st.B, sanitize(t.Path), st.O)
	pairs := [][2]string{{"owner", t.Owner}, {"format", formatName(t.Format)}}
	if t.CheckOnly {
		pairs = append(pairs, [2]string{"mode", "check only"})
	}
	pairs = append(pairs, [2]string{"managed", managedSummary(t)})
	st.KV(w, pairs)
}

// renderDoc is the -json document of render (schema_version 1). Content is
// set only with -full, exactly as the text mode prints it (secrets redacted).
type renderDoc struct {
	SchemaVersion int               `json:"schema_version"`
	Targets       []renderTargetDoc `json:"targets"`
}

type renderTargetDoc struct {
	Path        string   `json:"path"`
	Owner       string   `json:"owner"`
	Format      string   `json:"format"`
	CheckOnly   bool     `json:"check_only"`
	ManagedKeys []string `json:"managed_keys"`
	Content     *string  `json:"content,omitempty"`
}

func buildRenderDoc(t apply.Target, full bool) (renderTargetDoc, error) {
	doc := renderTargetDoc{Path: t.Path, Owner: t.Owner, Format: formatName(t.Format), CheckOnly: t.CheckOnly, ManagedKeys: managedKeys(t)}
	if full {
		body, err := renderBody(t)
		if err != nil {
			return doc, err
		}
		doc.Content = &body
	}
	return doc, nil
}

func formatName(f apply.Format) string {
	switch f {
	case apply.JSON:
		return "json"
	case apply.JSONC:
		return "jsonc"
	case apply.TOML:
		return "toml"
	case apply.YAML:
		return "yaml"
	case apply.Text:
		return "text"
	default:
		return "text"
	}
}

// managedText formats the keys agents manages in t.
func managedText(t apply.Target) (string, error) {
	switch t.Format {
	case apply.Text:
		s, ok := t.Managed.(string)
		if !ok {
			return "", errors.New("text target has non-text content")
		}
		return s, nil
	case apply.TOML:
		b, err := toml.Marshal(plainValue(t.Managed))
		if err != nil {
			return "", fmt.Errorf("marshal toml: %w", err)
		}
		return string(b), nil
	case apply.YAML:
		var buf bytes.Buffer
		enc := yaml.NewEncoder(&buf)
		enc.SetIndent(2)
		if err := enc.Encode(plainValue(t.Managed)); err != nil {
			return "", fmt.Errorf("encode yaml: %w", err)
		}
		if err := enc.Close(); err != nil {
			return "", fmt.Errorf("encode yaml: %w", err)
		}
		return buf.String(), nil
	case apply.JSON, apply.JSONC:
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		if err := enc.Encode(plainValue(t.Managed)); err != nil {
			return "", fmt.Errorf("encode json: %w", err)
		}
		return buf.String(), nil
	}
	return "", fmt.Errorf("unknown format %d", t.Format)
}

// plainValue converts ordered objects to plain maps and slices for the encoders.
func plainValue(v any) any {
	switch t := v.(type) {
	case *apply.Object:
		m := make(map[string]any, len(t.Keys))
		for _, k := range t.Keys {
			m[k] = plainValue(t.Values[k])
		}
		return m
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = plainValue(e)
		}
		return out
	default:
		return v
	}
}

// managedSummary is a one-line description of what agents manages in t: the
// top-level keys of a document, or the size of a text file.
func managedSummary(t apply.Target) string {
	if t.Format == apply.Text {
		text, _ := t.Managed.(string)
		return fmt.Sprintf("text, %d lines", strings.Count(text, "\n")+1)
	}
	m, ok := plainValue(t.Managed).(map[string]any)
	if !ok || len(m) == 0 {
		return "no managed keys"
	}
	keys := slices.Sorted(maps.Keys(m))
	return fmt.Sprintf("%d keys: %s", len(keys), strings.Join(keys, ", "))
}
