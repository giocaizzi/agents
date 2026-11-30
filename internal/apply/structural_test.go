package apply

import (
	"path/filepath"
	"strings"
	"testing"
)

const structTok = "long-tok-S3CRET"

// A secret equal to a structural key does not rewrite the key: the mask works
// on values, so the short secrets of the server stay redacted by position.
func TestRedactNeverRewritesKeys(t *testing.T) {
	t.Parallel()
	text := `{"mcpServers":{"s":{"command":"run","env":{"A":"mcpServers","B":"tok7chr"}}}}`
	got := Target{Format: JSON, Literal: []string{"mcpServers", "tok7chr"}}.Redact(text)
	if strings.Contains(got, "tok7chr") || !strings.Contains(got, `"mcpServers":{"s"`) || !strings.Contains(got, `"command":"run"`) {
		t.Errorf("Redact = %s", got)
	}
}

// Ordinary words that are also secret values stay visible as a command, a
// server name, a key and a path, and are masked inside args and a URL. A value
// of 7 characters (more bytes) is not substring-masked.
func TestSubstringMaskOnlyInArgsAndURL(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "production", "c.json")
	managed := map[string]any{"mcpServers": map[string]any{
		"production": map[string]any{
			"command": "localhost",
			"args":    []any{"--host", "localhost", "--note", "€€€€€€€x"},
			"env":     map[string]any{"production": "production", "localhost": "localhost", "EURO": "€€€€€€€"},
		},
		"remote": map[string]any{"url": "https://localhost/mcp?env=production", "headers": map[string]any{"H": "localhost"}},
	}}
	e := engineIn(dir)
	e.DryRun = true
	res := runOne(t, e, Target{Path: path, Format: JSON, Managed: managed, Literal: []string{"production", "localhost", "€€€€€€€"}})
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	for _, want := range []string{
		`"production": {`, `"command": "localhost"`, filepath.FromSlash("/production/c.json"),
		`"production": "«redacted»"`, `"localhost": "«redacted»"`, `"EURO": "«redacted»"`,
		`"--host"`, `"«redacted»",`, `"€€€€€€€x"`, `"url": "https://«redacted»/mcp?env=«redacted»"`,
	} {
		if !strings.Contains(res.Diff, want) {
			t.Errorf("diff lacks %s:\n%s", want, res.Diff)
		}
	}
	body := Target{Format: JSON, Managed: managed, Literal: []string{"production", "localhost"}}.Redact(`{"mcpServers":{"production":{"command":"localhost","args":["localhost"],"env":{"production":"production"}}}}`)
	if want := `{"mcpServers":{"production":{"command":"localhost","args":["«redacted»"],"env":{"production":"«redacted»"}}}}`; body != want {
		t.Errorf("Redact = %s, want %s", body, want)
	}
}

// The long secret is replaced inside the decoded args items and URL of a
// server, whatever the quoting of the file, and the keys stay.
func TestMaskTextReplacesSecretsInsideArgsAndURL(t *testing.T) {
	t.Parallel()
	set := NewSecretSet([]string{structTok})
	m := scalarMasker{str: func(path []string, v string) (string, bool) {
		return set.maskAt(path, v), false
	}}
	cases := map[string]struct {
		f    Format
		text string
		keep []string
	}{
		"json escaped": {JSON, `{"mcpServers":{"s":{"args":["--k","long-tok-S\u0033CRET"],"url":"https://h/` + structTok + `"}}}`, []string{`"--k"`, `"args"`}},
		"toml literal": {TOML, "[mcp_servers.s]\nargs = ['--k', '" + structTok + "']\nurl = 'https://h/" + structTok + "'\n", []string{"'--k'", "args = ["}},
		"toml basic":   {TOML, "[mcp_servers.s]\nargs = [\"--k\", \"" + structTok + "\"]\n", []string{`"--k"`}},
		"yaml":         {YAML, "servers:\n  s:\n    args:\n      - --k\n      - " + structTok + "\n    url: https://h/" + structTok + "\n", []string{"--k"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := maskText(tc.f, tc.text, m)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(got, structTok) || !strings.Contains(got, redactedMark) {
				t.Errorf("secret not masked:\n%s", got)
			}
			for _, k := range tc.keep {
				if !strings.Contains(got, k) {
					t.Errorf("lost %s:\n%s", k, got)
				}
			}
		})
	}
}

