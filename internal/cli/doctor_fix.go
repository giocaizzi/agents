package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/giocaizzi/agents/internal/apply"
	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/doctor"
	"github.com/giocaizzi/agents/internal/term"
)

// Reasons a fix is not applied.
const (
	reasonDryRun   = "preview (-n)"
	reasonNoTTY    = "not confirmed (no terminal)"
	reasonDeclined = "declined"
	reasonChanged  = "changed since read"
)

// fixView is one applied fix in the -json document.
type fixView struct {
	Key  string `json:"key"`
	File string `json:"file"`
	From string `json:"from"`
	To   string `json:"to"`
}

// skipView is one fix that was not applied.
type skipView struct {
	Key    string `json:"key"`
	Reason string `json:"reason"`
}

// choiceView is a finding with several candidates: left to the user.
type choiceView struct {
	Kind    string `json:"kind"`
	Harness string `json:"harness"`
	Tier    string `json:"tier"`
	Text    string `json:"text"`
}

// fixReport is the "fixes" member of the -json document.
type fixReport struct {
	Applied     []fixView    `json:"applied"`
	Skipped     []skipView   `json:"skipped"`
	NeedsChoice []choiceView `json:"needs_choice"`
}

// fix is one key to set to one value.
type fix struct {
	key, tier, harness string // key is the dotted config key
	from, to           string
}

// planFixes picks the fixes that are unambiguous: a better-model finding whose
// config key gets exactly one suggested model. A key with several different
// suggestions is never guessed: its findings go to the choices. Findings with
// no concrete key and value are not touched.
func planFixes(findings []doctor.Finding, settings []doctor.Setting) (fixes []fix, choices []choiceView) {
	byKey := map[string][]doctor.Finding{}
	var order []string
	for _, f := range findings {
		if f.Kind != doctor.KindBetterModel || f.Current == nil || f.Suggested == nil {
			continue
		}
		k := fmt.Sprintf("models.tiers.%s.%s", f.Tier, f.Harness)
		if _, ok := byKey[k]; !ok {
			order = append(order, k)
		}
		byKey[k] = append(byKey[k], f)
	}
	for _, k := range order {
		group := byKey[k]
		first := group[0]
		i := slices.IndexFunc(settings, func(s doctor.Setting) bool { return s.Key == k })
		same := !slices.ContainsFunc(group, func(f doctor.Finding) bool { return f.Suggested.ID != first.Suggested.ID })
		if !same || i < 0 {
			for _, f := range group {
				choices = append(choices, choiceView{string(f.Kind), f.Harness, f.Tier, f.Text})
			}
			continue
		}
		fixes = append(fixes, fix{
			key: k, tier: first.Tier, harness: first.Harness,
			from: settings[i].Model, to: fixValue(settings[i].Model, first.Suggested.ID),
		})
	}
	return fixes, choices
}

// fixValue writes the suggested canonical id "<provider>/<id>" the way the
// config wrote the current model: with the provider when it had one, else bare.
func fixValue(current, id string) string {
	if strings.Contains(current, "/") {
		return id
	}
	_, bare, _ := strings.Cut(id, "/")
	return bare
}

// fixSite is a place a fix may be written: a key path in a config file.
type fixSite struct {
	file string
	path []string
}

// fixSites are where the resolved origin of the key says it is set, best
// first; skip is the reason when the origin is not a config file.
func fixSites(res *config.Resolved, fx fix) (sites []fixSite, skip string) {
	origin, ok := res.Origin[fx.key]
	if !ok {
		return nil, "origin of the key unknown"
	}
	rel := []string{commandModels, "tiers", fx.tier, fx.harness}
	var prefix []string
	var files []string
	switch {
	case slices.Contains(res.Files, origin):
		files = []string{origin}
	case strings.HasPrefix(origin, "profile "):
		prefix = []string{"profiles", strings.TrimPrefix(origin, "profile ")}
		files = slices.Clone(res.Files)
	case strings.HasPrefix(origin, "os "):
		prefix = []string{"os", strings.TrimPrefix(origin, "os ")}
		files = slices.Clone(res.Files)
	default:
		return nil, fmt.Sprintf("set by %s, not a config file", origin)
	}
	// The highest precedence file is the last one read.
	slices.Reverse(files)
	for _, f := range files {
		sites = append(sites, fixSite{file: f, path: append(slices.Clone(prefix), rel...)})
	}
	return sites, ""
}

