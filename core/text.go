package core

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Text is laid out once: the engine prepares it with the platform's
// TextEngine, measures it at the widths layout asks for and lays it out
// at its final size. The main thread only draws the result.

// AttachmentLayout is a TextLayout of text with attachments. The engine
// asks it where each went after laying the text out.
type AttachmentLayout interface {
	// Attachment returns the box of attachment i in the content box, or
	// false when the line limit cut it off.
	Attachment(i int) (Bounds, bool)
}

// LineLayout is a TextLayout that reports its lines. The core asks it
// only when the text has an OnTextLayout handler, on the engine side,
// before the layout goes to the main thread; the core fills Text in.
type LineLayout interface {
	TextLines() []TextLine
}

// ApproxTextEngine measures text without a platform: every character is
// 0.6 of the font size wide, lines are 1.2 of it tall, and lines wrap at
// spaces unless the style's LineBreak says otherwise. Its font's ascent is the line, its descent 0 and its x height
// half the font size. Headless tests use it.
type ApproxTextEngine struct{}

var (
	approxTextPool   = sync.Pool{New: func() any { return &approxText{} }}
	approxLayoutPool = sync.Pool{New: func() any { return &ApproxLayout{} }}
)

// DrawsColorsFromText implements driver.TextColorAtDraw: ApproxLayout stores
// only geometry and lines, never foreground colors.
func (ApproxTextEngine) DrawsColorsFromText() bool { return true }

// Prepare implements TextEngine.
func (ApproxTextEngine) Prepare(t *driver.AttributedText) driver.PreparedText {
	a := approxTextPool.Get().(*approxText)
	a.t = *t
	a.attsUnsorted = attachmentsUnsorted(a.t.Attachments)
	return a
}

type approxText struct {
	t            driver.AttributedText
	attsUnsorted bool
}

// ApproxLayout is the TextLayout of ApproxTextEngine: the text's lines.
type ApproxLayout struct {
	Lines []string
	Size  Size
	// lines are the lines' boxes and offsets, for TextLines.
	lines []TextLine
	// attachments are the boxes of the text's attachments, cut off
	// unless shown.
	attachments []approxBox
	// carets hit-tests the lines, computed lazily on first caret query.
	carets      driver.CaretLayout
	caretsReady bool
	srcText     string
	srcCW       Points
	srcAtts     []driver.TextAttachment
	rawLines    []approxLine
	rawSingle   approxLine
	hasSingle   bool
	vertical    bool
	// inline single-line backing arrays avoid heap slices for the common case.
	lineTextBuf [1]string
	lineBoxBuf  [1]TextLine
	// pooled marks a layout handed out by approxText.Layout so Release
	// returns it to approxLayoutPool at most once.
	pooled    bool
	extraRefs atomic.Int32
}

type approxBox struct {
	box   Bounds
	shown bool
}

// Retain implements driver.SharedTextLayout.
func (l *ApproxLayout) Retain() {
	if l != nil {
		l.extraRefs.Add(1)
	}
}

// Release implements TextLayout.
func (l *ApproxLayout) Release() {
	if l == nil {
		return
	}
	if l.extraRefs.Add(-1) >= 0 {
		return
	}
	if !l.pooled {
		return
	}
	l.pooled = false
	l.extraRefs.Store(0)
	l.Size = Size{}
	l.carets = nil
	l.caretsReady = false
	l.srcText = ""
	l.srcCW = 0
	l.srcAtts = nil
	l.rawSingle = approxLine{}
	l.hasSingle = false
	l.vertical = false
	l.lineTextBuf[0] = ""
	l.lineBoxBuf[0] = TextLine{}

	const maxPooledCap = 64
	if cap(l.rawLines) <= maxPooledCap {
		clear(l.rawLines)
		l.rawLines = l.rawLines[:0]
	} else {
		l.rawLines = nil
	}
	if cap(l.Lines) > 1 && cap(l.Lines) <= maxPooledCap {
		clear(l.Lines)
		l.Lines = l.Lines[:0]
	} else {
		l.Lines = nil
	}
	if cap(l.lines) > 1 && cap(l.lines) <= maxPooledCap {
		clear(l.lines)
		l.lines = l.lines[:0]
	} else {
		l.lines = nil
	}
	if cap(l.attachments) <= maxPooledCap {
		clear(l.attachments)
		l.attachments = l.attachments[:0]
	} else {
		l.attachments = nil
	}
	approxLayoutPool.Put(l)
}