// An expanded secret the live file holds outside a string scalar (a JSON
// number, a plain YAML int, a JSONC comment) prints redacted on the - side.
func TestSensitiveOutsideStringScalarsRedacted(t *testing.T) {
	t.Parallel()
	const num, word = "98765432101", "SensitiveCMT1x"
	cases := []struct {
		name, file, live string
		f                Format
		managed          map[string]any
		secret           string
	}{
		{"json number", "s.json", "{\n  \"my_token\": " + num + "\n}\n", JSON, map[string]any{"my_token": num}, num},
		{"yaml plain int", "c.yml", "my_token: " + num + "\n", YAML, map[string]any{"my_token": num}, num},
		{"jsonc comment", "o.jsonc", "{\n  // token: " + word + "\n  \"a\": \"b\"\n}\n", JSONC, map[string]any{"a": "c", "t": word}, word},
		{"jsonc block comment", "o.jsonc", "{\n  /* " + word + " */ \"a\": \"b\"\n}\n", JSONC, map[string]any{"a": "c", "t": word}, word},
		{"toml integer", "c.toml", "my_token = " + num + "\n", TOML, map[string]any{"my_token": num}, num},
		{"toml comment", "c.toml", "# token: " + word + "\na = \"b\"\nb = 1 # " + word + "\n", TOML, map[string]any{"a": "c", "t": word}, word},
		{"yaml comment", "c.yml", "# token: " + word + "\na: b # " + word + "\n", YAML, map[string]any{"a": "c", "t": word}, word},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			diff := dryRunDiff(t, tc.file, tc.live, Target{Format: tc.f, Managed: tc.managed, Sensitive: []string{tc.secret}})
			if strings.Contains(diff, tc.secret) {
				t.Errorf("diff leaks %q:\n%s", tc.secret, diff)
			}
		})
	}
}

