package cli

import (
	"fmt"
	"slices"

	"github.com/giocaizzi/agents/internal/catalog"
	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/doctor"
)

// Provider kinds of a harness.
const (
	kindSingle = "single"
	kindMixed  = "mixed"
)

// providerKind says how many account providers serve a harness's models: a
// single harness has one, a mixed one serves models of several.
type providerKind struct {
	Kind      string   // kindSingle or kindMixed
	Providers []string // single: its provider; mixed: the providers of the configured models, sorted
}

// Label is "single", or "mixed (n providers)", or "mixed" when no model is
// configured.
func (k providerKind) Label() string {
	if k.Kind == kindSingle || len(k.Providers) == 0 {
		return k.Kind
	}
	noun := "providers"
	if len(k.Providers) == 1 {
		noun = "provider"
	}
	return fmt.Sprintf("%s (%d %s)", k.Kind, len(k.Providers), noun)
}

// harnessProviderKind classifies harness h. A mixed harness lists the distinct
// providers of the models configured for it: the tiers and the session model.
func harnessProviderKind(c catalog.Catalog, cfg *config.Config, h config.Harness) providerKind {
	if p, ok := doctor.SingleProvider(string(h)); ok {
		return providerKind{Kind: kindSingle, Providers: []string{p}}
	}
	models := []string{sessionChoice(cfg, h).Model}
	for _, t := range cfg.Models.Tiers {
		models = append(models, t.Model(h))
	}
	providers := []string{}
	for _, m := range models {
		if m == "" {
			continue
		}
		if p := doctor.ModelProvider(c, m); p != "" && !slices.Contains(providers, p) {
			providers = append(providers, p)
		}
	}
	slices.Sort(providers)
	return providerKind{Kind: kindMixed, Providers: providers}
}

// kindLabels is the label of every harness in hs, by name.
func kindLabels(c catalog.Catalog, cfg *config.Config, hs []string) map[string]string {
	out := make(map[string]string, len(hs))
	for _, h := range hs {
		out[h] = harnessProviderKind(c, cfg, config.Harness(h)).Label()
	}
	return out
}
