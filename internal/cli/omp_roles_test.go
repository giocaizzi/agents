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
	for _, row := range rows[1:] {
		if row.Value != "" || row.FallsBackTo == "" {
			t.Errorf("role %+v: want unset with a fallback", row)
		}
	}
}
