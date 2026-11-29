package catalog

import (
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/giocaizzi/agents/internal/term"
)

const (
	topRank   = 10
	midRank   = 50
	naMark    = "n/a"
	termModel = "MODEL"
)

func rankTerm() []string {
	return []string{"TEXT", "CODE", "AGENT", "WEB", "HARD", "MATH", "IF", "MULTI"}
}

func categoryLabel(cat string) string {
	switch cat {
	case CatHardPrompts:
		return "Hard prompts"
	case CatInstructionFollowing:
		return "Instruction following"
	case CatMultiTurn:
		return "Multi-turn"
	case "webdev":
		return "WebDev"
	default:
		return title(cat)
	}
}

// extColumn is one external benchmark column, shown only when some model has data.
type extColumn struct {
	head string
	val  func(External) float64
	fmt  func(float64) string
}

func percent(v float64) string {
	if v <= 1 {
		v *= 100
	}
	return fmt.Sprintf("%.0f%%", v)
}

func externalColumns(c Catalog) []extColumn {
	all := []extColumn{
		{"ECI", func(e External) float64 { return e.ECI }, func(v float64) string { return fmt.Sprintf("%.0f", v) }},
		{"TB", func(e External) float64 { return e.TerminalBench }, percent},
		{"SWE-V", func(e External) float64 { return e.SWEBenchVerified }, percent},
		{"METR", func(e External) float64 { return e.METRHorizonMin }, func(v float64) string { return fmt.Sprintf("%.0fm", v) }},
		{"OSWorld", func(e External) float64 { return e.OSWorld }, percent},
	}
	var out []extColumn
	for _, col := range all {
		for _, m := range c.Models {
			if col.val(m.External) != 0 {
				out = append(out, col)
				break
			}
		}
	}
	return out
}

