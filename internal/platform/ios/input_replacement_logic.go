package ios

import (
	"unicode"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// textReplacement is a word, was, at start in UTF-16 units, that the keyboard put now in place of.
type textReplacement struct {
	start    int
	was, now string
}

// endsAt reports whether inserting text in place of length UTF-16 units at location is the key that ended the word: one that is no part of a word, right after the replacement.
func (p textReplacement) endsAt(location, length int, text string) bool {
	r, n := utf8.DecodeRuneInString(text)
	return p.was != "" && length == 0 && location == p.start+driver.UTF16Len(p.now) && n > 0 && n == len(text) && !unicode.In(r, unicode.L, unicode.M, unicode.N)
}

// textAt is the length UTF-16 units of s from start.
func textAt(s string, start, length int) string {
	return s[driver.UTF16Offset(s, start):driver.UTF16Offset(s, start+length)]
}