// TextLines implements LineLayout.
func (l *ApproxLayout) TextLines() []TextLine { return l.lines }

func (l *ApproxLayout) ensureCarets() {
	if l.caretsReady {
		return
	}
	l.caretsReady = true
	lines := l.rawLines
	if l.hasSingle {
		lines = []approxLine{l.rawSingle}
	}
	l.carets = buildApproxCarets(l.srcText, l.srcCW, l.srcAtts, lines, l.lines)
}

// HitTest returns the caret nearest p in the layout's content box.
func (l *ApproxLayout) HitTest(p Point) Caret {
	l.ensureCarets()
	return l.carets.HitTest(p)
}

// CaretRect returns the caret at c, as high as its line.
func (l *ApproxLayout) CaretRect(c Caret) (Bounds, bool) {
	l.ensureCarets()
	return l.carets.CaretRect(c)
}

// RangeRects appends to out the boxes covering UTF-16 offsets start to
// end.
func (l *ApproxLayout) RangeRects(start, end int, out []Bounds) []Bounds {
	l.ensureCarets()
	return l.carets.RangeRects(start, end, out)
}

// Attachment implements AttachmentLayout.
func (l *ApproxLayout) Attachment(i int) (Bounds, bool) {
	if i < 0 || i >= len(l.attachments) {
		return Bounds{}, false
	}
	return l.attachments[i].box, l.attachments[i].shown
}

func (a approxText) charWidth() Points { return a.t.Style.Font.Size*0.6 + a.t.Style.LetterSpacing }

// indent is how far each paragraph's first line starts in.
func (a approxText) indent() Points { return max(a.t.Style.Indent, 0) }
func (a approxText) lineHeight() Points {
	if h := a.t.Style.LineHeight; h > 0 {
		return h
	}
	return a.t.Style.Font.Size * 1.2
}

// fontMetrics splits the line height into ascent above the baseline and descent below it,
// distributing extra explicit LineHeight as half-leading so middle- or descent-aligned inline
// attachments do not add their entire below-baseline extent on top of lineHeight.
func (a approxText) fontMetrics() (font driver.FontExtent, baseAscent, baseDescent Points) {
	fs := a.t.Style.Font.Size
	lh := a.lineHeight()
	nat := fs * 1.2
	fontDescent := fs * 0.25
	font = driver.FontExtent{
		Ascent:  nat - fontDescent,
		Descent: fontDescent,
		XHeight: fs / 2,
	}
	if lh >= nat {
		lead := (lh - nat) / 2
		baseAscent = font.Ascent + lead
		return font, baseAscent, lh - baseAscent
	}
	if nat > 0 {
		baseAscent = lh * (font.Ascent / nat)
		return font, baseAscent, lh - baseAscent
	}
	return font, 0, 0
}

// approxLine is a line of approxText: its words joined by single spaces,
// and where its attachments sit.
type approxLine struct {
	text           string
	start, end     int // byte offsets of its first and last words
	width          Points
	ascent, height Points
	atts           []approxAtt
	// indent is where the line starts: the text's indent on a
	// paragraph's first line, which width counts in.
	indent Points
}

type approxAtt struct {
	index int    // in the text's attachments
	x     Points // from the line's start
}

func attachmentsUnsorted(atts []driver.TextAttachment) bool {
	for i := 1; i < len(atts); i++ {
		if atts[i].Offset < atts[i-1].Offset {
			return true
		}
	}
	return false
}

func attachmentAt(atts []driver.TextAttachment, i int, unsorted bool) int {
	if unsorted {
		for k, at := range atts {
			if at.Offset == i {
				return k
			}
		}
		return -1
	}
	k, ok := slices.BinarySearchFunc(atts, i, func(at driver.TextAttachment, target int) int {
		return cmp.Compare(at.Offset, target)
	})
	if !ok {
		return -1
	}
	return k
}

