package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/giocaizzi/agents/internal/term"
)

const (
	commandRender   = "render"
	commandApply    = "apply"
	commandCheck    = "check"
	commandConfig   = "config"
	commandInit     = "init"
	commandSchema   = "schema"
	commandFeatures = "features"
	commandShow     = "show"
	commandPrompt   = "prompt"
	commandMCP      = "mcp"
	commandModels   = "models"
	commandPlugins  = "plugins"
	commandVersion  = "version"
	commandSync     = "sync"
	commandAdd      = "add"
	commandList     = "list"
	commandTiers    = "tiers"
	commandHarness  = "harness"
	commandStatus   = "status"
	commandInstall  = "install"
	commandRemove   = "remove"
	commandPrune    = "prune"
	configHelpEnv   = "AGENTS_CONFIG: config file; AGENTS_PROFILE: profile; AGENTS_HARNESSES: harnesses; XDG_CONFIG_HOME (Windows APPDATA): config directory."
	pluginHelpEnv   = configHelpEnv + " XDG_DATA_HOME (Windows LOCALAPPDATA): registry checkouts."
)

// helpNode contains prose only. Options are rendered from the executing parser.
type helpNode struct {
	name, summary, arguments, defaults, env, example string
	children                                         []helpNode
}

func helpTree() helpNode {
	return helpNode{name: "", summary: "Configure every AI coding harness from one config file", children: []helpNode{
		{name: commandCheck, summary: "Validate the configuration and the native files", defaults: "Validates the resolved config; -file - reads it from stdin; -live also reports native files that differ from what apply would write; -json prints {\"findings\": [...]}. Exits 1 on findings.", env: configHelpEnv, example: "agents check -live"},
		{name: commandRender, summary: "Print the native files apply would write", defaults: "Prints each target path and the keys agents manages in it, without writing; -full prints the managed content (secrets redacted); -harness limits the output to one harness; -json prints {\"schema_version\", \"targets\"}. On a terminal each target gets a header block; piped, the plain header lines and the raw body are unchanged.", env: configHelpEnv, example: "agents render -harness claude -json"},
		{name: commandApply, summary: "Install selected harness CLIs and write their native files", defaults: "Installs missing explicitly selected CLIs, merges only managed keys into native files, then removes retired agents-installed CLIs when -prune or install.prune is set. -n previews commands and diffs without changes; -json prints {\"schema_version\", \"dry_run\", \"targets\", \"install\", \"summary\"}. Symlinked file targets are refused; prune requires an explicit selection not narrowed by -harnesses or AGENTS_HARNESSES.", env: configHelpEnv, example: "agents apply -n -prune"},
		{name: commandHarness, summary: "Inspect, install, or remove harness CLIs", defaults: "Without a subcommand, shows harness status (harness list is an alias of it; harness show shows the configuration and one harness).", children: []helpNode{
			{name: commandStatus, summary: "Show harness CLI status (default)", defaults: "Prints one row per harness: provider kind, selection, source, path, version and method; a RECORDED_METHOD column appears only when a recorded method differs. -json prints {\"harnesses\": [...]} with name, provider, selected, installable, source, path, version, method and recorded_method. Status is advisory.", env: configHelpEnv, example: "agents harness status -json"},
			{name: commandList, summary: "List harness CLIs (alias of status)", defaults: "Same as status: same flags and the same -json document.", env: configHelpEnv, example: "agents harness list -json"},
			{name: commandShow, summary: "Show the harness configuration, one harness's CLI and native files", arguments: "[harness]  Harness to show (default: the harness and install config sections).", defaults: "With a name, prints its resolved config with origin, its CLI status and the native files render would produce (path, format, managed key count; no content). Without one, prints the harness and install config sections. For omp it adds the OMP roles (the value set by harness.omp.model_roles or the default tier and its origin, or unset and what OMP falls back to). -json prints {\"harness\", \"config\", \"cli\", \"targets\", \"provider_kind\", \"providers\", \"omp_roles\"}, or {\"harnesses\": [...]} without a name. Also lists the native files of the harness (layers) and, with a name, the settings keys they set, seen from the working directory or -dir; -json adds \"workdir\", \"layers\" and \"settings\".", env: configHelpEnv, example: "agents harness show claude"},
			{name: commandInstall, summary: "Install named harness CLIs", arguments: "<harness>...  Installable harness names (not vscode).", defaults: "Installs regardless of selection, records ownership, and leaves present CLIs untouched. -method overrides configuration; -n previews commands.", env: configHelpEnv, example: "agents harness install codex"},
			{name: commandRemove, summary: "Remove only CLIs agents installed", arguments: "<harness>...  Installable harness names (not vscode).", defaults: "Removes only recorded installations; refuses user-installed CLIs and preserves harness configuration. -n previews removals.", env: configHelpEnv, example: "agents harness remove -n codex"},
		}},
		{name: commandConfig, summary: "Inspect the configuration, starter file, schema, or feature matrix", defaults: "Without a subcommand, prints the resolved configuration (config show); config list lists the layers and profiles.", children: []helpNode{
			{name: commandShow, summary: "Print the resolved configuration (default)", defaults: "Prints TOML; -json prints JSON; -origin names the layer that set each key.", env: configHelpEnv, example: "agents config show -origin"},
			{name: commandList, summary: "List the configuration layers and profiles", defaults: "Prints the config files read, then the OS overlay, profile, environment and flag layers that set keys, each with its key count, and the declared profiles; -json prints {\"layers\": [...], \"profiles\": [...]}. Without a config file it points to config init.", env: configHelpEnv, example: "agents config list -json"},
			{name: commandInit, summary: "Write a starter TOML or YAML configuration", defaults: "Writes the user config.toml with mode 0600 unless it exists; -format yaml writes config.yaml, and a -file or AGENTS_CONFIG path ending .yaml or .yml implies YAML. Refuses conflicting default config files; -force only overwrites the same file, and -print writes to stdout instead.", env: configHelpEnv, example: "agents config init -print"},
			{name: commandEdit, summary: "Open the config file in your editor, then validate it", defaults: "Opens the active config file (-file, $AGENTS_CONFIG, else the default file) in $VISUAL, else $EDITOR, then runs the checks of agents check on it. agents never rewrites the file. Fails when no file exists: run agents config init.", env: configHelpEnv + " VISUAL, EDITOR: the editor, in that order.", example: "agents config edit"},
			{name: commandSchema, summary: "Print the JSON Schema of the configuration", defaults: "Writes the schema generated from the running binary to stdout.", example: "agents config schema"},
			{name: commandFeatures, summary: "Show which config keys each harness supports", defaults: "Prints one row per key and one column per harness: written, no native setting, or planned. -harnesses limits the columns; -json prints the table with the evidence behind each cell. Reads no configuration.", example: "agents config features -harnesses claude,codex"},
		}},
		{name: commandPrompt, summary: "Edit, show, list and check instruction layers", defaults: "Bare prompt prints this help; prompt show prints one cell and prompt list lists the layers.", children: []helpNode{
			{name: "edit", summary: "Edit one instruction layer", arguments: "<name>  Layer name.", defaults: "Runs instructions.edit_command ({name} and {file} are replaced), else $VISUAL, else $EDITOR.", env: configHelpEnv + " VISUAL, EDITOR: the editor, in that order.", example: "agents prompt edit core"},
			{name: commandShow, summary: "Print the composed instructions of one cell", defaults: "Uses the selected profile and the first selected harness unless -profile and -harness are set.", env: configHelpEnv, example: "agents prompt show -profile work -harness codex"},
			{name: commandList, summary: "List the instruction layers", defaults: "Prints one row per declared layer with its file, whether it exists, its size and the cells that use it, then the instructions config with its origin. prompt show prints one cell; prompt list lists the layers. -json prints the layers and the config section.", env: configHelpEnv, example: "agents prompt list"},
			{name: "matrix", summary: "List the layers of every profile and harness", defaults: "Prints one row per profile and harness; -json prints the same rows.", env: configHelpEnv, example: "agents prompt matrix -json"},
			{name: commandCheck, summary: "Render every cell and report problems", defaults: "A missing layer file of another profile is reported as skipped; -all makes it an error; -json prints the findings.", env: configHelpEnv, example: "agents prompt check -all -json"},
		}},
		{name: commandMCP, summary: "List, show, add and sync MCP servers of the config and of workspaces", defaults: "A subcommand is required (bare mcp prints this help and exits 2); mcp list lists the servers and mcp show shows one server or the mcp config section.", children: []helpNode{
			{name: commandSync, summary: "Write the MCP files of workspaces", arguments: "[path]  Directory with a .mcp.json source (default: the configured workspaces).", defaults: "Without path, writes the MCP files of every configured workspace; with path, writes that directory's native MCP files from its .mcp.json. -n prints the diff and writes nothing; -json prints the same result document as apply -json (env and header values redacted).", env: configHelpEnv + " MCP_CONNECTOR_ACCOUNT: fallback for -account.", example: "agents mcp sync -n -json"},
			{name: commandAdd, summary: "Add or update a workspace MCP server and sync", arguments: "<name> <commandOrUrl> [args...]  Server name, executable or URL, and forwarded server arguments.", defaults: "Transport is inferred from the command or URL. Options must precede name; following arguments are forwarded unchanged.", env: "MCP_CONNECTOR_ACCOUNT: fallback for -account when synchronizing.", example: "agents mcp add -e MODE=local example npx -y example-server"},
			{name: commandList, summary: "List MCP servers of the config and its workspaces", defaults: "Prints name, scope (global or the workspace name), transport, command or URL, the harnesses that hold the server and the workspace path. Env and header values are never printed; -json prints {\"servers\": [...]} with the redacted mark in place of values. Also lists the MCP servers of the native files seen from the working directory (or -dir), effective definition first, then the ones it shadows; -json adds \"workdir\" and \"native\".", env: configHelpEnv, example: "agents mcp list -json"},
			{name: commandShow, summary: "Show the MCP config section or one server", arguments: "[name]  Server name (default: the resolved mcp section with the layer of each key).", defaults: "With a name, prints the server (env, headers and OAuth client id redacted) and the native file of each harness with its dry-run status (create, update, unchanged, refused); a name defined in several scopes shows each. Exits 1 for an unknown name. Also lists the native MCP files (without a name) or the native layers that define the name, seen from the working directory or -dir; a name only those files define is shown from them. -json prints {\"server\", \"targets\"} or {\"config\"}, plus \"workdir\" and \"native\" or \"native_files\".", env: configHelpEnv, example: "agents mcp show example"},
		}},
		{name: commandModels, summary: "Show model tiers (default), the models config, or sync data", defaults: "Without a subcommand, displays the model tier list from the model catalog cache (models list is an alias of it); models show shows the models config, session models and OMP roles.", env: configHelpEnv + " XDG_CACHE_HOME (Windows LOCALAPPDATA): model catalog cache.", example: "agents models", children: []helpNode{
			{name: commandShow, summary: "Show the models config, session models and OMP roles", defaults: "Prints the resolved models config with the layer that set each key, the session model and effort per selected harness (typed key, default tier or harness default) and, with omp selected, its model roles; -json prints one document.", env: configHelpEnv, example: "agents models show -json"},
			{name: commandList, summary: "Display model tiers (alias of bare models)", defaults: "Same as agents models: displays the model tier list from the model catalog cache.", env: configHelpEnv + " XDG_CACHE_HOME (Windows LOCALAPPDATA): model catalog cache.", example: "agents models list -json"},
			{name: commandTiers, summary: "Show which model each tier and agent gets per harness", defaults: "Prints the tier x harness model matrix, then each assigned agent's tier and effective model per harness (plugin default, session model or unsupported where agents writes nothing); -json prints the same data.", env: configHelpEnv, example: "agents models tiers -json"},
			{name: commandSync, summary: "Refresh model data and recompute tiers", defaults: "Fetches live model and benchmark data and writes the model catalog cache; -json prints the result as one document.", env: configHelpEnv + " XDG_CACHE_HOME (Windows LOCALAPPDATA): model catalog cache.", example: "agents models sync -json"},
		}},
		{name: commandPlugins, summary: "Inspect, update, or prune plugins", defaults: "Without a subcommand, lists plugins (plugins list); plugins show shows the plugins config and registry, or one plugin.", children: []helpNode{
			{name: commandList, summary: "Inspect configured plugins", defaults: "Reads plugins from the configuration and the registry checkout.", env: pluginHelpEnv, example: "agents plugins list -json"},
			{name: commandShow, summary: "Show the plugin configuration and registry, or one plugin", arguments: "[name]  Plugin to show (default: the config section and registry checkout).", defaults: "Without name, prints the resolved plugins config with its origin and the registry checkout (source, path, revision, last pull) and makes no network request; with name, that plugin's per-harness state, versions, source and config rows. -json prints {config, registry} or {plugin, config}.", env: pluginHelpEnv, example: "agents plugins show dev-tools"},
			{name: "update", summary: "Update plugins across harnesses", defaults: "Pulls the registry checkout at most once a day (-force always); -n previews changes; -json prints the result as one document.", env: pluginHelpEnv, example: "agents plugins update -n"},
			{name: commandPrune, summary: "Prune plugins across harnesses", defaults: "-n previews removals; -json prints the result as one document.", env: pluginHelpEnv, example: "agents plugins prune -n -json"},
		}},
		{name: "usage", summary: "Show live provider account usage and refresh the cache", defaults: "Without a subcommand, queries all discovered providers and refreshes the cache (usage list lists accounts and usage show shows the cache, both without network); -provider limits it to one provider id and -json prints the report as JSON.", env: "HOME, XDG_CONFIG_HOME: account discovery; XDG_CACHE_HOME: usage cache; provider credentials are discovered from native client stores and provider environment variables.", example: "agents usage -provider anthropic", children: []helpNode{
			{name: commandList, summary: "List discovered provider accounts without querying them", defaults: "Prints provider, account, plan, harnesses, credential source kind and cache age for every discovered account; makes no network request. -provider limits it to one provider id; -json prints {\"accounts\": [...]}.", env: "HOME, XDG_CONFIG_HOME: account discovery; XDG_CACHE_HOME: usage cache.", example: "agents usage list -json"},
			{name: commandShow, summary: "Show the cached usage without querying providers", arguments: "[provider]  Provider id to show (default: all).", defaults: "Renders the usage screen from the cache with its age; makes no network request. With no cache it says so (run agents usage). -json prints the same document as agents usage -json.", env: "XDG_CACHE_HOME: usage cache.", example: "agents usage show anthropic"},
		}},
		{name: "doctor", summary: "Advise on models, accounts, and capacity from cached usage", defaults: "Reads configuration and the usage cache without refreshing provider usage, and prints the findings (it has no show or list subcommand: doctor lists findings and usage show shows the cached state). Group titles carry the harness provider kind (claude: single, pi: mixed (2 providers)); with omp selected it also reports unset OMP roles. -fix sets the one suggested model of a better-model finding, after a diff and a confirmation on a terminal; -yes with -fix applies every single-candidate fix without asking (diffs still print); -n previews; -q prints nothing when clean; -json prints the findings.", env: configHelpEnv + " XDG_CACHE_HOME: usage cache.", example: "agents doctor -json"},
		{name: commandVersion, summary: "Print version information", defaults: "Prints the build version, or dev when unavailable; -json prints version, commit, Go version, OS and architecture.", example: "agents version"},
		{name: helpCmd, summary: "Show help for a command path", arguments: "[command...]  Command and optional nested subcommand.", defaults: "Without arguments, shows root help.", example: "agents help mcp add"},
	}}
}

