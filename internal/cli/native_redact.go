package cli

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/giocaizzi/agents/internal/apply"
)

// Native rows (servers read from harness files) are redacted by an allowlist:
// files from a repository are untrusted and the shapes a secret can take in a
// URL or an arg cannot be enumerated, so only what is known to be harmless
// prints and everything else is hidden.

// redactedURLMark stands in for a native URL that is not a plain
// scheme://host[:port]. It is not apply.RedactedMark.
const redactedURLMark = "«redacted url»"

var (
	urlLikeRE   = regexp.MustCompile(`(?i)^[a-z][a-z0-9+.-]*:/|^[a-z][a-z0-9+.-]*:[^/]*@`)
	flagRE      = regexp.MustCompile(`^--?[A-Za-z0-9][A-Za-z0-9-]*$`)
	safeWordRE  = regexp.MustCompile(`^[A-Za-z0-9._/+-]{1,64}$`)
	scopedPkgRE = regexp.MustCompile(`^@[a-z0-9][a-z0-9._~-]*/[a-z0-9][a-z0-9._~-]*(@[A-Za-z0-9._^~-]+)?$`)
	schemeRE    = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*$`)
	hostRE      = regexp.MustCompile(`^[A-Za-z0-9._:\[\]-]+$`)
)

// safeBooleanFlag reports a flag that takes no value.
func safeBooleanFlag(f string) bool {
	switch f {
	case "-y", "--yes", "-q", "--quiet", "-v", "--verbose", "--stdio", "--debug", "--help", "-h",
		"--version", "--no-color", "--read-only", "--readonly":
		return true
	}
	return false
}

// safeValueFlag reports a flag whose value prints when it is a safe word. Any
// other flag hides the arg that follows it.
func safeValueFlag(f string) bool {
	switch f {
	case "--port", "-p", "--host", "--transport", "--log-level", "--loglevel", "--mode", "--timeout":
		return true
	}
	return false
}

// nativeURL prints only scheme://host[:port], and only when raw is plainly
// that shape; anything else (userinfo, opaque or odd forms, lists, a secret in
// the host) prints as the fixed mark. Path, query and fragment never print.
func nativeURL(raw string, secrets apply.SecretSet) string {
	if raw == "" {
		return ""
	}
	if strings.ContainsFunc(raw, unicode.IsSpace) || strings.ContainsAny(raw, `\,@`) ||
		strings.Count(raw, "://") != 1 {
		return redactedURLMark
	}
	if _, rest, _ := strings.Cut(raw, "://"); strings.HasPrefix(rest, "/") {
		return redactedURLMark
	}
	u, err := url.Parse(raw)
	if err != nil || !schemeRE.MatchString(u.Scheme) || u.Opaque != "" || u.User != nil ||
		u.Host == "" || !hostRE.MatchString(u.Host) {
		return redactedURLMark
	}
	for _, part := range []string{u.Host, u.Hostname(), u.Port()} {
		if part != "" && (secrets.Known(part) || secrets.Mask(part) != part) {
			return redactedURLMark
		}
	}
	return u.Scheme + "://" + u.Host
}

// nativeCommand prints a command with its secrets masked; a command that is a
// URL prints as one.
func nativeCommand(cmd string, secrets apply.SecretSet) string {
	if isURLLike(cmd) {
		return nativeURL(cmd, secrets)
	}
	return secrets.Mask(cmd)
}

func isURLLike(a string) bool {
	return strings.Contains(a, "://") || urlLikeRE.MatchString(a)
}

func isTokenRune(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-'
}

// mixedRun reports a run that holds both a letter and a digit.
func mixedRun(run string) bool {
	return strings.ContainsFunc(run, unicode.IsDigit) && strings.ContainsFunc(run, unicode.IsLetter)
}

// tokenLike reports a word that looks like a credential: a long run of
// letters, digits, "_" and "-" (split at every other character) that mixes
// letters and digits, or any run of 32 or more.
func tokenLike(w string) bool {
	for _, run := range strings.FieldsFunc(w, func(r rune) bool { return !isTokenRune(r) }) {
		if len(run) >= 32 || len(run) >= 20 && mixedRun(run) {
			return true
		}
	}
	return false
}

// safeWord reports a short plain word: a package name, a path, a number.
func safeWord(w string, secrets apply.SecretSet) bool {
	switch {
	case safeWordRE.MatchString(w) && !strings.HasPrefix(w, "-"):
	case len(w) <= 100 && scopedPkgRE.MatchString(w):
	default:
		return false
	}
	return !tokenLike(w) && !secrets.Known(w) && secrets.Mask(w) == w
}

// nativeArgs prints the args of a native server by allowlist: flag names, the
// values of known safe flags and short plain words; every other arg, and the
// arg after any other flag, prints as the redacted mark.
func nativeArgs(args []string, secrets apply.SecretSet) []string {
	const (
		none = iota
		hide
		safeValue
	)
	out := make([]string, len(args))
	pending := none
	for i, a := range args {
		switch pending {
		case hide:
			out[i], pending = apply.RedactedMark, none
			continue
		case safeValue:
			pending = none
			if safeWord(a, secrets) {
				out[i] = a
			} else {
				out[i] = apply.RedactedMark
			}
			continue
		}
		switch {
		case isURLLike(a):
			out[i] = nativeURLArg(a, secrets)
		case flagRE.MatchString(a):
			switch {
			case secrets.Mask(a) != a || tokenLike(a):
				out[i] = apply.RedactedMark
			case safeBooleanFlag(a):
				out[i] = a
			case safeValueFlag(a):
				out[i], pending = a, safeValue
			default:
				out[i], pending = a, hide
			}
		case strings.HasPrefix(a, "-"):
			out[i] = nativeInlineFlag(a, secrets)
		case safeWord(a, secrets):
			out[i] = a
		default:
			out[i] = apply.RedactedMark
		}
	}
	return out
}

// nativeURLArg prints a URL-like arg: the URL, or the value of --flag=URL.
func nativeURLArg(a string, secrets apply.SecretSet) string {
	if !strings.HasPrefix(a, "-") {
		return nativeURL(a, secrets)
	}
	name, val, ok := strings.Cut(a, "=")
	if !ok || !flagRE.MatchString(name) || secrets.Mask(name) != name || tokenLike(name) {
		return apply.RedactedMark
	}
	return name + "=" + nativeURL(val, secrets)
}

// nativeInlineFlag prints --name=value: the value only for a safe flag and a
// safe word. An arg that is not that shape prints as the redacted mark.
func nativeInlineFlag(a string, secrets apply.SecretSet) string {
	name, val, ok := strings.Cut(a, "=")
	if !ok || !flagRE.MatchString(name) || secrets.Mask(name) != name || tokenLike(name) {
		return apply.RedactedMark
	}
	if safeValueFlag(name) && safeWord(val, secrets) {
		return a
	}
	return name + "=" + apply.RedactedMark
}