// attachmentAt returns the index of the attachment at byte offset i.
// Attachments are in offset order, so the search is binary (which
// returns the earliest of equals, as a linear scan would): measuring
// a text with many attachments asks after every rune, not only
// attachment runes. Unsorted inputs fall back to a linear scan.
func (a approxText) attachmentAt(i int) int {
	return attachmentAt(a.t.Attachments, i, a.attsUnsorted)
}

// chunk fits a prefix of a wide word, always consuming one character and keeping a spacer joined to its neighboring character on either side.
func (a approxText) chunk(word string, at int, limit Points) (fit, chunk int) {
	var w Points
	cw := a.charWidth()
	for i := 0; i < len(word); {
		advance := Points(0)
		end, count := i, 0
		for end < len(word) {
			r, n := utf8.DecodeRuneInString(word[end:])
			switch r {
			case '\u2060':
			case driver.AttachmentRune:
				if k := a.attachmentAt(at + end); k >= 0 {
					advance += a.t.Attachments[k].Size.Width
				} else {
					advance += cw
				}
			default:
				advance += cw
			}
			end += n
			count++
			if r != '\u2060' && !strings.HasPrefix(word[end:], driver.PaddingGlue) {
				break
			}
		}
		if i > 0 && w+advance > limit {
			break
		}
		fit = end
		chunk += count
		w += advance
		i = end
	}
	return
}

// wordExceedsWidth reports whether word, which starts at byte offset at,
// is wider than limit. It stops as soon as the running sum passes limit,
// so breaking a long word checks each chunk's prefix once instead of
// re-measuring the whole remaining word per chunk. Callers reach it only
// with cw > 0, and attachment widths are layout sizes, not negative as
// constructed, so the running sum is monotonic. If any attachment within
// word has a negative or NaN width, which no constructor produces, it
// falls back to the exact full sum instead of trusting the early stop.
func (a approxText) wordExceedsWidth(word string, at int, limit Points) bool {
	cw := a.charWidth()
	if len(a.t.Attachments) == 0 {
		var w Points
		for i := 0; i < len(word); {
			if word[i] < utf8.RuneSelf {
				w += cw
				if w > limit {
					return true
				}
				i++
				continue
			}
			r, n := utf8.DecodeRuneInString(word[i:])
			i += n
			if r == '\u2060' {
				continue
			}
			w += cw
			if w > limit {
				return true
			}
		}
		return false
	}
	for _, att := range a.t.Attachments {
		if att.Offset >= at && att.Offset < at+len(word) && (att.Size.Width < 0 || math.IsNaN(float64(att.Size.Width))) {
			return a.wordWidth(word, at) > limit
		}
	}
	var w Points
	for i, r := range word {
		if r == '\u2060' {
			continue
		}
		rw := cw
		if r == driver.AttachmentRune {
			if k := a.attachmentAt(at + i); k >= 0 {
				rw = a.t.Attachments[k].Size.Width
			}
		}
		w += rw
		if w > limit {
			return true
		}
	}
	return false
}

// wordWidth is the width of word, which starts at byte offset at.
func (a approxText) wordWidth(word string, at int) Points {
	cw := a.charWidth()
	if len(a.t.Attachments) == 0 {
		runes := 0
		for i := 0; i < len(word); {
			if word[i] < utf8.RuneSelf {
				runes++
				i++
				continue
			}
			r, n := utf8.DecodeRuneInString(word[i:])
			if r != '\u2060' {
				runes++
			}
			i += n
		}
		return Points(runes) * cw
	}
	var w Points
	for i, r := range word {
		if r == driver.AttachmentRune {
			if k := a.attachmentAt(at + i); k >= 0 {
				w += a.t.Attachments[k].Size.Width
				continue
			}
		}
		if r != '\u2060' {
			w += cw
		}
	}
	return w
}

