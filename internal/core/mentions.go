package core

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Mentions reports whether item names ref, the rule behind `ask list
// --mentions` and the `mentions` argument of `ask_list` (spec §3.4).
// ref is compared exactly and never interpreted or resolved. The item
// matches when ref
//   - equals its tracker_ref after trimming whitespace, or
//   - is an element of its blocks, or
//   - occurs in its title or body as a whole token: the character
//     immediately before and the one immediately after the occurrence,
//     where there is one, is not a letter, digit or underscore.
//
// An item never matches on its own id, so `--mentions=<its id>` finds the
// items that name it, not the item itself.
func Mentions(item *Item, ref string) bool {
	if ref == "" || ref == item.ID {
		return false
	}
	if item.TrackerRef != nil && strings.TrimSpace(*item.TrackerRef) == ref {
		return true
	}
	for _, b := range item.Blocks {
		if b == ref {
			return true
		}
	}
	return containsToken(item.Title, ref) || containsToken(item.Body, ref)
}

// MentionsAny is Mentions with OR across refs; no refs matches everything.
func MentionsAny(item *Item, refs []string) bool {
	if len(refs) == 0 {
		return true
	}
	for _, r := range refs {
		if Mentions(item, r) {
			return true
		}
	}
	return false
}

// containsToken reports whether tok occurs in s with no word character
// (letter, digit or underscore) adjoining it on either side.
func containsToken(s, tok string) bool {
	for from := 0; ; {
		i := strings.Index(s[from:], tok)
		if i < 0 {
			return false
		}
		start := from + i
		end := start + len(tok)
		if !isWordBefore(s, start) && !isWordAfter(s, end) {
			return true
		}
		// Advance one byte past this start; Index re-aligns on the next
		// occurrence, so landing mid-rune is harmless.
		from = start + 1
	}
}

func isWordBefore(s string, i int) bool {
	if i == 0 {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(s[:i])
	return isWordRune(r)
}

func isWordAfter(s string, i int) bool {
	if i >= len(s) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s[i:])
	return isWordRune(r)
}

func isWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}
