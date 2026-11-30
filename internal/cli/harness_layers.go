package cli

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/giocaizzi/agents/internal/layers"
	"github.com/giocaizzi/agents/internal/term"
)

// harnessLayerView is one native file of a harness, without its values.
type harnessLayerView struct {
	Scope       string   `json:"scope"`
	Path        string   `json:"path"`
	Key         string   `json:"key"`
	Format      string   `json:"format"`
	Status      string   `json:"status"`
	Error       string   `json:"error"`
	Note        string   `json:"note"`
	Rank        int      `json:"rank"`
	Keys        []string `json:"keys"`
	ManagedKeys []string `json:"managed_keys"`
	Servers     []string `json:"servers"`
	// IgnoredServers is why the harness loads none of the servers, IgnoredKeys
	// the keys it ignores in this file.
	IgnoredServers string   `json:"ignored_servers"`
	IgnoredKeys    []string `json:"ignored_keys"`
}

// settingAlso is a lower layer that also sets a key.
type settingAlso struct {
	Scope   string `json:"scope"`
	Path    string `json:"path"`
	Ignored bool   `json:"ignored"`
}

// settingView is where one top-level settings key resolves.
type settingView struct {
	Key    string        `json:"key"`
	Status string        `json:"status"` // effective, or ignored when every layer that sets the key is ignored
	Scope  string        `json:"scope"`
	Path   string        `json:"path"`
	Owner  string        `json:"owner"`
	Also   []settingAlso `json:"also"`
}

func serverNames(l layers.Layer) []string {
	out := make([]string, len(l.Servers))
	for i, s := range l.Servers {
		out[i] = sanitize(s.Name)
	}
	return out
}

func newHarnessLayerView(l layers.Layer) harnessLayerView {
	return harnessLayerView{
		Scope: scopeWord(l.Scope), Path: sanitize(l.Path), Key: layerKey(l), Format: formatName(l.Format),
		Status: sanitize(string(l.Status)), Error: sanitize(l.Err), Note: sanitize(l.Note), Rank: l.Rank,
		Keys: sanitizeAll(l.Keys), ManagedKeys: sanitizeAll(l.ManagedKeys), Servers: serverNames(l),
		IgnoredServers: sanitize(l.IgnoredServers), IgnoredKeys: sanitizeAll(l.IgnoredKeys),
	}
}

// harnessLayerViews are the layers of harness h.
func harnessLayerViews(ls []layers.Layer, h string) []harnessLayerView {
	out := []harnessLayerView{}
	for _, l := range ls {
		if l.Harness == h {
			out = append(out, newHarnessLayerView(l))
		}
	}
	return out
}

// settingViews resolves the top-level settings keys of harness h.
func settingViews(ls []layers.Layer, h string) []settingView {
	return settingViewsOf(ls, layers.EffectiveKeys(ls), h)
}

func settingViewsOf(ls []layers.Layer, origins []layers.Origin, h string) []settingView {
	out := []settingView{}
	for _, o := range origins {
		if o.Harness != h {
			continue
		}
		also := o.Also
		status, win := nativeEffective, o.Layer
		if win < 0 {
			if len(also) == 0 {
				continue
			}
			status, win, also = nativeIgnored, also[0], also[1:]
		}
		if win >= len(ls) {
			continue
		}
		w := ls[win]
		v := settingView{
			Key: sanitize(o.Name), Status: status, Scope: scopeWord(w.Scope), Path: sanitize(w.Path),
			Owner: ownerOf(slices.Contains(w.ManagedKeys, o.Name)), Also: []settingAlso{},
		}
		for _, i := range also {
			if i >= 0 && i < len(ls) {
				v.Also = append(v.Also, settingAlso{Scope: scopeWord(ls[i].Scope), Path: sanitize(ls[i].Path), Ignored: slices.Contains(ls[i].IgnoredKeys, o.Name)})
			}
		}
		out = append(out, v)
	}
	return out
}

func dimDash(st term.Style) string { return st.D + "—" + st.O }

