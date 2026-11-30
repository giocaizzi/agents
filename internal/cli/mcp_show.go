package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/giocaizzi/agents/internal/apply"
	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/harness"
	"github.com/giocaizzi/agents/internal/mcpsync"
	"github.com/giocaizzi/agents/internal/term"
)

const (
	mcpScopeGlobal = "global"
)

// mcpServerView is one MCP server as list and show print it. Env and header
// values are never part of it: the maps carry the redacted mark.
type mcpServerView struct {
	Name      string            `json:"name"`
	Scope     string            `json:"scope"`
	Workspace string            `json:"workspace"`
	Transport string            `json:"transport"`
	Command   string            `json:"command"`
	Args      []string          `json:"args"`
	URL       string            `json:"url"`
	Env       map[string]string `json:"env"`
	Headers   map[string]string `json:"headers"`
	Harnesses []string          `json:"harnesses"`
	OAuth     *mcpOAuthView     `json:"oauth,omitempty"` // show only
}

type mcpOAuthView struct {
	ClientID     string `json:"client_id"`
	CallbackPort int    `json:"callback_port,omitempty"`
}

// mcpTargetView is the native file that holds a server and what a dry run
// would do to it.
type mcpTargetView struct {
	Harness string `json:"harness"`
	Path    string `json:"path"`
	Status  string `json:"status"`
}

// mcpEntry is a server with the native files that hold it.
type mcpEntry struct {
	view    mcpServerView
	targets []mcpTargetView
}

type mcpListDoc struct {
	Servers []mcpServerView     `json:"servers"`
	Workdir *workdirView        `json:"workdir,omitempty"`
	Native  *[]nativeServerView `json:"native,omitempty"`
}

type mcpShowServer struct {
	Server  mcpServerView   `json:"server"`
	Targets []mcpTargetView `json:"targets"`
}

// mcpShowDoc is the -json document of mcp show with a name. A name defined in
// several scopes lists the first as server and the rest as also.
type mcpShowDoc struct {
	Server  mcpServerView       `json:"server"`
	Targets []mcpTargetView     `json:"targets"`
	Also    []mcpShowServer     `json:"also,omitempty"`
	Workdir *workdirView        `json:"workdir,omitempty"`
	Native  *[]nativeServerView `json:"native,omitempty"`
}

type mcpConfigDoc struct {
	Config      sectionView       `json:"config"`
	Workdir     *workdirView      `json:"workdir,omitempty"`
	NativeFiles *[]nativeFileView `json:"native_files,omitempty"`
}

// redactedMap maps each key to the redacted mark.
func redactedMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k := range in {
		out[sanitize(k)] = apply.RedactedMark
	}
	return out
}

func mcpTransport(s config.MCPServer) string {
	switch {
	case s.Type != "":
		return s.Type
	case s.URL != "":
		return mcpsync.TransportHTTP
	case s.Command != "":
		return mcpsync.TransportStdio
	}
	return ""
}

// maskAll sanitizes each item of in after masking its secrets.
func maskAll(in []string, secrets apply.SecretSet) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = sanitize(secrets.Mask(s))
	}
	return out
}

func sanitizeAll(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = sanitize(s)
	}
	return out
}

// newMCPView is the view of a server; its args and URL print with the
// secrets of the set masked.
func newMCPView(name, scope, workspace string, s config.MCPServer, withOAuth bool, secrets apply.SecretSet) mcpServerView {
	v := mcpServerView{
		Name: sanitize(name), Scope: sanitize(scope), Workspace: sanitize(workspace),
		Transport: sanitize(mcpTransport(s)), Command: sanitize(s.Command), Args: maskAll(s.Args, secrets),
		URL: sanitize(secrets.Mask(s.URL)), Env: redactedMap(s.Env), Headers: redactedMap(s.Headers),
		Harnesses: []string{},
	}
	if withOAuth && (s.OAuth.ClientID != "" || s.OAuth.CallbackPort != 0) {
		v.OAuth = &mcpOAuthView{CallbackPort: s.OAuth.CallbackPort}
		if s.OAuth.ClientID != "" {
			v.OAuth.ClientID = apply.RedactedMark
		}
	}
	return v
}