// brokenLines appends the lines of a text whose style says where they break (driver.LineBreak), which maxWidth wraps.
func (a approxText) brokenLines(out []approxLine, maxWidth Points) []approxLine {
	cw, indent := a.charWidth(), a.indent()
	font, baseAscent, baseDescent := a.fontMetrics()
	lead := func(first bool) Points {
		if first {
			return indent
		}
		return 0
	}
	// walk calls f with the width and attachment, or -1, of each character of a line, its spaces collapsed into one as buildApproxCarets collapses them.
	walk := func(start, end int, f func(w Points, att int) bool) {
		space := false
		for i, r := range a.t.Text[start:end] {
			w, k := cw, -1
			switch {
			case r == '\u2060', r == ' ' && space:
				w = 0
			case r == driver.AttachmentRune:
				if k = a.attachmentAt(start + i); k >= 0 {
					w = a.t.Attachments[k].Size.Width
				}
			}
			space = r == ' '
			if !f(w, k) {
				return
			}
		}
	}
	lines := driver.WrapLines(a.t.Style.LineBreak, a.t.Text, func(start, end int, first bool) bool {
		if maxWidth.IsAuto() || cw <= 0 {
			return true
		}
		x := lead(first)
		walk(start, end, func(w Points, _ int) bool {
			x += w
			return x <= maxWidth+0.01
		})
		return x <= maxWidth+0.01
	})
	for _, l := range lines {
		line := approxLine{text: a.t.Text[l.Start:l.Content], start: l.Start, end: l.Content, indent: lead(l.First), ascent: baseAscent}
		line.width = line.indent
		below := baseDescent
		walk(l.Start, l.Content, func(w Points, k int) bool {
			if k >= 0 {
				line.atts = append(line.atts, approxAtt{index: k, x: line.width})
				above, b := a.t.Attachments[k].Extent(font)
				line.ascent, below = max(line.ascent, above), max(below, b)
			}
			line.width += w
			return true
		})
		line.height = line.ascent + below
		out = append(out, line)
		if n := a.t.MaxLines; n > 0 && len(out) == n {
			break
		}
	}
	return out
}

