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
// the whole userinfo, every query value and the fragment. A string that
// does not parse as a URL with a scheme is only masked with secrets.
func redactNativeURL(raw string, secrets apply.SecretSet) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return secrets.Mask(raw)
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
		parts := strings.Split(rawQuery, "&")
		for i, p := range parts {
			if k, _, ok := strings.Cut(p, "="); ok {
				parts[i] = k + "=" + apply.RedactedMark
			}
		}
		out += "?" + strings.Join(parts, "&")
	}
	return secrets.Mask(out)
}

// secretFlagName reports whether arg is a flag whose name suggests a secret,
// and whether it carries its value (--name=value).
func secretFlagName(arg string) (inline, ok bool) {
	if !strings.HasPrefix(arg, "-") {
		return false, false
	}
	name, _, inline := strings.Cut(strings.TrimLeft(arg, "-"), "=")
	lower := strings.ToLower(name)
	for _, w := range secretWords() {
		if strings.Contains(lower, w) {
			return inline, true
		}
	}
	return false, false
}

// redactNativeArgs masks args with secrets, then hides the value of flags
// whose name suggests a secret. A literal secret in a positional argument
// cannot be detected in general.
func redactNativeArgs(args []string, secrets apply.SecretSet) []string {
	out := make([]string, len(args))
	redactNext := false
	for i, a := range args {
		if redactNext && !strings.HasPrefix(a, "-") {
			out[i], redactNext = apply.RedactedMark, false
			continue
		}
		redactNext = false
		inline, ok := secretFlagName(a)
		switch {
		case ok && inline:
			flag, _, _ := strings.Cut(a, "=")
			out[i] = flag + "=" + apply.RedactedMark
		case ok:
			out[i], redactNext = a, true
		default:
			out[i] = secrets.Mask(a)
		}
	}
	return out
}
