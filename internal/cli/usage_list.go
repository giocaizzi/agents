package cli

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/provider"
	"github.com/giocaizzi/agents/internal/term"
	usg "github.com/giocaizzi/agents/internal/usage"
)

// usageListDoc is the -json document of usage list.
type usageListDoc struct {
	Accounts []usageListAccount `json:"accounts"`
}

type usageListAccount struct {
	Provider  string     `json:"provider"`
	Account   string     `json:"account"`
	Plan      string     `json:"plan"`
	Harnesses []string   `json:"harnesses"`
	Source    string     `json:"source"`
	Cached    bool       `json:"cached"`
	FetchedAt *time.Time `json:"fetched_at"`
}

// readCachedUsage reads the usage cache, noting a damaged one on stderr.
func (d Deps) readCachedUsage() usg.Cache {
	path := filepath.Join(config.ResolveDirs(d.Getenv, d.GOOS, d.home()).Cache, usageCacheFile)
	cached, err := readUsageCache(path)
	if err != nil {
		fmt.Fprintf(d.Stderr, "usage: ignoring cache: %v\n", err)
	}
	return cached
}

// runUsageListWith lists the discovered accounts and their cached state. It
// never queries a provider: discovery reads local files and stores only, and
// the cache is bound by credential fingerprint without network access. f
// supplies the clock only.
func (d Deps) runUsageListWith(args []string, store provider.Store, f usageFetcher) int {
	flags := d.newFlags("usage list")
	only := flags.String("provider", "", "limit the output to one provider id")
	asJSON := flags.Bool("json", false, "print the accounts as JSON")
	if err := parseInterspersed(flags, args); err != nil {
		return d.parseFailure(flags, err)
	}
	if flags.NArg() > 0 {
		return d.failCode("usage list", fmt.Errorf("unexpected argument %q", flags.Arg(0)), exitUsage)
	}

	cached := d.readCachedUsage()
	index := newCacheIndex(cached.Snapshots)
	accounts := provider.Merge(bindCached(provider.Discover(store), cached.Snapshots))
	doc := usageListDoc{Accounts: []usageListAccount{}}
	for _, a := range accounts {
		if *only != "" && a.Provider != *only {
			continue
		}
		v := usageListAccount{
			Provider:  sanitize(a.Provider),
			Account:   sanitize(a.Label),
			Plan:      sanitize(accountPlan(a)),
			Harnesses: make([]string, len(a.Harnesses)),
			Source:    sanitize(a.Source),
		}
		for i, h := range a.Harnesses {
			v.Harnesses[i] = sanitize(h)
		}
		ref := acctRef{id: a.ID, provider: a.Provider, label: a.Label, kind: a.Plan.Kind, fingerprints: a.Fingerprints, unknown: identityUnknown(a)}
		if s, ok := index.find(ref); ok {
			v.Cached = true
			v.FetchedAt = utcPtr(&s.FetchedAt)
		}
		doc.Accounts = append(doc.Accounts, v)
	}

	if *asJSON {
		if err := writeJSON(d.Stdout, doc); err != nil {
			return d.fail("usage list", err)
		}
		return 0
	}
	renderUsageList(d.Stdout, term.NewStyle(d.Stdout, d.Getenv), doc, f.now())
	return 0
}

// accountPlan is the plan name of an account, else its kind, else unknown.
func accountPlan(a provider.Account) string {
	switch {
	case a.Plan.Name != "":
		return a.Plan.Name
	case a.Plan.Kind != "":
		return string(a.Plan.Kind)
	}
	return string(usg.KindUnknown)
}

func renderUsageList(w io.Writer, st term.Style, doc usageListDoc, now time.Time) {
	st.Heading(w, "usage list", "accounts", "")
	if len(doc.Accounts) == 0 {
		st.Empty(w, "")
		return
	}
	dash := st.D + "—" + st.O
	cell := func(s string) string {
		if s == "" {
			return dash
		}
		return s
	}
	rows := make([][]string, len(doc.Accounts))
	for i, a := range doc.Accounts {
		age := dash
		if a.Cached {
			age = answerYes
			if a.FetchedAt != nil {
				age = usg.HumanDuration(now.Sub(*a.FetchedAt)) + " ago"
			}
		}
		rows[i] = []string{st.M + a.Provider + st.O, cell(a.Account), cell(a.Plan), cell(strings.Join(a.Harnesses, ", ")), cell(a.Source), age}
	}
	st.Table(w, []string{"PROVIDER", "ACCOUNT", "PLAN", "HARNESSES", "SOURCE", "CACHED"}, rows)
}

// runUsageShowWith prints the cached snapshots without any network access. f
// supplies the clock only.
func (d Deps) runUsageShowWith(args []string, f usageFetcher) int {
	flags := d.newFlags("usage show")
	asJSON := flags.Bool("json", false, "print the report as JSON")
	if err := parseInterspersed(flags, args); err != nil {
		return d.parseFailure(flags, err)
	}
	if flags.NArg() > 1 {
		return d.failCode("usage show", fmt.Errorf("unexpected argument %q", flags.Arg(1)), exitUsage)
	}

	cached := d.readCachedUsage()
	snaps := cached.Snapshots
	if flags.NArg() == 1 {
		snaps = filterProvider(snaps, flags.Arg(0))
	}
	now := f.now()
	if *asJSON {
		if err := writeJSON(d.Stdout, usageView(snaps, now)); err != nil {
			return d.fail("usage show", err)
		}
		return 0
	}
	st := term.NewStyle(d.Stdout, d.Getenv)
	if cached.WrittenAt.IsZero() {
		st.Heading(d.Stdout, "usage", "subscription usage per provider account", "")
		st.Empty(d.Stdout, "")
		fmt.Fprintf(d.Stdout, "  %srun agents usage%s\n", st.C, st.O)
		return 0
	}
	renderUsageMeta(d.Stdout, st, snaps, now, "cached "+usg.HumanDuration(now.Sub(cached.WrittenAt))+" ago")
	return 0
}