// A live value at a secret position (an env or headers leaf) that is not a
// string prints redacted on the - side even when it is not itself a known
// secret: the previous token of a rotation, or a literal under 8 characters.
// The scalar mask marks any scalar at a secret position, TOML dates included.
func TestNonStringAtSecretPositionRedacted(t *testing.T) {
	t.Parallel()
	server := func(root, val string) map[string]any {
		return map[string]any{root: map[string]any{"s": map[string]any{"command": "x", "env": map[string]any{"PIN": val}}}}
	}
	cases := []struct {
		name, file, live, old string
		f                     Format
		managed               map[string]any
		tg                    Target
	}{
		{
			"json number rotated", "c.json", `{"mcpServers":{"s":{"command":"x","env":{"PIN":12345678}}}}`, "12345678", JSON,
			server("mcpServers", "new-pin-999999"),
			Target{Sensitive: []string{"new-pin-999999"}},
		},
		{
			"json number short literal", "c.json", `{"mcpServers":{"s":{"command":"x","env":{"PIN":4321}}}}`, "4321", JSON,
			server("mcpServers", "4321"),
			Target{Literal: []string{"4321"}},
		},
		{
			"toml integer rotated", "c.toml", "[mcp_servers.s]\ncommand = 'x'\n[mcp_servers.s.env]\nPIN = 12345678\n", "12345678", TOML,
			server("mcp_servers", "new-pin-999999"),
			Target{Sensitive: []string{"new-pin-999999"}},
		},
		{
			"toml date", "c.toml", "[mcp_servers.s]\ncommand = 'x'\n[mcp_servers.s.env]\nPIN = 1979-05-27\n", "1979-05-27", TOML,
			server("mcp_servers", "n"),
			Target{Literal: []string{"n"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tg := tc.tg
			tg.Format, tg.Managed = tc.f, tc.managed
			diff := dryRunDiff(t, tc.file, tc.live, tg)
			if strings.Contains(diff, tc.old) {
				t.Errorf("diff leaks %q:\n%s", tc.old, diff)
			}
		})
	}
}

// Non-string live values at a secret position. A number nested in an array
// or inline table at an env leaf is part of the secret and prints redacted. A
// rotation from a number to a string shows «redacted, changed».
func TestNonStringUnderSecretPositionPolish(t *testing.T) {
	t.Parallel()
	managed := map[string]any{"mcpServers": map[string]any{"s": map[string]any{"command": "x", "env": map[string]any{"PIN": "new-pin-999999"}}}}
	cases := []struct {
		name, live string
		check      func(diff string) string
	}{
		{"nested number masked", `{"mcpServers":{"s":{"command":"x","env":{"PIN":[87654321]}}}}`, func(d string) string {
			if strings.Contains(d, "87654321") {
				return "diff leaks the nested number"
			}
			return ""
		}},
		{"number rotation shows change", `{"mcpServers":{"s":{"command":"x","env":{"PIN":12345678}}}}`, func(d string) string {
			if !strings.Contains(d, changedMark) {
				return "no «redacted, changed» mark for a rotated value"
			}
			return ""
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			diff := dryRunDiff(t, "c.json", tc.live, Target{Format: JSON, Managed: managed, Sensitive: []string{"new-pin-999999"}})
			if msg := tc.check(diff); msg != "" {
				t.Errorf("%s:\n%s", msg, diff)
			}
		})
	}
}

// A target that carries no known secret still masks its secret positions: a
// literal there may come through harness settings, not mcp.servers.
func TestRedactPositionWithoutKnownSecrets(t *testing.T) {
	t.Parallel()
	cases := map[Format]string{
		JSON: `{"mcpServers":{"s":{"command":"x","env":{"PIN":"passthru-S3CRET"}}}}`,
		TOML: "[mcp_servers.s]\ncommand = 'x'\n[mcp_servers.s.env]\nPIN = 'passthru-S3CRET'\n",
		YAML: "mcpServers:\n  s:\n    command: x\n    env:\n      PIN: passthru-S3CRET\n",
	}
	for f, text := range cases {
		got := Target{Format: f}.Redact(text)
		if strings.Contains(got, "passthru-S3CRET") || !strings.Contains(got, redactedMark) {
			t.Errorf("%s: Redact = %s", formatName(f), got)
		}
	}
}

// Every scalar under a secret position is masked, in a diff and in Redact,
// whatever its type and nesting, in every format; a rotation between a
// string and a number shows «redacted, changed».
func TestNestedSecretScalarsMasked(t *testing.T) {
	t.Parallel()
	const tok = "87654321"
	cases := []struct {
		name, file, live string
		f                Format
		root             string
		pin              any
	}{
		{"json inline table", "c.json", `{"mcpServers":{"s":{"command":"x","env":{"PIN":{"a":87654321,"b":"87654321"}}}}}`, JSON, "mcpServers", "new-pin-999999"},
		{"json nested string array", "c.json", `{"mcpServers":{"s":{"command":"x","env":{"PIN":["87654321",true]}}}}`, JSON, "mcpServers", "new-pin-999999"},
		{"toml array", "c.toml", "[mcp_servers.s]\ncommand = 'x'\n[mcp_servers.s.env]\nPIN = [87654321, 1.5]\n", TOML, "mcp_servers", "new-pin-999999"},
		{"toml inline table", "c.toml", "[mcp_servers.s]\ncommand = 'x'\n[mcp_servers.s.env]\nPIN = { a = 87654321 }\n", TOML, "mcp_servers", "new-pin-999999"},
		{"yaml sequence", "c.yaml", "mcpServers:\n  s:\n    command: x\n    env:\n      PIN:\n        - 87654321\n", YAML, "mcpServers", "new-pin-999999"},
		{"json string to number", "c.json", `{"mcpServers":{"s":{"command":"x","env":{"PIN":"87654321"}}}}`, JSON, "mcpServers", 99999999},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := (Target{Format: tc.f}).Redact(tc.live); strings.Contains(got, tok) {
				t.Errorf("Redact leaks %q:\n%s", tok, got)
			}
			managed := map[string]any{tc.root: map[string]any{"s": map[string]any{"command": "x", "env": map[string]any{"PIN": tc.pin}}}}
			diff := dryRunDiff(t, tc.file, tc.live, Target{Format: tc.f, Managed: managed, Sensitive: []string{"new-pin-999999"}})
			for _, leak := range []string{tok, "new-pin-999999", "99999999"} {
				if strings.Contains(diff, leak) {
					t.Errorf("diff leaks %q:\n%s", leak, diff)
				}
			}
			if !strings.Contains(diff, changedMark) {
				t.Errorf("no %s mark:\n%s", changedMark, diff)
			}
		})
	}
}

