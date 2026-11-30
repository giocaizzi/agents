package cli

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/giocaizzi/agents/internal/provider"
	usg "github.com/giocaizzi/agents/internal/usage"
)

// listStore holds one Claude Code login whose token is the fake secret.
func listStore() fakeStore {
	files := claudeCreds(secret)
	files["/h/.claude.json"] = `{"oauthAccount":{"accountUuid":"acc-1","emailAddress":"me@example.com","organizationUuid":"org-1"}}`
	return fakeStore{home: "/h", files: files}
}

// listCache writes a cache with a snapshot for the discovered account, fetched
// 12 minutes before usageNow.
func listCache(t *testing.T, path string, store fakeStore) {
	t.Helper()
	accounts := provider.Discover(store)
	snaps := make([]usg.Snapshot, 0, len(accounts))
	for _, a := range accounts {
		snaps = append(snaps, usg.Snapshot{
			Provider: a.Provider, ID: a.ID, Account: a.Label, Harnesses: a.Harnesses,
			Plan: a.Plan, Status: usg.StatusOK, FetchedAt: usageNow.Add(-12 * time.Minute),
		})
	}
	if err := writeUsageCache(path, snaps, usageNow); err != nil {
		t.Fatal(err)
	}
}

func TestScreenUsageList(t *testing.T) {
	t.Parallel()
	d, out, errb, path := usageDeps(t)
	store := listStore()
	listCache(t, path, store)
	if code := d.runUsageListWith(nil, store, testFetcher(t, nil)); code != 0 {
		t.Fatalf("exit = %d, stderr %q", code, errb)
	}
	assertGolden(t, "screen_usage_list", out.String())
}

func TestUsageListJSON(t *testing.T) {
	t.Parallel()
	d, out, errb, path := usageDeps(t)
	store := listStore()
	listCache(t, path, store)
	if code := d.runUsageListWith([]string{"-json"}, store, testFetcher(t, nil)); code != 0 {
		t.Fatalf("exit = %d, stderr %q", code, errb)
	}
	if !json.Valid(out.Bytes()) {
		t.Fatalf("invalid JSON:\n%s", out)
	}
	var doc usageListDoc
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Accounts) != 1 {
		t.Fatalf("accounts = %+v", doc.Accounts)
	}
	a := doc.Accounts[0]
	if a.Provider != "anthropic" || a.Account != "me@example.com" || a.Source == "" || !a.Cached || a.FetchedAt == nil || len(a.Harnesses) == 0 {
		t.Errorf("account = %+v", a)
	}
	if strings.Contains(out.String(), secret) {
		t.Errorf("output leaks the token:\n%s", out)
	}
}

func TestUsageListEmptyAndFilter(t *testing.T) {
	t.Parallel()
	d, out, _, _ := usageDeps(t)
	if code := d.runUsageListWith([]string{"-json"}, fakeStore{home: "/h"}, testFetcher(t, nil)); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out.String(), `"accounts": []`) {
		t.Errorf("want an empty accounts list:\n%s", out)
	}

	d, out, _, _ = usageDeps(t)
	if code := d.runUsageListWith([]string{"-json", "-provider", "openai"}, listStore(), testFetcher(t, nil)); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out.String(), `"accounts": []`) {
		t.Errorf("-provider openai should filter the anthropic account out:\n%s", out)
	}
}

func TestUsageListSanitizes(t *testing.T) {
	t.Parallel()
	store := listStore()
	store.files["/h/.claude.json"] = `{"oauthAccount":{"accountUuid":"acc-1","emailAddress":"me\u001b[31m@example.com","organizationUuid":"org-1"}}`
	d, out, _, _ := usageDeps(t)
	if code := d.runUsageListWith(nil, store, testFetcher(t, nil)); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if strings.Contains(out.String(), "\x1b") || !strings.Contains(out.String(), "me[31m@example.com") {
		t.Errorf("escape survived or account lost: %q", out)
	}
}

func TestUsageShowScreenAndJSON(t *testing.T) {
	t.Parallel()
	d, out, errb, path := usageDeps(t)
	if err := writeUsageCache(path, sampleSnapshots(), usageNow.Add(-12*time.Minute)); err != nil {
		t.Fatal(err)
	}
	f := testFetcher(t, nil)
	if code := d.runUsageShowWith(nil, f); code != 0 {
		t.Fatalf("exit = %d, stderr %q", code, errb)
	}
	assertGolden(t, "screen_usage_show", out.String())

	out.Reset()
	if code := d.runUsageShowWith([]string{"-json"}, f); code != 0 {
		t.Fatalf("exit = %d, stderr %q", code, errb)
	}
	var want strings.Builder
	cached, err := readUsageCache(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(&want, usageView(cached.Snapshots, usageNow)); err != nil {
		t.Fatal(err)
	}
	if out.String() != want.String() {
		t.Errorf("show -json differs from the usage document:\n%s\nwant\n%s", out, want.String())
	}
}

func TestUsageShowProviderFilter(t *testing.T) {
	t.Parallel()
	d, out, _, path := usageDeps(t)
	if err := writeUsageCache(path, sampleSnapshots(), usageNow); err != nil {
		t.Fatal(err)
	}
	if code := d.runUsageShowWith([]string{"openai"}, testFetcher(t, nil)); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out.String(), "openai") || strings.Contains(out.String(), "anthropic") {
		t.Errorf("filter failed:\n%s", out)
	}
}

func TestUsageShowNoCache(t *testing.T) {
	t.Parallel()
	d, out, _, _ := usageDeps(t)
	if code := d.runUsageShowWith(nil, testFetcher(t, nil)); code != 0 {
		t.Fatalf("exit = %d, want 0 (advisory)", code)
	}
	if !strings.Contains(out.String(), "run agents usage") {
		t.Errorf("no hint:\n%s", out)
	}

	d, out, _, _ = usageDeps(t)
	if code := d.runUsageShowWith([]string{"-json"}, testFetcher(t, nil)); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out.String(), `"providers": []`) {
		t.Errorf("want an empty providers list:\n%s", out)
	}
}

// TestUsageListAndShowMakeNoRequests runs both commands with credentials in
// the store and a fetcher aimed at a counting server: nothing may reach it.
func TestUsageListAndShowMakeNoRequests(t *testing.T) {
	t.Parallel()
	rec := &recorder{}
	srv := countingServer(rec)
	defer srv.Close()
	f := testFetcher(t, srv)
	store := listStore()

	d, out, _, path := usageDeps(t)
	listCache(t, path, store)
	if code := d.runUsageListWith(nil, store, f); code != 0 {
		t.Fatalf("list exit = %d", code)
	}
	if code := d.runUsageShowWith(nil, f); code != 0 {
		t.Fatalf("show exit = %d", code)
	}
	if n := len(rec.all()); n != 0 {
		t.Errorf("server got %d requests, want 0", n)
	}
	if strings.Contains(out.String(), secret) {
		t.Errorf("output leaks the token:\n%s", out)
	}
}
