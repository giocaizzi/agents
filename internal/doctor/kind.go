package doctor

import (
	"slices"
	"strings"

	"github.com/giocaizzi/agents/internal/catalog"
)

// KindOMPRoles is the Kind of the OMP role findings, which the caller builds
// (the role table lives in the CLI).
const KindOMPRoles Kind = "omp-roles"

// Account providers of the single harnesses.
const (
	provAnthropic = "anthropic"
	provOpenAI    = "openai"
	provGoogle    = "google"
)

// SingleProvider is the account provider that serves every model of harness h
// when it has exactly one: the provider of the logged-in account, so Copilot
// and VS Code are github-copilot even though the account serves models of
// several catalog providers. ok is false for harnesses that serve models of
// several providers (opencode, pi, omp) and for unknown names.
func SingleProvider(h string) (string, bool) {
	switch h {
	case hClaude:
		return provAnthropic, true
	case hCodex:
		return provOpenAI, true
	case hAntigravity:
		return provGoogle, true
	case hCopilot, "vscode":
		return copilotBilling, true
	}
	return "", false
}

// LookupModel resolves a model as written in the config to its canonical
// catalog id and model.
func LookupModel(c catalog.Catalog, model string) (string, catalog.Model, bool) {
	id, ok := resolve(c, model)
	if !ok {
		return "", catalog.Model{}, false
	}
	return id, c.Models[id], true
}

// ModelProvider is the catalog provider of a model as written in the config:
// the catalog's answer, else the "<provider>/" prefix, else "".
func ModelProvider(c catalog.Catalog, model string) string {
	if _, m, ok := LookupModel(c, model); ok {
		return m.Provider
	}
	if p, _, ok := strings.Cut(model, "/"); ok {
		return p
	}
	return ""
}

// AboveMedianPrice reports whether the catalog model id has a first-party API
// price above the median blended price of the catalog's priced models.
func AboveMedianPrice(c catalog.Catalog, id string) bool {
	m, ok := c.Models[id]
	if !ok || m.API == nil {
		return false
	}
	var prices []float64
	for mid, x := range c.Models {
		if x.API != nil && !isIgnored(c.Ignore, mid, x) {
			prices = append(prices, catalog.BlendedPrice(*x.API))
		}
	}
	slices.Sort(prices)
	n := len(prices)
	median := prices[n/2]
	if n%2 == 0 {
		median = (prices[n/2-1] + prices[n/2]) / 2
	}
	return catalog.BlendedPrice(*m.API) > median
}