func (a approxText) appendLines(out []approxLine, maxWidth Points) []approxLine {
	if a.t.Style.LineBreak != 0 {
		return a.brokenLines(out, maxWidth)
	}
	cw := a.charWidth()
	font, baseAscent, baseDescent := a.fontMetrics()
	noAtts := len(a.t.Attachments) == 0
	var line approxLine
	started := false
	contiguous := false
	start := 0 // the paragraph's byte offset
	indent := a.indent()
	maxLines := a.t.MaxLines
	flush := func() bool {
		line.ascent = baseAscent
		below := baseDescent
		if !started {
			line.start, line.end = start, start
		}
		for _, at := range line.atts {
			above, b := a.t.Attachments[at.index].Extent(font)
			line.ascent = max(line.ascent, above)
			below = max(below, b)
		}
		line.height = line.ascent + below
		out = append(out, line)
		line, started, contiguous = approxLine{}, false, false
		return maxLines > 0 && len(out) >= maxLines
	}
	place := func(word string, at int, knownW Points) {
		if started {
			line.width += cw
			if contiguous && at == line.end+1 {
				line.end = at + len(word)
				line.text = a.t.Text[line.start:line.end]
			} else {
				contiguous = false
				line.text += " " + word
				line.end = at + len(word)
			}
		} else {
			line.start = at
			line.end = at + len(word)
			line.text = word
			contiguous = true
		}
		if noAtts {
			if knownW >= 0 {
				line.width += knownW
			} else {
				line.width += a.wordWidth(word, at)
			}
		} else {
			for i, r := range word {
				if r == driver.AttachmentRune {
					if k := a.attachmentAt(at + i); k >= 0 {
						line.atts = append(line.atts, approxAtt{index: k, x: line.width})
						line.width += a.t.Attachments[k].Size.Width
						continue
					}
				}
				if r != '\u2060' {
					line.width += cw
				}
			}
		}
		started = true
	}
	text := a.t.Text
	unbounded := maxWidth.IsAuto() || cw <= 0
	for {
		var para string
		nl := strings.IndexByte(text[start:], '\n')
		if nl < 0 {
			para = text[start:]
		} else {
			para = text[start : start+nl]
		}
		line.width, line.indent = indent, indent
		for i := 0; i < len(para); {
			if para[i] == ' ' {
				i++
				continue
			}
			j := i
			runes := 0
			if noAtts {
				for j < len(para) {
					b := para[j]
					if b == ' ' {
						break
					}
					if b < utf8.RuneSelf {
						runes++
						j++
						continue
					}
					r, sz := utf8.DecodeRuneInString(para[j:])
					if r != '\u2060' {
						runes++
					}
					j += sz
				}
			} else {
				for j < len(para) && para[j] != ' ' {
					j++
				}
			}
			word, at := para[i:j], start+i
			i = j
			if unbounded {
				if noAtts {
					place(word, at, Points(runes)*cw)
				} else {
					place(word, at, -1)
				}
				continue
			}
			var ww Points
			if noAtts {
				ww = Points(runes) * cw
			} else {
				ww = a.wordWidth(word, at)
			}
			if started && line.width+cw+ww > maxWidth+0.01 {
				if flush() {
					return out
				}
			}
			// A word that does not fit after the indent breaks as one wider than the line does.
			limit := maxWidth - line.width
			// A word wider than the line breaks between its characters.
			if ww > limit+0.01 {
				if !noAtts {
					runes = utf8.RuneCountInString(word)
				}
				broke := false
				for runes > 1 && a.wordExceedsWidth(word, at, limit+0.01) {
					fit, chunk := a.chunk(word, at, limit+0.01)
					if fit >= len(word) {
						break
					}
					place(word[:fit], at, -1)
					if flush() {
						return out
					}
					word, at = word[fit:], at+fit
					runes -= chunk
					limit = maxWidth
					broke = true
				}
				if broke {
					ww = -1
				}
			}
			place(word, at, ww)
		}
		if flush() || nl < 0 {
			return out
		}
		start += nl + 1
	}
}

func (a approxText) size(lines []approxLine) Size {
	var s Size
	for _, l := range lines {
		s.Width = max(s.Width, l.width)
		s.Height += l.height
	}
	return s
}

// singleLine handles the common case: a single paragraph without attachments,
// leading/trailing spaces, or collapsed double spaces that fits within maxWidth.
func (a *approxText) singleLine(maxWidth Points) (approxLine, bool) {
	if len(a.t.Attachments) > 0 {
		return approxLine{}, false
	}
	s := a.t.Text
	if s == "" {
		_, baseAscent, baseDescent := a.fontMetrics()
		return approxLine{ascent: baseAscent, height: baseAscent + baseDescent}, true
	}
	if s[0] == ' ' || s[len(s)-1] == ' ' {
		return approxLine{}, false
	}
	cw := a.charWidth()
	indent := a.indent()
	bounded := !maxWidth.IsAuto() && cw > 0
	maxRunes := 0
	if bounded {
		avail := maxWidth + 0.01 - indent
		if avail < 0 {
			return approxLine{}, false
		}
		// Add 1 rune slack so the exact float check below decides the boundary.
		maxRunes = int(avail/cw) + 1
		if len(s) > maxRunes*4 {
			return approxLine{}, false
		}
	}
	var runes int
	prevSpace := false
	for i := 0; i < len(s); {
		b := s[i]
		if b > ' ' && b < utf8.RuneSelf {
			prevSpace = false
			runes++
			if bounded && runes > maxRunes {
				return approxLine{}, false
			}
			i++
			continue
		}
		if b < utf8.RuneSelf {
			if b == '\n' {
				return approxLine{}, false
			}
			if b == ' ' {
				if prevSpace {
					return approxLine{}, false
				}
				prevSpace = true
			} else {
				prevSpace = false
			}
			runes++
			if bounded && runes > maxRunes {
				return approxLine{}, false
			}
			i++
		} else {
			prevSpace = false
			_, sz := utf8.DecodeRuneInString(s[i:])
			runes++
			if bounded && runes > maxRunes {
				return approxLine{}, false
			}
			i += sz
		}
	}
	w := indent + Points(runes)*cw
	if bounded && w > maxWidth+0.01 {
		return approxLine{}, false
	}
	_, baseAscent, baseDescent := a.fontMetrics()
	return approxLine{text: s, start: 0, end: len(s), width: w, ascent: baseAscent, height: baseAscent + baseDescent, indent: indent}, true
}

