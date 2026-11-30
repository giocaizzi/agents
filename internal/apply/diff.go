package apply

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

const (
	diffContext = 3
	removedMark = "«removed»"
	// changedMark stands in for the new value of a secret whose value changed;
	// the old side shows «redacted».
	changedMark = "«redacted, changed»"
)

type diffOp struct {
	kind byte // ' ', '-', '+'
	text string
}

// hunk is a run of ops with its 1-based start lines in the old and new text.
type hunk struct {
	ops                []diffOp
	oldStart, newStart int
}

// buildDiff returns the diff of a change to t, safe to print: values of keys
// agents does not manage show as «unmanaged» and every secret of the target
// as «redacted». Both texts are masked scalar by scalar (see diffMasker) and
// then diffed; it never falls back to the raw texts.
func buildDiff(t Target, managed [][]string, oldText, newText string) string {
	if t.Format == Text {
		// A text body has no scalars to walk: replace the secrets wherever they occur.
		secrets := t.wholeSecrets()
		return unifiedDiff(t.Path, oldText, newText, func(_ byte, line string) string { return redact(line, secrets) })
	}
	oldDoc, errO := parseLive(t.Format, oldText)
	newDoc, errN := parseLive(t.Format, newText)
	if errO != nil || errN != nil {
		return "(diff unavailable: the file could not be scanned)\n"
	}
	d := newDiffMasker(t, managed, oldDoc, newDoc)
	a, errA := maskText(t.Format, oldText, d.masker(true))
	b, errB := maskText(t.Format, newText, d.masker(false))
	if errA != nil || errB != nil {
		return "(diff unavailable: the file could not be scanned)\n"
	}
	return unifiedDiff(t.Path, a, b, nil)
}

// diffMasker decides, for each scalar of the old and the new document of a
// diff, what stands in for it. Keys and structure are never touched.
type diffMasker struct {
	secretAt       func(path []string, v string) string // substring masking by position
	set            SecretSet
	isManaged      func(path []string) bool
	retired, exact map[string]bool
	legacy         [][]string
	oldDoc, newDoc *Object
}

func newDiffMasker(t Target, managed [][]string, oldDoc, newDoc *Object) *diffMasker {
	rotated := rotatedSecrets(t, oldDoc)
	retired := retiredValues(managed, oldDoc, newDoc)
	pool := slices.Concat(t.Literal, t.Sensitive, secretValues(oldDoc), secretValues(newDoc), rotated)
	set := newSecretSet(pool, t.Sensitive)
	return &diffMasker{
		secretAt: set.maskAt,
		set:      set,
		isManaged: func(path []string) bool {
			return slices.ContainsFunc(managed, func(m []string) bool { return hasPrefixPath(path, m) })
		},
		retired: toSet(retired), exact: toSet(rotated), legacy: t.Legacy,
		oldDoc: oldDoc, newDoc: newDoc,
	}
}

func toSet(values []string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, v := range values {
		out[v] = true
	}
	return out
}

// changed reports whether the value at path, a secret position, differs
// between the documents, whatever its type: a rotation from a number to a
// string is a change.
func (d *diffMasker) changed(path []string) bool {
	old, cur := getPath(d.oldDoc, path), getPath(d.newDoc, path)
	return old != nil && cur != nil && !equal(old, cur)
}

// masker returns the masks of the old or the new document. At a secret
// position the whole value, and every scalar inside an array or inline table
// there, is a mark: «redacted», or «redacted, changed» for the new value of a
// rotation; the old side shows «removed» for a value that retired. Elsewhere
// only a retired value and the secrets inside args and URLs are rewritten.
func (d *diffMasker) masker(old bool) scalarMasker {
	return scalarMasker{
		path: func(path []string) string {
			if !d.isManaged(path) {
				return unmanagedMark
			}
			return ""
		},
		scalar: func(path []string, raw string) string {
			pos, secret := secretPos(path)
			switch {
			case old && (d.retired[raw] || secret && d.migrated(pos)):
				return removedMark
			case secret && !old && d.changed(pos):
				return changedMark
			case secret || d.exact[raw] || d.set.Known(raw):
				return redactedMark
			}
			return ""
		},
		comment: d.set.Mask,
		str: func(path []string, v string) (string, bool) {
			pos, secret := secretPos(path)
			switch {
			case secret:
				switch {
				case old && d.migrated(pos):
					return removedMark, true
				case d.changed(pos) && !old:
					return changedMark, true
				case old && !d.changed(pos) && d.retired[v]:
					return removedMark, true
				}
				return redactedMark, true
			case old && d.retired[v]:
				return removedMark, true
			case d.exact[v]:
				return redactedMark, true
			}
			return d.secretAt(path, v), false
		},
	}
}

