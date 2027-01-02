package windows

import (
	"slices"
	"testing"
	"unicode/utf16"
)

func TestEncodeBreakableKeepsOffsets(t *testing.T) {
	const text = "é😀a\u2060b\nc\u2060d"
	at := gluedStarts(text)
	if want := []int{6}; !slices.Equal(at, want) {
		t.Fatalf("glued characters start at %v, want %v", at, want)
	}
	units, offsets, orig, added := encodeBreakable(text, at)
	if want := []uint16{0xe9, 0xd83d, 0xde00, ' ', 'a', 0x2060, 'b', '\n', 'c', 0x2060, 'd'}; !slices.Equal(units, want) {
		t.Errorf("units %#x, want %#x", units, want)
	}
	if want := []uint32{3}; !slices.Equal(added, want) {
		t.Errorf("added spaces at %v, want %v", added, want)
	}
	if want := []int{0, 2, 2, 2, 6, 7, 10, 11, 12, 13, 16, 17}; !slices.Equal(offsets, want) {
		t.Errorf("offsets %v, want %v", offsets, want)
	}
	if want := []int{0, 1, 2, 3, 3, 4, 5, 6, 7, 8, 9, 10}; !slices.Equal(orig, want) {
		t.Errorf("UTF-16 offsets %v, want %v", orig, want)
	}
}

func TestOpenTabsKeepsOffsets(t *testing.T) {
	const text = "\té\u2060b\n\n\t\tc\nd\t"
	units, offsets, orig, added := encodeBreakable(text, gluedStarts(text))
	plain, plainOffsets, _ := encodeKeepAllText(text, nil)
	for name, got := range map[string]func() ([]uint16, []int, []int, []uint32){
		"with added spaces": func() ([]uint16, []int, []int, []uint32) { return openTabs(units, offsets, orig, added) },
		"plain":             func() ([]uint16, []int, []int, []uint32) { return openTabs(plain, plainOffsets, nil, nil) },
	} {
		units, offsets, orig, added := got()
		if len(offsets) != len(units)+1 || len(orig) != len(units)+1 {
			t.Fatalf("%s: %d units, %d offsets, %d UTF-16 offsets", name, len(units), len(offsets), len(orig))
		}
		var kept []uint16
		for i, u := range units {
			if slices.Contains(added, uint32(i)) {
				if u != ' ' && (u != 0xa0 || units[i+1] != '\t' || offsets[i] != offsets[i+1] || orig[i] != orig[i+1]) {
					t.Errorf("%s: unit %d added as %#x before %#x", name, i, u, units[i+1])
				}
				continue
			}
			if orig[i] != len(kept) || offsets[i] != plainOffsets[len(kept)] {
				t.Errorf("%s: unit %d is at %d and %d", name, i, offsets[i], orig[i])
			}
			kept = append(kept, u)
		}
		if !slices.Equal(kept, plain) {
			t.Errorf("%s: units %q", name, utf16.Decode(units))
		}
	}
}
