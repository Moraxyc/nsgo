package windows

import (
	"strings"
	"unicode/utf16"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// gluedStarts returns the byte offsets of the characters of text a word joiner ties to the next, but those that open the text or a paragraph.
func gluedStarts(text string) []int {
	if !strings.ContainsAny(text, "\u2060\ufeff") {
		return nil
	}
	var out []int
	start := 0
	for _, end := range driver.ClusterEnds(text) {
		if strings.ContainsAny(text[start:end], "\u2060\ufeff") && start > 0 && text[start-1] != '\n' && text[start-1] != '\r' {
			out = append(out, start)
		}
		start = end
	}
	return out
}

// paragraphStarts returns the first unit of each paragraph of units
// that holds a character: the text's start and each unit after a line
// break.
func paragraphStarts(units []uint16) []uint32 {
	var out []uint32
	start := true
	for i, u := range units {
		switch {
		case u == '\n' || u == '\r' || u == 0x2029:
			start = true
		case start:
			out = append(out, uint32(i))
			start = false
		}
	}
	return out
}

// openTabs adds a no-break space before each tab that opens a paragraph of units, for the paragraph's indent: DirectWrite gives a tab no spacing. As encodeBreakable's spaces, it is one of added and has no width of its own; it has the offsets of its tab.
func openTabs(units []uint16, offsets, origUTF16 []int, added []uint32) ([]uint16, []int, []int, []uint32) {
	var at []uint32
	for _, start := range paragraphStarts(units) {
		if units[start] == '\t' {
			at = append(at, start)
		}
	}
	if len(at) == 0 {
		return units, offsets, origUTF16, added
	}
	n := len(units) + len(at)
	outUnits, outOffsets, outOrig, outAdded := make([]uint16, 0, n), make([]int, 0, n+1), make([]int, 0, n+1), make([]uint32, 0, len(added)+len(at))
	for i := range offsets {
		orig := i
		if origUTF16 != nil {
			orig = origUTF16[i]
		}
		if len(at) > 0 && int(at[0]) == i {
			at = at[1:]
			outAdded = append(outAdded, uint32(len(outUnits)))
			outUnits, outOffsets, outOrig = append(outUnits, 0xa0), append(outOffsets, offsets[i]), append(outOrig, orig)
		}
		if len(added) > 0 && int(added[0]) == i {
			added = added[1:]
			outAdded = append(outAdded, uint32(len(outUnits)))
		}
		if i < len(units) {
			outUnits = append(outUnits, units[i])
		}
		outOffsets, outOrig = append(outOffsets, offsets[i]), append(outOrig, orig)
	}
	return outUnits, outOffsets, outOrig, outAdded
}

// encodeBreakable encodes text into UTF-16 units for DirectWrite with a space, one of added, at the byte offsets at, before characters a word joiner ties together: its character wrapping breaks beside a joiner, so where they do not fit a line breakLines ends it at that space, which has no width otherwise (collapseBreakable). offsets and origUTF16 are encodeKeepAllText's, but an added space has the byte offset of the character before it, so an offset still finds its own character. Justified text stretches one as it does the text's spaces.
func encodeBreakable(text string, at []int) (units []uint16, offsets, origUTF16 []int, added []uint32) {
	orig, before := 0, 0
	for i, r := range text {
		if len(at) > 0 && at[0] == i {
			added = append(added, uint32(len(units)))
			units, offsets, origUTF16 = append(units, ' '), append(offsets, before), append(origUTF16, orig)
			at = at[1:]
		}
		n := len(units)
		units = utf16.AppendRune(units, r)
		for k := range len(units) - n {
			offsets, origUTF16 = append(offsets, i), append(origUTF16, orig+k)
		}
		orig += len(units) - n
		before = i
	}
	return units, append(offsets, len(text)), append(origUTF16, orig), added
}
