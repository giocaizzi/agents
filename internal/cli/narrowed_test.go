package cli

import (
	"io/fs"
	"slices"
	"testing"

	"github.com/giocaizzi/agents/internal/config"
)

// TestNarrowedRun resolves the harness selection through config.Load for
// every layer that can set it: only -harnesses and AGENTS_HARNESSES narrow a
// run; the config file selects persistently (with or without an active OS or
// profile overlay), and an empty env var or flag does not override it.
func TestNarrowedRun(t *testing.T) {
	t.Parallel()
	const base = "schema_version = 1\n"
	tests := []struct {
		name     string
		file     string
		env      map[string]string
		flag     []string // -harnesses split on commas, as loadConfig does
		profile  string
		want     bool
		wantSel  []config.Harness
		detected bool
	}{
		{name: "auto-detect", file: base, detected: true},
		{name: "config file", file: base + "harnesses = [\"claude\"]\n", wantSel: []config.Harness{"claude"}},
		{name: "explicit empty list", file: base + "harnesses = []\n", wantSel: []config.Harness{}},
		// OS and profile overlays cannot set harnesses (strict decode); an
		// active overlay leaves the file's selection persistent.
		{name: "with os overlay", file: base + "harnesses = [\"claude\"]\n[os.linux.autonomy]\nexecution_mode = \"ask\"\n", wantSel: []config.Harness{"claude"}},
		{name: "with profile", file: base + "harnesses = [\"claude\"]\n[profiles.work]\ninstructions = []\n", profile: "work", wantSel: []config.Harness{"claude"}},
		{name: "with profile from env", file: base + "harnesses = [\"claude\"]\n[profiles.work]\ninstructions = []\n", env: map[string]string{"AGENTS_PROFILE": "work"}, wantSel: []config.Harness{"claude"}},
		{name: "empty env", file: base + "harnesses = [\"claude\"]\n", env: map[string]string{"AGENTS_HARNESSES": ""}, wantSel: []config.Harness{"claude"}},
		{name: "env over config", file: base + "harnesses = [\"claude\", \"codex\"]\n", env: map[string]string{"AGENTS_HARNESSES": "claude"}, want: true, wantSel: []config.Harness{"claude"}},
		{name: "env with profile", file: base + "harnesses = [\"codex\"]\n[profiles.work]\ninstructions = []\n", profile: "work", env: map[string]string{"AGENTS_HARNESSES": "claude"}, want: true, wantSel: []config.Harness{"claude"}},
		{name: "env equal to config", file: base + "harnesses = [\"claude\"]\n", env: map[string]string{"AGENTS_HARNESSES": "claude"}, want: true, wantSel: []config.Harness{"claude"}},
		{name: "env on auto-detect", file: base, env: map[string]string{"AGENTS_HARNESSES": "claude"}, want: true, wantSel: []config.Harness{"claude"}},
		{name: "flag over env", file: base + "harnesses = [\"claude\"]\n", env: map[string]string{"AGENTS_HARNESSES": "codex"}, flag: []string{"pi"}, want: true, wantSel: []config.Harness{"pi"}},
		{name: "flag over config", file: base + "harnesses = [\"claude\", \"codex\"]\n", flag: []string{"claude"}, want: true, wantSel: []config.Harness{"claude"}},
		// A separator-only value names no harness but still comes from the
		// narrowing layer: it must narrow (retire nothing), never select
		// nothing persistently.
		{name: "separator-only env", file: base + "harnesses = [\"claude\"]\n", env: map[string]string{"AGENTS_HARNESSES": ","}, want: true},
		{name: "separator-only flag", file: base + "harnesses = [\"claude\"]\n", flag: []string{"", ""}, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r, err := config.Load(config.Options{
				Getenv:     func(k string) string { return tt.env[k] },
				GOOS:       "linux",
				Home:       t.TempDir(),
				ConfigPath: "/cfg/config.toml",
				Profile:    tt.profile,
				Harnesses:  tt.flag,
				ReadFile:   func(string) ([]byte, error) { return []byte(tt.file), nil },
				Stat:       func(string) (fs.FileInfo, error) { return nil, fs.ErrNotExist },
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := narrowedRun(r); got != tt.want {
				t.Errorf("narrowedRun = %v, want %v (origin %q)", got, tt.want, r.Origin["harnesses"])
			}
			if r.HarnessesDetected != tt.detected {
				t.Errorf("detected = %v, want %v", r.HarnessesDetected, tt.detected)
			}
			if !tt.detected && !slices.Equal(r.Harnesses, tt.wantSel) {
				t.Errorf("harnesses = %v, want %v", r.Harnesses, tt.wantSel)
			}
			if got := d0.installInputs(r).Narrowed; got != tt.want {
				t.Errorf("installInputs.Narrowed = %v, want %v", got, tt.want)
			}
		})
	}
}

// d0 is a zero Deps: installInputs reads only r and the Getenv it is given.
var d0 = Deps{GOOS: "linux", Getenv: func(string) string { return "" }}
