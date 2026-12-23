// Package cli — shared handling of a verb's positional arguments: sorting
// flags from positionals, and refusing more positionals than the verb takes.
package cli

import (
	"flag"
	"fmt"
	"os"
	"strings"
)

// reorderFlagsFirst lets users invoke commands in either order:
//
//	ask resolve <id> --note "x"
//	ask resolve --note "x" <id>
//
// Go's stdlib flag package stops parsing flags at the first positional, so
// the flags of fs, each with its value, are moved to the front and the
// positionals follow a `--`. Which token is a flag's value is decided as
// flag.Parse decides it: a boolean flag takes none, any other flag without
// an `=` takes the next token, whatever that looks like. So after parsing,
// fs.Args() is exactly the positionals the user typed, in order. A `--` in
// args ends the flags; everything after it is positional.
func reorderFlagsFirst(fs *flag.FlagSet, args []string) []string {
	flags := make([]string, 0, len(args)+1)
	var positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if len(a) < 2 || a[0] != '-' {
			positional = append(positional, a)
			continue
		}
		flags = append(flags, a)
		if takesNextToken(fs, a) {
			if i+1 == len(args) {
				// No value: let the parser say so, rather than hand it
				// the `--` below as one.
				return flags
			}
			i++
			flags = append(flags, args[i])
		}
	}
	return append(append(flags, "--"), positional...)
}

// lookupFlag returns the flag of fs that token names, or nil, and whether
// the token carries its value (`--name=value`).
func lookupFlag(fs *flag.FlagSet, token string) (f *flag.Flag, hasValue bool) {
	name := strings.TrimPrefix(strings.TrimPrefix(token, "-"), "-")
	name, _, hasValue = strings.Cut(name, "=")
	return fs.Lookup(name), hasValue
}

func isBoolFlag(f *flag.Flag) bool {
	b, ok := f.Value.(interface{ IsBoolFlag() bool })
	return ok && b.IsBoolFlag()
}

// takesNextToken reports whether token is a flag of fs whose value is the
// token after it.
func takesNextToken(fs *flag.FlagSet, token string) bool {
	f, hasValue := lookupFlag(fs, token)
	return f != nil && !hasValue && !isBoolFlag(f)
}

// refuseExtraArgs reports whether the parsed fs holds more positionals than
// the max its verb takes, and names one on stderr if so; the verb then
// returns 2, before it reads or writes anything. raw is the verb's
// arguments as typed.
func refuseExtraArgs(fs *flag.FlagSet, raw []string, max int) bool {
	if fs.NArg() <= max {
		return false
	}
	extra := fs.Arg(max)
	// `--json true` is the likely mistake: the flag is already on and
	// "true" is a positional. Name that one, even when it came first.
	value, flagToken := strayBoolValue(fs, raw)
	if flagToken != "" && max > 0 {
		extra = value
	}
	hint := ""
	if flagToken != "" && value == extra {
		hint = fmt.Sprintf(" (write %s=%s)", flagToken, value)
	}
	printUnexpectedArg(fs.Name(), extra, hint)
	return true
}

func printUnexpectedArg(verb, arg, hint string) {
	fmt.Fprintf(os.Stderr, "ask %s: unexpected argument %q%s\n", verb, cleanText(arg), hint)
}

// strayBoolValue finds the first "true" or "false" typed as a separate word
// after a boolean flag, and that flag as typed.
func strayBoolValue(fs *flag.FlagSet, raw []string) (value, flagToken string) {
	for i := 0; i+1 < len(raw) && raw[i] != "--"; i++ {
		a, next := raw[i], raw[i+1]
		if len(a) < 2 || a[0] != '-' {
			continue
		}
		if takesNextToken(fs, a) {
			i++
			continue
		}
		f, hasValue := lookupFlag(fs, a)
		if f != nil && !hasValue && (next == "true" || next == "false") {
			return next, a
		}
	}
	return "", ""
}