// sourceServer converts a .mcp.json entry to the config shape.
func sourceServer(e mcpsync.ServerEntry) config.MCPServer {
	s := config.MCPServer{Type: e.Type, URL: e.URL, Command: e.Command, Args: e.Args, Env: e.Env, Headers: e.Headers}
	if e.OAuth != nil {
		s.OAuth.ClientID, s.OAuth.CallbackPort = e.OAuth.ClientID, e.OAuth.CallbackPort
	}
	if s.OAuth.ClientID == "" {
		s.OAuth.ClientID = e.OAuthClientID
	}
	return s
}

// holdsServer reports whether a managed document has a server named name
// under any of the keys the native MCP files use for their server table.
func holdsServer(managed any, name string) bool {
	var children map[string]any
	switch m := managed.(type) {
	case map[string]any:
		children = m
	case *apply.Object:
		children = m.Values
	default:
		return false
	}
	for key, v := range children {
		switch key {
		case "mcpServers", "mcp_servers", "servers":
			if table, ok := v.(map[string]any); ok {
				if _, found := table[name]; found {
					return true
				}
			}
		}
		if holdsServer(v, name) {
			return true
		}
	}
	return false
}

func under(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// dryRunStatuses plans targets against the live files and returns the status
// of each path; nothing is written.
func dryRunStatuses(statePath string, targets []apply.Target) (map[string]string, error) {
	results, err := apply.Engine{StatePath: statePath, DryRun: true, Partial: true}.Run(targets)
	if err != nil {
		return nil, fmt.Errorf("plan native files: %w", err)
	}
	out := make(map[string]string, len(results))
	for _, res := range results {
		status := string(res.Status)
		if status == "" && res.Err != nil {
			status = "error"
		}
		out[res.Target.Path] = status
	}
	return out, nil
}

// heldBy lists the targets that hold name, with the status of each.
func heldBy(targets []apply.Target, name string, statuses map[string]string) ([]mcpTargetView, []string) {
	var views []mcpTargetView
	var owners []string
	for _, t := range targets {
		if !holdsServer(t.Managed, name) {
			continue
		}
		views = append(views, mcpTargetView{Harness: sanitize(t.Owner), Path: sanitize(t.Path), Status: statuses[t.Path]})
		if !slices.Contains(owners, t.Owner) {
			owners = append(owners, t.Owner)
		}
	}
	return views, sanitizeAll(owners)
}

// scopedTargets are the targets under root, or with an empty root the ones
// under no workspace root.
func scopedTargets(targets []apply.Target, roots map[string]string, root string) []apply.Target {
	var out []apply.Target
	for _, t := range targets {
		if root != "" {
			if under(root, t.Path) {
				out = append(out, t)
			}
			continue
		}
		if !slices.ContainsFunc(slices.Collect(maps.Values(roots)), func(other string) bool { return under(other, t.Path) }) {
			out = append(out, t)
		}
	}
	return out
}

// mcpEntries lists every server of the config, global then per workspace, with
// the native files that hold it and their dry-run status.
func (d Deps) mcpEntries(r *config.Resolved, withOAuth bool) ([]mcpEntry, error) {
	plan, _ := harness.Render(r, d.harnessEnv(r)) // a failed renderer still returns what rendered
	statuses, err := dryRunStatuses(filepath.Join(r.Dirs.State, "apply.json"), plan.Targets)
	if err != nil {
		return nil, err
	}
	roots := map[string]string{}
	for name, w := range r.Config.MCP.Workspaces {
		if p, unset := config.ExpandPath(w.Path, d.home(), d.Getenv); len(unset) == 0 && p != "" {
			roots[name] = p
		}
	}
	scoped := func(root string) []apply.Target { return scopedTargets(plan.Targets, roots, root) }
	known := config.Secrets(&r.Config)
	secrets := apply.NewSecretSet(known)
	entry := func(name, scope, workspace string, s config.MCPServer, targets []apply.Target) mcpEntry {
		v := newMCPView(name, scope, workspace, s, withOAuth, secrets)
		views, owners := heldBy(targets, name, statuses)
		v.Harnesses = owners
		return mcpEntry{view: v, targets: views}
	}

	var out []mcpEntry
	global := scoped("")
	for _, name := range slices.Sorted(maps.Keys(r.Config.MCP.Servers)) {
		out = append(out, entry(name, mcpScopeGlobal, "", r.Config.MCP.Servers[name], global))
	}
	for _, wname := range slices.Sorted(maps.Keys(r.Config.MCP.Workspaces)) {
		w := r.Config.MCP.Workspaces[wname]
		root, ok := roots[wname]
		if !ok {
			continue
		}
		targets := scoped(root)
		for _, name := range slices.Sorted(maps.Keys(w.Servers)) {
			out = append(out, entry(name, wname, root, w.Servers[name], targets))
		}
		src, err := d.sourceEntries(r, wname, root, w, withOAuth, known)
		if err != nil {
			fmt.Fprintf(d.Stderr, "mcp: %s: %v\n", filepath.Join(root, mcpsync.SourceFilename), err)
			continue
		}
		out = append(out, src...)
	}
	return out, nil
}

// sourceEntries lists the servers of the .mcp.json in root that the workspace
// config does not define, with the files `mcp sync <root>` would write for
// them. A missing source gives none.
func (d Deps) sourceEntries(r *config.Resolved, wname, root string, w config.Workspace, withOAuth bool, known []string) ([]mcpEntry, error) {
	data, err := os.ReadFile(filepath.Join(root, mcpsync.SourceFilename)) //nolint:gosec // the workspace path comes from the user's config
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read: %w", err)
	}
	var src mcpsync.Source
	if jerr := json.Unmarshal(data, &src); jerr != nil {
		return nil, fmt.Errorf("parse: %w", jerr)
	}
	selected := harness.Selected(r.Harnesses)
	names := make([]string, len(selected))
	for i, h := range selected {
		names[i] = string(h)
	}
	targets, _ := harness.WorkspaceTargets(root, src.MCPServers, names, true)
	statuses, err := dryRunStatuses(syncManifestPath(r.Dirs.State, root), targets)
	if err != nil {
		return nil, err
	}
	var owners []string
	for _, doc := range mcpsync.Docs(src.MCPServers, names) {
		if !slices.Contains(owners, doc.Harness) {
			owners = append(owners, doc.Harness)
		}
	}
	secrets := slices.Clone(known)
	for name, e := range src.MCPServers {
		s := sourceServer(e)
		secrets = append(secrets, config.SecretValues("mcp.servers."+name, s.Headers, s.Env, s.OAuth.ClientID)...)
	}
	masked := apply.NewSecretSet(secrets)
	var out []mcpEntry
	for _, name := range slices.Sorted(maps.Keys(src.MCPServers)) {
		if _, dup := w.Servers[name]; dup {
			continue
		}
		v := newMCPView(name, wname, root, sourceServer(src.MCPServers[name]), withOAuth, masked)
		views, _ := heldBy(targets, name, statuses)
		v.Harnesses = sanitizeAll(owners)
		out = append(out, mcpEntry{view: v, targets: views})
	}
	return out, nil
}