func findHelp(path string) (helpNode, bool) {
	n := helpTree()
	for part := range strings.FieldsSeq(path) {
		found := false
		for _, child := range n.children {
			if child.name == part {
				n = child
				found = true
				break
			}
		}
		if !found {
			return helpNode{}, false
		}
	}
	return n, true
}

func (d Deps) printHelp(w io.Writer, path string, fs *flag.FlagSet) {
	n, ok := findHelp(path)
	if !ok {
		return
	}
	s := term.NewStyle(w, d.Getenv)
	command := strings.TrimSpace("agents " + path)
	fmt.Fprintf(w, "%s%s%s — %s\n\n%sUSAGE%s\n  %s", s.B, command, s.O, n.summary, s.B, s.O, command)
	if len(n.children) > 0 {
		fmt.Fprint(w, " [command]")
	}
	if n.arguments != "" {
		fmt.Fprint(w, " "+strings.Split(n.arguments, "  ")[0])
	}
	if fs != nil || path == "" || len(n.children) == 0 {
		fmt.Fprint(w, " [options]")
	}
	fmt.Fprintln(w)
	if len(n.children) > 0 {
		fmt.Fprintf(w, "\n%sCOMMANDS%s\n", s.B, s.O)
		for _, child := range n.children {
			fmt.Fprintf(w, "  %s%-12s%s %s\n", s.M, child.name, s.O, child.summary)
		}
	}
	if n.arguments != "" {
		fmt.Fprintf(w, "\n%sARGUMENTS%s\n  %s\n", s.B, s.O, n.arguments)
	}
	// Root and groups deliberately don't aggregate leaf options or examples.
	if path == "" {
		fmt.Fprintf(w, "\n%sOPTIONS%s\n", s.B, s.O)
		fmt.Fprintln(w, "  -h, --help\n    Show this help and exit.")
		fmt.Fprintln(w, "  -v, --version\n    Print version information and exit.")
	}
	if len(n.children) == 0 {
		fmt.Fprintf(w, "\n%sOPTIONS%s\n", s.B, s.O)
		if fs != nil {
			old := fs.Output()
			fs.SetOutput(w)
			fs.PrintDefaults()
			fs.SetOutput(old)
		}
		fmt.Fprintln(w, "  -h, --help\n    Show this help and exit.")
	}
	if n.defaults != "" {
		fmt.Fprintf(w, "\n%sDEFAULTS%s\n  %s\n", s.B, s.O, n.defaults)
	}
	if n.env != "" {
		fmt.Fprintf(w, "\n%sENVIRONMENT%s\n  %s\n", s.B, s.O, n.env)
	}
	if len(n.children) == 0 && n.example != "" {
		fmt.Fprintf(w, "\n%sEXAMPLES%s\n  %s\n", s.B, s.O, n.example)
	}
	if path == "" || len(n.children) > 0 {
		fmt.Fprintln(w, "\nUse agents help <command> for command-specific help.")
	}
}

