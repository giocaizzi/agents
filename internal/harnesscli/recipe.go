// Package harnesscli installs and removes the command line tools of the
// harnesses. Everything vendor-specific is data in the recipe table; the plan
// is pure; the run executes through an Executor so that no test installs
// anything. Only what agents installed (recorded in install.json) is ever
// removed.
package harnesscli

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/giocaizzi/agents/internal/config"
)

const (
	flagVersion    = "--version"
	cmdBun         = "bun"
	cmdNPM         = "npm"
	cmdWinget      = "winget"
	verbInstall    = "install"
	flagID         = "--id"
	versionUnknown = "unknown"
	methodNPM      = config.MethodNPM
	methodWinget   = config.MethodWinget
)

// The operating systems a recipe is keyed by.
const (
	Darwin  = "darwin"
	Linux   = "linux"
	Windows = "windows"
)

// OSes lists the operating systems recipes exist for.
func OSes() []string { return []string{Darwin, Linux, Windows} }

// Method is one package-manager route to a CLI. Install, Remove and Check are
// complete argv lists. Check succeeds (and prints Contains, when set) while
// the package is installed.
type Method struct {
	Name     string
	Package  string
	Install  []string
	Remove   []string
	Check    []string
	Contains string
}

// Native is the vendor's own installer script. It is fetched over HTTPS and
// run as a file, never through a shell pipeline.
type Native struct {
	URL         string
	Interpreter []string // argv prefix; the script file follows
	Ext         string   // script file extension
	Args        []string
	Binary      string   // path template of the installed CLI (Paths[0], or inside it)
	Paths       []string // path templates removal deletes (Binary first), in removal order
}

// Recipe describes how one harness CLI is detected, versioned, installed and
// removed on one operating system.
type Recipe struct {
	Harness     config.Harness
	Binary      string   // looked up on PATH
	VersionArgs []string // appended to the resolved binary path
	Default     string   // method used when none is configured; "" for detect-only
	Methods     []Method // package managers, in display order
	Native      *Native  // nil when the vendor has no script for this OS
	AppPaths    []string // detect-only application locations (templates)
}

// Installable reports whether agents installs this CLI at all.
func (r Recipe) Installable() bool { return r.Default != "" }

// Allowed lists the methods valid for this recipe: native first when offered,
// then the package managers, and none last.
func (r Recipe) Allowed() []string {
	var out []string
	if r.Native != nil {
		out = append(out, config.MethodNative)
	}
	for _, m := range r.Methods {
		out = append(out, m.Name)
	}
	return append(out, config.MethodNone)
}

// Method returns the package-manager method called name.
func (r Recipe) Method(name string) (Method, bool) {
	i := slices.IndexFunc(r.Methods, func(m Method) bool { return m.Name == name })
	if i < 0 {
		return Method{}, false
	}
	return r.Methods[i], true
}

// RecipeFor returns the recipe of h on goos. The second result is false for a
// harness or operating system the table does not know.
func RecipeFor(h config.Harness, goos string) (Recipe, bool) {
	if !slices.Contains(OSes(), goos) {
		return Recipe{}, false
	}
	switch h {
	case config.Claude:
		return claude(goos), true
	case config.Copilot:
		return copilot(goos), true
	case config.VSCode:
		return vscode(goos), true
	case config.Codex:
		return codex(goos), true
	case config.OpenCode:
		return opencode(goos), true
	case config.Pi:
		return pi(), true
	case config.OMP:
		return omp(goos), true
	case config.Antigravity:
		return antigravity(goos), true
	}
	return Recipe{}, false
}

func base(h config.Harness, binary, def string) Recipe {
	return Recipe{Harness: h, Binary: binary, VersionArgs: []string{flagVersion}, Default: def}
}

func claude(goos string) Recipe {
	r := base(config.Claude, "claude", config.MethodNative)
	r.Native = script(goos, "https://claude.ai/install.sh", "https://claude.ai/install.ps1", "bash", nil,
		exe(goos == Windows, "~/.local/bin/claude"), "~/.local/share/claude")
	r.Methods = []Method{npm("@anthropic-ai/claude-code", false), pkgManager(goos, brew("claude-code", true), winget("Anthropic.ClaudeCode"))}
	return r
}

func copilot(goos string) Recipe {
	r := base(config.Copilot, "copilot", config.MethodNative)
	r.Methods = []Method{npm("@github/copilot", false), pkgManager(goos, brew("copilot-cli", true), winget("GitHub.Copilot"))}
	if goos == Windows {
		r.Default = methodWinget
	} else {
		r.Native = script(goos, "https://gh.io/copilot-install", "", "bash", nil, "~/.local/bin/copilot")
	}
	return r
}

