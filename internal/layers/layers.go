package layers

import "github.com/giocaizzi/agents/internal/apply"

// Env is the machine view discovery needs.
type Env struct {
	Home   string              // user home directory
	Cwd    string              // absolute working directory to inspect
	GOOS   string              // target operating system
	Getenv func(string) string // environment (APPDATA for VS Code on Windows)
	// SystemDirs maps a Spec.SystemKey to its managed/system directory. A
	// missing key skips the specs that need it (tests leave it empty).
	SystemDirs map[string]string
	// Managed returns the key paths agents recorded as written in the file at
	// path; base is the directory the layer was resolved from (the project
	// directory for a project file). Nil: nothing is managed.
	Managed func(path, base string) [][]string
}

// Status is what discovery found at a layer's path.
type Status string

// Statuses. Only StatusFound layers carry keys and servers.
const (
	StatusFound      Status = "found"
	StatusMissing    Status = "missing"
	StatusSymlink    Status = "symlink"    // refused, not followed or read
	StatusIrregular  Status = "not a file" // a directory, FIFO or device
	StatusTooLarge   Status = "too large"  // over MaxFileSize, not read
	StatusUnreadable Status = "unreadable" // a read error
	StatusInvalid    Status = "invalid"    // does not parse in its format
)

// MaxFileSize is the largest file discovery reads.
const MaxFileSize = 4 << 20

// Layer is one native file (or one key prefix of it) of one harness.
type Layer struct {
	Harness string
	Scope   Scope
	Path    string   // absolute
	Base    string   // directory the spec was resolved from
	Under   []string // key prefix inside the file, e.g. projects/<dir> for Claude's local MCP; nil for the whole file
	Format  apply.Format
	Rank    int
	Status  Status
	Err     string // the cause for unreadable and invalid
	Note    string
	// Settings marks a layer of settings; Keys are its top-level keys,
	// sorted, and ManagedKeys the ones agents recorded as written.
	Settings    bool
	Keys        []string
	ManagedKeys []string
	// Servers are the MCP servers defined in the layer, sorted by name.
	Servers []Server
	// IgnoredServers, when set, is why the harness loads none of Servers
	// (Claude Code's managed-mcp.json takes exclusive control). Such a layer
	// never wins a server name.
	IgnoredServers string
	// IgnoredKeys are the Keys the harness ignores in this file (Codex
	// ignores provider, notify and telemetry keys in a project config). They
	// never win a settings key.
	IgnoredKeys []string
}

// Server is one MCP server definition as a layer holds it, normalized from
// the file's own shape. Values of Env, Headers and ClientID are secrets: a
// caller that prints a server shows their keys only.
type Server struct {
	Name      string
	Transport string // stdio, http, sse, local, remote: as the file spells it, else inferred
	Command   string
	Args      []string
	URL       string
	Env       map[string]string
	Headers   map[string]string
	ClientID  string
	Managed   bool     // agents recorded a key of this entry as written
	KeyPath   []string // path of the entry in the file
}

// Origin is where one name (a server or a top-level settings key) resolves for
// one harness: the index of the winning layer and of the lower layers that
// also define it, highest rank first.
type Origin struct {
	Harness string
	Name    string
	Layer   int   // index into the layers passed in; -1 when every layer that defines the name is ignored
	Also    []int // the other layers that define the same name (shadowed or ignored), highest rank first
}