func (a *approxText) measureLines(maxWidth Points) Size {
	if a.t.Style.LineBreak != 0 {
		return a.size(a.brokenLines(nil, maxWidth))
	}
	var total Size
	cw := a.charWidth()
	font, baseAscent, baseDescent := a.fontMetrics()
	maxLines := a.t.MaxLines
	lineCount := 0
	var lineW, lineAscent, lineBelow Points
	started := false
	start := 0
	indent := a.indent()
	flush := func() bool {
		ascent := max(baseAscent, lineAscent)
		below := max(baseDescent, lineBelow)
		h := ascent + below
		total.Width = max(total.Width, lineW)
		total.Height += h
		lineCount++
		lineW, lineAscent, lineBelow = 0, 0, 0
		started = false
		return maxLines > 0 && lineCount >= maxLines
	}
	noAtts := len(a.t.Attachments) == 0
	place := func(word string, at int, knownW Points) {
		if started {
			lineW += cw
		}
		if noAtts {
			if knownW >= 0 {
				lineW += knownW
			} else {
				lineW += a.wordWidth(word, at)
			}
		} else {
			for i, r := range word {
				if r == driver.AttachmentRune {
					if k := a.attachmentAt(at + i); k >= 0 {
						att := a.t.Attachments[k]
						lineW += att.Size.Width
						above, below := att.Extent(font)
						lineAscent = max(lineAscent, above)
						lineBelow = max(lineBelow, below)
						continue
					}
				}
				if r != '\u2060' {
					lineW += cw
				}
			}
		}
		started = true
	}
	text := a.t.Text
	unbounded := maxWidth.IsAuto() || cw <= 0
	for {
		var para string
		nl := strings.IndexByte(text[start:], '\n')
		if nl < 0 {
			para = text[start:]
		} else {
			para = text[start : start+nl]
		}
		lineW = indent
		for i := 0; i < len(para); {
			if para[i] == ' ' {
				i++
				continue
			}
			j := i
			runes := 0
			if noAtts {
				for j < len(para) {
					b := para[j]
					if b == ' ' {
						break
					}
					if b < utf8.RuneSelf {
						runes++
						j++
						continue
					}
					r, sz := utf8.DecodeRuneInString(para[j:])
					if r != '\u2060' {
						runes++
					}
					j += sz
				}
			} else {
				for j < len(para) && para[j] != ' ' {
					j++
				}
			}
			word, at := para[i:j], start+i
			i = j
			if unbounded {
				if noAtts {
					place(word, at, Points(runes)*cw)
				} else {
					place(word, at, -1)
				}
				continue
			}
			var ww Points
			if noAtts {
				ww = Points(runes) * cw
			} else {
				ww = a.wordWidth(word, at)
			}
			if started && lineW+cw+ww > maxWidth+0.01 {
				if flush() {
					return total
				}
			}
			limit := maxWidth - lineW
			if ww > limit+0.01 {
				if !noAtts {
					runes = utf8.RuneCountInString(word)
				}
				broke := false
				for runes > 1 && a.wordExceedsWidth(word, at, limit+0.01) {
					fit, chunk := a.chunk(word, at, limit+0.01)
					if fit >= len(word) {
						break
					}
					place(word[:fit], at, -1)
					if flush() {
						return total
					}
					word, at = word[fit:], at+fit
					runes -= chunk
					limit = maxWidth
					broke = true
				}
				if broke {
					ww = -1
				}
			}
			place(word, at, ww)
		}
		if flush() || nl < 0 {
			return total
		}
		start += nl + 1
	}
}

