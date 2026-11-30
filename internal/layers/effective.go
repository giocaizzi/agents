package layers

import (
	"cmp"
	"maps"
	"slices"
)

// EffectiveServers resolves every server name per harness: the highest-ranked
// found layer that defines it and does not ignore its servers wins and the
// others are shadowed or ignored (no harness
// merges server fields across layers). Sorted by harness order, then name.
func EffectiveServers(ls []Layer) []Origin {
	return resolve(ls, func(l Layer) []string {
		names := make([]string, len(l.Servers))
		for i, s := range l.Servers {
			names[i] = s.Name
		}
		return names
	}, func(l Layer, _ string) bool { return l.IgnoredServers != "" })
}

// EffectiveKeys resolves every top-level settings key per harness the same
// way. A key in several layers may be merged by the harness rather than
// replaced (objects and lists); Also lists those layers either way.
func EffectiveKeys(ls []Layer) []Origin {
	return resolve(ls, func(l Layer) []string {
		if !l.Settings {
			return nil
		}
		return l.Keys
	}, func(l Layer, name string) bool { return slices.Contains(l.IgnoredKeys, name) })
}

// resolve groups the names each found layer defines by harness and name and
// picks the winner of each: the highest-ranked layer that does not ignore the
// name, the later layer on a tie; -1 when every defining layer ignores it.
func resolve(ls []Layer, names func(Layer) []string, ignored func(Layer, string) bool) []Origin {
	var order []string
	byHarness := map[string]map[string][]int{}
	for i, l := range ls {
		if !slices.Contains(order, l.Harness) {
			order = append(order, l.Harness)
		}
		if l.Status != StatusFound {
			continue
		}
		m := byHarness[l.Harness]
		if m == nil {
			m = map[string][]int{}
			byHarness[l.Harness] = m
		}
		for _, n := range names(l) {
			if !slices.Contains(m[n], i) {
				m[n] = append(m[n], i)
			}
		}
	}
	var out []Origin
	for _, h := range order {
		m := byHarness[h]
		sorted := make([]string, 0, len(m))
		for n := range m {
			sorted = append(sorted, n)
		}
		slices.Sort(sorted)
		for _, n := range sorted {
			out = append(out, origin(ls, h, n, m[n], ignored))
		}
	}
	return out
}

// origin picks the winner among the layers idx that define name n: the
// highest rank (the later layer on a tie) that does not ignore it.
func origin(ls []Layer, h, n string, defining []int, ignored func(Layer, string) bool) Origin {
	idx := slices.Clone(defining)
	slices.SortFunc(idx, func(a, b int) int {
		return cmp.Or(cmp.Compare(ls[b].Rank, ls[a].Rank), cmp.Compare(b, a))
	})
	o := Origin{Harness: h, Name: n, Layer: -1}
	if w := slices.IndexFunc(idx, func(i int) bool { return !ignored(ls[i], n) }); w >= 0 {
		o.Layer = idx[w]
		idx = slices.Delete(idx, w, w+1)
	}
	if len(idx) > 0 {
		o.Also = idx
	}
	return o
}

// Secrets returns every env, header and OAuth client id value of the servers
// of ls, for masking args and URLs as the other MCP views do.
func Secrets(ls []Layer) []string {
	var out []string
	add := func(v string) {
		if v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	for _, l := range ls {
		for _, s := range l.Servers {
			for _, k := range slices.Sorted(maps.Keys(s.Env)) {
				add(s.Env[k])
			}
			for _, k := range slices.Sorted(maps.Keys(s.Headers)) {
				add(s.Headers[k])
			}
			add(s.ClientID)
		}
	}
	return out
}