func (d Deps) newFlags(name string) *flag.FlagSet {
	fs := newFlags(name)
	// flag invokes Usage for both help and errors; parseFailure chooses the stream.
	fs.Usage = func() {}
	return fs
}

func (d Deps) parseFailure(fs *flag.FlagSet, err error) int {
	if errors.Is(err, flag.ErrHelp) {
		d.printHelp(d.Stdout, fs.Name(), fs)
		return 0
	}
	fmt.Fprintf(d.Stderr, "flag parse error: %v\n\n", err)
	d.printHelp(d.Stderr, fs.Name(), fs)
	return 2
}

func (d Deps) explicitHelp(ctx context.Context, path []string) int {
	name := strings.Join(path, " ")
	n, ok := findHelp(name)
	if !ok {
		local := ""
		for i := range path {
			candidate := strings.Join(path[:i+1], " ")
			if _, exists := findHelp(candidate); !exists {
				break
			}
			local = candidate
		}
		fmt.Fprintf(d.Stderr, "unknown help command: %s\n\n", name)
		d.printHelp(d.Stderr, local, nil)
		return 2
	}
	if len(n.children) > 0 || name == "" || name == helpCmd {
		d.printHelp(d.Stdout, name, nil)
		return 0
	}
	// Use the execution parser itself, so help cannot drift from accepted flags.
	return d.Run(ctx, append(append([]string{}, path...), "--help"))
}
