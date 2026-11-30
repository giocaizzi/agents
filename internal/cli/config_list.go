package cli

import (
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/term"
)

const (
	extYAML      = ".yaml"
	extYML       = ".yml"
	layerProfile = "profile"
)

// configListDoc is the -json document of config list.
type configListDoc struct {
	Layers   []configLayer   `json:"layers"`
	Profiles []configProfile `json:"profiles"`
}

type configLayer struct {
	Layer  string `json:"layer"`
	Kind   string `json:"kind"`
	Path   string `json:"path"`
	Format string `json:"format"`
	Keys   int    `json:"keys"`
}

type configProfile struct {
	Name     string `json:"name"`
	Selected bool   `json:"selected"`
}

// configLayers lists the layers that set keys in precedence order, lowest
// first: the config files read, then the OS overlay, the profile, the
// environment and the flags. Labels are the origin strings the loader
// records; the built-in default and auto-detect are not configured layers.
func configLayers(r *config.Resolved) []configLayer {
	counts := map[string]int{}
	for _, label := range r.Origin {
		counts[label]++
	}
	var out []configLayer
	for _, path := range r.Files {
		format := configFormatTOML
		if ext := strings.ToLower(filepath.Ext(path)); ext == extYAML || ext == extYML {
			format = configFormatYAML
		}
		out = append(out, configLayer{Layer: sanitize(path), Kind: "file", Path: sanitize(path), Format: format, Keys: counts[path]})
	}
	for _, kind := range []string{"os", layerProfile, "env", "flag"} {
		for _, label := range slices.Sorted(maps.Keys(counts)) {
			if strings.HasPrefix(label, kind+" ") && !slices.Contains(r.Files, label) {
				out = append(out, configLayer{Layer: sanitize(label), Kind: kind, Keys: counts[label]})
			}
		}
	}
	return out
}

func (d Deps) runConfigList(args []string) int {
	fs := d.newFlags(commandConfig + " " + commandList)
	cf := addConfigFlags(fs)
	asJSON := fs.Bool("json", false, "print JSON")
	if err := parseInterspersed(fs, args); err != nil {
		return d.parseFailure(fs, err)
	}
	if fs.NArg() > 0 {
		return d.failCode(fs.Name(), fmt.Errorf("unexpected argument %q", fs.Arg(0)), exitUsage)
	}
	r, err := d.loadConfig(cf)
	if err != nil {
		return d.fail(fs.Name(), err)
	}
	doc := configListDoc{Layers: nonNil(configLayers(r)), Profiles: []configProfile{}}
	for _, name := range slices.Sorted(maps.Keys(r.Config.Profiles)) {
		doc.Profiles = append(doc.Profiles, configProfile{Name: sanitize(name), Selected: name == r.Profile})
	}
	if *asJSON {
		if err := writeJSON(d.Stdout, doc); err != nil {
			return d.fail(commandConfig+" "+commandList, err)
		}
		return exitOK
	}
	renderConfigList(d.Stdout, term.NewStyle(d.Stdout, d.Getenv), doc, len(r.Files) > 0)
	return exitOK
}

func renderConfigList(w io.Writer, st term.Style, doc configListDoc, hasFile bool) {
	st.Heading(w, "config list", "layers", "")
	if !hasFile {
		fmt.Fprintf(w, "\n  %sno config file; run `agents config init`%s\n", st.D, st.O)
		return
	}
	st.Section(w, "Layers")
	rows := make([][]string, len(doc.Layers))
	for i, l := range doc.Layers {
		rows[i] = []string{l.Layer, l.Kind, strconv.Itoa(l.Keys)}
	}
	tiersTable(w, st, []string{"LAYER", "KIND", "KEYS"}, rows)
	fmt.Fprintln(w)
	st.Section(w, "Profiles")
	if len(doc.Profiles) == 0 {
		fmt.Fprint(w, "  ")
		st.Empty(w, "")
		return
	}
	prows := make([][]string, len(doc.Profiles))
	for i, p := range doc.Profiles {
		mark := st.Glyph(term.Skip)
		if p.Selected {
			mark = st.Glyph(term.OK)
		}
		prows[i] = []string{p.Name, mark}
	}
	tiersTable(w, st, []string{"PROFILE", "SELECTED"}, prows)
}
