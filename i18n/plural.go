package i18n

import (
	"math"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/cldr"
)

// pluralOperands holds the CLDR plural operands derived from a formatted
// decimal (n = absolute value, i = integer digits, v = visible fraction digit
// count, f = visible fraction digits as integer).
type pluralOperands struct {
	i int
	v int
	f int
}

const (
	// maxExactFloatInt is 2^53, above which every float64 is an exact integer.
	maxExactFloatInt = float64(1 << 53)
	// overflowOperand matches digitOperands when whole exceeds int range.
	overflowOperand = 1_000_000_000
	// maxIntFloatBound is the smallest float64 that exceeds math.MaxInt.
	maxIntFloatBound = float64(uint64(1) << (strconv.IntSize - 1))
)

func operandsOf(n float64) pluralOperands {
	abs := math.Abs(n)
	if abs < maxExactFloatInt {
		if tr := math.Trunc(abs); tr == abs {
			if abs < maxIntFloatBound {
				return pluralOperands{i: int(tr)}
			}
			return pluralOperands{i: overflowOperand}
		}
		// Fast path for non-halfway decimals in [0, 1e9): scaled = abs*1000
		// has ULP < 2^-12 (< 0.00025), so away from the .5 rounding boundary
		// math.Round(scaled) matches strconv.FormatFloat(abs, 'f', 3, 64) exactly.
		if abs < 1e9 {
			scaled := abs * 1000
			frac := scaled - math.Floor(scaled)
			if math.Abs(frac-0.5) > 0.001 {
				m := int(math.Round(scaled))
				rem := m % 1000
				if rem == 0 {
					return pluralOperands{i: m / 1000}
				}
				if rem%10 != 0 {
					return pluralOperands{i: m / 1000, v: 3, f: rem}
				}
				if rem%100 != 0 {
					return pluralOperands{i: m / 1000, v: 2, f: rem / 10}
				}
				return pluralOperands{i: m / 1000, v: 1, f: rem / 100}
			}
		}
		var buf [32]byte
		b := strconv.AppendFloat(buf[:0], abs, 'f', 3, 64)
		return parseDecimalBytes(b)
	}
	if abs < maxIntFloatBound {
		return pluralOperands{i: int(abs)}
	}
	return pluralOperands{i: overflowOperand}
}

func parseDecimalBytes(b []byte) pluralOperands {
	dot := -1
	for i, c := range b {
		if c == '.' {
			dot = i
			break
		}
	}
	whole := b
	var frac []byte
	if dot >= 0 {
		whole = b[:dot]
		end := len(b)
		for end > dot+1 && b[end-1] == '0' {
			end--
		}
		if end > dot+1 {
			frac = b[dot+1 : end]
		}
	}
	return pluralOperands{
		i: parseWholeDigitsBytes(whole),
		v: len(frac),
		f: parseFracDigitsBytes(frac),
	}
}

func parseWholeDigitsBytes(b []byte) int {
	if len(b) == 0 {
		return overflowOperand
	}
	const cutoff = math.MaxInt / 10
	var n int
	for _, c := range b {
		if c < '0' || c > '9' {
			return overflowOperand
		}
		d := int(c - '0')
		if n > cutoff || (n == cutoff && d > math.MaxInt%10) {
			return overflowOperand
		}
		n = n*10 + d
	}
	return n
}