func (a *approxText) Measure(maxExtent Points) Size {
	var s Size
	if line, ok := a.singleLine(maxExtent); ok {
		s = Size{Width: line.width, Height: line.height}
	} else {
		s = a.measureLines(maxExtent)
	}
	if a.t.Style.WritingMode.IsVertical() {
		return Size{Width: s.Height, Height: s.Width}
	}
	return s
}

func (a *approxText) Layout(size Size) driver.TextLayout {
	l := approxLayoutPool.Get().(*ApproxLayout)
	l.pooled = true
	l.extraRefs.Store(0)
	vertical := a.t.Style.WritingMode.IsVertical()
	l.vertical = vertical
	wrapLimit := size.Width + 0.01
	if vertical {
		wrapLimit = size.Height + 0.01
	}
	if line, ok := a.singleLine(wrapLimit); ok {
		l.Size = size
		l.srcText = a.t.Text
		l.srcCW = a.charWidth()
		l.rawSingle = line
		l.hasSingle = true
		fs := a.t.Style.Font.Size
		l.lineTextBuf[0] = line.text
		l.Lines = l.lineTextBuf[:1]
		box := Bounds{Origin: Point{X: line.indent, Y: 0}, Size: Size{Width: line.width - line.indent, Height: line.height}}
		if vertical {
			box = Bounds{Origin: Point{X: size.Width - line.height, Y: line.indent}, Size: Size{Width: line.height, Height: line.width - line.indent}}
		}
		l.lineBoxBuf[0] = TextLine{Start: line.start, End: line.end,
			Bounds:   box,
			Ascender: line.ascent, Descender: line.height - line.ascent, CapHeight: fs * 0.7, XHeight: fs / 2}
		l.lines = l.lineBoxBuf[:1]
		return l
	}
	lines := a.appendLines(l.rawLines[:0], wrapLimit)
	l.Size = size
	l.srcText = a.t.Text
	l.srcCW = a.charWidth()
	l.srcAtts = a.t.Attachments
	l.rawLines = lines
	if n := len(a.t.Attachments); n > 0 {
		if cap(l.attachments) >= n {
			l.attachments = l.attachments[:n]
			clear(l.attachments)
		} else {
			l.attachments = make([]approxBox, n)
		}
	} else {
		l.attachments = l.attachments[:0]
	}
	if len(lines) <= 1 {
		l.Lines = l.lineTextBuf[:0]
		l.lines = l.lineBoxBuf[:0]
	} else {
		if cap(l.Lines) >= len(lines) {
			l.Lines = l.Lines[:0]
		} else {
			l.Lines = make([]string, 0, len(lines))
		}
		if cap(l.lines) >= len(lines) {
			l.lines = l.lines[:0]
		} else {
			l.lines = make([]TextLine, 0, len(lines))
		}
	}
	var y Points
	x := size.Width
	fs := a.t.Style.Font.Size
	font, _, _ := a.fontMetrics()
	for _, line := range lines {
		l.Lines = append(l.Lines, line.text)
		if vertical {
			x -= line.height
			l.lines = append(l.lines, TextLine{Start: line.start, End: line.end,
				Bounds:   Bounds{Origin: Point{X: x, Y: line.indent}, Size: Size{Width: line.height, Height: line.width - line.indent}},
				Ascender: line.ascent, Descender: line.height - line.ascent, CapHeight: fs * 0.7, XHeight: fs / 2})
			for _, at := range line.atts {
				att := a.t.Attachments[at.index]
				l.attachments[at.index] = approxBox{box: Bounds{Origin: Point{X: x + (line.height-att.Size.Width)/2, Y: at.x}, Size: att.Size}, shown: true}
			}
			continue
		}
		l.lines = append(l.lines, TextLine{Start: line.start, End: line.end,
			Bounds:   Bounds{Origin: Point{X: line.indent, Y: y}, Size: Size{Width: line.width - line.indent, Height: line.height}},
			Ascender: line.ascent, Descender: line.height - line.ascent, CapHeight: fs * 0.7, XHeight: fs / 2})
		for _, at := range line.atts {
			att := a.t.Attachments[at.index]
			top := y + line.ascent - att.Ascent(font)
			l.attachments[at.index] = approxBox{box: Bounds{Origin: Point{X: at.x, Y: top}, Size: att.Size}, shown: true}
		}
		y += line.height
	}
	return l
}