func (d Deps) runMCPList(_ context.Context, args []string) int {
	fs := d.newFlags("mcp list")
	cf := addConfigFlags(fs)
	asJSON := fs.Bool("json", false, "print the servers as JSON")
	dir := fs.String("dir", "", dirFlagUsage)
	if err := parseInterspersed(fs, args); err != nil {
		return d.parseFailure(fs, err)
	}
	if fs.NArg() > 0 {
		return d.failCode("mcp list", fmt.Errorf("unexpected argument %q", fs.Arg(0)), exitUsage)
	}
	r, err := d.loadConfig(cf)
	if err != nil {
		return d.fail("mcp list", err)
	}
	entries, err := d.mcpEntries(r, false)
	if err != nil {
		return d.fail("mcp list", err)
	}
	doc := mcpListDoc{Servers: []mcpServerView{}}
	for _, e := range entries {
		doc.Servers = append(doc.Servers, e.view)
	}
	nv, err := d.nativeView(r, *dir, nil)
	if err != nil {
		return d.fail("mcp list", err)
	}
	if nv != nil {
		native := nonNil(nativeViews(nativeServerRows(nv.layers, nv.secrets)))
		doc.Workdir, doc.Native = nv.workdir(), &native
	}
	if *asJSON {
		if err := writeJSON(d.Stdout, doc); err != nil {
			return d.fail("mcp list", err)
		}
		return exitOK
	}
	renderMCPList(d.Stdout, term.NewStyle(d.Stdout, d.Getenv), doc)
	return exitOK
}

