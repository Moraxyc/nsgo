package driver

import (
	"slices"
	"sync"
)

// A final text layout answers where its carets are, as NSH's TextEngine
// hit testing does: the caret nearest a point, the caret's box at a
// position, and the boxes a range covers. Points are in the layout's
// content box, y down; offsets are UTF-16 units, as platforms and
// selections count them.

// Affinity says which line a caret offset is on where one offset is two
// places on screen: the end of a wrapped line and the start of the next.
type Affinity uint8

const (
	// Downstream is with the character after the offset: at the start of
	// the later line.
	Downstream Affinity = iota
	// Upstream is with the character before the offset: at the end of the
	// earlier line.
	Upstream
)

// Caret is a caret position in a text: a UTF-16 offset and the side it
// is on.
type Caret struct {
	Offset   int
	Affinity Affinity
}

// TextHitTester is a TextLayout that knows where its characters are. Its
// methods are safe on the engine goroutine and the main thread, also
// after the layout was released: what they read before stays, and a
// layout released unread answers as an empty text.
type TextHitTester interface {
	// HitTest returns the caret nearest p: on the line at p's height (the
	// first line above the text, the last below it), at the character
	// edge nearest p's x. A point past the end of a wrapped line gives the
	// line's end, Upstream, so the caret stays on that line.
	HitTest(p Point) Caret
	// CaretRect returns the caret at c: a box of no width as high as its
	// line, at the edge of the characters c stands between; false when
	// the layout has no lines.
	CaretRect(c Caret) (Bounds, bool)
	// RangeRects appends to out the line-high boxes covering the
	// characters from UTF-16 offset start to end: per line, one box per
	// run of adjacent characters (several where bidirectional text splits
	// the range), and through the line's end where the range goes on past
	// it. out is the caller's, so a selection drawn often reuses it.
	RangeRects(start, end int, out []Bounds) []Bounds
}

// HitTest returns the caret nearest p in l, the start of the text when l
// does not hit-test.
func HitTest(l TextLayout, p Point) Caret {
	if h, ok := l.(TextHitTester); ok {
		return h.HitTest(p)
	}
	return Caret{}
}

// CaretRect returns the caret at c in l; false when l has no lines or
// does not hit-test.
func CaretRect(l TextLayout, c Caret) (Bounds, bool) {
	if h, ok := l.(TextHitTester); ok {
		return h.CaretRect(c)
	}
	return Bounds{}, false
}

// RangeRects appends to out the boxes of the UTF-16 range from start to
// end in l.
func RangeRects(l TextLayout, start, end int, out []Bounds) []Bounds {
	if h, ok := l.(TextHitTester); ok {
		return h.RangeRects(start, end, out)
	}
	return out
}

// CaretLine is a laid-out line as CaretLayout hit-tests it.
type CaretLine struct {
	// Start and End are the UTF-16 offsets of its first character and
	// past its last, its line break included.
	Start, End int
	// Box is the line box: as high as the line, from its left edge to its
	// right, in the content box.
	Box Bounds
	// RTL says the line runs right to left: it ends at its left.
	RTL bool
	// Clusters are its characters' places in logical order, without its
	// line break.
	Clusters []CaretCluster
}

// CaretCluster is where characters that take one caret stop at each end
// (a grapheme cluster, or a ligature) sit on their line: UTF-16 offsets
// and their left and right edges.
type CaretCluster struct {
	Start, End  int
	Left, Right Points
	// RTL says they run right to left: they start at Right.
	RTL bool
}

func (c *CaretCluster) leading() Points {
	if c.RTL {
		return c.Right
	}
	return c.Left
}

func (c *CaretCluster) trailing() Points {
	if c.RTL {
		return c.Left
	}
	return c.Right
}

// CaretLayout hit-tests the lines an engine read from its layout, so
// every engine answers as the others do.
type CaretLayout []CaretLine

// MandatoryBreak reports whether r forces a line break: Unicode's BK, CR,
// LF and NL classes, the rule every text backend shares.
func MandatoryBreak(r rune) bool {
	switch r {
	case '\n', '\r', '\v', '\f', 0x85, 0x2028, 0x2029:
		return true
	}
	return false
}

// LineEnding is what ends a visual line.
type LineEnding uint8

const (
	// LineSoft is a wrap: the next line goes on at the same offset.
	LineSoft LineEnding = iota
	// LineHard is a mandatory separator.
	LineHard
	// LineEnd is the text's end, with no separator.
	LineEnd
)

