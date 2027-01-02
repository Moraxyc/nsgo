package driver

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// svgBox is a viewBox in user space.
type svgBox struct{ x, y, w, h float32 }

// svgRootMetrics reads the document's viewBox, intrinsic width and height,
// and preserveAspectRatio from the root <svg> element's attributes.
func svgRootMetrics(viewBox string, hasBoxAttr bool, widthAttr string, hasW bool, heightAttr string, hasH bool, par string) (box svgBox, width, height Points, ax, ay float32, uniform, slice bool, err error) {
	hasBox := false
	if hasBoxAttr {
		f, err := svgNumbers4(viewBox)
		if err != nil {
			return svgBox{}, 0, 0, 0, 0, false, false, fmt.Errorf("svg: viewBox: %w", err)
		}
		box = svgBox{f[0], f[1], f[2], f[3]}
		if box.w < 0 || box.h < 0 {
			return svgBox{}, 0, 0, 0, 0, false, false, errors.New("svg: negative viewBox size")
		}
		hasBox = box.w > 0 && box.h > 0
	}
	var w, h float32
	if hasW {
		n, err := svgLengthOf(widthAttr, box.w)
		if err != nil {
			return svgBox{}, 0, 0, 0, 0, false, false, fmt.Errorf("svg: width: %w", err)
		}
		w = n
	}
	if hasH {
		n, err := svgLengthOf(heightAttr, box.h)
		if err != nil {
			return svgBox{}, 0, 0, 0, 0, false, false, fmt.Errorf("svg: height: %w", err)
		}
		h = n
	}
	switch {
	case hasW && hasH:
	case hasW && hasBox:
		h = w * box.h / box.w
	case hasH && hasBox:
		w = h * box.w / box.h
	}
	if (w <= 0 || h <= 0) && hasBox {
		w, h = box.w, box.h
	}
	if w <= 0 || h <= 0 || math.IsInf(float64(w), 0) || math.IsInf(float64(h), 0) {
		return svgBox{}, 0, 0, 0, 0, false, false, errors.New("svg: no size")
	}
	if !hasBox {
		box = svgBox{w: w, h: h}
	}
	ax, ay, uniform, slice = svgAspect(par)
	return box, Points(w), Points(h), ax, ay, uniform, slice, nil
}

// svgFit computes the origin (ox, oy) and scale (sx, sy) mapping box into
// the target rectangle (x, y, w, h) according to preserveAspectRatio.
func svgFit(box svgBox, ax, ay float32, uniform, slice bool, x, y, w, h float32) (ox, oy, sx, sy float32, ok bool) {
	vw, vh := box.w, box.h
	if vw <= 0 || vh <= 0 || w <= 0 || h <= 0 {
		return 0, 0, 0, 0, false
	}
	sx, sy = w/vw, h/vh
	if uniform {
		scale := min(sx, sy)
		if slice {
			scale = max(sx, sy)
		}
		if scale <= 0 {
			return 0, 0, 0, 0, false
		}
		sx, sy = scale, scale
		// Rounded before each add, here and in the other geometry of SVG, so arm64 fuses none into a multiply-add and the shapes match amd64's (#6163).
		ox = x + float32((w-float32(vw*scale))*ax)
		oy = y + float32((h-float32(vh*scale))*ay)
		return ox, oy, sx, sy, true
	}
	if sx <= 0 || sy <= 0 {
		return 0, 0, 0, 0, false
	}
	return x, y, sx, sy, true
}

// svgAspect reads preserveAspectRatio: where a viewBox aligns in its viewport
// on each axis, from 0 for its start to 1 for its end, whether it scales
// uniformly, which none turns off, and whether it then covers the viewport
// rather than fits in it.
func svgAspect(v string) (ax, ay float32, uniform, slice bool) {
	ax, ay, uniform = 0.5, 0.5, true
	if v == "" {
		return
	}
	nextTok := func(s string) (tok, rest string) {
		i := 0
		for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r' || s[i] == '\f') {
			i++
		}
		s = s[i:]
		if s == "" {
			return "", ""
		}
		j := 0
		for j < len(s) && s[j] != ' ' && s[j] != '\t' && s[j] != '\n' && s[j] != '\r' && s[j] != '\f' {
			j++
		}
		return s[:j], s[j:]
	}
	f0, rest := nextTok(v)
	if f0 == "defer" {
		f0, rest = nextTok(rest)
	}
	if f0 == "" {
		return
	}
	if f0 == "none" {
		return 0, 0, false, false
	}
	align := func(s string) float32 {
		switch s {
		case "Min":
			return 0
		case "Max":
			return 1
		}
		return 0.5
	}
	if len(f0) == 8 && f0[0] == 'x' && f0[4] == 'Y' {
		ax, ay = align(f0[1:4]), align(f0[5:8])
	}
	f1, _ := nextTok(rest)
	return ax, ay, true, f1 == "slice"
}

// parseCSSDeclarations reads "name: value" pairs separated by semicolons.
func parseCSSDeclarations(s string) [][2]string {
	var out [][2]string
	for decl := range strings.SplitSeq(s, ";") {
		name, value, ok := strings.Cut(decl, ":")
		if !ok {
			continue
		}
		name = strings.ToLower(strings.TrimSpace(name))
		value = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(value), "!important"))
		if name != "" && value != "" {
			out = append(out, [2]string{name, value})
		}
	}
	return out
}

// svgLength reads a length in user units. Absolute units convert at 96
// per inch, em and ex take a 16-unit font, and a percentage reads as its
// number.
func svgLength(v string) (float32, error) { return svgLengthOf(v, 100) }

