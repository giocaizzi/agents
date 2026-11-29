package cli

import (
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/giocaizzi/agents/internal/apply"
	"github.com/giocaizzi/agents/internal/finding"
	"github.com/giocaizzi/agents/internal/harnesscli"
	"github.com/giocaizzi/agents/internal/term"
)

// Statuses of an install row, shared by the screen and the -json document.
const (
	installDone    = "done"
	installPlanned = "planned"
	installPresent = "present"
	installDrift   = "drift"
	installRefused = "refused"
	installError   = "error"
	labelWarning   = "warning" // the stderr label of a warning finding
)

// installRow is one harness CLI action of an apply run.
type installRow struct {
	Harness  string
	Action   string
	Status   string
	Text     string // the line shown on the screen, after the glyph
	Kind     term.Kind
	Err      string
	Commands []string // dry run: what would run
}

// applyView is everything the apply and mcp sync screens show: the CLI
// actions and the native file results of one run.
type applyView struct {
	Cmd     string
	Dry     bool
	Install []installRow
	Results []apply.Result
}

// applyExit is 1 when a result failed or a target was refused.
func applyExit(results []apply.Result) int {
	for _, res := range results {
		if res.Err != nil || res.Status == apply.StatusRefused {
			return exitFindings
		}
	}
	return exitOK
}

// writeApplyScreen prints the result screen of apply and mcp sync.
func writeApplyScreen(w io.Writer, st term.Style, v applyView) {
	meta := ""
	if v.Dry {
		meta = "dry run"
	}
	st.Heading(w, v.Cmd, "", meta)
	if len(v.Install) > 0 {
		st.Section(w, "Harness CLIs")
		for _, row := range v.Install {
			fmt.Fprintf(w, "    %s %s\n", st.Glyph(row.Kind), sanitize(row.Text))
			for _, c := range row.Commands {
				fmt.Fprintf(w, "      %s%s%s\n", st.D, sanitize(c), st.O)
			}
		}
		fmt.Fprintln(w)
	}
	st.Section(w, "Native files")
	if len(v.Results) == 0 {
		fmt.Fprint(w, "  ")
		st.Empty(w, "")
		return
	}
	for _, res := range v.Results {
		writeTargetRow(w, st, res)
		if v.Dry && res.Diff != "" {
			writeDiff(w, st, res.Diff)
		}
	}
	fmt.Fprintf(w, "\n  %s%s%s\n", st.D, applySummary(v.Results).line(), st.O)
}

// targetWord is the label and glyph of a native file result.
func targetWord(st term.Style, res apply.Result) (glyph, word string) {
	if res.Err != nil && res.Status != apply.StatusRefused {
		return st.Glyph(term.Err), installError
	}
	switch res.Status {
	case apply.StatusCreate:
		return st.G + "+" + st.O, "created"
	case apply.StatusUpdate:
		return st.Y + "~" + st.O, "updated"
	case apply.StatusDelete:
		return st.Y + "-" + st.O, "deleted"
	case apply.StatusUnchanged:
		return st.D + "=" + st.O, "unchanged"
	case apply.StatusDrift:
		return st.Glyph(term.Warn), "drift"
	case apply.StatusRefused:
		return st.Glyph(term.Err), "refused"
	}
	return st.Glyph(term.Skip), string(res.Status)
}