// renderHarnessLayers prints the Layers section of one harness.
func renderHarnessLayers(w io.Writer, st term.Style, wd *workdirView, layerViews []harnessLayerView) {
	st.Section(w, "Layers")
	if wd != nil {
		renderWorkdirKV(w, st, wd)
	}
	if len(layerViews) == 0 {
		fmt.Fprint(w, "  ")
		st.Empty(w, "")
		return
	}
	rows := make([][]string, len(layerViews))
	var paths, notes, errs []string
	for i, v := range layerViews {
		keys, agents, servers := dimDash(st), dimDash(st), dimDash(st)
		if v.Status != string(layers.StatusMissing) {
			keys, agents, servers = strconv.Itoa(len(v.Keys)), strconv.Itoa(len(v.ManagedKeys)), strconv.Itoa(len(v.Servers))
		}
		cell := pathCell(v.Path, v.Key)
		rows[i] = []string{v.Scope, v.Status, keys, agents, servers, cell}
		paths, notes, errs = append(paths, cell), append(notes, v.Note), append(errs, v.Error)
	}
	tiersTable(w, st, []string{colScope, colStatus, "KEYS", "AGENTS", "SERVERS", colPath}, rows)
	renderLayerNotes(w, st, paths, notes, errs)
	renderIgnoredNotes(w, st, layerViews)
}

// renderIgnoredNotes prints a dim line per layer whose servers or keys the
// harness ignores.
func renderIgnoredNotes(w io.Writer, st term.Style, views []harnessLayerView) {
	indent(w, func(w io.Writer) {
		for _, v := range views {
			cell := pathCell(v.Path, v.Key)
			if v.IgnoredServers != "" {
				fmt.Fprintf(w, "  %signored servers: %s: %s%s\n", st.D, cell, v.IgnoredServers, st.O)
			}
			if len(v.IgnoredKeys) > 0 {
				fmt.Fprintf(w, "  %signored keys: %s: %s%s\n", st.D, cell, strings.Join(v.IgnoredKeys, ", "), st.O)
			}
		}
	})
}

// renderHarnessSettings prints the Settings section of one harness.
func renderHarnessSettings(w io.Writer, st term.Style, settings []settingView) {
	st.Section(w, "Settings")
	if len(settings) == 0 {
		fmt.Fprint(w, "  ")
		st.Empty(w, "")
		return
	}
	rows := make([][]string, len(settings))
	for i, s := range settings {
		also := make([]string, len(s.Also))
		for j, a := range s.Also {
			also[j] = a.Scope
			if a.Ignored {
				also[j] += " (ignored)"
			}
		}
		rows[i] = []string{s.Key, s.Status, s.Scope, s.Owner, dashDim(st, strings.Join(also, ",")), s.Path}
	}
	tiersTable(w, st, []string{"KEY", colStatus, colScope, "OWNER", "ALSO SET IN", colPath}, rows)
}

// renderAllHarnessLayers prints one Layers table across harnesses.
func renderAllHarnessLayers(w io.Writer, st term.Style, wd *workdirView, ls []layers.Layer) {
	st.Section(w, "Layers")
	if wd != nil {
		renderWorkdirKV(w, st, wd)
	}
	if len(ls) == 0 {
		fmt.Fprint(w, "  ")
		st.Empty(w, "")
		return
	}
	rows := make([][]string, len(ls))
	var paths, notes, errs []string
	views := make([]harnessLayerView, len(ls))
	for i, l := range ls {
		v := newHarnessLayerView(l)
		views[i] = v
		cell := pathCell(v.Path, v.Key)
		rows[i] = []string{sanitize(l.Harness), v.Scope, v.Status, cell}
		paths, notes, errs = append(paths, cell), append(notes, v.Note), append(errs, v.Error)
	}
	tiersTable(w, st, []string{colHarness, colScope, colStatus, colPath}, rows)
	renderLayerNotes(w, st, paths, notes, errs)
	renderIgnoredNotes(w, st, views)
}
