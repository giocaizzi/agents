package cli

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/giocaizzi/agents/internal/apply"
	"github.com/giocaizzi/agents/internal/layers"
	"github.com/giocaizzi/agents/internal/term"
)

const filesOnlyNote = "files only: flags, environment and policy are not shown"

// nativeServerView is one MCP server as one native layer defines it. Env and
// header values are never part of it: the maps carry the redacted mark.
type nativeServerView struct {
	Harness         string            `json:"harness"`
	Name            string            `json:"name"`
	Scope           string            `json:"scope"`
	Path            string            `json:"path"`
	Key             string            `json:"key"`
	Status          string            `json:"status"`
	Owner           string            `json:"owner"`
	ShadowedBy      string            `json:"shadowed_by"`
	ShadowedByScope string            `json:"shadowed_by_scope"`
	ShadowedByKey   string            `json:"shadowed_by_key"`
	IgnoredReason   string            `json:"ignored_reason"`
	Transport       string            `json:"transport"`
	Command         string            `json:"command"`
	Args            []string          `json:"args"`
	URL             string            `json:"url"`
	Env             map[string]string `json:"env"`
	Headers         map[string]string `json:"headers"`
	Note            string            `json:"note"`
}

// nativeRow is a view with the server it was built from.
type nativeRow struct {
	view nativeServerView
	srv  layers.Server
}

// nativeFileView is one native MCP file.
type nativeFileView struct {
	Harness string `json:"harness"`
	Scope   string `json:"scope"`
	Path    string `json:"path"`
	Key     string `json:"key"`
	Status  string `json:"status"`
	Servers int    `json:"servers"`
	Note    string `json:"note"`
	Error   string `json:"error"`
}

// layerKey is the key prefix of a layer inside its file, "" for a whole file.
func layerKey(l layers.Layer) string { return sanitize(strings.Join(l.Under, ".")) }

// pathCell is the PATH cell of a layer: the path, then its key when the layer
// is part of a file.
func pathCell(path, key string) string {
	if key == "" {
		return path
	}
	return path + " [" + key + "]"
}

func ownerOf(managed bool) string {
	if managed {
		return ownerAgents
	}
	return ownerUser
}

func newNativeRow(l layers.Layer, s layers.Server, winner *layers.Layer, secrets apply.SecretSet) nativeRow {
	v := nativeServerView{
		Harness: sanitize(l.Harness), Name: sanitize(s.Name), Scope: scopeWord(l.Scope), Path: sanitize(l.Path), Key: layerKey(l),
		Status: nativeEffective, Owner: ownerOf(s.Managed), Transport: sanitize(nativeType(s.Transport, secrets)),
		Command: sanitize(nativeCommand(s.Command, secrets)), Args: sanitizeAll(nativeArgs(s.Args, secrets)), URL: sanitize(nativeURL(s.URL, secrets)),
		Env: redactedMap(s.Env), Headers: redactedMap(s.Headers), Note: sanitize(l.Note),
	}
	if l.IgnoredServers != "" {
		v.Status, v.IgnoredReason = nativeIgnored, sanitize(l.IgnoredServers)
	} else if winner != nil {
		v.Status = nativeShadowed
		v.ShadowedBy, v.ShadowedByScope, v.ShadowedByKey = sanitize(winner.Path), scopeWord(winner.Scope), layerKey(*winner)
	}
	return nativeRow{view: v, srv: s}
}

func findServer(l layers.Layer, name string) (layers.Server, bool) {
	i := slices.IndexFunc(l.Servers, func(s layers.Server) bool { return s.Name == name })
	if i < 0 {
		return layers.Server{}, false
	}
	return l.Servers[i], true
}

// nativeServerRows lists, per harness and server, the effective definition
// then the ones it shadows. When every layer that defines a name is ignored
// there is no effective row: each is listed as ignored.
func nativeServerRows(ls []layers.Layer, secrets apply.SecretSet) []nativeRow {
	return nativeServerRowsOf(ls, layers.EffectiveServers(ls), secrets)
}