func writeTargetRow(w io.Writer, st term.Style, res apply.Result) {
	glyph, word := targetWord(st, res)
	fmt.Fprintf(w, "    %s %s %s", glyph, term.Pad(word, len("unchanged")), sanitize(res.Target.Path))
	if n := len(managedKeys(res.Target)); n > 0 {
		fmt.Fprintf(w, "   %s%d %s%s", st.D, n, plural(n, "key", "keys"), st.O)
	}
	fmt.Fprintln(w)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// writeDiff prints a diff. Without colour it is the engine's text, byte for
// byte; with colour it is indented, + lines green and - lines red.
func writeDiff(w io.Writer, st term.Style, diff string) {
	if st.G == "" {
		fmt.Fprint(w, diff)
		if !strings.HasSuffix(diff, "\n") {
			fmt.Fprintln(w)
		}
		return
	}
	for line := range strings.Lines(strings.TrimSuffix(diff, "\n")) {
		line = strings.TrimSuffix(line, "\n")
		color := ""
		switch {
		case strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++"):
			color = st.G
		case strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---"):
			color = st.R
		}
		if color == "" {
			fmt.Fprintf(w, "      %s\n", line)
			continue
		}
		fmt.Fprintf(w, "      %s%s%s\n", color, line, st.O)
	}
}

// managedKeys is the sorted list of top-level keys agents manages in t; empty
// for a text file.
func managedKeys(t apply.Target) []string {
	if t.Format == apply.Text {
		return []string{}
	}
	m, ok := plainValue(t.Managed).(map[string]any)
	if !ok {
		return []string{}
	}
	return slices.Sorted(maps.Keys(m))
}

type counts struct {
	Changed   int `json:"changed"`
	Unchanged int `json:"unchanged"`
	Refused   int `json:"refused"`
	Drift     int `json:"drift"`
	Errors    int `json:"errors"`
}

func applySummary(results []apply.Result) counts {
	var c counts
	for _, res := range results {
		switch {
		case res.Status == apply.StatusRefused:
			c.Refused++
		case res.Err != nil:
			c.Errors++
		case res.Status == apply.StatusDrift:
			c.Drift++
		case res.Status == apply.StatusUnchanged:
			c.Unchanged++
		default:
			c.Changed++
		}
	}
	return c
}

// line is the footer, without the zero parts.
func (c counts) line() string {
	var parts []string
	for _, p := range []struct {
		n    int
		word string
	}{{c.Changed, "changed"}, {c.Unchanged, "unchanged"}, {c.Refused, "refused"}, {c.Drift, "drift"}, {c.Errors, plural(c.Errors, installError, installError+"s")}} {
		if p.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", p.n, p.word))
		}
	}
	return strings.Join(parts, " · ")
}

// applyDoc is the -json document of apply and mcp sync (schema_version 1). It
// carries what the screen shows and nothing more: no file content, only the
// redacted diff of a dry run.
type applyDoc struct {
	SchemaVersion int               `json:"schema_version"`
	DryRun        bool              `json:"dry_run"`
	Targets       []applyTargetDoc  `json:"targets"`
	Install       []applyInstallDoc `json:"install"`
	Summary       counts            `json:"summary"`
}

type applyTargetDoc struct {
	Path   string   `json:"path"`
	Owner  string   `json:"owner"`
	Status string   `json:"status"`
	Keys   []string `json:"keys"`
	Diff   string   `json:"diff"`
	Error  string   `json:"error"`
}

type applyInstallDoc struct {
	Harness  string   `json:"harness"`
	Action   string   `json:"action"`
	Status   string   `json:"status"`
	Error    string   `json:"error"`
	Commands []string `json:"commands"`
}

func buildApplyDoc(v applyView) applyDoc {
	doc := applyDoc{SchemaVersion: 1, DryRun: v.Dry, Summary: applySummary(v.Results)}
	doc.Targets = make([]applyTargetDoc, 0, len(v.Results))
	for _, res := range v.Results {
		t := applyTargetDoc{
			Path:   res.Target.Path,
			Owner:  res.Target.Owner,
			Status: string(res.Status),
			Keys:   managedKeys(res.Target),
		}
		if v.Dry {
			t.Diff = res.Diff
		}
		if res.Err != nil {
			t.Error = res.Err.Error()
			if res.Status != apply.StatusRefused {
				t.Status = installError
			}
		}
		doc.Targets = append(doc.Targets, t)
	}
	doc.Install = make([]applyInstallDoc, 0, len(v.Install))
	for _, row := range v.Install {
		doc.Install = append(doc.Install, applyInstallDoc{
			Harness: row.Harness, Action: row.Action, Status: row.Status, Error: row.Err,
			Commands: nonNil(row.Commands),
		})
	}
	return doc
}

