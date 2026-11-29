package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/giocaizzi/agents/internal/catalog"
	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/doctor"
	"github.com/giocaizzi/agents/internal/term"
	usg "github.com/giocaizzi/agents/internal/usage"
)

// doctorBudget bounds one doctor run.
const doctorBudget = 2 * time.Second

// quietLines caps the loud lines of -q output (the apply hook).
const quietLines = 5

func (d Deps) runDoctor(args []string) int {
	return d.runDoctorBudget(args, time.Now, doctorBudget)
}

// doctorRun is what one doctor run wrote: it prints only if it finished in time.
type doctorRun struct {
	out, err bytes.Buffer
	code     int
}

// runDoctorBudget is runDoctor with the clock and the time budget injected.
func (d Deps) runDoctorBudget(args []string, now func() time.Time, budget time.Duration) int {
	flags := d.newFlags("doctor")
	quiet := flags.Bool("q", false, "print nothing when there is nothing to report")
	asJSON := flags.Bool("json", false, "print the findings as JSON")
	fix := flags.Bool("fix", false, "apply the single-candidate fixes, asking before each")
	dry := flags.Bool("n", false, "with -fix, show the diffs and write nothing")
	yes := flags.Bool("yes", false, "with -fix, apply every single-candidate fix without asking")
	cf := addConfigFlags(flags)
	if err := parseInterspersed(flags, args); err != nil {
		return d.parseFailure(flags, err)
	}
	if *yes && !*fix {
		return d.usageFail("doctor", errors.New("-yes needs -fix"), "doctor", flags)
	}
	if *dry && !*fix {
		return d.usageFail("doctor", errors.New("-n needs -fix"), "doctor", flags)
	}
	if *fix {
		// Prompts must not run against the time budget, so -fix is not buffered.
		return d.doctorFix(now, *quiet, *asJSON, *dry, *yes, cf)
	}

	// The worker owns its buffers and hands them over on done; after an
	// overrun nothing reads them. It only reads files that cannot block
	// (readRegular), so it ends on its own.
	done := make(chan *doctorRun, 1)
	go func() {
		done <- d.doctorWork(now, *quiet, *asJSON, cf)
	}()
	timer := time.NewTimer(budget)
	defer timer.Stop()
	select {
	case r := <-done:
		_, _ = io.Copy(d.Stdout, &r.out)
		_, _ = io.Copy(d.Stderr, &r.err)
		return r.code
	case <-timer.C:
		if !*quiet {
			fmt.Fprintf(d.Stderr, "doctor: timed out after %s\n", budget)
		}
		return 0
	}
}

// doctorWork loads the inputs, runs the checks and renders into a doctorRun.
func (d Deps) doctorWork(now func() time.Time, quiet, asJSON bool, cf *configFlags) *doctorRun {
	r := &doctorRun{}
	fail := func(err error) *doctorRun {
		fmt.Fprintf(&r.err, "doctor: %v\n", err)
		r.code = 1
		return r
	}
	note := func(format string, a ...any) {
		if !quiet {
			fmt.Fprintf(&r.err, format, a...)
		}
	}

	st, err := d.doctorCompute(now, note, cf)
	if err != nil {
		return fail(err)
	}
	findings, meta := st.findings, st.meta

	switch {
	case asJSON:
		if err := writeDoctorJSON(&r.out, findings); err != nil {
			return fail(err)
		}
	case quiet && !doctor.Loud(findings):
	default:
		limit := 0
		if quiet {
			limit = quietLines
		}
		renderDoctorKinds(&r.out, term.NewStyle(d.Stdout, d.Getenv), findings, meta, limit, st.kinds)
	}
	return r
}

// doctorState is what one run of the checks found.
type doctorState struct {
	res      *config.Resolved
	settings []doctor.Setting
	findings []doctor.Finding
	meta     string            // the dim text after the title
	kinds    map[string]string // provider kind label of each checked harness
}