// svgLengthOf reads a length as svgLength does, with percentages of ref.
func svgLengthOf(v string, ref float32) (float32, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, nil
	}
	sc := svgScanner{s: v}
	n, ok := sc.number()
	if !ok {
		return 0, fmt.Errorf("bad number %q", v)
	}
	switch strings.TrimSpace(v[sc.i:]) {
	case "%":
		n *= ref / 100
	case "pt":
		n *= 96.0 / 72
	case "pc":
		n *= 16
	case "in":
		n *= 96
	case "cm":
		n *= 96 / 2.54
	case "mm":
		n *= 96 / 25.4
	case "em", "rem":
		n *= 16
	case "ex":
		n *= 8
	}
	return n, nil
}

// svgNumbers4 reads exactly 4 numbers into a stack array without heap allocation.
func svgNumbers4(v string) ([4]float32, error) {
	sc := svgScanner{s: v}
	var out [4]float32
	for i := range 4 {
		sc.skip()
		if sc.eof() {
			return out, fmt.Errorf("want 4 numbers in %q", v)
		}
		f, ok := sc.number()
		if !ok {
			return out, fmt.Errorf("want 4 numbers in %q", v)
		}
		out[i] = f
	}
	return out, nil
}

// svgNumbers reads n numbers separated by space or commas, or every number
// when n is negative.
func svgNumbers(v string, n int) ([]float32, error) {
	sc := svgScanner{s: v}
	out := make([]float32, 0, max(n, 0))
	for n < 0 || len(out) < n {
		sc.skip()
		if sc.eof() {
			break
		}
		f, ok := sc.number()
		if !ok {
			return nil, fmt.Errorf("want %d numbers in %q", n, v)
		}
		out = append(out, f)
	}
	if n >= 0 && len(out) != n {
		return nil, fmt.Errorf("want %d numbers in %q", n, v)
	}
	return out, nil
}

// svgScanner reads numbers, flags and commands from an attribute value.
type svgScanner struct {
	s string
	i int
}

func (s *svgScanner) eof() bool { return s.i >= len(s.s) }

func (s *svgScanner) peek() byte {
	if s.eof() {
		return 0
	}
	return s.s[s.i]
}

func (s *svgScanner) next() byte {
	b := s.s[s.i]
	s.i++
	return b
}

// pow10f32 holds the powers of ten that are exact in IEEE 754 binary32
// (5^10 = 9,765,625 < 2^24). Dividing an exact float32 mantissa (< 2^24) by
// pow10f32[k] produces a single correctly-rounded float32 matching
// strconv.ParseFloat(s, 32) bit-for-bit.
var pow10f32 = [...]float32{
	1, 1e1, 1e2, 1e3, 1e4, 1e5, 1e6, 1e7, 1e8, 1e9, 1e10,
}

func (s *svgScanner) skip() {
	str := s.s
	i := s.i
	n := len(str)
	for i < n {
		switch str[i] {
		case ' ', '\t', '\n', '\r', '\f', ',':
			i++
		default:
			s.i = i
			return
		}
	}
	s.i = i
}

// numberStart reports whether a number starts here, after separators.
func (s *svgScanner) numberStart() bool {
	s.skip()
	if s.i >= len(s.s) {
		return false
	}
	b := s.s[s.i]
	return b >= '0' && b <= '9' || b == '.' || b == '+' || b == '-'
}

func (s *svgScanner) number() (float32, bool) {
	str := s.s
	i := s.i
	n := len(str)
	for i < n {
		switch str[i] {
		case ' ', '\t', '\n', '\r', '\f', ',':
			i++
		default:
			goto doneSkip
		}
	}
doneSkip:
	start := i
	if i >= n {
		s.i = i
		return 0, false
	}
	neg := false
	if str[i] == '-' {
		neg = true
		i++
	} else if str[i] == '+' {
		i++
	}
	var mant uint64
	digits := false
	exact := true
	for i < n {
		c := str[i] - '0'
		if c > 9 {
			break
		}
		digits = true
		if mant < 1<<24 {
			mant = mant*10 + uint64(c)
		} else {
			exact = false
		}
		i++
	}
	frac := 0
	if i < n && str[i] == '.' {
		i++
		for i < n {
			c := str[i] - '0'
			if c > 9 {
				break
			}
			digits = true
			if mant < 1<<24 && frac < 10 {
				mant = mant*10 + uint64(c)
				frac++
			} else {
				exact = false
			}
			i++
		}
	}
	if !digits {
		s.i = start
		return 0, false
	}
	hasExp := false
	if i < n && (str[i] == 'e' || str[i] == 'E') {
		j := i + 1
		if j < n && (str[j] == '+' || str[j] == '-') {
			j++
		}
		if j < n && str[j] >= '0' && str[j] <= '9' {
			for j < n && str[j] >= '0' && str[j] <= '9' {
				j++
			}
			i = j
			hasExp = true
		}
	}
	s.i = i
	if !hasExp && exact && mant < 1<<24 {
		f := float32(mant)
		if frac > 0 {
			f /= pow10f32[frac]
		}
		if neg {
			f = -f
		}
		return f, true
	}
	f, err := strconv.ParseFloat(str[start:i], 32)
	if err != nil {
		s.i = start
		return 0, false
	}
	return float32(f), true
}

// flag reads a single 0 or 1, which may run into the next number.
func (s *svgScanner) flag() (bool, bool) {
	s.skip()
	if s.eof() {
		return false, false
	}
	switch s.s[s.i] {
	case '0':
		s.i++
		return false, true
	case '1':
		s.i++
		return true, true
	}
	return false, false
}
