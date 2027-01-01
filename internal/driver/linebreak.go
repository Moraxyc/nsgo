package driver

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/clipperhouse/uax29/v2/graphemes"
)

// LineBreak is where the lines of a text that wraps may break. White space at the end of a line hangs past it, whatever the value.
type LineBreak uint8

const (
	// LineBreakAuto breaks where the platform does for the text's
	// language, such as after a hyphen, and inside a word wider than the
	// line. It is what a text no style sets one for does.
	LineBreakAuto LineBreak = iota + 1
	// LineBreakSpaces breaks at white space only, and between the
	// characters of a word only when the word alone is wider than the
	// line: "git status --short" never leaves "--" at a line's end.
	LineBreakSpaces
	// LineBreakAnywhere breaks between any two characters, for hashes and
	// long tokens, and never inside one, such as an accented letter or an
	// emoji of several code points.
	LineBreakAnywhere
)

// BreakingSpace reports whether a line may break after r under LineBreakSpaces: white space but the no-break spaces, and the zero width space, which is there to break lines.
func BreakingSpace(r rune) bool {
	if r < 0x80 {
		return r == ' ' || (r >= '\t' && r <= '\r')
	}
	switch r {
	case '\u00a0', '\u2007', '\u202f':
		return false
	case '\u200b':
		return true
	}
	return unicode.IsSpace(r)
}

// lineGlue reports whether r keeps the characters on both its sides on one line.
func lineGlue(r rune) bool { return r == '\u2060' || r == '\ufeff' }

// nextCluster returns the end of the cluster of text that starts at byte i: a grapheme cluster, with those a word joiner ties to it.
func nextCluster(text string, i int) int {
	// ASCII fast path: under UAX #29, two consecutive ASCII bytes never combine
	// except CR+LF, and neither can be a word joiner or combining mark.
	if i < len(text) {
		b0 := text[i]
		if b0 < 0x80 && b0 != '\r' && (i+1 == len(text) || text[i+1] < 0x80) {
			return i + 1
		}
	}
	for {
		it := graphemes.FromString(text[i:])
		if !it.Next() {
			return len(text)
		}
		i += len(it.Value())
		if i >= len(text) {
			return len(text)
		}
		before, _ := utf8.DecodeLastRuneInString(text[:i])
		after, _ := utf8.DecodeRuneInString(text[i:])
		if !lineGlue(before) && !lineGlue(after) {
			return i
		}
	}
}

// clusterEnds returns where the clusters of text[start:end] end.
func clusterEnds(text string, start, end int) []int {
	ends := make([]int, 0, end-start)
	sub := text[:end]
	for i := start; i < end; {
		i = nextCluster(sub, i)
		ends = append(ends, i)
	}
	return ends
}

// ClusterEnds returns where the characters LineBreakAnywhere breaks between end in text, white space included.
func ClusterEnds(text string) []int { return clusterEnds(text, 0, len(text)) }

// trimBreakingSpace returns the end of text[start:end] without the white space a line's end hangs.
func trimBreakingSpace(text string, start, end int) int {
	for end > start {
		b := text[end-1]
		if b < utf8.RuneSelf {
			if b == ' ' || (b >= '\t' && b <= '\r') {
				end--
				continue
			}
			break
		}
		r, n := utf8.DecodeLastRuneInString(text[start:end])
		if !BreakingSpace(r) {
			break
		}
		end -= n
	}
	return end
}

// LineUnits returns the byte ranges of text no line breaks inside where there is room for them, without the white space around them: its words under LineBreakSpaces, its characters under LineBreakAnywhere. The widest is the text's narrowest width. b is one of those two.
func LineUnits(b LineBreak, text string) [][2]int {
	var out [][2]int
	start := -1
	for i := 0; i < len(text); {
		r, n := utf8.DecodeRuneInString(text[i:])
		switch {
		case BreakingSpace(r):
			if start >= 0 {
				out = append(out, [2]int{start, i})
				start = -1
			}
		case b == LineBreakAnywhere:
			n = nextCluster(text, i) - i
			out = append(out, [2]int{i, i + n})
		case start < 0:
			start = i
		}
		i += n
	}
	if start >= 0 {
		out = append(out, [2]int{start, len(text)})
	}
	return out
}

