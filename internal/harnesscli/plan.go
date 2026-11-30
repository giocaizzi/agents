package harnesscli

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/giocaizzi/agents/internal/config"
	"github.com/giocaizzi/agents/internal/finding"
)

// Action kinds.
const (
	KindInstall = "install"
	KindRemove  = "remove"
	KindForget  = "forget"  // drop a state entry whose CLI the user changed
	KindPresent = "present" // install asked for a CLI that is already there
	KindRefused = "refused" // remove asked for a CLI agents did not install
)

// Inputs is everything a plan depends on besides the probes and the state.
type Inputs struct {
	Selected []config.Harness // the harnesses the run covers
	Detected bool             // Selected came from auto-detection
	Narrowed bool             // Selected came from -harnesses or AGENTS_HARNESSES
	Enabled  bool             // install.enabled
	Prune    bool             // install.prune or apply -prune
	Methods  map[config.Harness]string
	GOOS     string
	Home     string
	Getenv   func(string) string
	Now      func() time.Time // clock of the state entries; nil means time.Now
}

// Env returns the path expansion environment.
func (in Inputs) Env() Env { return Env{GOOS: in.GOOS, Home: in.Home, Getenv: in.Getenv} }

// MethodFor returns the configured method of h, else the default of the OS.
func (in Inputs) MethodFor(h config.Harness) string {
	if m := in.Methods[h]; m != "" {
		return m
	}
	return Default(h, in.GOOS)
}

// Action is one step of a plan.
type Action struct {
	Kind    string
	Harness config.Harness
	Method  string
	Source  string // present: agents or user
	After   bool   // run after the file targets (prune)
}

// Phase returns the actions to run before the file targets (after false) or
// after them (after true), in order.
func Phase(actions []Action, after bool) []Action {
	return slices.DeleteFunc(slices.Clone(actions), func(a Action) bool { return a.After != after })
}

func statusOf(probes []Status, h config.Harness) Status {
	if i := slices.IndexFunc(probes, func(s Status) bool { return s.Harness == h }); i >= 0 {
		return probes[i]
	}
	return Status{Harness: h, Source: SourceMissing}
}

// PlanApply decides what apply does to the CLIs. Installs cover only the
// explicitly selected harnesses whose CLI is missing; prune removes state
// entries of harnesses that are not selected, nothing else.
func PlanApply(in Inputs, probes []Status, st *State) ([]Action, []finding.Finding) {
	var (
		actions []Action
		out     []finding.Finding
	)
	for _, h := range dedupe(in.Selected) {
		s := statusOf(probes, h)
		if s.Removing {
			out = append(out, pendingRemoval(h))
			continue
		}
		if s.InState && !s.Owned {
			actions = append(actions, Action{Kind: KindForget, Harness: h, Method: s.Recorded})
		}
		if s.Source != SourceMissing {
			continue
		}
		if !Installable(h) {
			out = append(out, finding.Note(string(h), "%s is an application agents only detects; install it yourself", h))
			continue
		}
		method := in.MethodFor(h)
		switch {
		case in.Detected:
			out = append(out, finding.Note(string(h), "%s CLI is missing; harnesses is auto-detected, so agents does not install it (list it in harnesses)", h))
		case !in.Enabled:
			out = append(out, finding.Note(string(h), "%s CLI is missing and install.enabled is false", h))
		case method == config.MethodNone:
			out = append(out, finding.Note(string(h), "%s CLI is missing and its install method is none", h))
		case !slices.Contains(Allowed(h, in.GOOS), method):
			out = append(out, notOffered(h, method, in.GOOS))
		default:
			actions = append(actions, Action{Kind: KindInstall, Harness: h, Method: method})
		}
	}
	if !in.Prune {
		return actions, out
	}
	switch {
	case in.Detected:
		return actions, append(out, finding.New("prune", "prune needs an explicit harnesses list"))
	case in.Narrowed:
		return actions, append(out, finding.New("prune", "prune is refused when -harnesses or AGENTS_HARNESSES narrows the run"))
	}
	for _, h := range st.Recorded() {
		if slices.Contains(in.Selected, h) {
			continue
		}
		s := statusOf(probes, h)
		kind := KindRemove
		if !s.Owned {
			kind = KindForget
		}
		actions = append(actions, Action{Kind: kind, Harness: h, Method: s.Recorded, After: true})
	}
	return actions, out
}

// PlanInstall plans an explicit `harness install`: every named harness,
// selected or not. method overrides the configured one for this run.
func PlanInstall(in Inputs, probes []Status, names []config.Harness, method string) ([]Action, []finding.Finding) {
	var (
		actions []Action
		out     []finding.Finding
	)
	for _, h := range dedupe(names) {
		if bad := checkName(h); bad != nil {
			out = append(out, *bad)
			continue
		}
		s := statusOf(probes, h)
		if s.Removing {
			out = append(out, pendingRemoval(h))
			continue
		}
		if s.InState && !s.Owned {
			actions = append(actions, Action{Kind: KindForget, Harness: h, Method: s.Recorded})
		}
		if s.Source != SourceMissing {
			actions = append(actions, Action{Kind: KindPresent, Harness: h, Source: s.Source})
			continue
		}
		m := method
		if m == "" {
			m = in.MethodFor(h)
		}
		switch {
		case m == config.MethodNone:
			out = append(out, finding.New(string(h), "method none installs nothing"))
		case !slices.Contains(Allowed(h, in.GOOS), m):
			out = append(out, notOffered(h, m, in.GOOS))
		default:
			actions = append(actions, Action{Kind: KindInstall, Harness: h, Method: m})
		}
	}
	return actions, out
}

// PlanRemove plans an explicit `harness remove`: only CLIs agents installed.
// A CLI found but not in the state is refused; a missing one is nothing to do.
func PlanRemove(probes []Status, names []config.Harness) ([]Action, []finding.Finding) {
	var (
		actions []Action
		out     []finding.Finding
	)
	for _, h := range dedupe(names) {
		if bad := checkName(h); bad != nil {
			out = append(out, *bad)
			continue
		}
		s := statusOf(probes, h)
		switch {
		case s.InState && s.Owned:
			actions = append(actions, Action{Kind: KindRemove, Harness: h, Method: s.Recorded})
		case s.InState:
			actions = append(actions, Action{Kind: KindForget, Harness: h, Method: s.Recorded})
		case s.Source == SourceUser || s.Source == SourceApp:
			actions = append(actions, Action{Kind: KindRefused, Harness: h, Source: s.Source})
		}
	}
	return actions, out
}

func pendingRemoval(h config.Harness) finding.Finding {
	return finding.New(string(h), "removal is unfinished; run agents harness remove %s before installing", h)
}

func checkName(h config.Harness) *finding.Finding {
	var f finding.Finding
	switch {
	case !h.Valid():
		f = finding.New(string(h), "unknown harness %q", h)
	case !Installable(h):
		f = finding.New(string(h), "%s is an application agents only detects", h)
	default:
		return nil
	}
	return &f
}

func notOffered(h config.Harness, method, goos string) finding.Finding {
	return finding.New("install.method."+string(h), "method %q is not offered for %s on %s (want one of %s)",
		method, h, goos, strings.Join(Allowed(h, goos), ", "))
}

func dedupe(hs []config.Harness) []config.Harness {
	var out []config.Harness
	for _, h := range hs {
		if !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	return out
}

// String renders an action for logs and test failures.
func (a Action) String() string {
	return fmt.Sprintf("%s %s %s", a.Kind, a.Harness, a.Method)
}