// fixFormat is the syntax of a config file, by extension as the loader does.
func fixFormat(path string) apply.Format {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".yaml", ".yml":
		return apply.YAML
	default:
		return apply.TOML
	}
}

// pendingFix is a fix with its edit computed: the diff to show, then Write.
type pendingFix struct {
	site         fixSite
	mode         fs.FileMode
	oldText, new string
}

// prepareFix reads the file the key is set in and computes the edit; skip is
// the reason when there is none.
func prepareFix(res *config.Resolved, fx fix) (p pendingFix, skip string) {
	sites, skip := fixSites(res, fx)
	if skip != "" {
		return p, skip
	}
	for _, s := range sites {
		if s.file == stdinPath {
			return p, "config read from stdin"
		}
		info, err := os.Lstat(s.file)
		switch {
		case err != nil:
			return p, fmt.Sprintf("cannot read %s: %v", s.file, err)
		case info.Mode()&fs.ModeSymlink != 0:
			return p, "config file is a symlink"
		case !info.Mode().IsRegular():
			return p, "config file is not a regular file"
		}
		data, err := os.ReadFile(s.file)
		if err != nil {
			return p, fmt.Sprintf("cannot read %s: %v", s.file, err)
		}
		text, err := apply.SetKey(string(data), fixFormat(s.file), s.path, fx.to)
		if errors.Is(err, apply.ErrNoKey) {
			continue
		}
		if err != nil {
			return p, fmt.Sprintf("cannot edit %s: %v", s.file, err)
		}
		return pendingFix{site: s, mode: info.Mode().Perm(), oldText: string(data), new: text}, ""
	}
	return p, "key not found in a config file"
}

// fixInteractive reports whether stdin and stderr are terminals, so a prompt
// can be answered. Deps.IsTTY, when set, answers for both.
func (d Deps) fixInteractive() bool {
	if d.IsTTY != nil {
		return d.IsTTY(d.Stderr)
	}
	f, ok := d.Stdin.(*os.File)
	return ok && term.IsTTY(f) && term.IsTTY(d.Stderr)
}

