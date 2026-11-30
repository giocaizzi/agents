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
}

// settingAlso is a lower layer that also sets a key.
type settingAlso struct {
	Scope string `json:"scope"`
	Path  string `json:"path"`
}

// settingView is where one top-level settings key resolves.
type settingView struct {
	Key   string        `json:"key"`
	Scope string        `json:"scope"`
	Path  string        `json:"path"`
	Owner string        `json:"owner"`
	Also  []settingAlso `json:"also"`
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
	out := []settingView{}
	for _, o := range layers.EffectiveKeys(ls) {
		if o.Harness != h || o.Layer < 0 || o.Layer >= len(ls) {
			continue
		}
		win := ls[o.Layer]
		v := settingView{
			Key: sanitize(o.Name), Scope: scopeWord(win.Scope), Path: sanitize(win.Path),
			Owner: ownerOf(slices.Contains(win.ManagedKeys, o.Name)), Also: []settingAlso{},
		}
		for _, i := range o.Also {
			if i >= 0 && i < len(ls) {
				v.Also = append(v.Also, settingAlso{Scope: scopeWord(ls[i].Scope), Path: sanitize(ls[i].Path)})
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
		}
		rows[i] = []string{s.Key, s.Scope, s.Owner, dashDim(st, strings.Join(also, ",")), s.Path}
	}
	tiersTable(w, st, []string{"KEY", colScope, "OWNER", "ALSO SET IN", colPath}, rows)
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
	for i, l := range ls {
		v := newHarnessLayerView(l)
		cell := pathCell(v.Path, v.Key)
		rows[i] = []string{sanitize(l.Harness), v.Scope, v.Status, cell}
		paths, notes, errs = append(paths, cell), append(notes, v.Note), append(errs, v.Error)
	}
	tiersTable(w, st, []string{colHarness, colScope, colStatus, colPath}, rows)
	renderLayerNotes(w, st, paths, notes, errs)
}
