//go:build windows

package windows

import (
	"sync"
	"sync/atomic"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// headlessGrownCache caches recent growing texts for headless TextEngine
// callers that have no window.
var (
	headlessGrownOnce  sync.Once
	headlessGrownCache *grownCache[*preparedText, *textLayout]
)

func (w *window) grownCache() *grownCache[*preparedText, *textLayout] {
	if w == nil {
		headlessGrownOnce.Do(func() {
			headlessGrownCache = newWindowGrownCache(nil)
		})
		return headlessGrownCache
	}
	if g := w.grown.Load(); g != nil {
		return g
	}
	g := newWindowGrownCache(w)
	if w.grown.CompareAndSwap(nil, g) {
		return g
	}
	g.clear()
	return w.grown.Load()
}

func newWindowGrownCache(w *window) *grownCache[*preparedText, *textLayout] {
	return newGrownCache(grownOps[*preparedText, *textLayout]{
		prepare: func(t *driver.AttributedText) *preparedText {
			return w.prepareAlone(t)
		},
		releasePrep: func(pt *preparedText) {
			if pt != nil {
				pt.Release()
			}
		},
		hasNativeState: func(pt *preparedText) bool {
			return pt != nil && pt.layout != nil
		},
		measurePiece: func(pt *preparedText, maxWidth driver.Points) (grownPieceMeasure, bool) {
			return pt.measurePiece(maxWidth)
		},
		layoutPiece: func(pt *preparedText, width driver.Points) (*textLayout, float32, bool) {
			return pt.layoutPiece(width)
		},
		retainLayout: func(l *textLayout) {
			if l != nil {
				l.Retain()
			}
		},
		releaseLayout: func(l *textLayout) {
			if l != nil {
				l.Release()
			}
		},
		fontGen: func() uint64 {
			return fontsVersion.Load()
		},
	})
}

// prepareGrown returns a grownPreparedText when t grew from a recent long
// text on w, or nil when t should be prepared whole.
func (w *window) prepareGrown(t *driver.AttributedText) driver.PreparedText {
	gp, ok := w.grownCache().prepare(t)
	if !ok {
		return nil
	}
	return &grownPreparedText{w: w, inner: gp}
}

// grownPreparedText implements driver.PreparedText for a text that grew from
// a cached long text: finished paragraphs come from shared pieces, and only
// the tail paragraph is freshly prepared.
type grownPreparedText struct {
	w     *window
	inner *grownPrepared[*preparedText, *textLayout]
}

func (gp *grownPreparedText) Measure(maxWidth driver.Points) driver.Size {
	piecesH, _, piecesW, anyPieces := gp.inner.measurePieces(maxWidth)
	tail := gp.inner.tail.Measure(maxWidth)
	w := float32(tail.Width)
	if anyPieces {
		w = max(w, piecesW)
	}
	return driver.Size{
		Width:  driver.Points(w),
		Height: driver.Points(piecesH) + tail.Height,
	}
}

func (gp *grownPreparedText) Layout(size driver.Size) driver.TextLayout {
	laidPieces, y := gp.inner.layoutPieces(size.Width)
	tailLayout := gp.inner.tail.layoutFinal(size, false)
	var tailHeight float32
	if len(tailLayout.lines) > 0 {
		last := tailLayout.lines[len(tailLayout.lines)-1]
		tailHeight = last.top + last.height
	}
	pieces := make([]grownLaidPiece[*textLayout], 0, len(laidPieces)+1)
	pieces = append(pieces, laidPieces...)
	pieces = append(pieces, grownLaidPiece[*textLayout]{
		layout:     tailLayout,
		startByte:  gp.inner.tailStartByte,
		endByte:    gp.inner.tailStartByte + gp.inner.tail.byteLen(),
		startUTF16: gp.inner.tailStartUTF16,
		endUTF16:   gp.inner.tailStartUTF16 + gp.inner.tail.utf16Len(),
		yOffset:    y,
		height:     tailHeight,
	})
	var attachPiece, attachLocal []int
	for pi, pc := range pieces {
		for ai := range pc.layout.attachments {
			attachPiece = append(attachPiece, pi)
			attachLocal = append(attachLocal, ai)
		}
	}
	out := &grownTextLayout{
		pieces:      pieces,
		attachPiece: attachPiece,
		attachLocal: attachLocal,
	}
	out.carets.Set(out.caretLines)
	return out
}

func (gp *grownPreparedText) Release() {
	gp.inner.release()
}

// grownTextLayout combines cached finished-paragraph *textLayouts with the
// freshly laid-out tail *textLayout into one drawnText / driver.TextLayout.
type grownTextLayout struct {
	pieces      []grownLaidPiece[*textLayout]
	attachPiece []int
	attachLocal []int
	carets      driver.LazyCarets
	extraRefs   atomic.Int32
}

var (
	_ drawnText               = (*grownTextLayout)(nil)
	_ driver.SharedTextLayout = (*grownTextLayout)(nil)
	_ driver.TextHitTester    = (*grownTextLayout)(nil)
)

func (l *grownTextLayout) Retain() {
	l.extraRefs.Add(1)
}

func (l *grownTextLayout) Release() {
	if l.extraRefs.Add(-1) >= 0 {
		return
	}
	l.carets.Drop()
	for i := range l.pieces {
		if l.pieces[i].layout != nil {
			l.pieces[i].layout.Release()
			l.pieces[i].layout = nil
		}
	}
	l.pieces = nil
}

func (l *grownTextLayout) inkBounds(box driver.Bounds) rectF {
	r := noArea
	for _, pc := range l.pieces {
		if pc.layout == nil {
			continue
		}
		pb := driver.Bounds{
			Origin: driver.Point{X: box.Origin.X, Y: box.Origin.Y + driver.Points(pc.yOffset)},
			Size:   driver.Size{Width: box.Size.Width, Height: driver.Points(pc.height)},
		}
		pr := pc.layout.inkBounds(pb)
		if !pr.empty() {
			r = union(r, pr)
		}
	}
	return r
}

func (l *grownTextLayout) drawBackgrounds(p *painter, x, y float32, tint *driver.Color) {
	for _, pc := range l.pieces {
		if pc.layout != nil {
			pc.layout.drawBackgrounds(p, x, y+pc.yOffset, tint)
		}
	}
}

func (l *grownTextLayout) drawClippedBackground(p *painter, x, y float32, brush *comObject) {
	for _, pc := range l.pieces {
		if pc.layout != nil {
			pc.layout.drawClippedBackground(p, x, y+pc.yOffset, brush)
		}
	}
}

func (l *grownTextLayout) draw(p *painter, x, y float32) {
	for _, pc := range l.pieces {
		if pc.layout != nil {
			pc.layout.draw(p, x, y+pc.yOffset)
		}
	}
}

func (l *grownTextLayout) TextLines() []driver.TextLine {
	total := 0
	for _, pc := range l.pieces {
		if pc.layout != nil {
			total += len(pc.layout.lines)
		}
	}
	out := make([]driver.TextLine, 0, total)
	for _, pc := range l.pieces {
		if pc.layout == nil {
			continue
		}
		for _, ln := range pc.layout.TextLines() {
			ln.Start += pc.startByte
			ln.End += pc.startByte
			ln.Bounds.Origin.Y += driver.Points(pc.yOffset)
			out = append(out, ln)
		}
	}
	return out
}

func (l *grownTextLayout) caretLines() driver.CaretLayout {
	total := 0
	for _, pc := range l.pieces {
		if pc.layout != nil {
			total += len(pc.layout.lines)
		}
	}
	out := make(driver.CaretLayout, 0, total)
	for _, pc := range l.pieces {
		if pc.layout == nil {
			continue
		}
		for _, cl := range pc.layout.caretLines() {
			cl.Start += pc.startUTF16
			cl.End += pc.startUTF16
			cl.Box.Origin.Y += driver.Points(pc.yOffset)
			for i := range cl.Clusters {
				cl.Clusters[i].Start += pc.startUTF16
				cl.Clusters[i].End += pc.startUTF16
			}
			out = append(out, cl)
		}
	}
	return out
}

func (l *grownTextLayout) HitTest(p driver.Point) driver.Caret {
	return l.carets.HitTest(p)
}

func (l *grownTextLayout) CaretRect(c driver.Caret) (driver.Bounds, bool) {
	return l.carets.CaretRect(c)
}

func (l *grownTextLayout) RangeRects(start, end int, out []driver.Bounds) []driver.Bounds {
	return l.carets.RangeRects(start, end, out)
}

func (l *grownTextLayout) Attachment(i int) (driver.Bounds, bool) {
	if i < 0 || i >= len(l.attachPiece) {
		return driver.Bounds{}, false
	}
	pc := l.pieces[l.attachPiece[i]]
	if pc.layout == nil {
		return driver.Bounds{}, false
	}
	b, ok := pc.layout.Attachment(l.attachLocal[i])
	if !ok {
		return driver.Bounds{}, false
	}
	b.Origin.Y += driver.Points(pc.yOffset)
	return b, true
}

func (l *grownTextLayout) indexAt(x, y float32) int {
	for _, pc := range l.pieces {
		if pc.layout == nil {
			continue
		}
		if y < pc.yOffset || y >= pc.yOffset+pc.height {
			continue
		}
		idx := pc.layout.indexAt(x, y-pc.yOffset)
		if idx < 0 {
			return -1
		}
		return pc.startByte + idx
	}
	return -1
}