func nativeServerRowsOf(ls []layers.Layer, origins []layers.Origin, secrets apply.SecretSet) []nativeRow {
	var out []nativeRow
	for _, o := range origins {
		var win *layers.Layer
		if o.Layer >= 0 && o.Layer < len(ls) {
			win = &ls[o.Layer]
			if s, ok := findServer(*win, o.Name); ok {
				out = append(out, newNativeRow(*win, s, nil, secrets))
			}
		}
		for _, i := range o.Also {
			if i < 0 || i >= len(ls) {
				continue
			}
			if s, ok := findServer(ls[i], o.Name); ok {
				out = append(out, newNativeRow(ls[i], s, win, secrets))
			}
		}
	}
	return out
}

// firstEffective is the first effective row, else the first row.
func firstEffective(rows []nativeRow) nativeRow {
	if i := slices.IndexFunc(rows, func(r nativeRow) bool { return r.view.Status == nativeEffective }); i >= 0 {
		return rows[i]
	}
	return rows[0]
}

// onlyNamed keeps the rows of the server called name.
func onlyNamed(rows []nativeRow, name string) []nativeRow {
	return slices.DeleteFunc(slices.Clone(rows), func(r nativeRow) bool { return r.view.Name != sanitize(name) })
}

func nativeViews(rows []nativeRow) []nativeServerView {
	out := make([]nativeServerView, len(rows))
	for i, r := range rows {
		out[i] = r.view
	}
	return out
}

func commandOrURL(command string, args []string, url string) string {
	if command != "" {
		return strings.Join(append([]string{command}, args...), " ")
	}
	return url
}

// renderNativeServers prints the table of native server rows, then the notes
// of the layers that contribute rows and the files-only line.
func renderNativeServers(w io.Writer, st term.Style, rows []nativeServerView) {
	if len(rows) == 0 {
		fmt.Fprint(w, "  ")
		st.Empty(w, "")
		return
	}
	table := make([][]string, len(rows))
	for i, v := range rows {
		status := v.Status
		if v.Status != nativeEffective {
			status = st.D + v.Status + st.O
		}
		table[i] = []string{
			v.Harness, v.Name, v.Scope, status, v.Owner,
			dashDim(st, commandOrURL(v.Command, v.Args, v.URL)), pathCell(v.Path, v.Key),
		}
	}
	tiersTable(w, st, []string{colHarness, colName, colScope, colStatus, "OWNER", "COMMAND OR URL", colPath}, table)
	var notes, ignored []string
	for _, v := range rows {
		if line := pathCell(v.Path, v.Key) + ": " + v.Note; v.Note != "" && !slices.Contains(notes, line) {
			notes = append(notes, line)
		}
		if line := pathCell(v.Path, v.Key) + ": " + v.IgnoredReason; v.IgnoredReason != "" && !slices.Contains(ignored, line) {
			ignored = append(ignored, line)
		}
	}
	indent(w, func(w io.Writer) {
		for _, n := range notes {
			fmt.Fprintf(w, "  %snote: %s%s\n", st.D, n, st.O)
		}
		for _, n := range ignored {
			fmt.Fprintf(w, "  %signored: %s%s\n", st.D, n, st.O)
		}
		fmt.Fprintf(w, "  %s%s%s\n", st.D, filesOnlyNote, st.O)
	})
}

// renderWorkdirKV prints the dir and root lines of the working directory, then
// a blank line.
func renderWorkdirKV(w io.Writer, st term.Style, wd *workdirView) {
	indent(w, func(w io.Writer) { st.KV(w, [][2]string{{"dir", wd.Dir}, {"root", wd.Root}}) })
	fmt.Fprintln(w)
}