// migrated reports whether path is held by a legacy entry that the change
// deletes: its values move to the new layout, so on the old side they retire.
func (d *diffMasker) migrated(path []string) bool {
	return getPath(d.newDoc, path) == nil &&
		slices.ContainsFunc(d.legacy, func(l []string) bool { return hasPrefixPath(path, l) })
}

// secretValues returns the strings and numbers of doc at or under a secret
// position, as text.
func secretValues(doc *Object) []string {
	var out []string
	walkSecrets(doc, nil, func(_ []string, v string) { out = append(out, v) })
	return out
}

// rotatedSecrets returns the live values, in live, of the managed string
// keys whose new value carries a secret: the previous token of a rotated
// secret is no longer in Sensitive but must not be printed on a - line.
func rotatedSecrets(t Target, live *Object) []string {
	if t.Format == Text || len(t.Sensitive) == 0 {
		return nil
	}
	managed, err := normalize(t.Managed)
	if err != nil {
		return nil
	}
	mo, ok := managed.(*Object)
	if !ok {
		return nil
	}
	var out []string
	collectRotated(mo, live, func(v string) bool {
		return slices.ContainsFunc(t.Sensitive, func(s string) bool { return s != "" && strings.Contains(v, s) })
	}, &out)
	return out
}

// collectRotated descends the managed value m and the live value l together,
// through objects and arrays (by index), and appends the live string wherever
// the managed one carries a secret.
func collectRotated(m, l any, hasSecret func(string) bool, out *[]string) {
	switch v := m.(type) {
	case *Object:
		if lo, ok := l.(*Object); ok {
			for _, k := range v.Keys {
				collectRotated(v.Values[k], lo.Values[k], hasSecret, out)
			}
		}
	case []any:
		if la, ok := l.([]any); ok {
			for i := 0; i < len(v) && i < len(la); i++ {
				collectRotated(v[i], la[i], hasSecret, out)
			}
		}
	case string:
		if old, ok := l.(string); ok && old != "" && hasSecret(v) {
			*out = append(*out, old)
		}
	}
}

// maskWhole replaces, in text, each value written as a whole JSON, TOML or
// YAML string with the mark in quotes. Matching the quoted or YAML-value form
// keeps a short value from altering keys, identifiers and other words; a
// quoted form followed by a colon or an equals sign is a key and is kept.
func maskWhole(f Format, text string, values []string, mark string) string {
	var forms []string
	for _, v := range values {
		if v == "" {
			continue
		}
		forms = append(forms, `"`+jsonInner(v, false)+`"`, `"`+jsonInner(v, true)+`"`, tomlString(v))
		if f == YAML {
			forms = append(forms, "'"+strings.ReplaceAll(v, "'", "''")+"'", ": "+v+"\n", "- "+v+"\n")
		}
	}
	if len(forms) == 0 {
		return text
	}
	slices.SortStableFunc(forms, func(a, b string) int { return len(b) - len(a) })
	var sb strings.Builder
	for i := 0; i < len(text); {
		n := 0
		for _, form := range forms {
			if strings.HasPrefix(text[i:], form) && !isKey(form, text[i+len(form):]) {
				n = len(form)
				sb.WriteString(replacement(form, mark))
				break
			}
		}
		if n == 0 {
			sb.WriteByte(text[i])
			n = 1
		}
		i += n
	}
	return sb.String()
}

// isKey reports whether a quoted form followed by rest is a key: a colon or
// an equals sign follows it.
func isKey(form, rest string) bool {
	if strings.HasPrefix(form, ":") || strings.HasPrefix(form, "-") {
		return false
	}
	rest = strings.TrimLeft(rest, " \t")
	return strings.HasPrefix(rest, ":") || strings.HasPrefix(rest, "=")
}