// WrappedLine is a line WrapLines broke, in bytes of the text.
type WrappedLine struct {
	// Start is its first byte and End its last's end, the white space it
	// hangs and the line break that ends it included; Content is the end
	// without either.
	Start, Content, End int
	// First is whether it opens a paragraph, and Hard whether a line break
	// ends it.
	First, Hard bool
}

// WrapLines breaks text into the lines b asks for, LineBreakSpaces or LineBreakAnywhere, for engines whose platform cannot: as many characters to a line as fits says fit, one at least. fits is asked of content without the white space at its end, first when the line opens a paragraph, and answers yes to any shorter piece of what it did. A text that ends in a line break ends with an empty line.
func WrapLines(b LineBreak, text string, fits func(start, end int, first bool) bool) []WrappedLine {
	return wrapLinesWithCap(b, text, 0, fits)
}

func wrapLinesWithCap(b LineBreak, text string, estLines int, fits func(start, end int, first bool) bool) []WrappedLine {
	var out []WrappedLine
	if estLines > 0 {
		out = make([]WrappedLine, 0, estLines)
	}
	for at := 0; ; {
		end, next, hard := len(text), len(text), false
		for i := at; i < len(text); {
			c := text[i]
			if c < utf8.RuneSelf {
				if c == '\n' || c == '\r' || c == '\v' || c == '\f' {
					end, next, hard = i, i+1, true
					if c == '\r' && next < len(text) && text[next] == '\n' {
						next++
					}
					break
				}
				i++
				continue
			}
			r, size := utf8.DecodeRuneInString(text[i:])
			if MandatoryBreak(r) {
				end, next, hard = i, i+size, true
				break
			}
			i += size
		}
		out = wrapParagraph(b, out, text, at, end, fits)
		last := &out[len(out)-1]
		last.End, last.Hard = next, hard
		if !hard {
			return out
		}
		at = next
	}
}

// wrapParagraph appends the lines of text[start:end], which has no line break.
func wrapParagraph(b LineBreak, out []WrappedLine, text string, start, end int, fits func(start, end int, first bool) bool) []WrappedLine {
	holds := func(start, end int, first bool) bool { return end <= start || fits(start, end, first) }
	whole := trimBreakingSpace(text, start, end)
	if holds(start, whole, true) {
		return append(out, WrappedLine{Start: start, Content: whole, End: end, First: true})
	}
	para := text[:end]
	// stops are where the paragraph may break, each past the white space
	// before it.
	var stopsBuf [64]int
	var stops []int
	if b == LineBreakAnywhere {
		if end-start <= len(stopsBuf) {
			stops = stopsBuf[:0]
		} else {
			stops = make([]int, 0, end-start)
		}
		for i := start; i < end; {
			e := nextCluster(para, i)
			if e == end {
				stops = append(stops, e)
			} else if para[e] < 0x80 {
				if !BreakingSpace(rune(para[e])) {
					stops = append(stops, e)
				}
			} else if r, _ := utf8.DecodeRuneInString(para[e:]); !BreakingSpace(r) {
				stops = append(stops, e)
			}
			i = e
		}
	} else {
		estStops := max((end-start)/6, 8)
		if estStops <= len(stopsBuf) {
			stops = stopsBuf[:0]
		} else {
			stops = make([]int, 0, estStops)
		}
		space := false
		for i := start; i < end; {
			var s bool
			var n int
			if para[i] < 0x80 {
				s = BreakingSpace(rune(para[i]))
				n = 1
			} else {
				var r rune
				r, n = utf8.DecodeRuneInString(para[i:])
				s = BreakingSpace(r)
			}
			if s != space {
				if space {
					stops = append(stops, i)
				}
				space = s
			}
			i += n
		}
		stops = append(stops, end)
	}
	first := true
	add := func(to int) {
		out = append(out, WrappedLine{Start: start, Content: trimBreakingSpace(text, start, to), End: to, First: first})
		start, first = to, false
	}
	guess := 1
	for start < end {
		for len(stops) > 0 && stops[0] <= start {
			stops = stops[1:]
		}
		n := mostThatFit(stops, guess, func(stop int) bool {
			return holds(start, trimBreakingSpace(text, start, stop), first)
		})
		if n > 0 {
			guess = n
			add(stops[n-1])
			continue
		}
		if b == LineBreakAnywhere {
			// One character, however wide.
			add(stops[0])
			continue
		}
		// A word wider than the line: its characters.
		word := trimBreakingSpace(text, start, stops[0])
		ends := clusterEnds(para[:word], start, word)
		n = max(mostThatFit(ends, 1, func(e int) bool { return holds(start, e, first) }), 1)
		if n == len(ends) {
			add(stops[0])
			continue
		}
		add(ends[n-1])
	}
	return out
}

