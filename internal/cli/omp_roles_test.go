package cli

import (
	"slices"
	"testing"

	"github.com/giocaizzi/agents/internal/config"
)

func TestOMPRoleRows(t *testing.T) {
	t.Parallel()
	rows := ompRoleRows(&config.Resolved{})
	roles := make([]string, 0, len(rows))
	for _, r := range rows {
		roles = append(roles, r.Role)
	}
	want := []string{"default", "smol", "slow", "vision", "plan", "commit", "tiny", "memory", "task", "advisor", "widget", "image", "web", "speech", "dictation", "judge"}
	if !slices.Equal(roles, want) {
		t.Errorf("roles = %v, want %v", roles, want)
	}
	if rows[0].Value != "" {
		t.Errorf("default value = %q without a model", rows[0].Value)
	}
	r := &config.Resolved{}
	r.Config.Harness.OMP.DefaultModel = "acme/big"
	rows = ompRoleRows(r)
	if rows[0].Value != "acme/big" {
		t.Errorf("default value = %q", rows[0].Value)
	}
	if rows[0].Origin != sourceTyped {
		t.Errorf("default origin = %q", rows[0].Origin)
	}
	for _, row := range rows[1:] {
		if row.Value != "" || row.Origin != "" || row.FallsBackTo == "" {
			t.Errorf("role %+v: want unset with a fallback", row)
		}
	}
}

func TestOMPRoleRowsSet(t *testing.T) {
	t.Parallel()
	r := &config.Resolved{}
	r.Config.Harness.OMP.ModelRoles = map[string]string{"smol": "acme/small-1:low", "default": "acme/big"}
	rows := ompRoleRows(r)
	if rows[0].Value != "acme/big" || rows[0].Origin != sourceTyped {
		t.Errorf("default = %+v", rows[0])
	}
	for _, row := range rows[1:] {
		switch row.Role {
		case "smol":
			if row.Value != "acme/small-1:low" || row.Origin != sourceTyped || row.FallsBackTo != "" {
				t.Errorf("smol = %+v", row)
			}
		default:
			if row.Value != "" || row.FallsBackTo == "" {
				t.Errorf("role %+v: want unset with a fallback", row)
			}
		}
	}
}

func TestOMPRoleTableMatchesConfigRoles(t *testing.T) {
	t.Parallel()
	got := make([]string, 1, 1+len(ompRoleTable()))
	got[0] = "default"
	for _, row := range ompRoleTable() {
		got = append(got, row.Role)
	}
	if !slices.Equal(got, config.OMPModelRoles()) {
		t.Errorf("table roles = %v, config roles = %v", got, config.OMPModelRoles())
	}
}
