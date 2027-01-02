package i18n

import (
	"strings"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/internal/cldr"
)

// ListType is what FormatList joins a list's items with.
type ListType = cldr.ListType

const (
	// Conjunction joins with "and": "a, b, and c".
	Conjunction = cldr.Conjunction
	// Disjunction joins with "or": "a, b, or c".
	Disjunction = cldr.Disjunction
	// UnitList joins the quantities of one measure: "5 lb, 12 oz".
	UnitList = cldr.UnitList
)

// FormatList joins items in lang's way, by CLDR's list patterns: "a, b,
// and c" in English, "a, b und c" in German, "a、b和c" in Chinese, with
// Spanish's "e" and "u" and Hebrew's "ו-" where the next item asks for
// them, as ICU writes them. The patterns link only into an app that
// formats a list.
func FormatList(lang string, items []string, t ListType, w Width) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	start, middle, end, pair := cldr.ListPatterns(lang, t, w)
	if len(items) == 2 {
		return fillPattern(joint(lang, t, pair, items[1]), items[0], items[1])
	}
	last := len(items) - 1
	endPat := joint(lang, t, end, items[last])
	if sp0, sp1, sp2, ok := splitBinaryPattern(start); ok {
		if mp0, mp1, mp2, ok := splitBinaryPattern(middle); ok {
			if ep0, ep1, ep2, ok := splitBinaryPattern(endPat); ok {
				midCount := len(items) - 3
				total := len(sp0) + len(sp1) + len(sp2) +
					midCount*(len(mp0)+len(mp1)+len(mp2)) +
					len(ep0) + len(ep1) + len(ep2)
				for _, item := range items {
					total += len(item)
				}
				var b strings.Builder
				b.Grow(total)
				b.WriteString(sp0)
				b.WriteString(items[0])
				b.WriteString(sp1)
				for i := 1; i <= last-2; i++ {
					b.WriteString(mp0)
					b.WriteString(items[i])
					b.WriteString(mp1)
				}
				b.WriteString(ep0)
				b.WriteString(items[last-1])
				b.WriteString(ep1)
				b.WriteString(items[last])
				b.WriteString(ep2)
				for range midCount {
					b.WriteString(mp2)
				}
				b.WriteString(sp2)
				return b.String()
			}
		}
	}
	s := fillPattern(endPat, items[last-1], items[last])
	for i := last - 2; i >= 1; i-- {
		s = fillPattern(middle, items[i], s)
	}
	return fillPattern(start, items[0], s)
}

// splitBinaryPattern splits a CLDR binary pattern of the form "pre{0}mid{1}post"
// when {0} appears once before a single {1}.
func splitBinaryPattern(p string) (pre, mid, post string, ok bool) {
	pre, rest, ok := strings.Cut(p, "{0}")
	if !ok {
		return "", "", "", false
	}
	mid, post, ok = strings.Cut(rest, "{1}")
	if !ok {
		return "", "", "", false
	}
	if strings.Contains(pre, "{1}") || strings.Contains(mid, "{0}") || strings.Contains(post, "{0}") || strings.Contains(post, "{1}") {
		return "", "", "", false
	}
	return pre, mid, post, true
}

func asciiLowerByte(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

// joint returns pattern, the last joint of a list, as lang changes it
// for the item after it: Spanish's "y" is "e" before an "i" sound and its
// "o" is "u" before an "o" sound, and Hebrew's "ו" takes a hyphen before
// what is not Hebrew.
func joint(lang string, t ListType, pattern, next string) string {
	switch langBase(lang) {
	case "es":
		if len(next) == 0 {
			return pattern
		}
		c0 := asciiLowerByte(next[0])
		switch t {
		case Conjunction, UnitList:
			if c0 == 'i' || (c0 == 'h' && len(next) >= 2 && asciiLowerByte(next[1]) == 'i' &&
				(len(next) == 2 || (asciiLowerByte(next[2]) != 'a' && asciiLowerByte(next[2]) != 'e'))) {
				switch pattern {
				case "{0} y {1}":
					return "{0} e {1}"
				case "{0}, y {1}":
					return "{0}, e {1}"
				}
				return strings.Replace(pattern, " y ", " e ", 1)
			}
		case Disjunction:
			if c0 == 'o' || c0 == '8' ||
				(c0 == 'h' && len(next) >= 2 && asciiLowerByte(next[1]) == 'o') ||
				(c0 == '1' && len(next) >= 2 && next[1] == '1' && (len(next) == 2 || next[2] < '0' || next[2] > '9')) {
				switch pattern {
				case "{0} o {1}":
					return "{0} u {1}"
				case "{0}, o {1}":
					return "{0}, u {1}"
				}
				return strings.Replace(pattern, " o ", " u ", 1)
			}
		}
	case "he", "iw":
		if len(next) > 0 {
			r0, _ := utf8.DecodeRuneInString(next)
			if r0 < 0x05D0 || r0 > 0x05EA {
				switch pattern {
				case "{0} ו{1}":
					return "{0} ו-{1}"
				case "{0}, ו{1}":
					return "{0}, ו-{1}"
				}
				return strings.Replace(pattern, "ו{1}", "ו-{1}", 1)
			}
		}
	}
	return pattern
}
