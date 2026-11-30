package cli

import (
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/giocaizzi/agents/internal/apply"
)

// Native rows (servers read from harness files) are redacted by an allowlist:
// files from a repository are untrusted and the shapes a secret can take in a
// URL or an arg cannot be enumerated, so only what is known to be harmless
// prints and everything else is hidden. A literal short secret given as a plain
// lowercase positional word cannot be detected in general.

// redactedURLMark stands in for a native URL that is not a plain
// scheme://host[:port]. It is not apply.RedactedMark.
const redactedURLMark = "«redacted url»"

var (
	urlLikeRE   = regexp.MustCompile(`(?i)^[a-z][a-z0-9+.-]*:/|^[a-z][a-z0-9+.-]*:[^/]*@`)
	longFlagRE  = regexp.MustCompile(`^--[A-Za-z0-9][A-Za-z0-9-]*$`)
	shortFlagRE = regexp.MustCompile(`^-[A-Za-z]$`)
	plainWordRE = regexp.MustCompile(`^(/|[a-z0-9])[a-z0-9._/-]*$`)
	scopedPkgRE = regexp.MustCompile(`^@[a-z0-9][a-z0-9._~-]*/[a-z0-9][a-z0-9._~-]*(@[a-z0-9._^~-]+)?$`)
	numberRE    = regexp.MustCompile(`^[0-9]{1,6}$`)
	hostnameRE  = regexp.MustCompile(`^[a-z0-9.-]{1,64}$`)
	hostPartRE  = regexp.MustCompile(`^[A-Za-z0-9._:\[\]-]+$`)
	digitRunRE  = regexp.MustCompile(`[0-9]{6,}`)
	hexRunRE    = regexp.MustCompile(`[0-9a-fA-F]{20,}`)
)

// oneOf reports v among the words of set.
func oneOf(v, set string) bool { return slices.Contains(strings.Fields(set), v) }

func segmentSep(r rune) bool { return strings.ContainsRune("/.+_-@", r) }
func labelSep(r rune) bool   { return r == '.' || r == ':' }

// safeBooleanFlag reports a flag that takes no value.
func safeBooleanFlag(f string) bool {
	switch f {
	case "-y", "--yes", "-q", "--quiet", "-v", "--verbose", "--stdio", "--debug", "--help", "-h",
		"--version", "--no-color", "--read-only", "--readonly",
		"-i", "-t", "-it", "-d", "--rm", "--interactive", "--tty", "--detach", "--init":
		return true
	}
	return false
}

// safeValueFlag reports a flag whose value prints when it passes that flag's
// check. Any other flag hides the arg that follows it.
func safeValueFlag(f string) bool {
	switch f {
	case "--port", "-p", "--host", "--transport", "--log-level", "--loglevel", "--mode", "--timeout":
		return true
	}
	return false
}

// safeFlagValue checks the value of a safe value flag against that flag's own
// shape; anything else is hidden.
func safeFlagValue(flag, v string, secrets apply.SecretSet) bool {
	if !clean(v, secrets) {
		return false
	}
	switch flag {
	case "--port", "-p", "--timeout":
		return numberRE.MatchString(v)
	case "--host":
		// An IPv6 zone is free text (fe80::1%anything): an address with one
		// is not shown.
		if a, err := netip.ParseAddr(v); err == nil {
			return a.Zone() == ""
		}
		return hostnameRE.MatchString(v) && !tokenHost(v)
	case "--transport":
		return oneOf(v, "stdio sse http streamable-http streamable_http websocket ws")
	case "--log-level", "--loglevel":
		return oneOf(v, "debug info warn warning error trace fatal silent")
	case "--mode":
		return oneOf(v, "dev prod production development test read-only readonly")
	}
	return false
}

// clean reports a word that holds no known secret.
func clean(w string, secrets apply.SecretSet) bool {
	return !secrets.Known(w) && secrets.Mask(w) == w
}

// nativeURL prints only scheme://host[:port], and only when raw is plainly
// that shape; anything else (userinfo, opaque or odd forms, lists, a scheme
// outside http, https, ws and wss, a secret or a token-like label in the host)
// prints as the fixed mark. Path, query and fragment never print.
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
	if err != nil || !oneOf(u.Scheme, "http https ws wss") || u.Opaque != "" || u.User != nil ||
		u.Host == "" || !hostPartRE.MatchString(u.Host) || tokenHost(u.Host) {
		return redactedURLMark
	}
	for _, part := range []string{u.Host, u.Hostname(), u.Port()} {
		if part != "" && !clean(part, secrets) {
			return redactedURLMark
		}
	}
	return u.Scheme + "://" + u.Host
}