// replacement is the marked text that stands in for form.
func replacement(form, mark string) string {
	switch {
	case strings.HasPrefix(form, ": "):
		return `: "` + mark + "\"\n"
	case strings.HasPrefix(form, "- "):
		return `- "` + mark + "\"\n"
	}
	return `"` + mark + `"`
}

// retiredValues returns the string leaves that managed paths held in oldDoc
// and no longer hold under a managed path in newDoc (an unmanaged leaf prints
// as «unmanaged», so it does not keep a value hidden). A key dropped from the
// config (an MCP server or header removed) leaves its secret out of
// Sensitive, and the manifest holds no values, so every retired managed string
// is masked on the - line that held it, whatever its path.
func retiredValues(managed [][]string, oldDoc, newDoc *Object) []string {
	kept := map[string]bool{}
	for _, p := range managed {
		for _, s := range stringLeaves(getPath(newDoc, p), nil) {
			kept[s] = true
		}
	}
	var out []string
	for _, p := range managed {
		for _, s := range stringLeaves(getPath(oldDoc, p), nil) {
			if !kept[s] {
				out = append(out, s)
			}
		}
	}
	return out
}

// stringLeaves appends every non-empty string under v to out.
func stringLeaves(v any, out []string) []string {
	switch x := v.(type) {
	case string:
		if x != "" {
			out = append(out, x)
		}
	case []any:
		for _, e := range x {
			out = stringLeaves(e, out)
		}
	case *Object:
		for _, k := range x.Keys {
			out = stringLeaves(x.Values[k], out)
		}
	}
	return out
}

// maskText masks the scalars of text, in its format, through m.
func maskText(f Format, text string, m scalarMasker) (string, error) {
	if strings.TrimSpace(text) == "" {
		return text, nil
	}
	if m.path == nil {
		m.path = func([]string) string { return "" }
	}
	switch f {
	case TOML:
		return maskTOML(text, m)
	case YAML:
		return maskYAML(text, m)
	case JSON, JSONC, Text:
	}
	return maskJSON(text, m)
}

// RedactedMark is the text that stands in for a secret value.
const RedactedMark = redactedMark

// Redact replaces every secret in text, as written raw or escaped for JSON
// (with and without HTML escaping), TOML or a URL, with «redacted».
func Redact(text string, secrets []string) string {
	return redact(text, secrets)
}

func redact(text string, secrets []string) string {
	var pairs []string
	for _, s := range secrets {
		if s == "" {
			continue
		}
		pairs = append(pairs, s)
		toml := tomlString(s)
		forms := []string{
			jsonInner(s, false), jsonInner(s, true), toml[1 : len(toml)-1],
			url.QueryEscape(s), url.PathEscape(s),
		}
		for _, f := range forms {
			if f != s && f != "" {
				pairs = append(pairs, f)
			}
		}
	}
	return replaceSecrets(text, pairs)
}

// replaceSecrets replaces every occurrence of each of pairs in text with
// «redacted». Overlapping and adjacent occurrences, of one secret or of
// several, merge into one range and one mark, so no tail of a secret survives.
func replaceSecrets(text string, pairs []string) string {
	var spans [][2]int
	for _, p := range pairs {
		if p == "" {
			continue
		}
		for from := 0; ; {
			i := strings.Index(text[from:], p)
			if i < 0 {
				break
			}
			spans = append(spans, [2]int{from + i, from + i + len(p)})
			from += i + 1
		}
	}
	if len(spans) == 0 {
		return text
	}
	slices.SortFunc(spans, func(a, b [2]int) int { return cmp.Compare(a[0], b[0]) })
	var sb strings.Builder
	pos := 0
	for i := 0; i < len(spans); {
		end := spans[i][1]
		j := i + 1
		for ; j < len(spans) && spans[j][0] <= end; j++ {
			end = max(end, spans[j][1])
		}
		sb.WriteString(text[pos:spans[i][0]])
		sb.WriteString(redactedMark)
		pos = end
		i = j
	}
	sb.WriteString(text[pos:])
	return sb.String()
}