// LineBoundary is where carets stand at the edges of a visual line, in
// UTF-16 offsets, and what ends it.
type LineBoundary struct {
	// Start is its first caret and End its last, before a separator,
	// trailing spaces kept: Upstream, unless the line is empty and End is
	// Start.
	Start, End Caret
	Break      LineEnding
	// Separator is a hard break's length in UTF-16 units, two for CRLF.
	Separator int
}

// Boundary returns the boundary of line i, or false past the lines. Engines
// report a separator in the line it ends, between it and the next line or
// in neither (`a\r\nb`'s first line may end at 3, 2 or 1); the boundary is
// the same for each, as a line's clusters leave its separator out.
func (cl CaretLayout) Boundary(i int) (LineBoundary, bool) {
	if i < 0 || i >= len(cl) {
		return LineBoundary{}, false
	}
	l := &cl[i]
	end := l.Start
	for k := range l.Clusters {
		end = max(end, l.Clusters[k].End)
	}
	after := max(l.End, end)
	if i+1 < len(cl) {
		after = max(cl[i+1].Start, end)
	}
	b := LineBoundary{Start: Caret{Offset: l.Start}, End: Caret{Offset: end}}
	switch {
	case after > end:
		b.Break, b.Separator = LineHard, after-end
	case i+1 < len(cl):
		b.Break = LineSoft
	default:
		b.Break = LineEnd
	}
	if end > l.Start {
		b.End.Affinity = Upstream
	}
	return b, true
}

// line returns the index of the line the caret at c is on: the line
// holding the offset, the earlier of two for Upstream at a line's end;
// past every line, the last starting at or before it; -1 without lines.
func (cl CaretLayout) line(c Caret) int {
	n := len(cl)
	if n == 0 {
		return -1
	}
	o := c.Offset
	// Binary search the monotonic Start/End layout, verifying the match.
	if n > 8 {
		if c.Affinity == Upstream {
			// First line with End >= o.
			lo, hi := 0, n
			for lo < hi {
				mid := int(uint(lo+hi) >> 1)
				if cl[mid].End < o {
					lo = mid + 1
				} else {
					hi = mid
				}
			}
			if lo < n && cl[lo].Start < o && o <= cl[lo].End {
				return lo
			}
		} else {
			// First line with End > o.
			lo, hi := 0, n
			for lo < hi {
				mid := int(uint(lo+hi) >> 1)
				if cl[mid].End <= o {
					lo = mid + 1
				} else {
					hi = mid
				}
			}
			if lo < n && cl[lo].Start <= o && o < cl[lo].End {
				return lo
			}
		}
	}
	for i := range cl {
		l := &cl[i]
		if c.Affinity == Upstream && l.Start < o && o <= l.End || c.Affinity == Downstream && l.Start <= o && o < l.End {
			return i
		}
	}
	at := -1
	for i := range cl {
		if cl[i].Start <= o {
			at = i
		}
	}
	if at < 0 {
		at = 0
	}
	return at
}

// HitTest implements TextHitTester.
func (cl CaretLayout) HitTest(p Point) Caret {
	n := len(cl)
	if n == 0 {
		return Caret{}
	}
	at := n - 1
	if n > 8 {
		// Binary search the first line whose bottom is strictly below p.Y.
		lo, hi := 0, n
		for lo < hi {
			mid := int(uint(lo+hi) >> 1)
			if p.Y < cl[mid].Box.Origin.Y+cl[mid].Box.Size.Height {
				hi = mid
			} else {
				lo = mid + 1
			}
		}
		if lo < n {
			at = lo
		}
	} else {
		for i := range cl {
			if p.Y < cl[i].Box.Origin.Y+cl[i].Box.Size.Height {
				at = i
				break
			}
		}
	}
	l := &cl[at]
	if len(l.Clusters) == 0 {
		return Caret{Offset: l.Start}
	}
	best, offset := Points(-1), l.Start
	maxEnd := l.Start
	for i := range l.Clusters {
		c := &l.Clusters[i]
		if c.End > maxEnd {
			maxEnd = c.End
		}
		lx, tx := c.Left, c.Right
		if c.RTL {
			lx, tx = tx, lx
		}
		if d := abs(p.X - lx); best < 0 || d < best {
			best, offset = d, c.Start
		}
		if d := abs(p.X - tx); d < best {
			best, offset = d, c.End
		}
	}
	// The end of a line that wraps is the end of that line (inline Boundary check).
	if offset == maxEnd && maxEnd > l.Start {
		after := max(l.End, maxEnd)
		if at+1 < n {
			after = max(cl[at+1].Start, maxEnd)
		}
		if after <= maxEnd {
			return Caret{Offset: maxEnd, Affinity: Upstream}
		}
	}
	return Caret{Offset: offset}
}

