package harnesscli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"testing"
	"time"
)

// installTimeout bounds one install or removal action.
const installTimeout = 15 * time.Minute

// maxScript bounds a downloaded installer script.
const maxScript = 8 << 20

// Executor is everything harnesscli does to the machine. System is the real
// implementation; tests inject a fake.
type Executor interface {
	LookPath(name string) (string, error)
	// Run runs argv with the given streams. argv[0] is resolved on PATH.
	Run(ctx context.Context, argv []string, stdin io.Reader, stdout, stderr io.Writer) error
	// Output returns the standard output of argv.
	Output(ctx context.Context, argv []string) ([]byte, error)
	// Fetch downloads an https URL.
	Fetch(ctx context.Context, url string) ([]byte, error)
	Lstat(name string) (fs.FileInfo, error)
	Remove(name string) error
	RemoveAll(name string) error
	// Fingerprint identifies an installed file/link and its current contents.
	Fingerprint(name string) (string, error)
	// RemoveOwned validates ancestors and deletes within a rooted parent only.
	RemoveOwned(name, identity string) error
	// WriteTemp writes data to a new temp file named after pattern and returns its path.
	WriteTemp(pattern string, data []byte) (string, error)
	// UserPath returns the entries of the persistent user PATH (windows
	// registry); it is empty elsewhere.
	UserPath() ([]string, error)
	// SetUserPath replaces the persistent user PATH (no-op outside windows).
	SetUserPath(entries []string) error
}

// errTesting is what System returns inside a test binary: no test installs
// anything.
var errTesting = errors.New("harnesscli: the real executor refuses to run in tests; inject a fake")

// System is the real Executor. Inside a test binary every method fails.
type System struct{}

// LookPath resolves name on PATH.
func (System) LookPath(name string) (string, error) {
	if testing.Testing() {
		return "", errTesting
	}
	p, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("look up %s: %w", name, err)
	}
	return p, nil
}

func (System) command(ctx context.Context, argv []string) (*exec.Cmd, error) {
	if testing.Testing() {
		return nil, errTesting
	}
	if len(argv) == 0 {
		return nil, errors.New("empty command")
	}
	bin, err := exec.LookPath(argv[0])
	if err != nil {
		return nil, fmt.Errorf("look up %s: %w", argv[0], err)
	}
	return exec.CommandContext(ctx, bin, argv[1:]...), nil
}

// Run runs argv with the given streams.
func (r System) Run(ctx context.Context, argv []string, stdin io.Reader, stdout, stderr io.Writer) error {
	cmd, err := r.command(ctx, argv)
	if err != nil {
		return err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("run %s: %w", argv[0], err)
	}
	return nil
}

// Output returns the standard output of argv.
func (r System) Output(ctx context.Context, argv []string) ([]byte, error) {
	cmd, err := r.command(ctx, argv)
	if err != nil {
		return nil, err
	}
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("run %s: %w", argv[0], err)
	}
	return out, nil
}

// Fetch downloads an https URL, at most maxScript bytes.
func (System) Fetch(ctx context.Context, rawURL string) ([]byte, error) {
	if testing.Testing() {
		return nil, errTesting
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" {
		return nil, fmt.Errorf("refusing to fetch %q: https only", rawURL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", rawURL, err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", rawURL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s: %s", rawURL, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxScript+1))
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", rawURL, err)
	}
	if len(data) > maxScript {
		return nil, fmt.Errorf("fetch %s: script larger than %d bytes", rawURL, maxScript)
	}
	return data, nil
}

// Lstat does not follow symlinks.
func (System) Lstat(name string) (fs.FileInfo, error) {
	if testing.Testing() {
		return nil, errTesting
	}
	fi, err := os.Lstat(name)
	if err != nil {
		return nil, fmt.Errorf("stat: %w", err)
	}
	return fi, nil
}

// Remove deletes one file, symlink or empty directory.
func (System) Remove(name string) error {
	if testing.Testing() {
		return errTesting
	}
	if err := os.Remove(name); err != nil {
		return fmt.Errorf("remove: %w", err)
	}
	return nil
}

// RemoveAll deletes a directory tree.
func (System) RemoveAll(name string) error {
	if testing.Testing() {
		return errTesting
	}
	if err := os.RemoveAll(name); err != nil {
		return fmt.Errorf("remove: %w", err)
	}
	return nil
}

// WriteTemp writes data to a new temp file named after pattern.
func (System) WriteTemp(pattern string, data []byte) (string, error) {
	if testing.Testing() {
		return "", errTesting
	}
	f, err := os.CreateTemp("", pattern)
	if err != nil {
		return "", fmt.Errorf("create temp file: %w", err)
	}
	_, werr := f.Write(data)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(f.Name())
		return "", fmt.Errorf("write temp file: %w", werr)
	}
	return f.Name(), nil
}

// UserPath returns the persistent user PATH entries (windows registry).
func (System) UserPath() ([]string, error) {
	if testing.Testing() {
		return nil, errTesting
	}
	return readUserPath()
}

// SetUserPath replaces the persistent user PATH (windows registry).
func (System) SetUserPath(entries []string) error {
	if testing.Testing() {
		return errTesting
	}
	return writeUserPath(entries)
}