// jsonInner is s as the inside of a JSON string, with HTML escaping or without.
func jsonInner(s string, html bool) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(html)
	if err := enc.Encode(s); err != nil {
		return s
	}
	q := strings.TrimRight(buf.String(), "\n")
	return q[1 : len(q)-1]
}

// unifiedDiff returns a unified diff of old and new, or "" when they are equal.
// mask, when set, rewrites each content line given its op kind; the file and hunk header lines
// are never passed through it.
func unifiedDiff(path, oldText, newText string, mask func(kind byte, line string) string) string {
	if oldText == newText {
		return ""
	}
	ops := lineDiff(splitLines(oldText), splitLines(newText))
	var sb strings.Builder
	fmt.Fprintf(&sb, "--- %s\n+++ %s\n", path, path)
	for _, h := range hunks(ops) {
		oldCount, newCount := 0, 0
		var body strings.Builder
		for _, op := range h.ops {
			if op.kind != '+' {
				oldCount++
			}
			if op.kind != '-' {
				newCount++
			}
			text := op.text
			if mask != nil {
				text = mask(op.kind, text)
			}
			body.WriteByte(op.kind)
			body.WriteString(text)
			if !strings.HasSuffix(op.text, "\n") {
				body.WriteString("\n\\ No newline at end of file\n")
			}
		}
		fmt.Fprintf(&sb, "@@ -%s +%s @@\n", hunkRange(h.oldStart, oldCount), hunkRange(h.newStart, newCount))
		sb.WriteString(body.String())
	}
	return sb.String()
}

// hunks groups the changed ops with diffContext lines of context; changes
// separated by more than twice the context start a new hunk.
func hunks(ops []diffOp) []hunk {
	// oldAt[i], newAt[i] are the line numbers (1-based) at ops[i].
	oldAt := make([]int, len(ops)+1)
	newAt := make([]int, len(ops)+1)
	oldAt[0], newAt[0] = 1, 1
	for i, op := range ops {
		oldAt[i+1], newAt[i+1] = oldAt[i], newAt[i]
		if op.kind != '+' {
			oldAt[i+1]++
		}
		if op.kind != '-' {
			newAt[i+1]++
		}
	}

	var out []hunk
	for i := 0; i < len(ops); {
		if ops[i].kind == ' ' {
			i++
			continue
		}
		start := max(i-diffContext, 0)
		last := i
		end := i
		for ; end < len(ops) && end-last <= 2*diffContext; end++ {
			if ops[end].kind != ' ' {
				last = end
			}
		}
		stop := min(last+1+diffContext, len(ops))
		out = append(out, hunk{ops: ops[start:stop], oldStart: oldAt[start], newStart: newAt[start]})
		i = stop
	}
	return out
}

