package cli

import (
	"net/url"
	"strings"

	"github.com/giocaizzi/agents/internal/apply"
)

// secretWords are the substrings (case-insensitive) of a flag name that mark
// its value as a credential.
func secretWords() []string {
	return []string{"key", "token", "secret", "password", "passwd", "pwd", "auth", "credential", "bearer", "apikey", "api-key", "api_key"}
}

// redactNativeURL hides what a URL carries as a credential by its structure:
// the whole userinfo, every query part and the fragment. A URL that does not
// parse, or parses as an opaque form, goes through a hand redactor, so no
// raw string passes through.
func redactNativeURL(raw string, secrets apply.SecretSet) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Opaque != "" {
		return secrets.Mask(redactURLByHand(raw))
	}
	// The whole userinfo is a credential: a token often stands in the user
	// name position (https://TOKEN@host), not only after a colon.
	hasUser := u.User != nil
	rawQuery := u.RawQuery
	u.User, u.RawQuery, u.ForceQuery, u.Fragment, u.RawFragment = nil, "", false, "", ""
	out := u.String()
	if hasUser {
		if i := strings.Index(out, "//"); i >= 0 {
			out = out[:i+2] + apply.RedactedMark + "@" + out[i+2:]
		}
	}
	if rawQuery != "" {
		out += "?" + redactQuery(rawQuery)
	}
	return secrets.Mask(out)
}

// redactQuery keeps the keys of a query and hides every value; a part without
// "=" is hidden whole.
func redactQuery(q string) string {
	parts := strings.Split(q, "&")
	for i, p := range parts {
		if k, _, ok := strings.Cut(p, "="); ok {
			parts[i] = k + "=" + apply.RedactedMark
		} else {
			parts[i] = apply.RedactedMark
		}
	}
	return strings.Join(parts, "&")
}

// schemeEnd returns the index just after the scheme separator of raw ("://",
// or "scheme:" for an opaque form), or 0 when there is none.
func schemeEnd(raw string) int {
	if i := strings.Index(raw, "://"); i > 0 {
		return i + 3
	}
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
		case i > 0 && (c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.'):
		case c == ':' && i > 0:
			return i + 1
		default:
			return 0
		}
	}
	return 0
}

// redactURLByHand redacts without parsing: everything between the scheme
// separator and the last "@" of the head, every query part, and the fragment.
func redactURLByHand(raw string) string {
	if i := strings.Index(raw, "#"); i >= 0 {
		raw = raw[:i]
	}
	query, hasQuery := "", false
	if i := strings.Index(raw, "?"); i >= 0 {
		raw, query, hasQuery = raw[:i], raw[i+1:], true
	}
	start := schemeEnd(raw)
	if at := strings.LastIndex(raw[start:], "@"); at >= 0 {
		raw = raw[:start] + apply.RedactedMark + raw[start+at:]
	}
	if hasQuery {
		raw += "?" + redactQuery(query)
	}
	return raw
}

// secretFlagName reports whether arg is a flag whose name suggests a secret,
// and whether it carries its value (--name=value).
func secretFlagName(arg string) (inline, ok bool) {
	if !strings.HasPrefix(arg, "-") {
		return false, false
	}
	name, _, inline := strings.Cut(strings.TrimLeft(arg, "-"), "=")
	return inline, hasSecretWord(name)
}

func hasSecretWord(name string) bool {
	lower := strings.ToLower(name)
	for _, w := range secretWords() {
		if strings.Contains(lower, w) {
			return true
		}
	}
	return false
}

func isHeaderFlag(flag string) bool {
	return flag == "--header" || flag == "-H"
}

// redactHeader keeps the name of a "Name: value" header and hides the value
// when the name is a credential; a value without a colon is hidden whole.
func redactHeader(h string, secrets apply.SecretSet) string {
	name, _, ok := strings.Cut(h, ":")
	if !ok {
		return apply.RedactedMark
	}
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "authorization", "proxy-authorization", "cookie":
		return name + ": " + apply.RedactedMark
	}
	if hasSecretWord(name) {
		return name + ": " + apply.RedactedMark
	}
	return redactArgURLs(h, secrets)
}

// redactArgURLs redacts a URL inside an arg: the whole token when it starts
// with a scheme, else from the scheme start (after "--flag=" or in the middle).
func redactArgURLs(a string, secrets apply.SecretSet) string {
	i := strings.Index(a, "://")
	if i < 0 {
		return secrets.Mask(a)
	}
	start := i
	for start > 0 {
		c := a[start-1]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.' {
			start--
			continue
		}
		break
	}
	return secrets.Mask(a[:start]) + redactNativeURL(a[start:], secrets)
}

// redactNativeArgs masks args with secrets, hides URL credentials, NAME=VALUE
// assignments with a secret-like name, header values and the value of flags
// whose name suggests a secret. Another literal secret in a positional
// argument cannot be detected in general.
func redactNativeArgs(args []string, secrets apply.SecretSet) []string {
	out := make([]string, len(args))
	redactNext, headerNext := false, false
	for i, a := range args {
		switch {
		case headerNext:
			out[i], headerNext = redactHeader(a, secrets), false
			continue
		case redactNext && !strings.HasPrefix(a, "-"):
			out[i], redactNext = apply.RedactedMark, false
			continue
		}
		redactNext = false
		out[i] = redactNativeArg(a, secrets, &redactNext, &headerNext)
	}
	return out
}

func redactNativeArg(a string, secrets apply.SecretSet, redactNext, headerNext *bool) string {
	if strings.HasPrefix(a, "-") {
		flag, val, inlineVal := strings.Cut(a, "=")
		if sp := strings.Index(a, " "); sp > 0 && (!inlineVal || sp < len(flag)) {
			// flag and value in one arg: "--token secret"
			flag, val = a[:sp], a[sp+1:]
			switch {
			case isHeaderFlag(flag):
				return flag + " " + redactHeader(val, secrets)
			case hasSecretWord(strings.TrimLeft(flag, "-")):
				return flag + " " + apply.RedactedMark
			}
			return redactArgURLs(a, secrets)
		}
		switch {
		case isHeaderFlag(flag) && inlineVal:
			return flag + "=" + redactHeader(val, secrets)
		case isHeaderFlag(flag):
			*headerNext = true
			return a
		}
		if inline, ok := secretFlagName(a); ok {
			if inline {
				return flag + "=" + apply.RedactedMark
			}
			*redactNext = true
			return a
		}
		return redactArgURLs(a, secrets)
	}
	if name, _, ok := strings.Cut(a, "="); ok && hasSecretWord(name) {
		return name + "=" + apply.RedactedMark
	}
	return redactArgURLs(a, secrets)
}