// renderWorkdirSection prints the "Working directory" section of mcp list.
func renderWorkdirSection(w io.Writer, st term.Style, wd *workdirView, rows []nativeServerView) {
	st.Section(w, "Working directory")
	renderWorkdirKV(w, st, wd)
	renderNativeServers(w, st, rows)
}

// isMCPLayer reports whether l is a file of an MCP server table: it matches a
// spec of its harness and scope that declares one.
func isMCPLayer(l layers.Layer) bool {
	path := "/" + strings.TrimLeft(strings.ReplaceAll(l.Path, `\`, "/"), "/")
	return slices.ContainsFunc(layers.Specs(), func(sp layers.Spec) bool {
		return len(sp.Servers) > 0 && sp.Harness == l.Harness && sp.Scope == l.Scope && strings.HasSuffix(path, "/"+sp.Path)
	})
}

func nativeFiles(ls []layers.Layer) []nativeFileView {
	out := []nativeFileView{}
	for _, l := range ls {
		if !isMCPLayer(l) {
			continue
		}
		out = append(out, nativeFileView{
			Harness: sanitize(l.Harness), Scope: scopeWord(l.Scope), Path: sanitize(l.Path), Key: layerKey(l), Status: sanitize(string(l.Status)),
			Servers: len(l.Servers), Note: sanitize(l.Note), Error: sanitize(l.Err),
		})
	}
	return out
}

// renderLayerNotes prints a dim "note:" line per distinct note and an
// "error:" line per layer error.
func renderLayerNotes(w io.Writer, st term.Style, paths, notes, errs []string) {
	indent(w, func(w io.Writer) {
		var seen []string
		for i, p := range paths {
			if notes[i] != "" && !slices.Contains(seen, p+notes[i]) {
				seen = append(seen, p+notes[i])
				fmt.Fprintf(w, "  %snote: %s: %s%s\n", st.D, p, notes[i], st.O)
			}
			if errs[i] != "" {
				fmt.Fprintf(w, "  %serror: %s: %s%s\n", st.D, p, errs[i], st.O)
			}
		}
	})
}

// renderNativeFiles prints the "Native MCP files" section of mcp show.
func renderNativeFiles(w io.Writer, st term.Style, wd *workdirView, files []nativeFileView) {
	st.Section(w, "Native MCP files")
	if wd != nil {
		renderWorkdirKV(w, st, wd)
	}
	if len(files) == 0 {
		fmt.Fprint(w, "  ")
		st.Empty(w, "")
		return
	}
	table := make([][]string, len(files))
	var paths, notes, errs []string
	for i, f := range files {
		servers := st.D + "—" + st.O
		if f.Status == string(layers.StatusFound) {
			servers = strconv.Itoa(f.Servers)
		}
		cell := pathCell(f.Path, f.Key)
		table[i] = []string{f.Harness, f.Scope, f.Status, servers, cell}
		paths, notes, errs = append(paths, cell), append(notes, f.Note), append(errs, f.Error)
	}
	tiersTable(w, st, []string{colHarness, colScope, colStatus, "SERVERS", colPath}, table)
	renderLayerNotes(w, st, paths, notes, errs)
}

// nativeOnlyServer is the Server block of a name that only native files
// define: its effective definition for the first harness.
func nativeOnlyServer(row nativeRow) mcpShowServer {
	v := row.view
	s := mcpServerView{
		Name: v.Name, Scope: "native " + v.Harness + " " + v.Scope, Workspace: v.Path, Transport: v.Transport,
		Command: v.Command, Args: v.Args, URL: v.URL, Env: v.Env, Headers: v.Headers, Harnesses: []string{v.Harness},
	}
	if v.Status == nativeIgnored {
		s.Scope += " (ignored)"
	}
	if row.srv.ClientID != "" {
		s.OAuth = &mcpOAuthView{ClientID: apply.RedactedMark}
	}
	return mcpShowServer{Server: s, Targets: []mcpTargetView{}}
}