func dashDim(st term.Style, s string) string {
	if s == "" {
		return st.D + "—" + st.O
	}
	return s
}

func renderMCPList(w io.Writer, st term.Style, doc mcpListDoc) {
	st.Heading(w, "mcp list", "servers", "")
	renderMCPServers(w, st, doc.Servers)
	if doc.Workdir != nil && doc.Native != nil {
		fmt.Fprintln(w)
		renderWorkdirSection(w, st, doc.Workdir, *doc.Native)
	}
}

func renderMCPServers(w io.Writer, st term.Style, servers []mcpServerView) {
	if len(servers) == 0 {
		st.Empty(w, "")
		return
	}
	rows := make([][]string, len(servers))
	for i, s := range servers {
		target := commandOrURL(s.Command, s.Args, s.URL)
		harnesses := dashDim(st, strings.Join(s.Harnesses, ","))
		rows[i] = []string{s.Name, s.Scope, dashDim(st, s.Transport), dashDim(st, target), harnesses, dashDim(st, s.Workspace)}
	}
	st.Table(w, []string{colName, colScope, "TRANSPORT", "COMMAND OR URL", "HARNESSES", "WORKSPACE"}, rows)
}

func (d Deps) runMCPShow(_ context.Context, args []string) int {
	fs := d.newFlags("mcp show")
	cf := addConfigFlags(fs)
	asJSON := fs.Bool("json", false, "print the result as JSON")
	dir := fs.String("dir", "", dirFlagUsage)
	if err := parseInterspersed(fs, args); err != nil {
		return d.parseFailure(fs, err)
	}
	if fs.NArg() > 1 {
		return d.failCode("mcp show", fmt.Errorf("takes at most one server name, got %d", fs.NArg()), exitUsage)
	}
	r, err := d.loadConfig(cf)
	if err != nil {
		return d.fail("mcp show", err)
	}
	nv, err := d.nativeView(r, *dir, nil)
	if err != nil {
		return d.fail("mcp show", err)
	}
	if fs.NArg() == 0 {
		return d.showMCPConfig(r, nv, *asJSON)
	}
	return d.showMCPServer(r, nv, fs.Arg(0), *asJSON)
}

// maskArgsAndURLs masks the secrets of the set in the rows that hold the args
// or the URL of a server.
func maskArgsAndURLs(rows []sectionRow, secrets apply.SecretSet) error {
	for i, row := range rows {
		if !strings.HasSuffix(row.Key, ".args") && !strings.HasSuffix(row.Key, ".url") {
			continue
		}
		var v any
		if err := json.Unmarshal(row.Value, &v); err != nil {
			return fmt.Errorf("format %s: %w", row.Key, err)
		}
		switch x := v.(type) {
		case string:
			v = secrets.Mask(x)
		case []any:
			for j, item := range x {
				if str, ok := item.(string); ok {
					x[j] = secrets.Mask(str)
				}
			}
		}
		val, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("format %s: %w", row.Key, err)
		}
		rows[i].Value = val
	}
	return nil
}

// showMCPConfig prints the resolved mcp section.
func (d Deps) showMCPConfig(r *config.Resolved, nv *nativeView, asJSON bool) int {
	rows, err := sectionRows(r, "mcp", mcpSecret)
	if err == nil {
		err = maskArgsAndURLs(rows, apply.NewSecretSet(config.Secrets(&r.Config)))
	}
	if err != nil {
		return d.fail("mcp show", err)
	}
	if asJSON {
		doc := mcpConfigDoc{Config: newSectionView("mcp", rows)}
		if nv != nil {
			files := nativeFiles(nv.layers)
			doc.Workdir, doc.NativeFiles = nv.workdir(), &files
		}
		if err := writeJSON(d.Stdout, doc); err != nil {
			return d.fail("mcp show", err)
		}
		return exitOK
	}
	st := term.NewStyle(d.Stdout, d.Getenv)
	st.Heading(d.Stdout, "mcp show", "config", "")
	renderSection(d.Stdout, st, "mcp", rows, "mcp")
	if nv != nil {
		fmt.Fprintln(d.Stdout)
		renderNativeFiles(d.Stdout, st, nv.workdir(), nativeFiles(nv.layers))
	}
	return exitOK
}

