package driver

import (
	"unicode"
	"unicode/utf8"
)

// WritingMode sets how a text's lines run and stack.
type WritingMode uint8

const (
	// WritingModeHorizontal runs lines left to right (or right to left) and
	// stacks them top to bottom. It is the default.
	WritingModeHorizontal WritingMode = iota
	// WritingModeVerticalRL runs lines top to bottom and stacks columns right
	// to left (CSS writing-mode: vertical-rl, text-orientation: mixed): CJK
	// glyphs stay upright with vertical glyph forms (OpenType vert) and Latin
	// runs rotate 90° clockwise.
	WritingModeVerticalRL
)

// IsVertical reports whether m lays lines out vertically.
func (m WritingMode) IsVertical() bool {
	return m == WritingModeVerticalRL
}

// VerticalRun is a contiguous byte range of a vertical text sharing one
// orientation under CSS text-orientation: mixed (UAX #50).
type VerticalRun struct {
	Start, End int
	Upright    bool
}

// VerticalUpright reports whether r stands upright in vertical-rl text under
// CSS text-orientation: mixed (UAX #50 Vertical_Orientation U, Tu or Tr).
// CJK ideographs, Kana, Hangul, Bopomofo, fullwidth forms, CJK punctuation
// (including 「」, （）, ー, 、, 。), vertical presentation forms and emoji
// stay upright (using OpenType vert glyph forms where the font provides them);
// Latin, digits, ASCII punctuation and other horizontal scripts return false
// so they rotate 90° clockwise.
func VerticalUpright(r rune) bool {
	switch {
	case r < 0x00A0:
		return false
	// Hangul Jamo.
	case r >= 0x1100 && r <= 0x11FF:
		return true
	// CJK Radicals, Kangxi Radicals, Ideographic Description, CJK Symbols and
	// Punctuation (「」「」「、」「。」…), Hiragana, Katakana (including ー U+30FC),
	// Bopomofo, Hangul Compatibility Jamo, Kanbun, Bopomofo Extended, CJK Strokes,
	// Katakana Phonetic Extensions, Enclosed CJK, CJK Compatibility, CJK Extension A.
	case r >= 0x2E80 && r <= 0x4DBF:
		return true
	// CJK Unified Ideographs.
	case r >= 0x4E00 && r <= 0x9FFF:
		return true
	// Yi, Hangul Jamo Extended-A, Hangul Syllables, Hangul Jamo Extended-B.
	case r >= 0xA000 && r <= 0xA4CF,
		r >= 0xA960 && r <= 0xA97F,
		r >= 0xAC00 && r <= 0xD7FF:
		return true
	// CJK Compatibility Ideographs.
	case r >= 0xF900 && r <= 0xFAFF:
		return true
	// Vertical Forms, CJK Compatibility Forms, Small Form Variants.
	case r >= 0xFE10 && r <= 0xFE1F,
		r >= 0xFE30 && r <= 0xFE6F:
		return true
	// Fullwidth ASCII & punctuation (including （ U+FF08, ） U+FF09) and fullwidth symbols.
	case r >= 0xFF01 && r <= 0xFF60,
		r >= 0xFFE0 && r <= 0xFFE6:
		return true
	// CJK Unified Ideographs Extensions B–I, CJK Compatibility Ideographs Supplement,
	// Kana Supplement / Extended.
	case r >= 0x1B000 && r <= 0x1B2FF,
		r >= 0x20000 && r <= 0x3FFFF:
		return true
	// Common emoji and symbol blocks (UAX #50 U).
	case r >= 0x2600 && r <= 0x27BF,
		r >= 0x1F000 && r <= 0x1FAFF:
		return true
	}
	return unicode.Is(unicode.Han, r)
}

// VerticalRuns splits text into contiguous runs of upright (UAX #50 U/Tu/Tr)
// and rotated (UAX #50 R) characters. Combining marks inherit the orientation
// of the base character they follow.
func VerticalRuns(text string) []VerticalRun {
	if text == "" {
		return nil
	}
	var runs []VerticalRun
	start := 0
	upright := false
	hasRun := false
	for i := 0; i < len(text); {
		r, n := utf8.DecodeRuneInString(text[i:])
		u := VerticalUpright(r)
		if hasRun && (unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || r == '\uFE0F' || r == '\uFE0E' || r == '\u200D') {
			u = upright
		}
		if !hasRun {
			start, upright, hasRun = i, u, true
		} else if u != upright {
			runs = append(runs, VerticalRun{Start: start, End: i, Upright: upright})
			start, upright = i, u
		}
		i += n
	}
	if hasRun {
		runs = append(runs, VerticalRun{Start: start, End: len(text), Upright: upright})
	}
	return runs
}
