package cli

import "github.com/giocaizzi/agents/internal/config"

// ompRole is one oh-my-pi model role: the value agents writes (empty when it
// writes none) and where it comes from, what OMP falls back to when the role is
// unset, and a note.
type ompRole struct {
	Role        string `json:"role"`
	Value       string `json:"value"`
	Origin      string `json:"origin"`
	FallsBackTo string `json:"falls_back_to"`
	Note        string `json:"note"`
}

const (
	ompBuiltIn    = "OMP built-in list"
	ompDefault    = "OMP default"
	ompKindModels = "OMP built-in model-kind default"
	notVerified   = "not verified"
)

// ompRoleTable returns the fallback of every OMP model role other than default,
// from oh-my-pi v19.3.0 (https://github.com/can1357/oh-my-pi): docs/models.md
// lines 872-890, packages/coding-agent/src/config/model-resolver.ts lines
// 1331-1364 and packages/coding-agent/src/commit/model-selection.ts line 46.
// A role harness.omp.model_roles does not set is shown as unset.
func ompRoleTable() []ompRole {
	return []ompRole{
		{Role: "smol", FallsBackTo: "default, else " + ompBuiltIn},
		{Role: "slow", FallsBackTo: "default, else " + ompBuiltIn},
		{Role: "vision", FallsBackTo: ompDefault, Note: notVerified},
		{Role: "plan", FallsBackTo: ompDefault, Note: notVerified},
		{Role: "commit", FallsBackTo: "smol, then default"},
		{Role: "tiny", FallsBackTo: "smol"},
		{Role: "memory", FallsBackTo: "tiny, then the smol list"},
		{Role: "task", FallsBackTo: ompDefault, Note: notVerified},
		{Role: "advisor", FallsBackTo: "slow", Note: "configured slow only, never the active model"},
		{Role: "widget", FallsBackTo: "like smol"},
		{Role: "image", FallsBackTo: ompKindModels},
		{Role: "web", FallsBackTo: ompKindModels},
		{Role: "speech", FallsBackTo: ompKindModels},
		{Role: "dictation", FallsBackTo: ompKindModels},
		{Role: "judge", FallsBackTo: ompKindModels},
	}
}

// ompRoleRows lists the OMP model roles in OMP's order: default with the model
// agents writes, then every other role with the selector harness.omp.model_roles
// sets (and its origin) or unset with its fallback.
func ompRoleRows(r *config.Resolved) []ompRole {
	s := sessionChoice(&r.Config, config.OMP)
	rows := make([]ompRole, 0, 1+len(ompRoleTable()))
	def := ompRole{Role: "default", Value: s.Model, FallsBackTo: "root"}
	if s.Model != "" {
		def.Origin = s.Source
	}
	rows = append(rows, def)
	for _, row := range ompRoleTable() {
		if v := r.Config.Harness.OMP.ModelRoles[row.Role]; v != "" {
			row = ompRole{Role: row.Role, Value: v, Origin: sourceTyped}
		}
		rows = append(rows, row)
	}
	return rows
}
