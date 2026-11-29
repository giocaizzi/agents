package cli

import (
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/harness"
	"github.com/giocaizzi/agents/internal/term"
)

// How an agent's model reaches a harness.
const (
	modeAssigned      = "assigned"       // written through the harness's per-agent setting
	modePluginDefault = "plugin default" // the tier has no model for the harness
	modeSession       = "session model"  // written as the harness's main session model
	modeUnsupported   = "unsupported"    // no per-agent setting: the plugin default applies
	noModel           = "-"
)

// tiersReport is the data of agents models tiers.
type tiersReport struct {
	Harnesses []string   `json:"harnesses"`
	Default   string     `json:"default,omitempty"`
	Tiers     []tierRow  `json:"tiers"`
	Agents    []agentRow `json:"agents"`
}

// tierRow is the model of one tier per harness.
type tierRow struct {
	Name   string            `json:"name"`
	Models map[string]string `json:"models"`
}

// agentRow is one assigned agent (or the main session) with its tier and,
// per harness, the effective model and how it is applied.
type agentRow struct {
	Agent   string                `json:"agent"`
	Tier    string                `json:"tier"`
	Effects map[string]agentModel `json:"harnesses"`
}

type agentModel struct {
	Model string `json:"model"`
	Mode  string `json:"mode"`
}

// runModelsTiers prints the tier x harness model matrix and the agent assignments.
func (d Deps) runModelsTiers(_ context.Context, args []string) int {
	fs := d.newFlags(commandModels + " " + commandTiers)
	cf := addConfigFlags(fs)
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return d.parseFailure(fs, err)
	}
	r, err := d.loadConfig(cf)
	if err != nil {
		fmt.Fprintf(d.Stderr, "models tiers: %v\n", err)
		return exitFindings
	}
	rep := buildTiersReport(r, d.harnessEnv(r).Agents)
	if *asJSON {
		if err := writeJSON(d.Stdout, rep); err != nil {
			fmt.Fprintf(d.Stderr, "models tiers: %v\n", err)
			return exitFindings
		}
		return exitOK
	}
	printTiers(d, rep)
	return exitOK
}

// buildTiersReport resolves the matrix and the assignments for the selected harnesses.
func buildTiersReport(r *config.Resolved, agents []string) tiersReport {
	c := &r.Config
	selected := harness.Selected(r.Harnesses)
	rep := tiersReport{Harnesses: []string{}, Default: c.Models.Default, Tiers: []tierRow{}, Agents: []agentRow{}}
	for _, h := range selected {
		rep.Harnesses = append(rep.Harnesses, string(h))
	}
	for _, name := range slices.Sorted(maps.Keys(c.Models.Tiers)) {
		row := tierRow{Name: name, Models: map[string]string{}}
		for _, h := range selected {
			row.Models[string(h)] = orDash(c.Models.Tiers[name].Model(h))
		}
		rep.Tiers = append(rep.Tiers, row)
	}
	if t, ok := harness.DefaultTier(c); ok {
		row := agentRow{Agent: "(session)", Tier: c.Models.Default, Effects: map[string]agentModel{}}
		for _, h := range selected {
			row.Effects[string(h)] = sessionEffect(t, h)
		}
		rep.Agents = append(rep.Agents, row)
	}
	assigned := harness.ResolveAssign(c, agents)
	for _, id := range slices.Sorted(maps.Keys(assigned)) {
		t := c.Models.Tiers[assigned[id]]
		row := agentRow{Agent: id, Tier: assigned[id], Effects: map[string]agentModel{}}
		for _, h := range selected {
			row.Effects[string(h)] = agentEffect(t, h)
		}
		rep.Agents = append(rep.Agents, row)
	}
	return rep
}

func sessionEffect(t config.Tier, h config.Harness) agentModel {
	switch {
	case !harness.SupportsSession(h):
		return agentModel{Model: noModel, Mode: modeUnsupported}
	case t.Model(h) == "":
		return agentModel{Model: noModel, Mode: modePluginDefault}
	}
	return agentModel{Model: t.Model(h), Mode: modeSession}
}

func agentEffect(t config.Tier, h config.Harness) agentModel {
	switch {
	case t.Model(h) == "":
		return agentModel{Model: noModel, Mode: modePluginDefault}
	case !harness.SupportsPerAgent(h):
		return agentModel{Model: noModel, Mode: modeUnsupported}
	}
	return agentModel{Model: t.Model(h), Mode: modeAssigned}
}

func orDash(s string) string {
	if s == "" {
		return noModel
	}
	return s
}

// printTiers writes the report: a heading, the tier matrix, then the agents.
func printTiers(d Deps, rep tiersReport) {
	st := term.NewStyle(d.Stdout, d.Getenv)
	st.Heading(d.Stdout, "models tiers", "model per tier and agent", "")

	st.Section(d.Stdout, "Tiers")
	if len(rep.Tiers) == 0 {
		fmt.Fprint(d.Stdout, "  ")
		st.Empty(d.Stdout, "")
	} else {
		header := append([]string{"TIER"}, rep.Harnesses...)
		rows := make([][]string, 0, len(rep.Tiers))
		for _, t := range rep.Tiers {
			row := append(make([]string, 0, 1+len(rep.Harnesses)), st.M+t.Name+st.O)
			for _, h := range rep.Harnesses {
				row = append(row, t.Models[h])
			}
			rows = append(rows, row)
		}
		tiersTable(d.Stdout, st, header, rows)
	}
	if len(rep.Agents) == 0 {
		return
	}

	fmt.Fprintln(d.Stdout)
	st.Section(d.Stdout, "Agents")
	header := append([]string{"AGENT", "TIER"}, rep.Harnesses...)
	rows := make([][]string, 0, len(rep.Agents))
	for _, a := range rep.Agents {
		row := []string{st.M + sanitize(a.Agent) + st.O, st.M + a.Tier + st.O}
		for _, h := range rep.Harnesses {
			e := a.Effects[h]
			switch e.Mode {
			case modeAssigned:
				row = append(row, e.Model)
			case modeSession:
				row = append(row, e.Model+" "+st.D+"("+e.Mode+")"+st.O)
			case modeUnsupported:
				row = append(row, st.D+e.Mode+st.O)
			default:
				row = append(row, e.Mode)
			}
		}
		rows = append(rows, row)
	}
	tiersTable(d.Stdout, st, header, rows)
}

// tiersTable writes a table two spaces deeper than its section title.
func tiersTable(w io.Writer, st term.Style, header []string, rows [][]string) {
	var b strings.Builder
	st.Table(&b, header, rows)
	for line := range strings.Lines(b.String()) {
		fmt.Fprint(w, "  "+line)
	}
}
