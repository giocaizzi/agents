package cli

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/giocaizzi/agents/internal/apply"
	"github.com/giocaizzi/agents/internal/catalog"
	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/term"
)

// harnessTargetDoc is one native file a harness receives, without its content.
type harnessTargetDoc struct {
	Path        string `json:"path"`
	Format      string `json:"format"`
	ManagedKeys int    `json:"managed_keys"`
}

// harnessShowDoc is the -json document of harness show <name>, and one entry
// of the list of harness show.
type harnessShowDoc struct {
	Harness      config.Harness      `json:"harness"`
	ProviderKind string              `json:"provider_kind"`
	Providers    []string            `json:"providers"`
	Config       sectionView         `json:"config"`
	CLI          harnessStatusRow    `json:"cli"`
	Targets      []harnessTargetDoc  `json:"targets"`
	OMPRoles     []ompRole           `json:"omp_roles"`
	Workdir      *workdirView        `json:"workdir,omitempty"`
	Layers       *[]harnessLayerView `json:"layers,omitempty"`
	Settings     *[]settingView      `json:"settings,omitempty"`
}

// harnessConfigRows are the rows of harness.<name> and the install keys that
// concern name: install.method.<name> and the install keys not per harness.
func harnessConfigRows(r *config.Resolved, name config.Harness) ([]sectionRow, error) {
	rows, err := sectionRows(r, "harness."+string(name), nil)
	if err != nil {
		return nil, err
	}
	install, err := sectionRows(r, "install", nil)
	if err != nil {
		return nil, err
	}
	own := "install.method." + string(name)
	for _, row := range install {
		if !strings.HasPrefix(row.Key, "install.method.") || row.Key == own {
			rows = append(rows, row)
		}
	}
	slices.SortFunc(rows, func(a, b sectionRow) int { return strings.Compare(a.Key, b.Key) })
	return rows, nil
}

func (d Deps) runHarnessShow(ctx context.Context, args []string) int {
	const cmd = commandHarness + " " + commandShow
	fs := d.newFlags(cmd)
	cf := addConfigFlags(fs)
	asJSON := fs.Bool("json", false, "print JSON")
	dir := fs.String("dir", "", dirFlagUsage)
	if err := parseInterspersed(fs, args); err != nil {
		return d.parseFailure(fs, err)
	}
	if fs.NArg() > 1 {
		return d.failCode(cmd, fmt.Errorf("unexpected argument %q", fs.Arg(1)), exitUsage)
	}
	name := config.Harness(fs.Arg(0))
	if fs.NArg() == 1 && !name.Valid() {
		return d.failCode(cmd, fmt.Errorf("unknown harness %q", fs.Arg(0)), exitUsage)
	}
	r, err := d.loadConfig(cf)
	if err != nil {
		return d.fail(cmd, err)
	}
	rows, err := d.harnessRows(ctx, r)
	if err != nil {
		return d.fail(cmd, err)
	}
	plan, err := d.renderPlan(r)
	for _, w := range plan.Warnings {
		fmt.Fprintf(d.Stderr, "warning: %s\n", w)
	}
	if err != nil {
		return d.fail(cmd, err)
	}
	hs := names(name, fs.NArg(), r)
	docs, err := harnessShowDocs(r, d.catalogOrEmpty(r), rows, plan.Targets, hs)
	if err != nil {
		return d.fail(cmd, err)
	}
	nv, err := d.nativeView(r, *dir, hs)
	if err != nil {
		return d.fail(cmd, err)
	}
	attachLayers(docs, nv, fs.NArg() == 1)
	switch {
	case fs.NArg() == 1 && *asJSON:
		err = writeJSON(d.Stdout, docs[0])
	case fs.NArg() == 1:
		d.renderHarnessShow(docs[0])
	case *asJSON:
		doc := struct {
			Harnesses []harnessShowDoc `json:"harnesses"`
			Workdir   *workdirView     `json:"workdir,omitempty"`
		}{Harnesses: nonNil(docs)}
		if nv != nil {
			doc.Workdir = nv.workdir()
		}
		err = writeJSON(d.Stdout, doc)
	default:
		err = d.renderHarnessSections(r, nv)
	}
	if err != nil {
		return d.fail(cmd, err)
	}
	return exitOK
}

// names is the harness list of a show: the named one, else the selected ones.
func names(name config.Harness, nargs int, r *config.Resolved) []config.Harness {
	if nargs == 1 {
		return []config.Harness{name}
	}
	return r.Harnesses
}

// harnessShowDocs builds the document of each harness in hs.
func harnessShowDocs(r *config.Resolved, cat catalog.Catalog, rows []harnessStatusRow, targets []apply.Target, hs []config.Harness) ([]harnessShowDoc, error) {
	out := make([]harnessShowDoc, 0, len(hs))
	for _, h := range hs {
		cfg, err := harnessConfigRows(r, h)
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(rows, func(row harnessStatusRow) bool { return row.Name == h })
		kind := harnessProviderKind(cat, &r.Config, h)
		doc := harnessShowDoc{
			Harness: h, ProviderKind: kind.Kind, Providers: kind.Providers,
			Config: newSectionView("harness."+string(h), cfg), CLI: rows[i],
			Targets: harnessTargets(targets, h), OMPRoles: []ompRole{},
		}
		if h == config.OMP {
			doc.OMPRoles = ompRoleRows(r)
		}
		out = append(out, doc)
	}
	return out, nil
}

