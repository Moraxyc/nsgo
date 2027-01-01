package i18n

import (
	"strings"

	"github.com/nsgo-dev/nsgo/internal/cldr"
)

// Width is how long FormatUnit, FormatRelativeTime and FormatList write
// units, relative times and the joints of lists, as Intl's long, short
// and narrow styles. Its zero value is LongWidth.
type Width = cldr.Width

const (
	// LongWidth writes words: "3 hours", "in 3 hours", "a, b, and c".
	LongWidth = cldr.LongWidth
	// ShortWidth abbreviates: "3 hr", "in 3 hr.", "a, b, & c".
	ShortWidth = cldr.ShortWidth
	// NarrowWidth is shortest: "3h", "in 3h", "a, b, c".
	NarrowWidth = cldr.NarrowWidth
)

// FormatUnit writes n of unit in lang's words, by CLDR's unit patterns:
// "3 hours", "3 Stunden", "3小时", as FormatNumber writes the number and
// in the plural form its rounded digits take. unit is named as Intl's
// NumberFormat names it: one of ECMA-402's simple units ("hour",
// "kilometer", "celsius", "megabyte", "percent", ...) or two of them
// joined by "-per-" ("kilometer-per-hour", "megabyte-per-second"). The
// tables link only into an app that formats a unit. An unknown unit is
// written after the number as it is given.
func FormatUnit(lang string, n float64, unit string, w Width) string {
	return FormatUnitWith(lang, n, unit, w, NumberOptions{})
}

// FormatUnitWith is FormatUnit, writing the number by o. o.Percent is
// ignored: the unit "percent" writes n as it is, not a fraction.
func FormatUnitWith(lang string, n float64, unit string, w Width, o NumberOptions) string {
	o.Percent = false
	text, digits := cldr.FormatNumberDigits(lang, n, o)
	cat := Other.String()
	if digits != "" {
		cat = cardinalOf(lang, digitOperands(digits)).String()
	}
	if p, ok := cldr.UnitCount(lang, unit, cat, w); ok {
		return fillPattern(p, text, "")
	}
	if num, per, ok := strings.Cut(unit, "-per-"); ok {
		if p, ok := cldr.UnitCount(lang, num, cat, w); ok {
			if pp, ok := cldr.UnitPer(lang, per, w); ok {
				return fillNestedPattern(pp, p, text)
			}
			if one, ok := cldr.UnitCount(lang, per, One.String(), w); ok {
				counted := fillPattern(p, text, "")
				name := stripZeroPlaceholder(one)
				return fillPattern(cldr.PerPattern(lang, w), counted, name)
			}
		}
	}
	return text + " " + unit
}

// fillNestedPattern substitutes {0} in outer with inner (where inner's {0} is
// substituted with text) in a single allocation.
func fillNestedPattern(outer, inner, text string) string {
	oi := strings.IndexByte(outer, '{')
	ii := strings.IndexByte(inner, '{')
	if oi >= 0 && oi+2 < len(outer) && outer[oi+1] == '0' && outer[oi+2] == '}' &&
		ii >= 0 && ii+2 < len(inner) && inner[ii+1] == '0' && inner[ii+2] == '}' {
		oRest := outer[oi+3:]
		iRest := inner[ii+3:]
		if strings.IndexByte(oRest, '{') < 0 && strings.IndexByte(iRest, '{') < 0 {
			var b strings.Builder
			b.Grow(oi + ii + len(text) + len(iRest) + len(oRest))
			b.WriteString(outer[:oi])
			b.WriteString(inner[:ii])
			b.WriteString(text)
			b.WriteString(iRest)
			b.WriteString(oRest)
			return b.String()
		}
	}
	return fillPattern(outer, fillPattern(inner, text, ""), "")
}

func stripZeroPlaceholder(one string) string {
	before, after, ok := strings.Cut(one, "{0}")
	if !ok {
		return strings.TrimSpace(one)
	}
	if before == "" {
		return strings.TrimSpace(after)
	}
	if after == "" {
		return strings.TrimSpace(before)
	}
	return strings.TrimSpace(before + after)
}

// fillPattern writes a CLDR pattern with {0} and {1} replaced by a and b.
func fillPattern(p, a, b string) string {
	i := strings.IndexByte(p, '{')
	if i < 0 {
		return p
	}
	// Fast path for the common single-placeholder pattern "pre{0}post" (units, relative times).
	if i+2 < len(p) && p[i+2] == '}' && (p[i+1] == '0' || p[i+1] == '1') {
		rest := p[i+3:]
		if strings.IndexByte(rest, '{') < 0 {
			val := a
			if p[i+1] == '1' {
				val = b
			}
			return p[:i] + val + rest
		}
	}
	var s strings.Builder
	s.Grow(len(p) + len(a) + len(b))
	for {
		if i+2 >= len(p) || p[i+2] != '}' || (p[i+1] != '0' && p[i+1] != '1') {
			s.WriteString(p[:i+1])
			p = p[i+1:]
		} else {
			s.WriteString(p[:i])
			if p[i+1] == '0' {
				s.WriteString(a)
			} else {
				s.WriteString(b)
			}
			p = p[i+3:]
		}
		i = strings.IndexByte(p, '{')
		if i < 0 {
			s.WriteString(p)
			return s.String()
		}
	}
}