func parseFracDigitsBytes(b []byte) int {
	var n int
	for _, c := range b {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// digitOperands returns the operands of a number written in ASCII
// digits, as rounded for showing: "1.50" has two visible fraction digits.
func digitOperands(s string) pluralOperands {
	whole, frac, _ := strings.Cut(s, ".")
	i := parseWholeDigitsString(whole)
	f := parseFracDigitsString(frac)
	return pluralOperands{i: i, v: len(frac), f: f}
}

func parseWholeDigitsString(s string) int {
	if len(s) == 0 {
		return overflowOperand
	}
	const cutoff = math.MaxInt / 10
	var n int
	for j := 0; j < len(s); j++ {
		c := s[j]
		if c < '0' || c > '9' {
			return overflowOperand
		}
		d := int(c - '0')
		if n > cutoff || (n == cutoff && d > math.MaxInt%10) {
			return overflowOperand
		}
		n = n*10 + d
	}
	return n
}

func parseFracDigitsString(s string) int {
	var n int
	for j := 0; j < len(s); j++ {
		c := s[j]
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

func langBase(lang string) string {
	if len(lang) >= 2 && (len(lang) == 2 || lang[2] == '-' || lang[2] == '_') {
		c0, c1 := lang[0], lang[1]
		if c0 >= 'a' && c0 <= 'z' && c1 >= 'a' && c1 <= 'z' {
			return lang[:2]
		}
	}
	end := len(lang)
	needsLower := false
	for j := 0; j < len(lang); j++ {
		c := lang[j]
		if c == '-' || c == '_' {
			end = j
			break
		}
		if c >= 'A' && c <= 'Z' || c >= 0x80 {
			needsLower = true
		}
	}
	base := lang[:end]
	if !needsLower {
		return base
	}
	return strings.ToLower(base)
}

func isPortuguesePT(lang string) bool {
	if len(lang) <= 2 {
		return false
	}
	if len(lang) == 5 && (lang[2] == '-' || lang[2] == '_') {
		c3, c4 := lang[3]|0x20, lang[4]|0x20
		if c3 == 'p' && c4 == 't' {
			return true
		}
		if c3 == 'b' && c4 == 'r' {
			return false
		}
	}
	t, ok := cldr.ParseTag(lang)
	return ok && t.Region == "PT"
}

// cardinalCategory implements Unicode CLDR cardinal plural rules without
// importing golang.org/x/text/feature/plural.
func cardinalCategory(lang string, n float64) Category {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return Other
	}
	return cardinalOf(lang, operandsOf(n))
}

// cardinalOf returns the cardinal category of a number of operands op.
func cardinalOf(lang string, op pluralOperands) Category {
	i, v, f := op.i, op.v, op.f
	base := langBase(lang)
	if base == "en" {
		if i == 1 && v == 0 {
			return One
		}
		return Other
	}

	switch base {
	// No plural distinction (other only).
	case "zh", "yue", "ja", "ko", "vi", "th", "lo", "km", "my", "id", "ms", "jv", "su", "tr", "az", "ka", "kk", "ky", "uz", "mn", "bo", "dz", "ug", "yo", "ig", "wo", "bm", "sg", "to", "sm", "haw", "mi":
		return Other

	// French / Portuguese / Armenian / Persian / Hindi / Bengali / Gujarati / Kannada / Zulu / Amharic / etc.
	case "fr":
		if i == 0 || i == 1 {
			return One
		}
		if v == 0 && i != 0 && i%1000000 == 0 {
			return Many
		}
		return Other
	case "pt":
		if isPortuguesePT(lang) {
			// European Portuguese: one is 1 alone.
			if i == 1 && v == 0 {
				return One
			}
		} else if i == 0 || i == 1 {
			return One
		}
		if v == 0 && i != 0 && i%1000000 == 0 {
			return Many
		}
		return Other
	case "hi", "bn", "gu", "kn", "fa", "am", "as", "zu", "hy", "mr", "ne":
		if i == 0 || (i == 1 && v == 0) {
			return One
		}
		return Other

	// Spanish / Italian / Catalan (one: i=1, v=0; many: e/millions).
	case "es", "it", "ca":
		if i == 1 && v == 0 {
			return One
		}
		if v == 0 && i != 0 && i%1000000 == 0 {
			return Many
		}
		return Other

	// East Slavic: Russian, Ukrainian, Belarusian.
	case "ru", "uk", "be":
		if v == 0 {
			i10, i100 := i%10, i%100
			if i10 == 1 && i100 != 11 {
				return One
			}
			if i10 >= 2 && i10 <= 4 && (i100 < 12 || i100 > 14) {
				return Few
			}
			if i10 == 0 || (i10 >= 5 && i10 <= 9) || (i100 >= 11 && i100 <= 14) {
				return Many
			}
		}
		return Other

	// Polish.
	case "pl":
		if v == 0 {
			if i == 1 {
				return One
			}
			i10, i100 := i%10, i%100
			if i10 >= 2 && i10 <= 4 && (i100 < 12 || i100 > 14) {
				return Few
			}
			if i != 1 && (i10 == 0 || i10 == 1) || (i10 >= 5 && i10 <= 9) || (i100 >= 12 && i100 <= 14) {
				return Many
			}
		}
		return Other

	// Czech, Slovak.
	case "cs", "sk":
		if v == 0 {
			if i == 1 {
				return One
			}
			if i >= 2 && i <= 4 {
				return Few
			}
			return Other
		}
		return Many

	// Bosnian, Croatian, Serbian.
	case "bs", "hr", "sr":
		i10, i100 := i%10, i%100
		f10, f100 := f%10, f%100
		if (v == 0 && i10 == 1 && i100 != 11) || (f10 == 1 && f100 != 11) {
			return One
		}
		if (v == 0 && i10 >= 2 && i10 <= 4 && (i100 < 12 || i100 > 14)) || (f10 >= 2 && f10 <= 4 && (f100 < 12 || f100 > 14)) {
			return Few
		}
		return Other

	// Slovenian.
	case "sl":
		if v == 0 {
			switch i % 100 {
			case 1:
				return One
			case 2:
				return Two
			case 3, 4:
				return Few
			}
		}
		return Other

	// Arabic.
	case "ar":
		if v == 0 {
			if i == 0 {
				return Zero
			}
			if i == 1 {
				return One
			}
			if i == 2 {
				return Two
			}
			i100 := i % 100
			if i100 >= 3 && i100 <= 10 {
				return Few
			}
			if i100 >= 11 && i100 <= 99 {
				return Many
			}
		}
		return Other

	// Hebrew.
	case "he", "iw":
		if i == 1 && v == 0 {
			return One
		}
		if i == 2 && v == 0 {
			return Two
		}
		return Other

	// Romanian.
	case "ro":
		if i == 1 && v == 0 {
			return One
		}
		if v != 0 || i == 0 || (i != 1 && i%100 >= 1 && i%100 <= 19) {
			return Few
		}
		return Other

	// Lithuanian.
	case "lt":
		i10, i100 := i%10, i%100
		if i10 == 1 && (i100 < 11 || i100 > 19) {
			return One
		}
		if i10 >= 2 && i10 <= 9 && (i100 < 11 || i100 > 19) {
			return Few
		}
		if f != 0 {
			return Many
		}
		return Other

	// Latvian.
	case "lv":
		i10, i100 := i%10, i%100
		f10, f100 := f%10, f%100
		if i10 == 0 || (i100 >= 11 && i100 <= 19) || (v == 2 && f100 >= 11 && f100 <= 19) {
			return Zero
		}
		if (i10 == 1 && i100 != 11) || (v == 2 && f10 == 1 && f100 != 11) || (v != 2 && f10 == 1) {
			return One
		}
		return Other

	// Welsh.
	case "cy":
		if v == 0 {
			switch i {
			case 0:
				return Zero
			case 1:
				return One
			case 2:
				return Two
			case 3:
				return Few
			case 6:
				return Many
			}
		}
		return Other

	// Irish.
	case "ga":
		if v == 0 {
			switch {
			case i == 1:
				return One
			case i == 2:
				return Two
			case i >= 3 && i <= 6:
				return Few
			case i >= 7 && i <= 10:
				return Many
			}
		}
		return Other

	// Danish: n = 1 or t != 0 and i = 0,1.
	case "da":
		if i == 1 || i == 0 && f != 0 {
			return One
		}
		return Other

	// Icelandic, Macedonian.
	case "is", "mk":
		if (v == 0 && i%10 == 1 && i%100 != 11) || (f%10 == 1 && f%100 != 11) {
			return One
		}
		return Other

	// Filipino / Tagalog.
	case "fil", "tl":
		if v == 0 && (i == 1 || i == 2 || i == 3) || (v == 0 && i%10 != 4 && i%10 != 6 && i%10 != 9) || (v != 0 && f%10 != 4 && f%10 != 6 && f%10 != 9) {
			return One
		}
		return Other

	// Default (English, German, Dutch, Scandinavian, Greek, Finnish, Hungarian, Estonian, Bulgarian, Swahili, etc.).
	default:
		if i == 1 && v == 0 {
			return One
		}
		return Other
	}
}

// ordinalCategory implements Unicode CLDR ordinal plural rules.
func ordinalCategory(lang string, n float64) Category {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return Other
	}
	op := operandsOf(n)
	i := op.i
	i10, i100 := i%10, i%100

	switch langBase(lang) {
	case "en":
		if i10 == 1 && i100 != 11 {
			return One
		}
		if i10 == 2 && i100 != 12 {
			return Two
		}
		if i10 == 3 && i100 != 13 {
			return Few
		}
		return Other
	case "fr", "ga", "hy", "lo", "ms", "vi", "fil", "tl", "mo", "ro", "sq":
		if i == 1 {
			return One
		}
		return Other
	case "sv":
		if (i10 == 1 || i10 == 2) && i100 != 11 && i100 != 12 {
			return One
		}
		return Other
	case "it":
		switch i {
		case 8, 11, 80, 800:
			return Many
		}
		return Other
	case "ca":
		switch i {
		case 1, 3:
			return One
		case 2:
			return Two
		case 4:
			return Few
		}
		return Other
	case "cy":
		switch i {
		case 0, 7, 8, 9:
			return Zero
		case 1:
			return One
		case 2:
			return Two
		case 3, 4:
			return Few
		case 5, 6:
			return Many
		}
		return Other
	case "hu":
		if i == 1 || i == 5 {
			return One
		}
		return Other
	case "uk":
		if i10 == 3 && i100 != 13 {
			return Few
		}
		return Other
	case "be":
		if (i10 == 2 || i10 == 3) && i100 != 12 && i100 != 13 {
			return Few
		}
		return Other
	case "hi":
		switch i {
		case 1:
			return One
		case 2, 3:
			return Two
		case 4:
			return Few
		case 6:
			return Many
		}
		return Other
	case "bn", "as":
		switch i {
		case 1, 5, 7, 8, 9, 10:
			return One
		case 2, 3:
			return Two
		case 4:
			return Few
		case 6:
			return Many
		}
		return Other
	case "ka":
		if i == 1 {
			return One
		}
		if i == 0 || (i100 >= 2 && i100 <= 20) || i100 == 40 || i100 == 60 || i100 == 80 {
			return Many
		}
		return Other
	case "mk":
		if i10 == 1 && i100 != 11 {
			return One
		}
		if i10 == 2 && i100 != 12 {
			return Two
		}
		if (i10 == 7 || i10 == 8) && i100 != 17 && i100 != 18 {
			return Many
		}
		return Other
	default:
		return Other
	}
}
