package cli

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/feature"
	"github.com/giocaizzi/agents/internal/term"
)

// runFeatures prints the feature matrix: which config keys each harness
// supports.
func (d Deps) runFeatures(_ context.Context, args []string) int {
	fs := d.newFlags(commandConfig + " " + commandFeatures)
	harnesses := fs.String("harnesses", "", "comma-separated harnesses to show (default: all)")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := parseInterspersed(fs, args); err != nil {
		return d.parseFailure(fs, err)
	}
	ids := feature.HarnessIDs()
	if *harnesses != "" {
		ids = ids[:0:0]
		for h := range strings.SplitSeq(*harnesses, ",") {
			h = strings.TrimSpace(h)
			if !config.Harness(h).Valid() {
				return d.failCode("config features", fmt.Errorf("unknown harness %q", h), exitUsage)
			}
			if !slices.Contains(ids, h) {
				ids = append(ids, h)
			}
		}
	}
	// Show the harnesses in canonical order whatever order they were given in.
	ids = slices.DeleteFunc(slices.Clone(feature.HarnessIDs()), func(h string) bool { return !slices.Contains(ids, h) })
	rows := featureRows(ids)

	if *asJSON {
		out := struct {
			Harnesses []string          `json:"harnesses"`
			Features  []feature.Feature `json:"features"`
		}{ids, rows}
		if err := writeJSON(d.Stdout, out); err != nil {
			return d.fail("config features", err)
		}
		return exitOK
	}

	st := term.NewStyle(d.Stdout, d.Getenv)
	st.Heading(d.Stdout, "config features", "", "")
	var table [][]string
	for _, f := range rows {
		if f.Scope == feature.ScopeInternal {
			continue
		}
		cells := []string{st.M + f.Key + st.O}
		for _, h := range ids {
			cells = append(cells, featureCell(st, f.Cells, h))
		}
		table = append(table, cells)
	}
	st.Table(d.Stdout, append([]string{"KEY"}, ids...), table)
	fmt.Fprintf(d.Stdout, "\n  %s✓ written   - no native setting   planned: the harness has one, agents does not write it yet%s\n", st.D, st.O)
	return exitOK
}

// featureRows is the feature table with the cells of ids only. A harness-scoped
// key of another harness is dropped.
func featureRows(ids []string) []feature.Feature {
	var out []feature.Feature
	for _, f := range feature.Features {
		cells := map[string]feature.Cell{}
		for _, h := range ids {
			if c, ok := f.Cells[h]; ok {
				cells[h] = c
			}
		}
		if f.Scope == feature.ScopeHarness && len(cells) == 0 {
			continue
		}
		f.Cells = cells
		if len(cells) == 0 {
			f.Cells = nil
		}
		out = append(out, f)
	}
	return out
}

// featureCell is the coloured matrix cell of harness h.
func featureCell(st term.Style, cells map[string]feature.Cell, h string) string {
	switch sym := featureSymbol(cells, h); sym {
	case "✓":
		return st.G + sym + st.O
	case "-":
		return st.D + sym + st.O
	case "":
		return ""
	default:
		return st.Y + sym + st.O
	}
}

func featureSymbol(cells map[string]feature.Cell, h string) string {
	c, ok := cells[h]
	switch {
	case !ok:
		return ""
	case c.Status == feature.StatusRendered:
		return "✓"
	case c.Status == feature.StatusUnsupported:
		return "-"
	}
	return string(feature.StatusPlanned)
}