// renderHarnessSections prints the harness and install config sections of
// every selected harness.
func (d Deps) renderHarnessSections(r *config.Resolved, nv *nativeView) error {
	harnessRows, err := sectionRows(r, "harness", nil)
	if err != nil {
		return err
	}
	installRows, err := sectionRows(r, "install", nil)
	if err != nil {
		return err
	}
	st := term.NewStyle(d.Stdout, d.Getenv)
	selected := make([]string, len(r.Harnesses))
	for i, h := range r.Harnesses {
		selected[i] = string(h)
	}
	st.Heading(d.Stdout, commandHarness+" "+commandShow, "", sanitize(strings.Join(selected, ", ")))
	renderSection(d.Stdout, st, "Harness", harnessRows, "harness")
	fmt.Fprintln(d.Stdout)
	renderSection(d.Stdout, st, "Install", installRows, "install")
	if nv != nil {
		fmt.Fprintln(d.Stdout)
		renderAllHarnessLayers(d.Stdout, st, nv.workdir(), nv.layers)
	}
	return nil
}

// attachLayers adds the native layers to each document; a single named
// harness also gets its settings and the working directory.
func attachLayers(docs []harnessShowDoc, nv *nativeView, named bool) {
	if nv == nil {
		return
	}
	for i := range docs {
		views := harnessLayerViews(nv.layers, string(docs[i].Harness))
		docs[i].Layers = &views
		if named {
			settings := settingViews(nv.layers, string(docs[i].Harness))
			docs[i].Workdir, docs[i].Settings = nv.workdir(), &settings
		}
	}
}

// harnessTargets lists the native files of harness h in targets, without content.
func harnessTargets(targets []apply.Target, h config.Harness) []harnessTargetDoc {
	out := []harnessTargetDoc{}
	for _, t := range targets {
		if t.Owner == string(h) {
			out = append(out, harnessTargetDoc{Path: t.Path, Format: formatName(t.Format), ManagedKeys: len(managedKeys(t))})
		}
	}
	return out
}

// renderHarnessShow prints the Config, CLI and Native files sections of one harness.
func (d Deps) renderHarnessShow(doc harnessShowDoc) {
	st := term.NewStyle(d.Stdout, d.Getenv)
	w := d.Stdout
	st.Heading(w, commandHarness+" "+commandShow, string(doc.Harness), "")
	renderSection(w, st, "Config", doc.Config.Keys, "")
	fmt.Fprintln(w)
	st.Section(w, "CLI")
	dash := func(v string) string {
		if v = sanitize(v); v == "" {
			return "—"
		}
		return v
	}
	indent(w, func(w io.Writer) {
		st.KV(w, [][2]string{
			{"provider", doc.CLI.Provider},
			{"selected", doc.CLI.Selected},
			{kvSource, dash(doc.CLI.Source)},
			{"version", dash(doc.CLI.Version)},
			{"method", dash(doc.CLI.Method)},
			{"recorded method", dash(doc.CLI.RecordedMethod)},
			{"path", dash(doc.CLI.Path)},
		})
	})
	fmt.Fprintln(w)
	st.Section(w, "Native files")
	if len(doc.Targets) == 0 {
		fmt.Fprint(w, "  ")
		st.Empty(w, "")
	} else {
		table := make([][]string, 0, len(doc.Targets))
		for _, t := range doc.Targets {
			table = append(table, []string{sanitize(t.Path), t.Format, strconv.Itoa(t.ManagedKeys)})
		}
		tiersTable(w, st, []string{colPath, "FORMAT", "MANAGED_KEYS"}, table)
	}
	if len(doc.OMPRoles) > 0 {
		fmt.Fprintln(w)
		renderOMPRoles(w, st, doc.OMPRoles)
	}
	if doc.Layers != nil && doc.Settings != nil {
		fmt.Fprintln(w)
		renderHarnessLayers(w, st, doc.Workdir, *doc.Layers)
		fmt.Fprintln(w)
		renderHarnessSettings(w, st, *doc.Settings)
	}
}

// renderOMPRoles prints the OMP roles section of harness show omp.
func renderOMPRoles(w io.Writer, st term.Style, roles []ompRole) {
	st.Section(w, "OMP roles")
	rows := make([][]string, len(roles))
	for i, o := range roles {
		value := st.D + "unset" + st.O
		if o.Value != "" {
			value = sanitize(o.Value)
		}
		note := o.Note
		if note != "" {
			note = st.D + note + st.O
		}
		rows[i] = []string{st.M + o.Role + st.O, value, o.Origin, o.FallsBackTo, note}
	}
	tiersTable(w, st, []string{"ROLE", "VALUE", "ORIGIN", "FALLS BACK TO", "NOTE"}, rows)
}
