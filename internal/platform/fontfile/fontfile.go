// Package fontfile reads what the backends need to register an app's
// font files: the family, weight and slant of each face in a TrueType,
// OpenType, collection, WOFF 1.0 or WOFF2 file, from its name and OS/2 tables.
// Backends whose systems read font files themselves (CoreText, DirectWrite,
// fontconfig) need none of it; the web's FontFace and Android's Typeface
// take the family from the app.
package fontfile

import (
	"encoding/binary"
	"errors"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

const (
	tagOS2  uint32 = 'O'<<24 | 'S'<<16 | '/'<<8 | '2'
	tagFvar uint32 = 'f'<<24 | 'v'<<16 | 'a'<<8 | 'r'
	tagName uint32 = 'n'<<24 | 'a'<<16 | 'm'<<8 | 'e'
	tagTTCF uint32 = 't'<<24 | 't'<<16 | 'c'<<8 | 'f'
	tagOTTO uint32 = 'O'<<24 | 'T'<<16 | 'T'<<8 | 'O'
	tagTrue uint32 = 't'<<24 | 'r'<<16 | 'u'<<8 | 'e'
	tagWght uint32 = 'w'<<24 | 'g'<<16 | 'h'<<8 | 't'
)

// Face is one face of a font file.
type Face struct {
	// Family is the face's typographic family, else its family.
	Family string
	// Weight is its OS/2 weight class, 100 to 900; 400 without one.
	Weight int
	// MinWeight and MaxWeight are the face's wght variable axis range (1 to
	// 1000) when present with MinWeight < MaxWeight; otherwise both equal
	// Weight.
	MinWeight, MaxWeight int
	Italic               bool
}

// Describe returns the faces of a font file (TTF, OTF, TTC/OTC, WOFF 1.0 or WOFF2).
func Describe(data []byte) ([]Face, error) {
	sfnt, err := driver.NormalizeFontData(data)
	if err != nil {
		return nil, err
	}
	if binary.BigEndian.Uint32(sfnt[:4]) != tagTTCF {
		f, err := face(sfnt, 0)
		if err != nil {
			return nil, err
		}
		return []Face{f}, nil
	}
	n := int(binary.BigEndian.Uint32(sfnt[8:]))
	if n <= 0 || 12+4*n > len(sfnt) {
		return nil, errors.New("fontfile: bad collection")
	}
	out := make([]Face, 0, n)
	for i := range n {
		f, err := face(sfnt, int(binary.BigEndian.Uint32(sfnt[12+4*i:])))
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

// face reads the face whose table directory is at offset.
func face(data []byte, offset int) (Face, error) {
	if offset < 0 || offset+12 > len(data) {
		return Face{}, errors.New("fontfile: bad offset")
	}
	switch binary.BigEndian.Uint32(data[offset : offset+4]) {
	case 0x00010000, tagOTTO, tagTrue:
	default:
		return Face{}, errors.New("fontfile: not a TrueType or OpenType font")
	}
	var os2, fvar, names []byte
	n := int(binary.BigEndian.Uint16(data[offset+4:]))
	if offset+12+16*n > len(data) {
		return Face{}, errors.New("fontfile: bad table directory")
	}
	dataLen := len(data)
	dir := data[offset+12 : offset+12+16*n]
	for i := range n {
		rec := dir[16*i : 16*i+16 : 16*i+16]
		at, size := int(binary.BigEndian.Uint32(rec[8:12])), int(binary.BigEndian.Uint32(rec[12:16]))
		if at < 0 || size < 0 || at > dataLen || size > dataLen-at {
			return Face{}, errors.New("fontfile: truncated table data")
		}
		switch binary.BigEndian.Uint32(rec[0:4]) {
		case tagOS2:
			os2 = data[at : at+size]
		case tagFvar:
			fvar = data[at : at+size]
		case tagName:
			names = data[at : at+size]
		}
	}
	f := Face{Weight: 400}
	if len(os2) >= 64 {
		if w := int(binary.BigEndian.Uint16(os2[4:])); w >= 1 && w <= 1000 {
			f.Weight = w
		}
		f.Italic = binary.BigEndian.Uint16(os2[62:])&1 != 0
	}
	f.MinWeight, f.MaxWeight = f.Weight, f.Weight
	if lo, hi, ok := fvarWeightRange(fvar); ok {
		f.MinWeight, f.MaxWeight = lo, hi
	}
	f.Family = familyName(names)
	if f.Family == "" {
		return Face{}, errors.New("fontfile: no family name")
	}
	return f, nil
}

type nameCand struct {
	winEn      []byte
	unicodeAny []byte
	mac        []byte
}

func (c *nameCand) record(platform, encoding, language uint16, raw []byte) {
	if c.winEn != nil {
		return
	}
	switch {
	case platform == 3 && (encoding == 1 || encoding == 10):
		if len(raw)%2 != 0 {
			return
		}
		if language == 0x409 || language&0xff == 0x09 {
			if !isBlankUTF16BE(raw) {
				c.winEn = raw
			}
			return
		}
		if c.unicodeAny == nil && !isBlankUTF16BE(raw) {
			c.unicodeAny = raw
		}
	case platform == 0:
		if len(raw)%2 != 0 || c.unicodeAny != nil || isBlankUTF16BE(raw) {
			return
		}
		c.unicodeAny = raw
	case platform == 1 && encoding == 0:
		if c.mac == nil && !isBlankBytes(raw) {
			c.mac = raw
		}
	}
}

func (c *nameCand) decode() string {
	if c.winEn != nil {
		return decodeUTF16BE(c.winEn)
	}
	if c.unicodeAny != nil {
		return decodeUTF16BE(c.unicodeAny)
	}
	if c.mac != nil {
		return strings.TrimSpace(string(c.mac))
	}
	return ""
}

// familyName returns the typographic family (nameID 16) when present, else the
// family name (nameID 1), preferring Windows Unicode English, then any Unicode
// record, else Macintosh Roman.
func familyName(t []byte) string {
	if len(t) < 6 {
		return ""
	}
	count := int(binary.BigEndian.Uint16(t[2:]))
	stringsOff := int(binary.BigEndian.Uint16(t[4:]))
	if stringsOff > len(t) {
		return ""
	}
	var fam, typo nameCand
	maxCount := min(count, (len(t)-6)/12)
	recs := t[6 : 6+12*maxCount]
	for i := range maxCount {
		rec := recs[12*i : 12*i+12 : 12*i+12]
		nameID := binary.BigEndian.Uint16(rec[6:8])
		if nameID != 1 && nameID != 16 {
			continue
		}
		size, at := int(binary.BigEndian.Uint16(rec[8:10])), stringsOff+int(binary.BigEndian.Uint16(rec[10:12]))
		if size == 0 || at < stringsOff || at+size > len(t) {
			continue
		}
		platform, encoding := binary.BigEndian.Uint16(rec[0:2]), binary.BigEndian.Uint16(rec[2:4])
		language := binary.BigEndian.Uint16(rec[4:6])
		raw := t[at : at+size]
		if nameID == 16 {
			typo.record(platform, encoding, language, raw)
			if typo.winEn != nil {
				return decodeUTF16BE(typo.winEn)
			}
		} else {
			fam.record(platform, encoding, language, raw)
		}
	}
	if s := typo.decode(); s != "" {
		return s
	}
	return fam.decode()
}

func isBlankBytes(b []byte) bool {
	for _, c := range b {
		if c >= utf8.RuneSelf {
			return strings.TrimSpace(string(b)) == ""
		}
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' && c != '\v' && c != '\f' {
			return false
		}
	}
	return true
}

func isBlankUTF16BE(raw []byte) bool {
	for i := 0; i < len(raw); i += 2 {
		u := binary.BigEndian.Uint16(raw[i:])
		if u >= utf8.RuneSelf {
			if !unicode.IsSpace(rune(u)) {
				return false
			}
			continue
		}
		if u != ' ' && u != '\t' && u != '\n' && u != '\r' && u != '\v' && u != '\f' {
			return false
		}
	}
	return true
}

func isASCIISpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f'
}

func decodeUTF16BE(raw []byte) string {
	n := len(raw) / 2
	var stack [192]byte
	buf := stack[:0]
	if n*3 > len(stack) {
		buf = make([]byte, 0, n*3)
	}
	hasNonASCII := false
	for i := 0; i < n; i++ {
		u := binary.BigEndian.Uint16(raw[2*i:])
		if u < utf8.RuneSelf {
			buf = append(buf, byte(u))
			continue
		}
		hasNonASCII = true
		var r rune
		if utf16.IsSurrogate(rune(u)) && i+1 < n {
			u2 := binary.BigEndian.Uint16(raw[2*(i+1):])
			if r = utf16.DecodeRune(rune(u), rune(u2)); r != unicode.ReplacementChar {
				i++
			}
		} else if utf16.IsSurrogate(rune(u)) {
			r = unicode.ReplacementChar
		} else {
			r = rune(u)
		}
		buf = utf8.AppendRune(buf, r)
	}
	if !hasNonASCII {
		start, end := 0, len(buf)
		for start < end && isASCIISpace(buf[start]) {
			start++
		}
		for end > start && isASCIISpace(buf[end-1]) {
			end--
		}
		return string(buf[start:end])
	}
	return strings.TrimSpace(string(buf))
}

// fvarWeightRange reads the wght axis [min, max] from an OpenType fvar table,
// rounded and clamped to [1, 1000], returning ok when min < max.
func fvarWeightRange(t []byte) (lo, hi int, ok bool) {
	if len(t) < 16 {
		return 0, 0, false
	}
	axesOff := int(binary.BigEndian.Uint16(t[4:]))
	axisCount := int(binary.BigEndian.Uint16(t[8:]))
	axisSize := int(binary.BigEndian.Uint16(t[10:]))
	if axisSize < 20 || axesOff < 16 || axesOff+axisCount*axisSize > len(t) {
		return 0, 0, false
	}
	for i := range axisCount {
		rec := axesOff + i*axisSize
		if binary.BigEndian.Uint32(t[rec:rec+4]) != tagWght {
			continue
		}
		minFixed := int32(binary.BigEndian.Uint32(t[rec+4:]))
		maxFixed := int32(binary.BigEndian.Uint32(t[rec+12:]))
		minVal := fixedToWeight(minFixed)
		maxVal := fixedToWeight(maxFixed)
		if minVal < maxVal {
			return minVal, maxVal, true
		}
		return 0, 0, false
	}
	return 0, 0, false
}

func fixedToWeight(v int32) int {
	// 16.16 fixed-point rounded to nearest integer and clamped to [1, 1000].
	n := int((int64(v) + 0x8000) >> 16)
	return min(max(n, 1), 1000)
}