// doctorCompute loads the inputs and runs the checks; note reports what it
// ignored (a bad catalog or cache).
func (d Deps) doctorCompute(now func() time.Time, note func(string, ...any), cf *configFlags) (*doctorState, error) {
	cfg, err := d.loadConfig(cf)
	if err != nil {
		return nil, err
	}
	cat, _, err := d.loadCatalog(cfg, "", false)
	if err != nil {
		note("doctor: ignoring model catalog: %v\n", err)
	}
	path := filepath.Join(cfg.Dirs.Cache, usageCacheFile)
	at := now()

	cached, cacheErr := readUsageCache(path)
	if cacheErr != nil {
		note("doctor: ignoring usage cache: %v\n", cacheErr)
	}
	snaps := cached.Snapshots
	haveUsage := !cached.WrittenAt.IsZero()
	meta := "(no usage data; run agents usage)"
	if haveUsage {
		meta = "(usage from " + usg.HumanDuration(at.Sub(cached.WrittenAt)) + " ago; run agents usage to refresh)"
	}
	clean := make([]usg.Snapshot, len(snaps))
	for i, s := range snaps {
		clean[i] = sanitized(s)
	}

	var harnesses []string
	for _, h := range cfg.Harnesses {
		if slices.Contains(doctorHarnesses(), string(h)) {
			harnesses = append(harnesses, string(h))
		}
	}
	if len(harnesses) == 0 {
		harnesses = snapshotHarnesses(clean)
	}
	harnesses = orderHarnesses(harnesses)
	settings := doctor.Settings(cfg.Config, harnesses)
	findings := doctor.Check(doctor.Input{
		Catalog:   cat,
		Settings:  settings,
		Harnesses: harnesses,
		Snapshots: clean,
		HaveUsage: haveUsage,
		Now:       at,
	})
	if slices.Contains(harnesses, harnessOMP) {
		findings = append(findings, ompRoleFindings(cat, ompRoleRows(cfg))...)
	}
	return &doctorState{res: cfg, settings: settings, findings: findings, meta: meta, kinds: kindLabels(cat, &cfg.Config, harnesses)}, nil
}

// writeDoctorJSON writes {"findings": [...]}, an empty list as [].
func writeDoctorJSON(w io.Writer, findings []doctor.Finding) error {
	return writeJSON(w, struct {
		Findings []doctor.Finding `json:"findings"`
	}{nonNil(findings)})
}

// snapshotHarnesses is the union of the snapshots' harnesses.
func snapshotHarnesses(snaps []usg.Snapshot) []string {
	var out []string
	for _, s := range snaps {
		for _, h := range s.Harnesses {
			if h != "" && !slices.Contains(out, h) {
				out = append(out, h)
			}
		}
	}
	return out
}

// doctorHarnesses are the harnesses doctor advises on, in display order.
func doctorHarnesses() []string {
	return []string{harnessClaude, harnessCopilot, harnessCodex, harnessAntigravity, harnessOpencode, harnessPi, harnessOMP}
}

// orderHarnesses sorts harnesses into display order: the known ones in
// harnessOrder, then the others alphabetically.
func orderHarnesses(hs []string) []string {
	known := doctorHarnesses()
	rank := func(h string) int {
		if i := slices.Index(known, h); i >= 0 {
			return i
		}
		return len(known)
	}
	out := slices.Clone(hs)
	slices.SortStableFunc(out, func(a, b string) int {
		if c := rank(a) - rank(b); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	return out
}

// The roles that inherit default and are priced like it.
const (
	ompRoleSmol   = "smol"
	ompRoleCommit = "commit"
)

// ompRoleFindings are the OMP role findings: one info finding listing the
// unset roles, which fall back, and a warning when smol or commit is unset
// while default is a model the catalog prices above the median, since they
// inherit it.
func ompRoleFindings(cat catalog.Catalog, roles []ompRole) []doctor.Finding {
	var unset []string
	var def string
	for _, r := range roles {
		switch {
		case r.Role == "default":
			def = r.Value
		case r.Value == "":
			unset = append(unset, r.Role)
		}
	}
	if len(unset) == 0 {
		return nil
	}
	out := make([]doctor.Finding, 1, 2)
	out[0] = doctor.Finding{
		Level: doctor.LevelInfo, Kind: doctor.KindOMPRoles, Harness: harnessOMP,
		Text: "omp roles unset, so they fall back: " + strings.Join(unset, ", "),
		Fix:  "agents harness show omp",
	}
	id, _, ok := doctor.LookupModel(cat, def)
	if def == "" || !ok || !doctor.AboveMedianPrice(cat, id) {
		return out
	}
	var inherit []string
	for _, r := range []string{ompRoleSmol, ompRoleCommit} {
		if slices.Contains(unset, r) {
			inherit = append(inherit, r)
		}
	}
	if len(inherit) == 0 {
		return out
	}
	return append(out, doctor.Finding{
		Level: doctor.LevelWarn, Kind: doctor.KindOMPRoles, Harness: harnessOMP,
		Text: fmt.Sprintf("omp %s unset: they inherit default %s, priced above the catalog median", strings.Join(inherit, " and "), def),
		Fix:  "set a cheaper smol model in omp",
	})
}
