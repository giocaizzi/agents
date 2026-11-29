package cli

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/giocaizzi/agents/internal/term"
	usg "github.com/giocaizzi/agents/internal/usage"
)

const (
	minNameCol = 14
	barWidth   = 20
)

// sanitize drops control characters (C0, DEL, C1, ESC and so tab and newline
// too), bidi controls and zero-width characters from a string that came from a provider or the cache, so it cannot
// drive the terminal.
func sanitize(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || hidden(r) {
			return -1
		}
		return r
	}, s)
}

// hidden reports bidi controls and zero-width characters, which can reorder or
// hide text on screen. ZWNJ and ZWJ stay: names and emoji sequences need them.
func hidden(r rune) bool {
	switch {
	case r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069, r == 0x200E, r == 0x200F:
		return true
	case r == 0x061C, r == 0x200B, r == 0x2060, r == 0xFEFF:
		return true
	}
	return false
}

// sanitized returns a copy of the snapshot with every printable string cleaned.
func sanitized(s usg.Snapshot) usg.Snapshot {
	s.Provider = sanitize(s.Provider)
	s.Account = sanitize(s.Account)
	s.Note = sanitize(s.Note)
	s.Source = sanitize(s.Source)
	s.Plan.Name = sanitize(s.Plan.Name)
	s.Plan.Raw = sanitize(s.Plan.Raw)
	s.Plan.Kind = usg.Kind(sanitize(string(s.Plan.Kind)))
	s.Status = usg.Status(sanitize(string(s.Status)))
	hs := make([]string, len(s.Harnesses))
	for i, h := range s.Harnesses {
		hs[i] = sanitize(h)
	}
	s.Harnesses = hs
	limits := make([]usg.Limit, len(s.Limits))
	for i, l := range s.Limits {
		l.Name = sanitize(l.Name)
		l.Note = sanitize(l.Note)
		l.Used, l.Remaining, l.Cap = cleanAmount(l.Used), cleanAmount(l.Remaining), cleanAmount(l.Cap)
		limits[i] = l
	}
	s.Limits = limits
	return s
}

func cleanAmount(a *usg.Amount) *usg.Amount {
	if a == nil {
		return nil
	}
	c := *a
	c.Unit = sanitize(c.Unit)
	return &c
}

// planText is the plan column: its name, or unknown (<raw>), then the account.
// sibling is true when another subscription snapshot of the same provider is shown, which an
// account of unproven identity may be the same as.
func planText(s usg.Snapshot, sibling bool) string {
	var text string
	switch {
	case s.Plan.Name != "":
		text = s.Plan.Name
	case s.Plan.Kind == usg.KindUnknown || s.Plan.Kind == "":
		text = "unknown"
		if s.Plan.Raw != "" {
			text += " (" + s.Plan.Raw + ")"
		}
	default:
		text = string(s.Plan.Kind)
	}
	switch {
	case s.Account != "":
		text += " · " + s.Account
	case s.IdentityUnknown && sibling:
		text += " · same account? unknown"
	case s.IdentityUnknown:
		text += " · identity unknown"
	}
	return text
}

func sortSnapshots(snaps []usg.Snapshot) []usg.Snapshot {
	out := append([]usg.Snapshot(nil), snaps...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Provider != out[j].Provider {
			return out[i].Provider < out[j].Provider
		}
		if out[i].Account != out[j].Account {
			return out[i].Account < out[j].Account
		}
		return strings.Join(out[i].Harnesses, ",") < strings.Join(out[j].Harnesses, ",")
	})
	return out
}

// usageDoc is the -json document of usage.
type usageDoc struct {
	SchemaVersion int             `json:"schema_version"`
	GeneratedAt   time.Time       `json:"generated_at"`
	Providers     []usageProvider `json:"providers"`
}

