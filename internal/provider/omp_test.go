package provider

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/giocaizzi/agents/internal/usage"
)

func TestReadOmpMissing(t *testing.T) {
	t.Parallel()
	st := newFake("linux")
	if got := readOmp(st); len(got) != 0 {
		t.Errorf("readOmp on empty home = %+v, want none", got)
	}
}

func TestReadOmpUnreadable(t *testing.T) {
	t.Parallel()
	st := newFake("linux")
	st.ompRowsErr = errors.New("corrupt database")
	got := readOmp(st)
	assertViews(t, got, []view{{
		Provider: "omp", Harnesses: []string{"omp"}, Auth: AuthNone,
		Status: string(usage.StatusUnavailable), Note: noteUnreadable,
	}})
}

func TestReadOmpCredentials(t *testing.T) {
	t.Parallel()
	st := newFake("linux")
	exp := testNow.Add(time.Hour)
	access := jwt(t, map[string]any{
		"exp": float64(exp.Unix()),
		openaiAuthClaim: map[string]any{
			"chatgpt_account_id": "acct-omp",
			"chatgpt_plan_type":  "plus",
		},
		openaiProfileClaim: map[string]any{
			"email": "octocat@example.com",
		},
	})
	db := filepath.Join(st.home, ".omp", "agent", "agent.db")
	st.ompRows[db] = []OmpRow{
		{
			ID: 1, Provider: "openai-codex", CredentialType: "oauth",
			Data: []byte(`{"access":"` + access + `","refresh":"ref","expires":` + "1793970000000" + `,"accountId":"acct-omp"}`),
		},
		{
			ID: 2, Provider: "anthropic", CredentialType: "api_key",
			Data: []byte(`{"key":"sk-ant-test","email":"dev@example.com"}`),
		},
		{
			ID: 3, Provider: "github-copilot", CredentialType: "oauth", DisabledCause: "revoked",
			Data: []byte(`{"access":"ghu_tok","refresh":"gho_ref","enterpriseUrl":"https://ghe.example.com"}`),
		},
		{
			ID: 4, Provider: "openai", CredentialType: "oauth",
			Data: []byte(`{"access":"tok-share","expires":1793970000000}`),
		},
		{
			ID: 5, Provider: "broken", CredentialType: "oauth",
			Data: []byte(`not json`),
		},
		{
			ID: 6, Provider: "mcp_oauth:profile:default:https://mcp.example.com/mcp", CredentialType: "oauth",
			Data: []byte(`{"access":"mcp-test-token"}`),
		},
		{
			ID: 7, Provider: "mcp_oauth:https://mcp.example.com/mcp", CredentialType: "oauth",
			Data: []byte(`not json`),
		},
	}

	got := readOmp(st)
	if len(got) != 5 {
		t.Fatalf("len = %d, want 5: %+v", len(got), got)
	}
	if got[0].Provider != OpenAI || got[0].Label != "octocat@example.com" || got[0].Cred.AccountID() != "acct-omp" || got[0].Source != srcSQLite {
		t.Errorf("row 0 (openai-codex) = %+v", got[0])
	}
	if got[1].Provider != Anthropic || got[1].Auth != AuthAPIKey || got[1].Status != usage.StatusNoAPI {
		t.Errorf("row 1 (anthropic key) = %+v", got[1])
	}
	if got[2].Provider != GitHubCopilot || !got[2].Inactive || got[2].Host != "https://ghe.example.com" {
		t.Errorf("row 2 (disabled copilot) = %+v", got[2])
	}
	if !got[3].TokenSharing || got[3].Status != usage.StatusNotVisible {
		t.Errorf("row 3 (token-sharing openai) = %+v", got[3])
	}
	if got[4].Status != usage.StatusUnavailable || got[4].Note != noteUnreadable || got[4].Source != srcSQLite {
		t.Errorf("row 4 (malformed) = %+v", got[4])
	}
}
