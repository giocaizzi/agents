package cli

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/giocaizzi/agents/internal/term"
)

// layerUse is one profile x harness cell that composes a layer.
type layerUse struct {
	Profile string `json:"profile"`
	Harness string `json:"harness"`
}

// layerView is one declared instruction layer as prompt list -json reports it.
type layerView struct {
	Name   string     `json:"name"`
	File   string     `json:"file"`
	Exists bool       `json:"exists"`
	Bytes  int64      `json:"bytes"`
	UsedBy []layerUse `json:"used_by"`
}

// promptListDoc is the -json document of prompt list.
type promptListDoc struct {
	Layers []layerView `json:"layers"`
	Config sectionView `json:"config"`
}

func (d Deps) runPromptList(args []string) int {
	fs := d.newFlags("prompt list")
	cf := addConfigFlags(fs)
	asJSON := fs.Bool("json", false, "print JSON")
	v, code := d.loadPrompt(fs, cf, args, 0)
	if v == nil {
		return code
	}
	uses := map[string][]layerUse{}
	for _, row := range v.spec.Matrix(v.profiles, v.hosts) {
		for _, name := range row.Layers {
			uses[name] = append(uses[name], layerUse{row.Profile, row.Harness})
		}
	}
	var layers []layerView
	for _, name := range slices.Sorted(maps.Keys(v.spec.Layers)) {
		file := v.spec.Path(name)
		lv := layerView{Name: name, File: file, UsedBy: nonNil(uses[name])}
		if info, err := os.Stat(file); err == nil && info.Mode().IsRegular() {
			lv.Exists, lv.Bytes = true, info.Size()
		}
		layers = append(layers, lv)
	}
	rows, err := sectionRows(v.r, "instructions", nil)
	if err != nil {
		return d.fail("prompt list", err)
	}
	if *asJSON {
		if err := writeJSON(d.Stdout, promptListDoc{Layers: nonNil(layers), Config: newSectionView("instructions", rows)}); err != nil {
			return d.fail("prompt list", err)
		}
		return exitOK
	}
	st := term.NewStyle(d.Stdout, d.Getenv)
	st.Heading(d.Stdout, "prompt list", "instruction layers", "")
	st.Section(d.Stdout, "Layers")
	if len(layers) == 0 {
		fmt.Fprint(d.Stdout, "  ")
		st.Empty(d.Stdout, "")
	} else {
		table := make([][]string, 0, len(layers))
		for _, l := range layers {
			glyph, size := st.Glyph(term.Err), "—"
			if l.Exists {
				glyph, size = st.Glyph(term.OK), strconv.FormatInt(l.Bytes, 10)
			}
			table = append(table, []string{st.M + sanitize(l.Name) + st.O, sanitize(l.File), glyph, size, usedByText(l.UsedBy)})
		}
		tiersTable(d.Stdout, st, []string{colName, "FILE", "EXISTS", "BYTES", "USED BY"}, table)
	}
	fmt.Fprintln(d.Stdout)
	renderSection(d.Stdout, st, "Config", rows, "instructions")
	return exitOK
}

// usedByText joins the cells as profile/harness (harness alone when no
// profile is declared); "—" when no cell uses the layer.
func usedByText(uses []layerUse) string {
	if len(uses) == 0 {
		return "—"
	}
	parts := make([]string, len(uses))
	for i, u := range uses {
		parts[i] = u.Harness
		if u.Profile != "" {
			parts[i] = u.Profile + "/" + u.Harness
		}
	}
	return sanitize(strings.Join(parts, ", "))
}
