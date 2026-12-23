package core

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// CleanText replaces every character of s that is not printable with a
// space. That takes out control characters and escape sequences, and also
// the invisible ones that would reorder or hide the text around them
// (direction overrides, zero-width spaces, line and paragraph separators).
// It is for text read from a file in the store on its way to a terminal.
func CleanText(s string) string {
	return strings.Map(PrintableRune, s)
}

// PrintableRune is r, or a space when r is not printable. The zero-width
// joiner and non-joiner are kept: they move and hide nothing, and joined
// emoji and several scripts (Persian, Hindi) are misspelled without them.
func PrintableRune(r rune) rune {
	switch {
	case r == '\u200c' || r == '\u200d':
		return r
	case !unicode.IsPrint(r) || r == utf8.RuneError:
		return ' '
	}
	return r
}