// CaretRect implements TextHitTester.
func (cl CaretLayout) CaretRect(c Caret) (Bounds, bool) {
	i := cl.line(c)
	if i < 0 {
		return Bounds{}, false
	}
	l := &cl[i]
	x := l.Box.Origin.X
	if l.RTL {
		x += l.Box.Size.Width
	}
	clusters := l.Clusters
	found := false
	// Binary search the monotonic logical cluster list when long, then inspect
	// the local neighborhood to preserve exact tie-breaking at direction changes.
	startIdx := 0
	if len(clusters) > 16 {
		lo, hi := 0, len(clusters)
		for lo < hi {
			mid := int(uint(lo+hi) >> 1)
			if clusters[mid].End < c.Offset {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		if lo > 0 && clusters[lo-1].End < c.Offset {
			startIdx = lo
		}
	}
	// The cluster after the offset, or the one before for Upstream: at a
	// change of direction they are in two places.
	for k := startIdx; k < len(clusters); k++ {
		clst := &clusters[k]
		if clst.Start == c.Offset && (c.Affinity == Downstream || !found) {
			x, found = clst.leading(), true
		} else if clst.End == c.Offset && (c.Affinity == Upstream || !found) {
			x, found = clst.trailing(), true
		} else if !found && clst.Start < c.Offset && c.Offset < clst.End {
			x = clst.leading()
		} else if clst.Start > c.Offset {
			break
		}
	}
	if len(clusters) > 0 && !found && c.Offset >= clusters[len(clusters)-1].End {
		x = clusters[len(clusters)-1].trailing()
	}
	return Bounds{Origin: Point{X: x, Y: l.Box.Origin.Y}, Size: Size{Height: l.Box.Size.Height}}, true
}

// RangeRects implements TextHitTester.
func (cl CaretLayout) RangeRects(start, end int, out []Bounds) []Bounds {
	if start >= end || len(cl) == 0 {
		return out
	}
	var order []int
	firstLine := 0
	if len(cl) > 8 {
		lo, hi := 0, len(cl)
		for lo < hi {
			mid := int(uint(lo+hi) >> 1)
			if cl[mid].End <= start {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		firstLine = lo
	}
	for i := firstLine; i < len(cl); i++ {
		l := &cl[i]
		if l.Start >= end {
			break
		}
		if start >= l.End {
			continue
		}
		from := len(out)
		clusters := l.Clusters
		sorted := true
		for k := 1; k < len(clusters); k++ {
			a, b := &clusters[k-1], &clusters[k]
			if b.Left < a.Left || b.Left == a.Left && b.Right < a.Right {
				sorted = false
				break
			}
		}
		// Visually adjacent selected clusters make one box whenever no
		// unselected cluster sits visually between them.
		inRun := false
		if sorted {
			ly, lh := l.Box.Origin.Y, l.Box.Size.Height
			for k := range clusters {
				c := &clusters[k]
				if c.Start < end && start < c.End {
					if inRun {
						last := &out[len(out)-1]
						right := max(last.Origin.X+last.Size.Width, c.Right)
						last.Origin.X = min(last.Origin.X, c.Left)
						last.Size.Width = right - last.Origin.X
					} else {
						out = append(out, Bounds{Origin: Point{X: c.Left, Y: ly},
							Size: Size{Width: c.Right - c.Left, Height: lh}})
						inRun = true
					}
				} else if c.Right > c.Left {
					inRun = false
				}
			}
		} else {
			order = slices.Grow(order[:0], len(clusters))[:len(clusters)]
			for k := range order {
				order[k] = k
			}
			slices.SortFunc(order, func(i, j int) int {
				a, b := &clusters[i], &clusters[j]
				switch {
				case a.Left < b.Left:
					return -1
				case a.Left > b.Left:
					return 1
				case a.Right < b.Right:
					return -1
				case a.Right > b.Right:
					return 1
				}
				return 0
			})
			ly, lh := l.Box.Origin.Y, l.Box.Size.Height
			for _, k := range order {
				c := &clusters[k]
				if c.Start < end && start < c.End {
					if inRun {
						last := &out[len(out)-1]
						right := max(last.Origin.X+last.Size.Width, c.Right)
						last.Origin.X = min(last.Origin.X, c.Left)
						last.Size.Width = right - last.Origin.X
					} else {
						out = append(out, Bounds{Origin: Point{X: c.Left, Y: ly},
							Size: Size{Width: c.Right - c.Left, Height: lh}})
						inRun = true
					}
				} else if c.Right > c.Left {
					inRun = false
				}
			}
		}
		// A range that goes on past the line covers the rest of it.
		if end > l.End || end == l.End && i+1 < len(cl) && cl[i+1].Start == l.End && start < l.End {
			out = cl.throughEnd(l, out, from)
		}
	}
	return out
}

// throughEnd stretches the boxes from index from of line l to the line's
// end edge, or adds a box of no width there.
func (cl CaretLayout) throughEnd(l *CaretLine, out []Bounds, from int) []Bounds {
	left, right := l.Box.Origin.X, l.Box.Origin.X+l.Box.Size.Width
	for _, c := range l.Clusters {
		left, right = min(left, c.Left), max(right, c.Right)
	}
	if len(out) == from {
		x := right
		if l.RTL {
			x = left
		}
		return append(out, Bounds{Origin: Point{X: x, Y: l.Box.Origin.Y}, Size: Size{Height: l.Box.Size.Height}})
	}
	if l.RTL {
		first := &out[from]
		first.Size.Width += first.Origin.X - left
		first.Origin.X = left
	} else {
		last := &out[len(out)-1]
		last.Size.Width = right - last.Origin.X
	}
	return out
}

// LazyCarets builds a CaretLayout once, when hit testing first asks, and
// guards the native layout it reads from against its release: an engine
// embeds it, calls Set with the function that reads the lines while the
// layout is alive, and Drop as it releases it.
type LazyCarets struct {
	mu    sync.Mutex
	read  func() CaretLayout
	lines CaretLayout
	done  bool
	// detached is set by SetDetached: read runs without mu held.
	detached bool
	// gen counts Set, SetDetached and Drop, so a detached read that one of
	// them overtook is not kept.
	gen uint64
}

// Set has l read its lines with read, the first time they are asked for.
// The read holds l's lock, so Drop waits for it to finish.
func (l *LazyCarets) Set(read func() CaretLayout) {
	l.mu.Lock()
	l.read, l.lines, l.done, l.detached = read, nil, false, false
	l.gen++
	l.mu.Unlock()
}

// SetDetached has l read its lines with read, the first time they are
// asked for, without holding l's lock: for a read that touches no native
// layout Drop guards but may wait on a thread that itself asks l for its
// lines, such as Linux's, which runs on the GTK main thread while that
// thread draws selections. Threads asking at once may each read; the
// first result is kept.
func (l *LazyCarets) SetDetached(read func() CaretLayout) {
	l.mu.Lock()
	l.read, l.lines, l.done, l.detached = read, nil, false, true
	l.gen++
	l.mu.Unlock()
}

// Drop forgets the native layout: lines not read yet stay empty.
func (l *LazyCarets) Drop() {
	l.mu.Lock()
	l.read = nil
	l.done = true
	l.gen++
	l.mu.Unlock()
}

// Lines returns the lines, read on first use.
func (l *LazyCarets) Lines() CaretLayout {
	l.mu.Lock()
	if !l.done && l.read != nil && l.detached {
		return l.readDetachedLocked(l.read)
	}
	defer l.mu.Unlock()
	if !l.done && l.read != nil {
		l.lines, l.done = l.read(), true
		l.read = nil
	}
	return l.lines
}

// readDetachedLocked runs read with l's lock released, which it takes
// held and leaves released, and keeps what it read unless a Set,
// SetDetached or Drop came meanwhile or another thread kept its lines first.
func (l *LazyCarets) readDetachedLocked(read func() CaretLayout) CaretLayout {
	gen := l.gen
	l.mu.Unlock()
	lines := read()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.gen != gen {
		return l.lines
	}
	if !l.done {
		l.lines, l.done, l.read = lines, true, nil
	}
	return l.lines
}

// LinesWith returns the lines, calling read on first use without requiring an
// eager Set allocation on every text layout that is never hit-tested.
func (l *LazyCarets) LinesWith(read func() CaretLayout) CaretLayout {
	l.mu.Lock()
	if !l.done && l.read != nil && l.detached {
		return l.readDetachedLocked(l.read)
	}
	defer l.mu.Unlock()
	if !l.done {
		if l.read != nil {
			read = l.read
		}
		if read != nil {
			l.lines = read()
		}
		l.done = true
		l.read = nil
	}
	return l.lines
}

// HitTest implements TextHitTester.
func (l *LazyCarets) HitTest(p Point) Caret { return l.Lines().HitTest(p) }

// CaretRect implements TextHitTester.
func (l *LazyCarets) CaretRect(c Caret) (Bounds, bool) { return l.Lines().CaretRect(c) }

// RangeRects implements TextHitTester.
func (l *LazyCarets) RangeRects(start, end int, out []Bounds) []Bounds {
	return l.Lines().RangeRects(start, end, out)
}