type usageProvider struct {
	Provider  string       `json:"provider"`
	Account   string       `json:"account"`
	Plan      usagePlan    `json:"plan"`
	Harnesses []string     `json:"harnesses"`
	Status    string       `json:"status"`
	Stale     bool         `json:"stale"`
	FetchedAt *time.Time   `json:"fetched_at"`
	Note      string       `json:"note"`
	Limits    []usageLimit `json:"limits"`
}

type usagePlan struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type usageAmount struct {
	Value float64 `json:"value"`
	Unit  string  `json:"unit"`
}

type usageLimit struct {
	Name      string       `json:"name"`
	Scope     string       `json:"scope"`
	Used      *usageAmount `json:"used"`
	Remaining *usageAmount `json:"remaining"`
	Cap       *usageAmount `json:"cap"`
	Percent   *float64     `json:"percent"`
	ResetsAt  *time.Time   `json:"resets_at"`
	Hidden    bool         `json:"hidden"`
	Disabled  bool         `json:"disabled"`
	Note      string       `json:"note"`
}

func amountView(a *usg.Amount) *usageAmount {
	if a == nil {
		return nil
	}
	return &usageAmount{Value: a.Value, Unit: a.Unit}
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil || t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

// usageView builds the -json document from the snapshots, after sanitized and
// in the order of the screen.
func usageView(snaps []usg.Snapshot, now time.Time) usageDoc {
	clean := make([]usg.Snapshot, len(snaps))
	for i, s := range snaps {
		clean[i] = sanitized(s)
	}
	doc := usageDoc{SchemaVersion: 1, GeneratedAt: now.UTC(), Providers: []usageProvider{}}
	for _, s := range sortSnapshots(clean) {
		p := usageProvider{
			Provider:  s.Provider,
			Account:   s.Account,
			Plan:      usagePlan{Name: s.Plan.Name, Kind: string(s.Plan.Kind)},
			Harnesses: nonNil(s.Harnesses),
			Status:    string(s.Status),
			Stale:     s.Status == usg.StatusStale,
			FetchedAt: utcPtr(&s.FetchedAt),
			Note:      s.Note,
			Limits:    []usageLimit{},
		}
		for _, l := range s.Limits {
			p.Limits = append(p.Limits, usageLimit{
				Name: l.Name, Scope: string(l.Scope),
				Used: amountView(l.Used), Remaining: amountView(l.Remaining), Cap: amountView(l.Cap),
				Percent: l.UsedPct, ResetsAt: utcPtr(l.ResetsAt),
				Hidden: l.Hidden, Disabled: l.Disabled, Note: l.Note,
			})
		}
		doc.Providers = append(doc.Providers, p)
	}
	return doc
}

// renderUsage writes the report.
func renderUsage(w io.Writer, st term.Style, snaps []usg.Snapshot, now time.Time) {
	renderUsageMeta(w, st, snaps, now, "")
}

// renderUsageMeta is renderUsage with a dim meta text after the heading.
func renderUsageMeta(w io.Writer, st term.Style, snaps []usg.Snapshot, now time.Time, meta string) {
	st.Heading(w, "usage", "subscription usage per provider account", meta)

	clean := make([]usg.Snapshot, len(snaps))
	for i, s := range snaps {
		clean[i] = sanitized(s)
	}
	snaps = sortSnapshots(clean)
	nameW := minNameCol
	for _, s := range snaps {
		for _, l := range s.Limits {
			nameW = max(nameW, term.Width(l.Name))
		}
	}
	perProvider := map[string]int{}
	for _, s := range snaps {
		// An API key is never the same account as a login, and a token-sharing
		// login is never an account of unproven identity.
		if !isMetered(s.Plan.Kind) && s.Plan.Name != usg.NameTokenSharing {
			perProvider[s.Provider]++
		}
	}
	for _, s := range snaps {
		fmt.Fprintf(w, "%s%s%s · %s%s%s\n", st.B, s.Provider, st.O,
			st.M, planText(s, perProvider[s.Provider] > 1), st.O)
		if len(s.Harnesses) > 0 {
			fmt.Fprintf(w, "  %sharnesses:%s %s\n", st.D, st.O, strings.Join(s.Harnesses, ", "))
		}
		if s.Status == usg.StatusStale {
			fmt.Fprintf(w, "  %s%s%s\n", st.D, staleText(s, now), st.O)
		}

		for _, l := range s.Limits {
			fmt.Fprintln(w, limitLine(st, l, nameW, now))
		}
		if msg := warning(s); msg != "" {
			fmt.Fprintf(w, "  %s %s\n", st.Glyph(term.Warn), msg)
		}
		fmt.Fprintln(w)
	}
}

// warning is the text of the "!" line under a snapshot; empty when there is none.
func warning(s usg.Snapshot) string {
	switch {
	case s.Status == usg.StatusOK, s.Status == usg.StatusStale:
		return s.Note
	case s.Note != "":
		return s.Note
	}
	return string(s.Status)
}

func staleText(s usg.Snapshot, now time.Time) string {
	parts := []string{"stale"}
	if s.Source != "" {
		parts = append(parts, s.Source)
	}
	if !s.FetchedAt.IsZero() {
		parts = append(parts, usg.HumanDuration(now.Sub(s.FetchedAt))+" ago")
	}
	return "(" + strings.Join(parts, ", ") + ")"
}

func limitLine(st term.Style, l usg.Limit, nameW int, now time.Time) string {
	head := "  " + term.Pad(l.Name, nameW) + " "
	dim := func(s string) string { return st.D + s + st.O }
	switch {
	case l.Hidden:
		if l.Note != "" {
			return head + dim(l.Note)
		}
		return head + dim("managed by org")
	case l.Disabled:
		return head + dim("not applied now")
	}

	var parts []string
	if l.Scope == usg.ScopePool {
		parts = append(parts, "pool")
	}
	if t := amountText(l); t != "" {
		parts = append(parts, t)
	}
	if l.Unlimited {
		parts = append(parts, "unlimited")
	}
	if l.ResetsAt != nil {
		parts = append(parts, resetText(*l.ResetsAt, now))
	}
	if l.Note != "" {
		parts = append(parts, l.Note)
	}

	var line string
	if l.UsedPct != nil {
		line = head + st.Bar(*l.UsedPct, barWidth) + fmt.Sprintf("  %3.0f%% used", *l.UsedPct)
		if len(parts) > 0 {
			line += "   " + dim(strings.Join(parts, " · "))
		}
		return line
	}
	if len(parts) == 0 {
		parts = []string{"no data"}
	}
	return head + dim(strings.Join(parts, " · "))
}

func resetText(at, now time.Time) string {
	until := at.Sub(now)
	switch {
	case until <= 0:
		return "reset"
	case until < 24*time.Hour:
		return "resets in " + usg.HumanDuration(until)
	case until < 7*24*time.Hour:
		return "resets " + at.In(now.Location()).Format("Mon 15:04")
	}
	return "resets " + at.In(now.Location()).Format("Jan 2")
}

func num(v float64) string {
	return strings.TrimSuffix(strings.TrimRight(strconv.FormatFloat(v, 'f', 2, 64), "0"), ".")
}

// amountText is "90 of 300 left", "12.5 USD left" or "3 of 10 used".
func amountText(l usg.Limit) string {
	unit := func(a *usg.Amount) string {
		if a == nil || a.Unit == "" || a.Unit == "requests" {
			return ""
		}
		return " " + a.Unit
	}
	switch {
	case l.Remaining != nil && l.Cap != nil:
		return num(l.Remaining.Value) + " of " + num(l.Cap.Value) + unit(l.Cap) + " left"
	case l.Remaining != nil:
		return num(l.Remaining.Value) + unit(l.Remaining) + " left"
	case l.Used != nil && l.Cap != nil:
		return num(l.Used.Value) + " of " + num(l.Cap.Value) + unit(l.Cap) + " used"
	case l.Used != nil:
		return num(l.Used.Value) + unit(l.Used) + " used"
	}
	return ""
}
