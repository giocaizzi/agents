package doctor

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/giocaizzi/agents/internal/usage"
)

// A mixed harness checks each configured model against its own provider.
func TestMixedHarnessPerProviderAdvice(t *testing.T) {
	t.Parallel()
	hs := []string{"opencode"}
	settings := []Setting{
		settingFor("opencode", "scout", "anthropic/claude-haiku-4-5"),
		settingFor("opencode", "worker", "openai/gpt-mini"),
	}

	t.Run("an account for one provider only", func(t *testing.T) {
		t.Parallel()
		got := check(hs, []usage.Snapshot{snap("anthropic", flatPlan, hs)}, settings...)
		noAcct := only(got, KindNoAccount)
		if len(noAcct) != 1 || noAcct[0].Text != "no openai account found for worker (openai/gpt-mini)" {
			t.Errorf("no-account findings = %v, want only the openai one", texts(noAcct))
		}
		// Candidates come only from providers the harness has an account for.
		for _, f := range only(got, KindBetterModel) {
			if f.Suggested.ID != "anthropic/claude-haiku-5" || f.Billing != "within your flat plan" {
				t.Errorf("%s suggestion = %s (%s), want the anthropic one on the flat plan", f.Tier, f.Suggested.ID, f.Billing)
			}
		}
	})

	t.Run("an account for each provider", func(t *testing.T) {
		t.Parallel()
		snaps := []usage.Snapshot{snap("anthropic", flatPlan, hs), snap("openai", meteredPlan, hs)}
		got := check(hs, snaps, settings...)
		if n := only(got, KindNoAccount); len(n) != 0 {
			t.Errorf("no-account findings = %v, want none", texts(n))
		}
		billing := map[string]string{}
		for _, f := range only(got, KindBetterModel) {
			billing[f.Tier] = f.Billing
		}
		// Each suggestion is billed by the account of the suggested model's provider.
		want := map[string]string{"scout": "within your flat plan", "worker": "within your flat plan"}
		if diff := cmp.Diff(want, billing); diff != "" {
			t.Errorf("billing by tier (-want +got):\n%s", diff)
		}
	})
}

func TestSingleProvider(t *testing.T) {
	t.Parallel()
	for h, want := range map[string]string{"claude": "anthropic", "codex": "openai", "antigravity": "google", "copilot": "github-copilot", "vscode": "github-copilot"} {
		if got, ok := SingleProvider(h); !ok || got != want {
			t.Errorf("SingleProvider(%s) = %q, %v; want %q", h, got, ok, want)
		}
	}
	for _, h := range []string{"opencode", "pi", "omp", "unknown"} {
		if p, ok := SingleProvider(h); ok {
			t.Errorf("SingleProvider(%s) = %q, want none", h, p)
		}
	}
}

func TestModelProviderAndMedian(t *testing.T) {
	t.Parallel()
	c := fixtureCatalog()
	for model, want := range map[string]string{"claude-haiku-5": "anthropic", "openai/gpt-mini": "openai", "acme/ghost": "acme", "ghost": ""} {
		if got := ModelProvider(c, model); got != want {
			t.Errorf("ModelProvider(%q) = %q, want %q", model, got, want)
		}
	}
	if !AboveMedianPrice(c, "openai/gpt-6") || AboveMedianPrice(c, "google/gemini-flash") || AboveMedianPrice(c, "anthropic/claude-nameless") {
		t.Error("AboveMedianPrice: want gpt-6 above, gemini-flash below, an unpriced model never above")
	}
}