// mostThatFit returns how many of stops, in order, fit: it looks around guess first, as a text's lines hold about as many each, so a long text is not measured whole for each line.
func mostThatFit(stops []int, guess int, fits func(int) bool) int {
	lo, hi := 0, len(stops)+1 // the first lo fit, hi do not
	for step := max(guess, 1); lo+step < hi; step *= 2 {
		if !fits(stops[lo+step-1]) {
			hi = lo + step
			break
		}
		lo += step
	}
	l, r := lo, hi-1
	for l < r {
		mid := int(uint(l+r) >> 1)
		if fits(stops[mid]) {
			l = mid + 1
		} else {
			r = mid
		}
	}
	return l
}

// WrapText is WrapLines by width: advances holds, at the byte each character starts at, how wide it is with the text on one line, 0 at other bytes. Lines are no wider than limit, a paragraph's first with indent before it. tab, when more than 0, is how far apart the text's tab stops are: a tab is as wide as where it falls makes it, not as advances say, and goes on to the next stop where it would be narrower than leastTab.
func WrapText(b LineBreak, text string, advances []Points, limit, indent, tab, leastTab Points) []WrappedLine {
	if limit.IsAuto() {
		return WrapLines(b, text, func(int, int, bool) bool { return true })
	}
	tabs := tab > 0 && strings.IndexByte(text, '\t') >= 0
	if !tabs && len(advances) >= len(text) {
		return wrapTextNoTabs(b, text, advances, float64(limit), float64(max(indent, 0)))
	}
	var sumBuf [256]float64
	var sums []float64
	if len(advances) < len(sumBuf) {
		sums = sumBuf[:len(advances)+1]
		sums[0] = 0
	} else {
		sums = make([]float64, len(advances)+1)
	}
	for i, w := range advances {
		sums[i+1] = sums[i] + float64(w)
	}
	estLines := 1
	if limit > 0 && len(sums) > 0 {
		estLines = max(int(sums[len(sums)-1]/float64(limit))+2, 4)
	}
	return wrapLinesWithCap(b, text, estLines, func(start, end int, first bool) bool {
		x := 0.0
		if first {
			x = float64(max(indent, 0))
		}
		if !tabs {
			return x+sums[end]-sums[start] <= float64(limit)
		}
		for at := start; at < end; {
			n := strings.IndexByte(text[at:end], '\t')
			if n < 0 {
				x += sums[end] - sums[at]
				break
			}
			x += sums[at+n] - sums[at]
			stop := (math.Floor(x/float64(tab)) + 1) * float64(tab)
			if stop-x < float64(leastTab) {
				stop += float64(tab)
			}
			x = stop
			at += n + 1
		}
		return x <= float64(limit)
	})
}

func isBreakingSpaceAt(s string, i int) bool {
	b := s[i]
	if b < utf8.RuneSelf {
		return b == ' ' || (b >= '\t' && b <= '\r')
	}
	r, _ := utf8.DecodeRuneInString(s[i:])
	return BreakingSpace(r)
}