// nativeCommand prints a command by the allowlist of a positional arg; a
// command that is a URL follows the URL rule.
func nativeCommand(cmd string, secrets apply.SecretSet) string {
	switch {
	case cmd == "":
		return ""
	case isURLLike(cmd):
		return nativeURL(cmd, secrets)
	case safeWord(cmd, secrets):
		return cmd
	}
	return apply.RedactedMark
}

// nativeType prints a transport type only when it is a known one.
func nativeType(t string, secrets apply.SecretSet) string {
	if t == "" || oneOf(t, "stdio http sse streamable-http streamable_http local remote ws websocket") && clean(t, secrets) {
		return t
	}
	return apply.RedactedMark
}

func isURLLike(a string) bool {
	return strings.Contains(a, "://") || urlLikeRE.MatchString(a)
}

// mixedRun reports a run that holds both a letter and a digit.
func mixedRun(run string) bool {
	return strings.ContainsFunc(run, unicode.IsDigit) && strings.ContainsFunc(run, unicode.IsLetter)
}

// tokenLike reports a word that looks like a credential: the whole word or
// any segment (split at / . + _ - @) of 16 or more characters that mixes
// letters and digits, a segment of 32 or more, a run of 6 or more digits in a
// word of 12 or more, or 20 or more hex digits.
func tokenLike(w string) bool {
	if len(w) >= 16 && mixedRun(w) || len(w) >= 12 && digitRunRE.MatchString(w) {
		return true
	}
	for _, seg := range strings.FieldsFunc(w, segmentSep) {
		if len(seg) >= 32 || len(seg) >= 16 && mixedRun(seg) || hexRunRE.MatchString(seg) {
			return true
		}
	}
	return false
}

// tokenHost applies tokenLike to a host and to each label of it (split at "."
// and ":"), and hides a long label with an upper-case letter (base64 shapes).
func tokenHost(h string) bool {
	if tokenLike(h) {
		return true
	}
	for _, l := range strings.FieldsFunc(h, labelSep) {
		if tokenLike(l) || len(l) >= 20 && strings.ContainsFunc(l, unicode.IsUpper) {
			return true
		}
	}
	return false
}

// safeWord reports a short plain word: a lower-case package name or path, a
// scoped npm package, or a number.
func safeWord(w string, secrets apply.SecretSet) bool {
	if !clean(w, secrets) {
		return false
	}
	switch {
	case numberRE.MatchString(w):
		return true
	case strings.Trim(w, "0123456789") == "": // a long number
		return false
	case len(w) <= 64 && plainWordRE.MatchString(w):
	case len(w) <= 100 && scopedPkgRE.MatchString(w):
	default:
		return false
	}
	return !tokenLike(w)
}

// isFlag reports a flag name: a double-dash name, exactly one letter after a
// single dash, or a listed single-dash flag. Any other single-dash arg may
// hold a value glued to the flag (-pSECRET) and is not a flag name.
func isFlag(a string) bool {
	if strings.HasPrefix(a, "--") {
		return longFlagRE.MatchString(a)
	}
	return shortFlagRE.MatchString(a) || safeBooleanFlag(a) || safeValueFlag(a)
}

// nativeArgs prints the args of a native server by allowlist: flag names, the
// values of known safe flags and short plain words; every other arg, and the
// arg after any other flag, prints as the redacted mark.
func nativeArgs(args []string, secrets apply.SecretSet) []string {
	out := make([]string, len(args))
	hide := false
	valueOf := "" // the safe value flag whose value comes next
	for i, a := range args {
		switch {
		case hide:
			out[i], hide = apply.RedactedMark, false
			continue
		case valueOf != "":
			out[i] = apply.RedactedMark
			if safeFlagValue(valueOf, a, secrets) {
				out[i] = a
			}
			valueOf = ""
			continue
		}
		switch {
		case isURLLike(a):
			out[i] = nativeURLArg(a, secrets)
		case isFlag(a):
			switch {
			case !clean(a, secrets) || tokenLike(a):
				out[i] = apply.RedactedMark
			case safeBooleanFlag(a):
				out[i] = a
			case safeValueFlag(a):
				out[i], valueOf = a, a
			default:
				out[i], hide = a, true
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
	if !ok || !longFlagRE.MatchString(name) || !clean(name, secrets) || tokenLike(name) {
		return apply.RedactedMark
	}
	return name + "=" + nativeURL(val, secrets)
}

// nativeInlineFlag prints --name=value: the value only for a safe flag and a
// value that passes its check. An arg that is not that shape (a single-dash
// flag with a glued value included) prints as the redacted mark.
func nativeInlineFlag(a string, secrets apply.SecretSet) string {
	name, val, ok := strings.Cut(a, "=")
	if !ok || !longFlagRE.MatchString(name) || !clean(name, secrets) || tokenLike(name) {
		return apply.RedactedMark
	}
	if safeValueFlag(name) && safeFlagValue(name, val, secrets) {
		return a
	}
	return name + "=" + apply.RedactedMark
}
