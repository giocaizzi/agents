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

// Discover lists the layers of the named harnesses as seen from env.Cwd, in
// the order of harnesses, each harness's layers by ascending Rank. Fixed-path
// layers are listed whether or not the file exists; walked layers only where
// a file exists, plus the working directory's candidate when none does. A
// path that is the same as a user layer of the harness (a project inside the
// home directory at its root) is listed once, as the user layer.
func Discover(env Env, harnesses []string) []Layer {
	_, _ = env, harnesses
	return nil
}

// ProjectRoot is the nearest directory at or above cwd that holds a .git
// entry (directory or file), else cwd.
func ProjectRoot(cwd string) string {
	return cwd
}

// Origin is where one name (a server or a top-level settings key) resolves for
// one harness: the index of the winning layer and of the lower layers that
// also define it, highest rank first.
type Origin struct {
	Harness string
	Name    string
	Layer   int   // index into the layers passed in
	Also    []int // lower-ranked layers that define the same name
}

// EffectiveServers resolves every server name per harness: the highest-ranked
// found layer that defines it wins and the others are shadowed (no harness
// merges server fields across layers). Sorted by harness order, then name.
func EffectiveServers(ls []Layer) []Origin {
	_ = ls
	return nil
}

// EffectiveKeys resolves every top-level settings key per harness the same
// way. A key in several layers may be merged by the harness rather than
// replaced (objects and lists); Also lists those layers either way.
func EffectiveKeys(ls []Layer) []Origin {
	_ = ls
	return nil
}

// Secrets returns every env, header and OAuth client id value of the servers
// of ls, for masking args and URLs as the other MCP views do.
func Secrets(ls []Layer) []string {
	_ = ls
	return nil
}

// DefaultSystemDirs is the managed/system directory of each harness that has
// one on goos.
func DefaultSystemDirs(goos string, getenv func(string) string) map[string]string {
	_, _ = goos, getenv
	return map[string]string{}
}