func sumAdvances(advances []Points, start, end int) float64 {
	var total float64
	for i := start; i < end; i++ {
		total += float64(advances[i])
	}
	return total
}

func wrapTextNoTabs(b LineBreak, text string, advances []Points, limit, indent float64) []WrappedLine {
	estLines := 4
	if limit > 0 && len(text) > 0 {
		var total float64
		for i := range len(text) {
			total += float64(advances[i])
		}
		estLines = max(int(total/limit)+2, 4)
	}
	out := make([]WrappedLine, 0, estLines)
	for at := 0; ; {
		end, next, hard := len(text), len(text), false
		for i := at; i < len(text); {
			c := text[i]
			if c < utf8.RuneSelf {
				if c == '\n' || c == '\r' || c == '\v' || c == '\f' {
					end, next, hard = i, i+1, true
					if c == '\r' && next < len(text) && text[next] == '\n' {
						next++
					}
					break
				}
				i++
				continue
			}
			r, size := utf8.DecodeRuneInString(text[i:])
			if MandatoryBreak(r) {
				end, next, hard = i, i+size, true
				break
			}
			i += size
		}
		if b == LineBreakAnywhere {
			out = wrapParagraphTextAnywhere(out, text, advances, at, end, limit, indent)
		} else {
			out = wrapParagraphTextSpaces(out, text, advances, at, end, limit, indent)
		}
		last := &out[len(out)-1]
		last.End, last.Hard = next, hard
		if !hard {
			return out
		}
		at = next
	}
}

func wrapParagraphTextSpaces(out []WrappedLine, text string, advances []Points, start, end int, limit, indent float64) []WrappedLine {
	whole := trimBreakingSpace(text, start, end)
	if whole <= start || indent+sumAdvances(advances, start, whole) <= limit {
		return append(out, WrappedLine{Start: start, Content: whole, End: end, First: true})
	}
	para := text[:end]
	first := true
	lineStart := start
	for lineStart < end {
		xInit := 0.0
		if first {
			xInit = indent
		}
		x := 0.0
		lastNonSpaceEnd := lineStart
		xAtLastNonSpace := 0.0
		bestStop := -1
		bestContent := lineStart
		space := false
		i := lineStart
		for i < end {
			var isSp bool
			var n int
			if para[i] < utf8.RuneSelf {
				b := para[i]
				isSp = b == ' ' || (b >= '\t' && b <= '\r')
				n = 1
			} else {
				r, sz := utf8.DecodeRuneInString(para[i:])
				isSp = BreakingSpace(r)
				n = sz
			}
			if isSp != space {
				if space {
					// Transition space -> !space: i is a break stop.
					if lastNonSpaceEnd <= lineStart || xInit+xAtLastNonSpace <= limit {
						bestStop = i
						bestContent = lastNonSpaceEnd
					} else {
						break
					}
				}
				space = isSp
			}
			if n == 1 {
				x += float64(advances[i])
			} else {
				x += sumAdvances(advances, i, i+n)
			}
			i += n
			if !isSp {
				lastNonSpaceEnd = i
				xAtLastNonSpace = x
			}
		}
		if i == end {
			// Final stop at end.
			if lastNonSpaceEnd <= lineStart || xInit+xAtLastNonSpace <= limit {
				out = append(out, WrappedLine{Start: lineStart, Content: lastNonSpaceEnd, End: end, First: first})
				return out
			}
		}
		if bestStop >= 0 {
			out = append(out, WrappedLine{Start: lineStart, Content: bestContent, End: bestStop, First: first})
			lineStart = bestStop
			first = false
			continue
		}
		// Single word wider than the line: find the first stop (end of word + trailing space)
		// and break the word cluster-by-cluster without allocating stops/clusterEnds.
		firstStop := min(i, end)
		wordEnd := lastNonSpaceEnd
		wordSub := para[:wordEnd]
		wx := 0.0
		fitEnd := -1
		for pos := lineStart; pos < wordEnd; {
			nextPos := nextCluster(wordSub, pos)
			if nextPos == pos+1 {
				wx += float64(advances[pos])
			} else {
				wx += sumAdvances(advances, pos, nextPos)
			}
			if xInit+wx <= limit {
				fitEnd = nextPos
				pos = nextPos
			} else {
				if fitEnd < 0 {
					fitEnd = nextPos
				}
				break
			}
		}
		if fitEnd < 0 || fitEnd >= wordEnd {
			out = append(out, WrappedLine{Start: lineStart, Content: wordEnd, End: firstStop, First: first})
			lineStart = firstStop
		} else {
			out = append(out, WrappedLine{Start: lineStart, Content: fitEnd, End: fitEnd, First: first})
			lineStart = fitEnd
		}
		first = false
	}
	return out
}