func vscode(goos string) Recipe {
	r := base(config.VSCode, "code", "")
	switch goos {
	case Darwin:
		r.AppPaths = []string{"/Applications/Visual Studio Code.app"}
	case Windows:
		r.AppPaths = []string{
			"{LOCALAPPDATA|~/AppData/Local}/Programs/Microsoft VS Code/Code.exe",
			"{ProgramFiles|C:/Program Files}/Microsoft VS Code/Code.exe",
		}
	}
	return r
}

func codex(goos string) Recipe {
	r := base(config.Codex, "codex", config.MethodNative)
	const releases = "{CODEX_HOME|~/.codex}/packages/standalone"
	r.Methods = []Method{npm("@openai/codex", false)}
	if goos == Windows {
		const bin = "{CODEX_INSTALL_DIR|{LOCALAPPDATA|~/AppData/Local}/Programs/OpenAI/Codex/bin}"
		// The bin dir is a junction to <releases>/current/bin: removing the
		// junction before the releases never follows it.
		r.Native = script(goos, "", "https://chatgpt.com/codex/install.ps1", "", nil, bin+"/codex.exe")
		r.Native.Paths = []string{bin, releases}
		return r
	}
	const bin = "{CODEX_INSTALL_DIR|~/.local/bin}"
	r.Native = script(goos, "https://chatgpt.com/codex/install.sh", "", "sh", nil, bin+"/codex", bin+"/codex-code-mode-host", releases)
	r.Methods = append(r.Methods, brew("codex", true))
	return r
}

func opencode(goos string) Recipe {
	r := base(config.OpenCode, "opencode", config.MethodNative)
	r.Methods = []Method{npm("@opencode/cli", false), bun("@opencode/cli")}
	if goos == Windows {
		r.Default = methodNPM
		return r
	}
	r.Native = script(goos, "https://opencode.ai/v2/install", "", "bash", nil, "~/.opencode/bin/opencode")
	r.Methods = append(r.Methods, brew("anomalyco/tap/opencode-v2", false))
	return r
}

func pi() Recipe {
	r := base(config.Pi, "pi", methodNPM)
	r.Methods = []Method{npm("@earendil-works/pi-coding-agent", true)}
	return r
}

func omp(goos string) Recipe {
	r := base(config.OMP, "omp", config.MethodNative)
	r.Methods = []Method{bun("@oh-my-pi/pi-coding-agent")}
	if goos == Windows {
		r.Native = script(goos, "", "https://omp.sh/install.ps1", "", nil, "{LOCALAPPDATA|~/AppData/Local}/omp/omp.exe")
		return r
	}
	// The vendor --uninstall would also remove bun and npm installs of omp, so
	// removal deletes the recorded files instead. The .bak and .new files are
	// the installer's own replacement leftovers.
	const bin = "{PI_INSTALL_DIR|~/.local/bin}/omp"
	r.Native = script(goos, "https://omp.sh/install", "", "sh", []string{"--binary"}, bin, bin+".bak", bin+".new")
	r.Methods = append(r.Methods, brew("can1357/tap/omp", false))
	return r
}

func antigravity(goos string) Recipe {
	r := base(config.Antigravity, "agy", config.MethodNative)
	if goos == Windows {
		r.Native = script(goos, "", "https://antigravity.google/cli/install.ps1", "", nil, "{LOCALAPPDATA|~/AppData/Local}/agy/bin/agy.exe")
		return r
	}
	r.Native = script(goos, "https://antigravity.google/cli/install.sh", "", "bash", nil, "~/.local/bin/agy")
	return r
}

// pkgManager picks the OS's system package manager method: brew on unix,
// winget on windows.
func pkgManager(goos string, unix, win Method) Method {
	if goos == Windows {
		return win
	}
	return unix
}

// Allowed lists the install methods valid for h on goos (empty for an unknown
// harness). A detect-only harness allows only none.
func Allowed(h config.Harness, goos string) []string {
	r, ok := RecipeFor(h, goos)
	if !ok {
		return nil
	}
	return r.Allowed()
}

// Default returns the method agents uses for h on goos when none is
// configured: none for a detect-only harness, "" for an unknown one.
func Default(h config.Harness, goos string) string {
	r, ok := RecipeFor(h, goos)
	switch {
	case !ok:
		return ""
	case !r.Installable():
		return config.MethodNone
	}
	return r.Default
}

// Installable reports whether agents installs the CLI of h (VS Code is an
// application it only detects).
func Installable(h config.Harness) bool {
	r, ok := RecipeFor(h, Linux)
	return ok && r.Installable()
}

