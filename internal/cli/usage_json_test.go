package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	usg "github.com/giocaizzi/agents/internal/usage"
)

func TestUsageViewJSON(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	if err := writeJSON(&buf, usageView(sampleSnapshots(), renderNow)); err != nil {
		t.Fatal(err)
	}
	if !json.Valid(buf.Bytes()) {
		t.Fatalf("invalid JSON:\n%s", &buf)
	}
	var doc usageDoc
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.SchemaVersion != 1 || !doc.GeneratedAt.Equal(renderNow) {
		t.Errorf("header = %d %v", doc.SchemaVersion, doc.GeneratedAt)
	}
	if len(doc.Providers) != len(sampleSnapshots()) || doc.Providers[0].Provider != "anthropic" {
		t.Errorf("providers = %+v", doc.Providers)
	}
	var stale bool
	for _, p := range doc.Providers {
		stale = stale || p.Stale
		if p.Limits == nil || p.Harnesses == nil {
			t.Errorf("%s: nil list in %+v", p.Provider, p)
		}
	}
	if !stale {
		t.Error("no stale provider in the document")
	}
	for _, key := range []string{`"percent"`, `"resets_at"`, `"remaining": null`, `"fetched_at"`} {
		if !strings.Contains(buf.String(), key) {
			t.Errorf("document lacks %s", key)
		}
	}
}

func TestUsageViewSanitizes(t *testing.T) {
	t.Parallel()
	snap := usg.Snapshot{
		Provider: "acme\x1b[31m", Account: "me" + string(rune(0x202e)) + "@example.com", Harnesses: []string{"pi\x07"},
		Plan:   usg.Plan{Kind: usg.KindIndividual, Name: "Pro\x1b]0;x\x07"},
		Status: usg.StatusOK, Note: "n\x00ote",
		Limits: []usg.Limit{{Name: "5h\x1b", Note: "l\x1bnote", Used: &usg.Amount{Value: 1, Unit: "u\x1b"}}},
	}
	var buf bytes.Buffer
	if err := writeJSON(&buf, usageView([]usg.Snapshot{snap}, renderNow)); err != nil {
		t.Fatal(err)
	}
	var doc usageDoc
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	for _, p := range doc.Providers {
		for _, s := range []string{p.Provider, p.Account, p.Plan.Name, p.Note, p.Harnesses[0], p.Limits[0].Name, p.Limits[0].Note, p.Limits[0].Used.Unit} {
			if s != sanitize(s) {
				t.Errorf("control characters survived in %q", s)
			}
		}
	}
	if got := doc.Providers[0].Account; got != "me@example.com" {
		t.Errorf("account = %q", got)
	}
}

func TestUsageViewEmptyPrintsList(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	if err := writeJSON(&buf, usageView(nil, renderNow)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `"providers": []`) {
		t.Errorf("want an empty providers list:\n%s", &buf)
	}
}

func TestRunUsageJSON(t *testing.T) {
	t.Parallel()
	d, out, errb, _ := usageDeps(t)
	f := testFetcher(t, nil)
	if code := d.runUsageWith(t.Context(), []string{"-json"}, fakeStore{home: f.home}, f); code != 0 {
		t.Fatalf("exit = %d, stderr %q", code, errb)
	}
	var doc usageDoc
	dec := json.NewDecoder(out)
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("stdout is not a JSON document: %v\n%s", err, out)
	}
	if dec.More() || doc.Providers == nil || !doc.GeneratedAt.Equal(usageNow.UTC()) {
		t.Errorf("doc = %+v, more = %v", doc, dec.More())
	}
}
