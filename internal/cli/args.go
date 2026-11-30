package cli

import (
	"flag"
	"strings"
)

// parseInterspersed parses args with fs, accepting flags before, between and
// after positional arguments. "--" ends the flags, a lone "-" is positional,
// and a non-boolean flag takes the next token as its value even when that
// starts with "-". Unknown flags are left for fs.Parse to reject. The
// positional arguments keep their order and are available through fs.Args.
func parseInterspersed(fs *flag.FlagSet, args []string) error {
	var flags, positional []string
	for rest := args; len(rest) > 0; {
		a := rest[0]
		rest = rest[1:]
		if a == "--" {
			positional = append(positional, rest...)
			break
		}
		if len(a) < 2 || a[0] != '-' {
			positional = append(positional, a)
			continue
		}
		flags = append(flags, a)
		name := strings.TrimLeft(a, "-")
		if strings.Contains(name, "=") {
			continue
		}
		f := fs.Lookup(name)
		if f == nil {
			continue
		}
		if b, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
			continue
		}
		if len(rest) == 0 {
			return fs.Parse(flags) //nolint:wrapcheck // reports the missing value
		}
		flags = append(flags, rest[0])
		rest = rest[1:]
	}
	if len(positional) > 0 {
		flags = append(flags, "--")
		flags = append(flags, positional...)
	}
	return fs.Parse(flags) //nolint:wrapcheck // callers match flag.ErrHelp and print the parser's message
}