// script builds the native recipe of one OS from the unix and windows URLs.
// paths[0] is the binary; the first path of the list is removed first.
func script(goos, unixURL, winURL, shell string, args []string, paths ...string) *Native {
	n := &Native{Args: args, Binary: paths[0], Paths: paths}
	if goos == Windows {
		n.URL = winURL
		n.Ext = ".ps1"
		n.Interpreter = []string{"powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File"}
		return n
	}
	n.URL = unixURL
	n.Ext = ".sh"
	n.Interpreter = []string{shell}
	return n
}

func exe(win bool, p string) string {
	if win {
		return p + ".exe"
	}
	return p
}

func npm(pkg string, ignoreScripts bool) Method {
	install := []string{cmdNPM, verbInstall, "-g", pkg}
	if ignoreScripts {
		install = append(install, "--ignore-scripts")
	}
	return Method{
		Name: methodNPM, Package: pkg, Install: install,
		Remove: []string{cmdNPM, "uninstall", "-g", pkg},
		Check:  []string{cmdNPM, "ls", "-g", "--depth=0", pkg}, Contains: pkg,
	}
}

func bun(pkg string) Method {
	return Method{
		Name: config.MethodBun, Package: pkg,
		Install: []string{cmdBun, verbInstall, "-g", pkg},
		Remove:  []string{cmdBun, "remove", "-g", pkg},
		Check:   []string{cmdBun, "pm", "ls", "-g"}, Contains: pkg,
	}
}

func brew(name string, cask bool) Method {
	with := func(verb string) []string {
		argv := []string{"brew", verb}
		if cask {
			argv = append(argv, "--cask")
		}
		return append(argv, name)
	}
	return Method{
		Name: config.MethodBrew, Package: name,
		Install: with("install"), Remove: with("uninstall"), Check: with("list"),
	}
}

func winget(id string) Method {
	return Method{
		Name: methodWinget, Package: id,
		Install: []string{
			cmdWinget, verbInstall, flagID, id, "-e",
			"--accept-package-agreements", "--accept-source-agreements", "--disable-interactivity",
		},
		Remove: []string{cmdWinget, "uninstall", flagID, id, "-e", "--disable-interactivity"},
		Check:  []string{cmdWinget, "list", flagID, id, "-e"}, Contains: id,
	}
}

// Env is what path templates expand against.
type Env struct {
	GOOS   string
	Home   string
	Getenv func(string) string
}

// Expand resolves a path template: a leading ~ is Home, {NAME|fallback} is the
// environment value of NAME when set and the expanded fallback otherwise.
// Templates use forward slashes; on windows the result uses backslashes.
func (e Env) Expand(tmpl string) string {
	out := e.expand(tmpl)
	if e.GOOS == Windows {
		out = strings.ReplaceAll(out, "/", `\`)
	}
	return out
}

func (e Env) expand(tmpl string) string {
	var b strings.Builder
	rest := tmpl
	for {
		i := strings.IndexByte(rest, '{')
		if i < 0 {
			b.WriteString(rest)
			break
		}
		b.WriteString(rest[:i])
		end := closing(rest[i:])
		if end < 0 { // malformed template: keep the text
			b.WriteString(rest[i:])
			break
		}
		body := rest[i+1 : i+end]
		name, fallback, _ := strings.Cut(body, "|")
		if v := e.getenv(name); v != "" {
			b.WriteString(v)
		} else {
			b.WriteString(e.expand(fallback))
		}
		rest = rest[i+end+1:]
	}
	out := b.String()
	if out == "~" || strings.HasPrefix(out, "~/") {
		out = e.Home + out[1:]
	}
	return out
}

func (e Env) getenv(name string) string {
	if e.Getenv == nil {
		return ""
	}
	return e.Getenv(name)
}

// closing returns the index of the brace that closes the one at s[0], or -1.
func closing(s string) int {
	depth := 0
	for i := range len(s) {
		switch s[i] {
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return -1
}

// norm makes two paths of one OS comparable: forward slashes, cleaned, and
// lower case on windows.
func norm(goos, p string) string {
	p = path.Clean(strings.ReplaceAll(p, `\`, "/"))
	if goos == Windows {
		p = strings.ToLower(p)
	}
	return p
}

func samePath(goos, a, b string) bool { return norm(goos, a) == norm(goos, b) }

var versionRe = regexp.MustCompile(`\d+\.\d+\.\d+\S*`)

// ParseVersion returns the first x.y.z token of a --version output, or
// "unknown". Sentence punctuation after the token ("GitHub Copilot CLI
// 1.0.117.") is not part of the version.
func ParseVersion(out string) string {
	if v := strings.TrimRight(versionRe.FindString(out), ".,;:)]'\""); v != "" {
		return v
	}
	return versionUnknown
}