func hunkRange(start, count int) string {
	switch count {
	case 0:
		return strconv.Itoa(start-1) + ",0"
	case 1:
		return strconv.Itoa(start)
	default:
		return strconv.Itoa(start) + "," + strconv.Itoa(count)
	}
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.SplitAfter(s, "\n")
	if parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

// lineDiff computes an edit script from a to b with Myers' O(ND) algorithm in
// linear space: it finds the middle of the shortest edit script and recurses
// on both halves.
func lineDiff(a, b []string) []diffOp {
	return diffRange(make([]diffOp, 0, len(a)+len(b)), a, b)
}

func diffRange(ops []diffOp, a, b []string) []diffOp {
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	for _, l := range a[:pre] {
		ops = append(ops, diffOp{' ', l})
	}
	a, b = a[pre:], b[pre:]
	suf := 0
	for suf < len(a) && suf < len(b) && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	ma, mb := a[:len(a)-suf], b[:len(b)-suf]
	switch {
	case len(ma) == 0:
		for _, l := range mb {
			ops = append(ops, diffOp{'+', l})
		}
	case len(mb) == 0:
		for _, l := range ma {
			ops = append(ops, diffOp{'-', l})
		}
	default:
		x, y, ok := middleSnake(ma, mb)
		if !ok {
			for _, l := range ma {
				ops = append(ops, diffOp{'-', l})
			}
			for _, l := range mb {
				ops = append(ops, diffOp{'+', l})
			}
			break
		}
		ops = diffRange(ops, ma[:x], mb[:y])
		ops = diffRange(ops, ma[x:], mb[y:])
	}
	for _, l := range a[len(a)-suf:] {
		ops = append(ops, diffOp{' ', l})
	}
	return ops
}

// pass is one direction of the middle-snake search: v[off+k] is the furthest
// x reached on diagonal k, or -1 when the diagonal was not reached.
type pass struct {
	v      []int
	ks, ke int                 // diagonals trimmed off the low and high end after a path left the grid
	eq     func(x, y int) bool // whether the next step along a diagonal matches
}

func (p *pass) has(j int) bool { return j >= 0 && j < len(p.v) && p.v[j] != -1 }

// extend moves diagonal k to the furthest point reachable with d edits.
func (p *pass) extend(off, d, k, n, m int) (int, int) {
	i := off + k
	var x int
	if k == -d || (k != d && p.v[i-1] < p.v[i+1]) {
		x = p.v[i+1]
	} else {
		x = p.v[i-1] + 1
	}
	y := x - k
	for x < n && y < m && p.eq(x, y) {
		x++
		y++
	}
	p.v[i] = x
	return x, y
}

// inside reports whether (x, y) is on the grid; if not it trims the diagonal range.
func (p *pass) inside(x, y, n, m int) bool {
	switch {
	case x > n:
		p.ke += 2
		return false
	case y > m:
		p.ks += 2
		return false
	}
	return true
}

// middleSnake searches forward from the start and backward from the end, one
// edit at a time, until the two paths meet, and returns the meeting point
// (x in a, y in b). It reports false when the point does not split the
// problem into smaller ones.
func middleSnake(a, b []string) (int, int, bool) {
	n, m := len(a), len(b)
	maxD := (n + m + 1) / 2
	off := maxD
	newPass := func(eq func(x, y int) bool) *pass {
		v := make([]int, 2*maxD+2)
		for i := range v {
			v[i] = -1
		}
		v[off+1] = 0
		return &pass{v: v, eq: eq}
	}
	s := &snake{
		f:     newPass(func(x, y int) bool { return a[x] == b[y] }),
		r:     newPass(func(x, y int) bool { return a[n-x-1] == b[m-y-1] }),
		n:     n,
		m:     m,
		off:   off,
		delta: n - m,
	}
	s.front = s.delta%2 != 0 // the paths first meet in the forward pass when the lengths differ by an odd number
	for d := range maxD {
		if x, y, ok := s.forward(d); ok {
			return split(x, y, n, m)
		}
		if x, y, ok := s.reverse(d); ok {
			return split(x, y, n, m)
		}
	}
	return 0, 0, false
}

// snake holds both searches of one middleSnake call.
type snake struct {
	f, r             *pass
	n, m, off, delta int
	front            bool
}

// forward extends the forward paths by one edit and reports where they meet the backward ones.
func (s *snake) forward(d int) (int, int, bool) {
	for k := -d + s.f.ks; k <= d-s.f.ke; k += 2 {
		x, y := s.f.extend(s.off, d, k, s.n, s.m)
		if !s.f.inside(x, y, s.n, s.m) || !s.front {
			continue
		}
		if j := s.off + s.delta - k; s.r.has(j) && x >= s.n-s.r.v[j] {
			return x, y, true
		}
	}
	return 0, 0, false
}

// reverse extends the backward paths by one edit and reports where they meet the forward ones.
func (s *snake) reverse(d int) (int, int, bool) {
	for k := -d + s.r.ks; k <= d-s.r.ke; k += 2 {
		x, _ := s.r.extend(s.off, d, k, s.n, s.m)
		y := x - k
		if !s.r.inside(x, y, s.n, s.m) || s.front {
			continue
		}
		if j := s.off + s.delta - k; s.f.has(j) && s.f.v[j] >= s.n-x {
			return s.f.v[j], s.f.v[j] - (j - s.off), true
		}
	}
	return 0, 0, false
}

// split accepts a meeting point only when both halves are smaller than the whole.
func split(x, y, n, m int) (int, int, bool) {
	if x < 0 || y < 0 || x > n || y > m || (x == 0 && y == 0) || (x == n && y == m) {
		return 0, 0, false
	}
	return x, y, true
}
