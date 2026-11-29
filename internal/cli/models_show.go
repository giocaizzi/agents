package cli

import (
	"cmp"
	"context"
	"fmt"
	"io"

	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/harness"
	"github.com/giocaizzi/agents/internal/term"
)

// Where a session model comes from.
const (
	sourceTyped          = "typed key"
	sourceTier           = "default tier"
	sourceHarnessDefault = "harness default"
	colHarness           = "HARNESS"
	colSource            = "SOURCE"
)

// sessionRow is the session model of one harness: -json shape and screen row.
type sessionRow struct {
	Harness string `json:"harness"`
	Model   string `json:"model"`
	Effort  string `json:"effort"`
	Source  string `json:"source"`
}

// modelsShowView is the -json document of agents models show.
type modelsShowView struct {
	Config   sectionView  `json:"config"`
	Session  []sessionRow `json:"session"`
	OMPRoles []ompRole    `json:"omp_roles"`
}

// sessionChoice returns the session model and effort agents writes for h and
// where the model comes from, mirroring the precedence of the renderers: the
// typed harness key, then the default tier, then the harness's own default.
func sessionChoice(c *config.Config, h config.Harness) sessionRow {
	typed := map[config.Harness][2]string{
		config.Codex: {c.Harness.Codex.Model, c.Harness.Codex.ModelReasoningEffort},
		config.Pi:    {c.Harness.Pi.DefaultModel, c.Harness.Pi.DefaultThinkingLevel},
		config.OMP:   {c.Harness.OMP.DefaultModel, c.Harness.OMP.DefaultThinkingLevel},
	}[h]
	typedModel, typedEffort := typed[0], typed[1]
	var tierModel, tierEffort string
	if t, ok := harness.DefaultTier(c); ok && harness.SupportsSession(h) {
		if tierModel = t.Model(h); tierModel != "" {
			tierEffort = t.EffortFor(h)
		}
	}
	row := sessionRow{Harness: string(h), Source: sourceHarnessDefault}
	switch {
	case typedModel != "":
		row.Model, row.Source = typedModel, sourceTyped
	case tierModel != "":
		row.Model, row.Source = tierModel, sourceTier
	}
	// opencode has no session-level effort.
	if h != config.OpenCode && harness.SupportsSession(h) {
		row.Effort = cmp.Or(typedEffort, tierEffort, c.Models.DefaultEffortLevel)
	}
	return row
}

func buildModelsShowView(r *config.Resolved) (modelsShowView, error) {
	rows, err := sectionRows(r, commandModels, nil)
	if err != nil {
		return modelsShowView{}, err
	}
	v := modelsShowView{Config: newSectionView(commandModels, rows), Session: []sessionRow{}, OMPRoles: []ompRole{}}
	for _, h := range harness.Selected(r.Harnesses) {
		v.Session = append(v.Session, sessionChoice(&r.Config, h))
		if h == config.OMP {
			v.OMPRoles = ompRoleRows(r)
		}
	}
	return v, nil
}

// runModelsConfig prints the resolved models config, the session model per
// selected harness and, with omp selected, its model roles.
func (d Deps) runModelsConfig(_ context.Context, args []string) int {
	const cmd = "models show"
	fs := d.newFlags(cmd)
	cf := addConfigFlags(fs)
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return d.parseFailure(fs, err)
	}
	if fs.NArg() > 0 {
		return d.failCode(cmd, fmt.Errorf("unexpected argument %q", fs.Arg(0)), exitUsage)
	}
	r, err := d.loadConfig(cf)
	if err != nil {
		return d.fail(cmd, err)
	}
	v, err := buildModelsShowView(r)
	if err != nil {
		return d.fail(cmd, err)
	}
	if *asJSON {
		if err := writeJSON(d.Stdout, v); err != nil {
			return d.fail(cmd, err)
		}
		return 0
	}
	renderModelsShow(d.Stdout, term.NewStyle(d.Stdout, d.Getenv), v)
	return 0
}

func renderModelsShow(w io.Writer, st term.Style, v modelsShowView) {
	st.Heading(w, "models show", "models config and session models", "")
	renderSection(w, st, "Config", v.Config.Keys, commandModels)

	fmt.Fprintln(w)
	st.Section(w, "Session models")
	if len(v.Session) == 0 {
		st.Empty(w, "")
	} else {
		rows := make([][]string, len(v.Session))
		for i, s := range v.Session {
			rows[i] = []string{st.M + s.Harness + st.O, orDash(s.Model), orDash(s.Effort), st.D + s.Source + st.O}
		}
		tiersTable(w, st, []string{colHarness, "MODEL", "EFFORT", colSource}, rows)
	}
	if len(v.OMPRoles) == 0 {
		return
	}

	fmt.Fprintln(w)
	st.Section(w, "OMP roles")
	rows := make([][]string, len(v.OMPRoles))
	for i, o := range v.OMPRoles {
		value := st.D + "unset" + st.O
		if o.Value != "" {
			value = o.Value
		}
		note := o.Note
		if note != "" {
			note = st.D + note + st.O
		}
		rows[i] = []string{st.M + o.Role + st.O, value, o.FallsBackTo, note}
	}
	tiersTable(w, st, []string{"ROLE", "VALUE", "FALLS BACK TO", "NOTE"}, rows)
}