// A number at a secret position is part of the secret, like a string there:
// the same digits in a comment or inside a server's args print redacted, in a
// diff and in Redact.
func TestNumberSecretMaskedInCommentsAndArgs(t *testing.T) {
	t.Parallel()
	const tok = "87654321"
	cases := []struct {
		name, file, live string
		f                Format
	}{
		{"jsonc", "c.jsonc", `{"mcpServers":{"s":{"command":"x","args":["--pin=87654321"],"env":{"PIN":87654321 /* 87654321 */}}}}`, JSONC},
		{"toml", "c.toml", "[mcpServers.s]\ncommand = 'x'\nargs = ['--pin=87654321']\n[mcpServers.s.env]\nPIN = 87654321 # 87654321\n", TOML},
		{"yaml", "c.yaml", "mcpServers:\n  s:\n    command: x\n    args: [--pin=87654321]\n    env:\n      PIN: 87654321 # 87654321\n", YAML},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := (Target{Format: tc.f}).Redact(tc.live); strings.Contains(got, tok) {
				t.Errorf("Redact leaks %q:\n%s", tok, got)
			}
			managed := map[string]any{"mcpServers": map[string]any{"s": map[string]any{"command": "x", "args": []any{"--pin=87654321"}, "env": map[string]any{"PIN": "new-pin-999999"}}}}
			diff := dryRunDiff(t, tc.file, tc.live, Target{Format: tc.f, Managed: managed, Sensitive: []string{"new-pin-999999"}})
			if strings.Contains(diff, tok) {
				t.Errorf("diff leaks %q:\n%s", tok, diff)
			}
		})
	}
}

// dryRunDiff writes live to file in a new directory, dry-runs tg against it
// and returns the diff.
func dryRunDiff(t *testing.T, file, live string, tg Target) string {
	t.Helper()
	dir := t.TempDir()
	tg.Path = filepath.Join(dir, file)
	writeFileT(t, tg.Path, live)
	e := engineIn(dir)
	e.DryRun = true
	res := runOne(t, e, tg)
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	return res.Diff
}

// A managed key added to a TOML inline table shows in the diff: the entries of
// the table are masked one by one, so an unmanaged entry stays «unmanaged» and
// the new one is visible, redacted at a secret position.
func TestTOMLInlineTableAddedKeyInDiff(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, live string
		managed    map[string]any
		want       []string
		leaks      []string
	}{
		{
			name:    "env at a secret position",
			live:    "[mcp_servers.s]\ncommand = 'x'\nenv = { A = 1 }\n",
			managed: map[string]any{"mcp_servers": map[string]any{"s": map[string]any{"env": map[string]any{"B": "new-pin-999999"}}}},
			want:    []string{`-env = { A = "«unmanaged»" }`, `+env = { A = "«unmanaged»", B = "«redacted»" }`},
			leaks:   []string{"new-pin-999999"},
		},
		{
			name:    "plain inline table",
			live:    "[tui]\nopts = { a = 'mine' }\n",
			managed: map[string]any{"tui": map[string]any{"opts": map[string]any{"b": "shown"}}},
			want:    []string{`-opts = { a = "«unmanaged»" }`, `+opts = { a = "«unmanaged»", b = "shown" }`},
			leaks:   []string{"mine"},
		},
		{
			name:    "empty inline table",
			live:    "[tui]\nopts = {}\n",
			managed: map[string]any{"tui": map[string]any{"opts": map[string]any{"b": "shown"}}},
			want:    []string{`-opts = {}`, `+opts = { b = "shown" }`},
		},
		{
			name: "nested tables, arrays and secrets in an unmanaged inline table",
			live: "mcp_servers = { s = { command = 'x', env = { T = 'tok-env-1', N = 87654321, D = { X = 'tok-deep-2' } }, " +
				"args = ['--key=tok-arg-3'], http_headers = { Authorization = 'Bearer tok-hdr-4' } } }\n",
			managed: map[string]any{"mcp_servers": map[string]any{"s": map[string]any{"env": map[string]any{"B": "new-pin-999999"}}}},
			want:    []string{`B = "«redacted»"`, `T = "«unmanaged»"`, `Authorization = "«unmanaged»"`},
			leaks:   []string{"tok-env-1", "87654321", "tok-deep-2", "tok-arg-3", "tok-hdr-4", "new-pin-999999"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			diff := dryRunDiff(t, "c.toml", tc.live, Target{Format: TOML, Managed: tc.managed, Sensitive: []string{"new-pin-999999"}})
			for _, w := range tc.want {
				if !strings.Contains(diff, w) {
					t.Errorf("diff lacks %s:\n%s", w, diff)
				}
			}
			for _, l := range tc.leaks {
				if strings.Contains(diff, l) {
					t.Errorf("diff leaks %q:\n%s", l, diff)
				}
			}
		})
	}
}