// buildApproxCarets reads the caret lines of lines, laid out at boxes: each
// character is a cluster as wide as it measures, the spaces between two
// words one character together.
func buildApproxCarets(text string, cw Points, atts []driver.TextAttachment, lines []approxLine, boxes []TextLine) driver.CaretLayout {
	// Line starts are nondecreasing, so UTF-16 units are counted by
	// advancing a cursor over each span once, not by rescanning the
	// text from its start for every line boundary.
	cursor, unitsSoFar := 0, 0
	units := func(byteOffset int) int {
		byteOffset = min(byteOffset, len(text))
		if byteOffset < cursor {
			cursor, unitsSoFar = 0, 0
		}
		// Line offsets are decode boundaries by construction (words
		// split at spaces, long words between runes), so counting
		// per segment matches counting the whole prefix.
		unitsSoFar += driver.UTF16Len(text[cursor:byteOffset])
		cursor = byteOffset
		return unitsSoFar
	}
	unsorted := attachmentsUnsorted(atts)
	out := make(driver.CaretLayout, len(lines))
	for i, line := range lines {
		end := len(text)
		if i+1 < len(lines) {
			end = lines[i+1].start
		}
		start := units(line.start)
		cl := driver.CaretLine{Start: start, End: units(end), Box: boxes[i].Bounds}
		if i == 0 {
			// The first line's range starts at 0 even when leading
			// spaces were skipped; its clusters count from start.
			cl.Start = 0
		}
		x, unit, space := line.indent, start, false
		for k, r := range text[line.start:line.end] {
			w := cw
			if r == '\u2060' {
				w = 0
			}
			if r == driver.AttachmentRune {
				if idx := attachmentAt(atts, line.start+k, unsorted); idx >= 0 {
					w = atts[idx].Size.Width
				}
			} else if r == ' ' && space {
				w = 0 // spaces collapse into one
			}
			space = r == ' '
			n := len(utf16.Encode([]rune{r}))
			cl.Clusters = append(cl.Clusters, driver.CaretCluster{Start: unit, End: unit + n, Left: x, Right: x + w})
			x += w
			unit += n
		}
		out[i] = cl
	}
	return out
}

func (a *approxText) Release() {
	a.t = driver.AttributedText{}
	a.attsUnsorted = false
	approxTextPool.Put(a)
}

// nextViewAttachment skips the width-only boxes in a text's layout. Only real attachments have child views.
func nextViewAttachment(attachments []driver.TextAttachment, i int) int {
	for i < len(attachments) && attachments[i].Spacer {
		i++
	}
	return i
}

// WordRange returns the UTF-16 range [start, end) of the word at offset in
// text, by the platform's word breaker (Apple's dictionary tokenizer, which
// segments Chinese and Japanese into words) or else Unicode word boundaries,
// which a nil Scope uses.
func (cx *Scope) WordRange(text string, offset int) (start, end int) {
	if wb, ok := cx.wordBreaker(); ok {
		return wb.WordRange(text, offset)
	}
	return driver.WordRange(text, offset)
}

// NextWord returns the UTF-16 offset of the next word boundary from offset in
// text going forward (dir > 0) or backward (dir < 0), by the platform's word
// breaker or else Unicode word boundaries.
func (cx *Scope) NextWord(text string, offset int, dir int) int {
	if wb, ok := cx.wordBreaker(); ok {
		return wb.NextWord(text, offset, dir)
	}
	return driver.NextWord(text, offset, dir)
}

func (cx *Scope) wordBreaker() (driver.WordBreaker, bool) {
	if cx == nil {
		return nil, false
	}
	t := cx.tree()
	if t == nil {
		return nil, false
	}
	wb, ok := unwrapPlatform(t.text).(driver.WordBreaker)
	return wb, ok
}