func cost(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// priceCells returns the $In, $Out and $Cache cells: n/a without a first-party
// price, an empty cache cell when the provider lists no cache-read price.
func priceCells(m Model) (in, out, cache string) {
	if m.API == nil {
		return naMark, naMark, ""
	}
	in, out = "$"+cost(m.API.In), "$"+cost(m.API.Out)
	if m.API.CacheRead != 0 {
		cache = "$" + cost(m.API.CacheRead)
	}
	return in, out, cache
}

// contextCell formats a context window compactly: 1M, 1.05M, 400k; empty for 0.
func contextCell(n int) string {
	switch {
	case n >= 1_000_000:
		return strconv.FormatFloat(math.Round(float64(n)/1e4)/100, 'f', -1, 64) + "M"
	case n >= 1_000:
		return strconv.Itoa(int(math.Round(float64(n)/1e3))) + "k"
	case n > 0:
		return strconv.Itoa(n)
	}
	return ""
}

func title(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// lookup returns the model of id and its display name: the id itself when the
// model is missing from Models.
func lookup(c Catalog, id string) (Model, string) {
	m, ok := c.Models[id]
	if !ok || m.Name == "" {
		return m, id
	}
	return m, m.Name
}

// best is the top-ranked model in one category.
type best struct {
	label   string
	name    string
	variant string
	rank    int
}

func bestWhen(c Catalog) []best {
	var out []best
	for _, cat := range Categories() {
		id, rank := "", 0
		for _, k := range sortedKeys(c.Models) {
			r, ok := c.Models[k].Arena[cat]
			if !ok || r.Rank <= 0 {
				continue
			}
			if id == "" || r.Rank < rank {
				id, rank = k, r.Rank
			}
		}
		if id == "" {
			continue
		}
		m := c.Models[id]
		out = append(out, best{categoryLabel(cat), m.Name, m.Arena[cat].Variant, rank})
	}
	return out
}

func rankOf(m Model, cat string) (int, bool) {
	r, ok := m.Arena[cat]
	return r.Rank, ok && r.Rank > 0
}

func externalCell(m Model, e extColumn) string {
	if v := e.val(m.External); v != 0 {
		return e.fmt(v)
	}
	return ""
}

func termRank(st term.Style, rank int, ok bool) string {
	switch {
	case !ok:
		return st.D + "·" + st.O
	case rank <= topRank:
		return st.G + "#" + strconv.Itoa(rank) + st.O
	case rank <= midRank:
		return "#" + strconv.Itoa(rank)
	default:
		return st.D + "#" + strconv.Itoa(rank) + st.O
	}
}

func dimOr(st term.Style, cell string) string {
	if cell == "" || cell == naMark {
		if cell == "" {
			cell = "·"
		}
		return st.D + cell + st.O
	}
	return cell
}

func termRows(st term.Style, c Catalog, ids []string, ext []extColumn) [][]string {
	rows := make([][]string, 0, len(ids))
	for _, id := range ids {
		m, name := lookup(c, id)
		in, out, cache := priceCells(m)
		row := make([]string, 0, 7+len(Categories())+len(ext))
		row = append(row, st.M+name+st.O, m.Provider, st.D+id+st.O,
			dimOr(st, in), dimOr(st, out), dimOr(st, cache), dimOr(st, contextCell(m.Context)))
		for _, cat := range Categories() {
			r, ok := rankOf(m, cat)
			row = append(row, termRank(st, r, ok))
		}
		for _, e := range ext {
			row = append(row, dimOr(st, externalCell(m, e)))
		}
		rows = append(rows, row)
	}
	return rows
}

// alignColumns pads every cell but the last of each row to the widest cell of
// its column across all tables, so the tier tables line up with each other.
func alignColumns(header []string, tables [][][]string) {
	widths := make([]int, len(header))
	for i, h := range header {
		widths[i] = term.Width(h)
	}
	for _, rows := range tables {
		for _, r := range rows {
			for i, cell := range r {
				widths[i] = max(widths[i], term.Width(cell))
			}
		}
	}
	for _, rows := range tables {
		for _, r := range rows {
			for i := range len(r) - 1 {
				r[i] = term.Pad(r[i], widths[i])
			}
		}
	}
}

// indented writes the table with two more spaces of indent, so its rows sit
// under the section title.
func indented(w io.Writer, st term.Style, header []string, rows [][]string) {
	var b strings.Builder
	st.Table(&b, header, rows)
	for line := range strings.Lines(b.String()) {
		fmt.Fprint(w, "  "+line)
	}
}

func termTier(w io.Writer, st term.Style, tier string, header []string, rows [][]string) {
	st.Section(w, fmt.Sprintf("%s %s(%d)%s", title(tier), st.D, len(rows), st.O))
	if len(rows) == 0 {
		fmt.Fprint(w, "  ")
		st.Empty(w, "")
		return
	}
	indented(w, st, header, rows)
}

func termUntiered(w io.Writer, st term.Style, header []string, rows [][]string) {
	if len(rows) == 0 {
		st.Section(w, fmt.Sprintf("Untiered %s(0)%s", st.D, st.O))
		fmt.Fprint(w, "  ")
		st.Empty(w, "every tracked model has a tier")
		return
	}
	st.Section(w, fmt.Sprintf("%s Untiered %s(%d)%s", st.Glyph(term.Warn), st.D, len(rows), st.O))
	indented(w, st, header, rows)
}

func termBest(w io.Writer, st term.Style, c Catalog) {
	bw := bestWhen(c)
	if len(bw) == 0 {
		return
	}
	fmt.Fprintln(w)
	st.Section(w, "Best when")
	rows := make([][]string, 0, len(bw))
	for _, x := range bw {
		name := st.M + x.name + st.O
		if x.variant != "" {
			name += " " + st.D + "(" + x.variant + ")" + st.O
		}
		rows = append(rows, []string{x.label, name, st.G + "#" + strconv.Itoa(x.rank) + st.O})
	}
	indented(w, st, []string{"CATEGORY", termModel, "RANK"}, rows)
}

// WriteTerminal prints the catalog screen: a heading, then one section per tier, then
// untiered models, then the best model per arena category.
func WriteTerminal(w io.Writer, st term.Style, c Catalog) {
	ext := externalColumns(c)
	st.Heading(w, "models", "tier list",
		fmt.Sprintf("catalog %s · arena %s", c.SyncedAt, c.Sources.Arena.PublishDate))

	header := append([]string{termModel, "PROVIDER", "ID", "$IN", "$OUT", "$CACHE", "CTX"}, rankTerm()...)
	for _, e := range ext {
		header = append(header, strings.ToUpper(e.head))
	}
	tables := make([][][]string, 0, len(Tiers())+1)
	for _, tier := range Tiers() {
		tables = append(tables, termRows(st, c, c.Tiers[tier], ext))
	}
	tables = append(tables, termRows(st, c, c.Untiered(), ext))
	alignColumns(header, tables)
	for i, tier := range Tiers() {
		termTier(w, st, tier, header, tables[i])
		fmt.Fprintln(w)
	}
	termUntiered(w, st, header, tables[len(Tiers())])
	termBest(w, st, c)

	note := "Rankings: LMArena leaderboard dataset"
	if len(ext) > 0 {
		note += " · Benchmarks: Epoch AI, CC-BY"
	}
	fmt.Fprintf(w, "\n  %s%s%s\n", st.D, note, st.O)
}
