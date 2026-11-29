package cli

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/giocaizzi/agents/internal/catalog"
	"github.com/giocaizzi/agents/internal/doctor"
	"github.com/giocaizzi/agents/internal/term"
)

func ompCatalog() catalog.Catalog {
	priced := func(provider, id string, in, out float64) catalog.Model {
		return catalog.Model{Name: id, Provider: provider, ID: id, API: &catalog.Price{In: in, Out: out}}
	}
	return catalog.Catalog{Models: map[string]catalog.Model{
		"acme/small": priced("acme", "small", 0.1, 0.5),
		"acme/mid":   priced("acme", "mid", 1, 5),
		"acme/large": priced("acme", "large", 5, 25),
	}}
}

func ompRolesWithDefault(model string) []ompRole {
	return append([]ompRole{{Role: "default", Value: model, FallsBackTo: "root"}}, ompRoleTable()...)
}

func TestOMPRoleFindings(t *testing.T) {
	t.Parallel()
	cat := ompCatalog()

	t.Run("a pricey default warns once besides the info", func(t *testing.T) {
		t.Parallel()
		got := ompRoleFindings(cat, ompRolesWithDefault("acme/large"))
		if len(got) != 2 {
			t.Fatalf("findings = %+v, want an info and a warning", got)
		}
		info, warn := got[0], got[1]
		if info.Level != doctor.LevelInfo || info.Kind != doctor.KindOMPRoles || info.Harness != harnessOMP ||
			!strings.Contains(info.Text, "smol, slow, vision") || strings.Count(info.Text, "omp roles") != 1 {
			t.Errorf("info = %+v", info)
		}
		want := "omp smol and commit unset: they inherit default acme/large, priced above the catalog median"
		if warn.Level != doctor.LevelWarn || warn.Kind != doctor.KindOMPRoles || warn.Text != want {
			t.Errorf("warn = %+v, want text %q", warn, want)
		}
	})

	for name, model := range map[string]string{"a cheap default": "acme/small", "the median model": "acme/mid", "an unknown default": "acme/ghost", "no default": ""} {
		t.Run(name+" does not warn", func(t *testing.T) {
			t.Parallel()
			got := ompRoleFindings(cat, ompRolesWithDefault(model))
			if diff := cmp.Diff([]doctor.Level{doctor.LevelInfo}, levels(got)); diff != "" {
				t.Errorf("levels (-want +got):\n%s", diff)
			}
		})
	}
}

func TestOMPRoleFindingsSetRoles(t *testing.T) {
	t.Parallel()
	roles := ompRolesWithDefault("acme/large")
	for i := range roles {
		if roles[i].Role == "smol" || roles[i].Role == "commit" {
			roles[i].Value = "acme/small"
		}
	}
	got := ompRoleFindings(ompCatalog(), roles)
	if len(got) != 1 || strings.Contains(got[0].Text, "smol") || strings.Contains(got[0].Text, "commit") {
		t.Errorf("findings = %+v, want one info without smol and commit", got)
	}
}

func levels(fs []doctor.Finding) []doctor.Level {
	out := make([]doctor.Level, 0, len(fs))
	for _, f := range fs {
		out = append(out, f.Level)
	}
	return out
}

func TestRenderDoctorKindsQuiet(t *testing.T) {
	t.Parallel()
	// Titles carry the kind; quiet lines do not.
	var plain, quiet strings.Builder
	fs := []doctor.Finding{{Level: doctor.LevelInfo, Kind: doctor.KindOMPRoles, Harness: "omp", Text: "omp roles unset, so they fall back: smol"}}
	renderDoctorKinds(&plain, term.Style{}, fs, "", 0, map[string]string{"omp": "mixed (2 providers)"})
	if !strings.Contains(plain.String(), "omp: mixed (2 providers)\n  i omp roles unset") {
		t.Errorf("screen:\n%s", plain.String())
	}
	renderDoctorKinds(&quiet, term.Style{}, fs, "", 5, map[string]string{"omp": "mixed (2 providers)"})
	if strings.Contains(quiet.String(), "mixed") {
		t.Errorf("quiet:\n%s", quiet.String())
	}
}