// doctorFix is doctor -fix: the report, then each single-candidate fix as a
// diff and a confirmation, then what is left. Diffs and prompts go to stderr
// in -json mode so stdout holds only the document.
func (d Deps) doctorFix(now func() time.Time, quiet, asJSON, dry, yes bool, cf *configFlags) int {
	note := func(format string, a ...any) {
		if !quiet {
			fmt.Fprintf(d.Stderr, format, a...)
		}
	}
	state, err := d.doctorCompute(now, note, cf)
	if err != nil {
		return d.fail("doctor", err)
	}
	st := term.NewStyle(d.Stdout, d.Getenv)
	if !asJSON && (!quiet || doctor.Loud(state.findings)) {
		renderDoctorKinds(d.Stdout, st, state.findings, state.meta, 0, state.kinds)
	}

	fixes, choices := planFixes(state.findings, state.settings)
	rep := fixReport{NeedsChoice: choices}
	shown := d.Stdout
	if asJSON {
		shown = d.Stderr
	}
	interactive := d.fixInteractive()
	in := bufio.NewReader(d.Stdin)
	for _, fx := range fixes {
		p, skip := prepareFix(state.res, fx)
		if skip == "" {
			fmt.Fprintf(shown, "\n%s", apply.DiffKey(p.site.file, fixFormat(p.site.file), p.site.path, p.oldText, p.new))
			skip = d.confirmFix(in, fx, p, dry, yes, interactive)
		}
		if skip != "" {
			rep.Skipped = append(rep.Skipped, skipView{fx.key, skip})
			continue
		}
		rep.Applied = append(rep.Applied, fixView{fx.key, p.site.file, fx.from, fx.to})
	}

	if len(rep.Applied) > 0 {
		if state, err = d.doctorCompute(now, note, cf); err != nil {
			return d.fail("doctor", err)
		}
	}
	code := 0
	if slices.ContainsFunc(rep.Skipped, func(s skipView) bool { return s.Reason == reasonChanged }) {
		code = exitFindings
	}
	if asJSON {
		doc := struct {
			Findings []doctor.Finding `json:"findings"`
			Fixes    fixReport        `json:"fixes"`
		}{nonNil(state.findings), rep.nonNil()}
		if err := writeJSON(d.Stdout, doc); err != nil {
			return d.fail("doctor", err)
		}
		return code
	}
	fmt.Fprintln(d.Stdout)
	renderFixes(d.Stdout, st, rep)
	if len(rep.Applied) > 0 {
		fmt.Fprintln(d.Stdout)
		renderDoctorKinds(d.Stdout, st, state.findings, "(remaining)", 0, state.kinds)
	}
	return code
}

// confirmFix asks whether to write p (yes skips the question) and writes it;
// the result is the reason it was not written, "" when it was.
func (d Deps) confirmFix(in *bufio.Reader, fx fix, p pendingFix, dry, yes, interactive bool) string {
	switch {
	case dry:
		return reasonDryRun
	case yes:
	case !interactive:
		return reasonNoTTY
	default:
		fmt.Fprintf(d.Stderr, "set %s to %s; apply? [y/N] ", fx.key, fx.to)
		line, _ := in.ReadString('\n')
		if ans := strings.ToLower(strings.TrimSpace(line)); ans != "y" && ans != answerYes {
			return reasonDeclined
		}
	}
	if err := apply.WriteFileIfUnchanged(p.site.file, []byte(p.new), p.mode, p.oldText); err != nil {
		if errors.Is(err, apply.ErrChanged) {
			d.fail("doctor -fix", fmt.Errorf("%s changed since it was read; run doctor -fix again", p.site.file))
			return reasonChanged
		}
		return err.Error()
	}
	return ""
}

// nonNil makes every list of the report print as [] when empty.
func (r fixReport) nonNil() fixReport {
	return fixReport{nonNil(r.Applied), nonNil(r.Skipped), nonNil(r.NeedsChoice)}
}

// renderFixes writes what -fix did: the applied and skipped fixes, then the
// findings that need the user's choice.
func renderFixes(w io.Writer, st term.Style, rep fixReport) {
	st.Section(w, "Fixes")
	if len(rep.Applied)+len(rep.Skipped) == 0 {
		fmt.Fprint(w, "  ")
		st.Empty(w, "no single-candidate fix")
	}
	for _, a := range rep.Applied {
		fmt.Fprintf(w, "    %s %s  %s → %s  %s%s%s\n", st.Glyph(term.OK), sanitize(a.Key), sanitize(a.From), sanitize(a.To), st.D, sanitize(a.File), st.O)
	}
	for _, s := range rep.Skipped {
		fmt.Fprintf(w, "    %s %s  %s%s%s\n", st.Glyph(term.Skip), sanitize(s.Key), st.D, sanitize(s.Reason), st.O)
	}
	if len(rep.NeedsChoice) == 0 {
		return
	}
	fmt.Fprintln(w)
	st.Section(w, "Needs your choice")
	for _, c := range rep.NeedsChoice {
		fmt.Fprintf(w, "    %s %s\n", st.Glyph(term.Info), sanitize(c.Text))
	}
}