// showMCPServer prints every server called name, with its native files.
func (d Deps) showMCPServer(r *config.Resolved, nv *nativeView, name string, asJSON bool) int {
	entries, err := d.mcpEntries(r, true)
	if err != nil {
		return d.fail("mcp show", err)
	}
	var found []mcpShowServer
	for _, e := range entries {
		if e.view.Name == sanitize(name) {
			found = append(found, mcpShowServer{Server: e.view, Targets: nonNil(e.targets)})
		}
	}
	var native []nativeRow
	if nv != nil {
		native = onlyNamed(nativeServerRows(nv.layers, nv.secrets), name)
	}
	if len(found) == 0 && len(native) > 0 {
		found = append(found, nativeOnlyServer(firstEffective(native)))
	}
	if len(found) == 0 {
		return d.fail("mcp show", fmt.Errorf("unknown server %q: run agents mcp list to see the configured servers", sanitize(name)))
	}
	if asJSON {
		doc := mcpShowDoc{Server: found[0].Server, Targets: found[0].Targets, Also: found[1:]}
		if nv != nil {
			views := nonNil(nativeViews(native))
			doc.Workdir, doc.Native = nv.workdir(), &views
		}
		if err := writeJSON(d.Stdout, doc); err != nil {
			return d.fail("mcp show", err)
		}
		return exitOK
	}
	st := term.NewStyle(d.Stdout, d.Getenv)
	st.Heading(d.Stdout, "mcp show", sanitize(name), "")
	for i, f := range found {
		if i > 0 {
			fmt.Fprintln(d.Stdout)
		}
		renderMCPServer(d.Stdout, st, f, len(found) > 1)
	}
	if nv != nil {
		fmt.Fprintln(d.Stdout)
		st.Section(d.Stdout, "Native layers")
		renderNativeServers(d.Stdout, st, nativeViews(native))
	}
	return exitOK
}

func renderMCPServer(w io.Writer, st term.Style, f mcpShowServer, multi bool) {
	s := f.Server
	title := "Server"
	if multi {
		title += " — " + s.Scope
	}
	st.Section(w, title)
	pairs := [][2]string{{"scope", s.Scope}}
	add := func(k, v string) {
		if v != "" {
			pairs = append(pairs, [2]string{k, v})
		}
	}
	add("workspace", s.Workspace)
	add("transport", s.Transport)
	add("command", s.Command)
	add("args", strings.Join(s.Args, " "))
	add("url", s.URL)
	add("env", markedKeys(s.Env))
	add("headers", markedKeys(s.Headers))
	if s.OAuth != nil {
		add("oauth client id", s.OAuth.ClientID)
		if s.OAuth.CallbackPort != 0 {
			add("callback port", strconv.Itoa(s.OAuth.CallbackPort))
		}
	}
	indent(w, func(w io.Writer) { st.KV(w, pairs) })
	fmt.Fprintln(w)
	st.Section(w, "Native files")
	if len(f.Targets) == 0 {
		fmt.Fprint(w, "  ")
		st.Empty(w, "")
		return
	}
	rows := make([][]string, len(f.Targets))
	for i, t := range f.Targets {
		rows[i] = []string{t.Harness, t.Path, dashDim(st, t.Status)}
	}
	tiersTable(w, st, []string{colHarness, colPath, colStatus}, rows)
}

// markedKeys is "KEY=«redacted»" for each key of m, sorted, comma separated.
func markedKeys(m map[string]string) string {
	keys := slices.Sorted(maps.Keys(m))
	for i, k := range keys {
		keys[i] = k + "=" + m[k]
	}
	return strings.Join(keys, ", ")
}