// emitApply writes the screen, or the -json document, and returns the exit code
// of the results.
func (d Deps) emitApply(v applyView, asJSON bool) int {
	code := applyExit(v.Results)
	for _, row := range v.Install {
		if row.Status == installError || row.Status == installRefused {
			code = exitFindings
		}
	}
	if asJSON {
		if err := writeJSON(d.Stdout, buildApplyDoc(v)); err != nil {
			return d.fail(v.Cmd, err)
		}
		return code
	}
	writeApplyScreen(d.Stdout, term.NewStyle(d.Stdout, d.Getenv), v)
	return code
}

// failFindings prints the findings that stopped a run: on stdout as check
// does, or on stderr in -json mode so that stdout stays empty.
func (d Deps) failFindings(cmd string, findings []finding.Finding, asJSON bool) int {
	sortFindings(findings)
	w := d.Stdout
	if asJSON {
		w = d.Stderr
	}
	renderFindings(w, term.NewStyle(w, d.Getenv), findings, cmd, "", "config ok", 0)
	return exitFindings
}

// installFindingRows reports the planner's findings on stderr and turns its
// errors into rows of the Harness CLIs section.
func (d Deps) installFindingRows(findings []finding.Finding) []installRow {
	var rows []installRow
	for _, f := range findings {
		label := "note"
		switch f.Severity {
		case finding.Error:
			label = installError
			row := installRow{Harness: strings.TrimPrefix(f.Where, "install.method."), Action: "install", Status: installError, Kind: term.Err, Err: f.Message}
			row.Text = "error install " + row.Harness
			if f.Where == commandPrune {
				row.Harness, row.Action, row.Text = "", commandPrune, "error prune"
			}
			rows = append(rows, row)
		case finding.Warning:
			label = labelWarning
		case finding.Info:
		}
		fmt.Fprintf(d.Stderr, "%s: %s: %s\n", label, f.Where, f.Message)
	}
	return rows
}

// runInstallRows runs actions and returns one row per result. Installer
// output and failure causes go to stderr.
func (d Deps) runInstallRows(ctx context.Context, ex harnesscli.Executor, in harnesscli.Inputs, st *harnesscli.State, actions []harnesscli.Action, dry bool) []installRow {
	results := harnesscli.Run(ctx, ex, in, st, actions, dry, d.Stderr)
	rows := make([]installRow, 0, len(results))
	for i, res := range results {
		h := string(res.Harness)
		row := installRow{Harness: h, Action: actions[i].Kind, Status: installDone, Kind: term.OK, Commands: res.Lines}
		if dry {
			row.Status, row.Kind = installPlanned, term.Info
		}
		would := ""
		if dry {
			would = "would "
		}
		switch res.Word {
		case harnesscli.WordInstall:
			row.Text = strings.Join(strings.Fields(fmt.Sprintf("%s %s %s %s", installVerb("install", dry), h, res.Method, res.Version)), " ")
		case harnesscli.WordRemove:
			row.Text = strings.Join(strings.Fields(fmt.Sprintf("%s %s %s", installVerb("remove", dry), h, res.Method)), " ")
		case harnesscli.WordDrift:
			row.Status, row.Kind = installDrift, term.Warn
			row.Text = fmt.Sprintf("%sdrop the record of %s (the CLI changed outside agents)", would, h)
		case harnesscli.WordRefused:
			row.Status, row.Kind = installRefused, term.Err
			row.Text = fmt.Sprintf("refused remove %s (not installed by agents)", h)
		case harnesscli.WordPresent:
			row.Status, row.Kind = installPresent, term.OK
			row.Text = fmt.Sprintf("%s already installed (%s)", h, res.Source)
		case harnesscli.WordError:
			kind := actions[i].Kind
			if kind == harnesscli.KindForget {
				kind = harnesscli.KindRemove
			}
			row.Action, row.Status, row.Kind = kind, installError, term.Err
			row.Text = fmt.Sprintf("error %s %s", kind, h)
		}
		if res.Err != nil {
			row.Err = res.Err.Error()
			fmt.Fprintf(d.Stderr, "%s: %v\n", res.Harness, res.Err)
		}
		rows = append(rows, row)
	}
	return rows
}

func installVerb(word string, dry bool) string {
	switch {
	case dry:
		return "would " + word
	case word == "install":
		return "installed"
	default:
		return "removed"
	}
}