func wrapParagraphTextAnywhere(out []WrappedLine, text string, advances []Points, start, end int, limit, indent float64) []WrappedLine {
	whole := trimBreakingSpace(text, start, end)
	if whole <= start || indent+sumAdvances(advances, start, whole) <= limit {
		return append(out, WrappedLine{Start: start, Content: whole, End: end, First: true})
	}
	para := text[:end]
	first := true
	lineStart := start
	for lineStart < end {
		xInit := 0.0
		if first {
			xInit = indent
		}
		x := 0.0
		lastNonSpaceEnd := lineStart
		xAtLastNonSpace := 0.0
		bestStop := -1
		bestContent := lineStart
		firstStop := -1
		firstContent := lineStart
		i := lineStart
		for i < end {
			e := nextCluster(para, i)
			if e == i+1 {
				x += float64(advances[i])
			} else {
				x += sumAdvances(advances, i, e)
			}
			// A cluster contributes non-space content up to its last non-breaking-space
			// byte; a word joiner can glue non-space text to a trailing breaking space.
			if e == i+1 {
				b := para[i]
				if b != ' ' && (b < '\t' || b > '\r') {
					lastNonSpaceEnd = e
					xAtLastNonSpace = x
				}
			} else if trimmed := trimBreakingSpace(para, i, e); trimmed > i {
				lastNonSpaceEnd = trimmed
				if trimmed == e {
					xAtLastNonSpace = x
				} else {
					xAtLastNonSpace = x - sumAdvances(advances, trimmed, e)
				}
			}
			if e == end || !isBreakingSpaceAt(para, e) {
				if firstStop < 0 {
					firstStop = e
					firstContent = lastNonSpaceEnd
				}
				if lastNonSpaceEnd <= lineStart || xInit+xAtLastNonSpace <= limit {
					bestStop = e
					bestContent = lastNonSpaceEnd
				} else {
					break
				}
			}
			i = e
		}
		if bestStop >= 0 {
			out = append(out, WrappedLine{Start: lineStart, Content: bestContent, End: bestStop, First: first})
			lineStart = bestStop
		} else {
			out = append(out, WrappedLine{Start: lineStart, Content: firstContent, End: firstStop, First: first})
			lineStart = firstStop
		}
		first = false
	}
	return out
}

// SpreadAdvances readies for WrapText the advances of clusters that hold several characters, such as an fi ligature, whose width is all at the byte the cluster starts at: each of its characters takes as much of it. starts says where a cluster starts, by byte; a line break belongs to none.
func SpreadAdvances(text string, advances []Points, starts []bool) {
	var ends []int
	for i := 0; i < len(text); {
		if !starts[i] {
			i++
			continue
		}
		to := i + 1
		for to < len(text) && !starts[to] && text[to] != '\n' && text[to] != '\r' {
			to++
		}
		if to-i > 1 && utf8.RuneCountInString(text[i:to]) > 1 {
			ends = ends[:0]
			for at := i; at < to; {
				at = nextCluster(text[:to], at)
				ends = append(ends, at)
			}
			each, at := advances[i]/Points(len(ends)), i
			for _, end := range ends {
				advances[at] = each
				at = end
			}
		}
		i = to
	}
}
