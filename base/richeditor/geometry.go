package richeditor

import (
	"math"
	"slices"
	"sort"
	"unicode/utf16"

	"github.com/nsgo-dev/nsgo/core"
)

// boxOf is a block's box in the content box.
func (v *rv) boxOf(b *block) (Rect2, bool) {
	return v.refBox(b.ref)
}

func (v *rv) refBox(r *core.Ref) (Rect2, bool) {
	box, ok := r.Bounds()
	origin, have := v.content.Bounds()
	if !ok || !have {
		return Rect2{}, false
	}
	return Rect2{float64(box.Origin.X - origin.Origin.X), float64(box.Origin.Y - origin.Origin.Y), float64(box.Size.Width), float64(box.Size.Height)}, true
}

// textblockAt is the textblock holding pos, nil for none.
func (v *rv) textblockAt(pos int) *block {
	at := sort.Search(len(v.textblocks), func(i int) bool {
		b := v.textblocks[i]
		return b.pos+1+b.nowNode.Content.Size >= pos
	})
	if at < len(v.textblocks) && v.textblocks[at].pos < pos {
		return v.textblocks[at]
	}
	return nil
}

// CoordsAtPos implements Geometry.
func (v *rv) CoordsAtPos(pos, side int) (Rect2, bool) { return v.coordsAtPos(pos, side < 0) }

// caretAt is the box a caret at pos draws at: the selection's head keeps
// its side of a soft line break, and other positions start the line after.
func (v *rv) caretAt(pos int) (Rect2, bool) {
	return v.coordsAtPos(pos, v.lineUpstream && pos == v.s.State().Selection.Head())
}

func (v *rv) coordsAtPos(pos int, upstream bool) (Rect2, bool) {
	innerCaret := v.composing.GetUntracked() != "" && v.s.State().Selection.Head() == pos
	if innerCaret && v.compReplacement.to != 0 {
		pos = v.compReplacement.from
	}
	b := v.textblockAt(pos)
	if b == nil {
		if GapCursorValid(v.s.State().Doc.Resolve(pos)) {
			if r, ok := v.gapBox(pos); ok {
				return r, true
			}
		}
		for _, l := range v.leaves {
			if l.pos == pos {
				if r, ok := v.boxOf(l); ok {
					r.Width = 0
					return r, true
				}
			}
		}
		return Rect2{}, false
	}
	frame, ok := v.boxOf(b)
	if !ok {
		return Rect2{}, false
	}
	off := pos - b.pos - 1
	text := b.textOf(off)
	// During composition, place the caret at the IME's inner offset within the
	// composition runs, defaulting to the end when no inner selection was
	// reported.
	if innerCaret {
		if start, length, ok := compositionTextRange(b.runs, b.lastCompAt); ok {
			if v.compHasSel {
				text = start + min(max(v.compSel.End, 0), length)
			} else {
				text = start + length
			}
		}
	}
	box, ok := b.ref.TextCaretBox(text, upstream)
	if !ok {
		return Rect2{frame.X, frame.Y, 0, frame.Height}, true
	}
	return Rect2{frame.X + float64(box.Origin.X), frame.Y + float64(box.Origin.Y), 0, float64(box.Size.Height)}, true
}

// compositionTextRange returns the combined UTF-16 text offset and length of
// the contiguous composition runs at document offset off within a textblock.
func compositionTextRange(runs []textRun, off int) (start, length int, ok bool) {
	end := 0
	for _, r := range runs {
		if !r.composition || r.docAt != off {
			continue
		}
		if !ok {
			start = r.textAt
			ok = true
		}
		end = r.textAt + r.textLen
	}
	if !ok {
		return 0, 0, false
	}
	return start, end - start, true
}

func rectDistance(r Rect2, x, y float64) float64 {
	dx := max(r.X-x, 0, x-(r.X+r.Width))
	dy := max(r.Y-y, 0, y-(r.Y+r.Height))
	// Height first: a click beside a line goes to that line.
	return dy*4096 + dx
}

// cellOf is the table cell around b, nil for none.
func cellOf(b *block) *block {
	for p := b.parent; p != nil; p = p.parent {
		if isCellType(p.typ) {
			return p
		}
	}
	return nil
}

// hit is the nearest textblock to a point, a press in a cell staying in that
// cell, since a neighbor beside it may be nearer.
func (v *rv) hit(x, y float64) *block {
	var inCell *block
	for _, t := range v.tables {
		for _, c := range t.kids.GetUntracked() {
			if r, ok := v.boxOf(c); ok && x >= r.X && x < r.X+r.Width && y >= r.Y && y < r.Y+r.Height {
				inCell = c
			}
		}
	}
	best, bestAt := math.Inf(1), (*block)(nil)
	for _, b := range v.textblocks {
		if inCell != nil && cellOf(b) != inCell {
			continue
		}
		if r, ok := v.boxOf(b); ok {
			if d := rectDistance(r, x, y); d < best {
				best, bestAt = d, b
			}
		}
	}
	return bestAt
}

// PosAtCoords implements Geometry.
func (v *rv) PosAtCoords(x, y float64) (int, bool) {
	b := v.hit(x, y)
	if b == nil {
		return 0, false
	}
	frame, _ := v.boxOf(b)
	t, _, ok := b.ref.TextCaretAt(core.Point{X: core.Points(x - frame.X), Y: core.Points(y - frame.Y)})
	if !ok {
		return b.pos + 1, true
	}
	return b.pos + 1 + b.docOf(t), true
}

// overAt is the document position of the drawn character or inline leaf at
// pt, or -1 outside drawn glyphs.
func (v *rv) overAt(pt core.Point) int {
	b := v.hit(float64(pt.X), float64(pt.Y))
	if b == nil {
		return -1
	}
	frame, ok := v.boxOf(b)
	if !ok {
		return -1
	}
	local := core.Point{X: pt.X - core.Points(frame.X), Y: pt.Y - core.Points(frame.Y)}
	if at, _, ok := b.ref.TextCaretAt(local); ok {
		for i, r := range b.runs {
			if r.docLen == 0 || r.textLen == 0 || at < r.textAt || at > r.textAt+r.textLen {
				continue
			}
			if pos := v.overRun(b, local, i, at); pos >= 0 {
				return pos
			}
		}
	}
	for i, r := range b.runs {
		if r.docLen == 0 || r.textLen == 0 {
			continue
		}
		if !containsRangeBox(b.ref.TextRangeBoxes(r.textAt, r.textAt+r.textLen), local) {
			continue
		}
		if pos := v.overRun(b, local, i, -1); pos >= 0 {
			return pos
		}
	}
	return -1
}

// overRun finds the document position of the drawn character in run i at
// local, testing the runes beside caret when caret is not negative.
func (v *rv) overRun(b *block, local core.Point, i, caret int) int {
	r := b.runs[i]
	p := b.pieces[i]
	if r.atom {
		if containsRangeBox(b.ref.TextRangeBoxes(r.textAt, r.textAt+r.textLen), local) {
			return b.pos + 1 + r.docAt
		}
		return -1
	}
	textAt, docAt := r.textAt, r.docAt
	for _, ch := range p.text {
		n := max(utf16.RuneLen(ch), 1)
		if (caret < 0 || textAt <= caret && caret <= textAt+n) &&
			containsRangeBox(b.ref.TextRangeBoxes(textAt, textAt+n), local) {
			return b.pos + 1 + docAt
		}
		textAt += n
		docAt += n
	}
	return -1
}

func containsRangeBox(boxes []core.Bounds, pt core.Point) bool {
	for _, box := range boxes {
		if box.Contains(pt) {
			return true
		}
	}
	return false
}

// blockInDirection reports whether frame lies beyond bounds in direction dir,
// with a small tolerance for zero-gap layouts and subpixel rounding.
func blockInDirection(frame, bounds Rect2, dir int) bool {
	const eps = 0.5
	if dir < 0 {
		return frame.Y+frame.Height <= bounds.Y+eps && frame.Y < bounds.Y
	}
	return frame.Y >= bounds.Y+bounds.Height-eps && frame.Y+frame.Height > bounds.Y+bounds.Height
}

func isAncestorBlock(anc, b *block) bool {
	for p := b; p != nil; p = p.parent {
		if p == anc {
			return true
		}
	}
	return false
}

// sameTableColumn reports whether cell b lies beyond a in direction dir within
// their shared table and shares at least one column with a.
func (v *rv) sameTableColumn(a, b *block, dir int) bool {
	ra, rb := a.rect.GetUntracked(), b.rect.GetUntracked()
	if ra.Right > ra.Left && rb.Right > rb.Left {
		if ra.Left >= rb.Right || rb.Left >= ra.Right {
			return false
		}
		if dir < 0 {
			return rb.Bottom <= ra.Top
		}
		return rb.Top >= ra.Bottom
	}
	ba, okA := v.boxOf(a)
	bb, okB := v.boxOf(b)
	if !okA || !okB {
		return true
	}
	const eps = 0.5
	if min(ba.X+ba.Width, bb.X+bb.Width) <= max(ba.X, bb.X)+eps {
		return false
	}
	if dir < 0 {
		return bb.Y+bb.Height <= ba.Y+eps
	}
	return bb.Y >= ba.Y+ba.Height-eps
}

// adjacentBlock finds the nearest textblock to current in direction dir.
// When current is inside a table cell, blocks in the same cell are tried first,
// and leaving the cell stays within the cell's column(s) of that table.
func (v *rv) adjacentBlock(current *block, bounds Rect2, x float64, dir int) (*block, Rect2) {
	var curCell *block
	if current != nil {
		curCell = cellOf(current)
	}
	edgeOf := func(r Rect2) float64 {
		if dir > 0 {
			return r.Y + r.Height
		}
		return r.Y
	}
	if curCell != nil {
		edge := edgeOf(bounds)
		best := math.Inf(1)
		var target *block
		var box Rect2
		for _, b := range v.textblocks {
			if b == current || cellOf(b) != curCell {
				continue
			}
			frame, found := v.boxOf(b)
			if !found || !blockInDirection(frame, bounds, dir) {
				continue
			}
			if distance := rectDistance(frame, x, edge); distance < best {
				best, target, box = distance, b, frame
			}
		}
		if target != nil {
			return target, box
		}
	}
	exitBounds := bounds
	if curCell != nil {
		if cellBox, ok := v.boxOf(curCell); ok {
			exitBounds = cellBox
		}
	}
	edge := edgeOf(exitBounds)
	bestCell, bestBlock := math.Inf(1), math.Inf(1)
	bestInX := false
	var target *block
	var box Rect2
	for _, b := range v.textblocks {
		if b == current {
			continue
		}
		bCell := cellOf(b)
		if curCell != nil && bCell == curCell {
			continue
		}
		if curCell != nil && bCell != nil && curCell.parent == bCell.parent && !v.sameTableColumn(curCell, bCell, dir) {
			continue
		}
		frame, found := v.boxOf(b)
		if !found || !blockInDirection(frame, exitBounds, dir) {
			continue
		}
		blockDist := rectDistance(frame, x, edge)
		cellDist := blockDist
		primary := frame
		if bCell != nil && !isAncestorBlock(bCell, current) {
			if cellBox, ok := v.boxOf(bCell); ok {
				cellDist = rectDistance(cellBox, x, edge)
				primary = cellBox
			}
		}
		inX := x >= primary.X && x < primary.X+primary.Width
		better := cellDist < bestCell ||
			(cellDist == bestCell && inX && !bestInX) ||
			(cellDist == bestCell && inX == bestInX && blockDist < bestBlock)
		if better {
			bestCell, bestInX, bestBlock, target, box = cellDist, inX, blockDist, b, frame
		}
	}
	return target, box
}

// adjacentLine tries the neighboring line in the current textblock before
// crossing to a block in that direction. A point just outside a block can
// still be nearer that block than the next one when the editor has a gap.
func (v *rv) adjacentLine(current *block, caret Rect2, x float64, dir int) (int, bool, bool) {
	edge := caret.Y
	if dir > 0 {
		edge += caret.Height
	}
	bounds := caret
	if current != nil {
		if frame, ok := v.boxOf(current); ok {
			bounds = frame
			y := edge + float64(dir) - frame.Y
			offset, up, found := current.ref.TextCaretAt(core.Point{X: core.Points(x - frame.X), Y: core.Points(y)})
			if found {
				next, found := current.ref.TextCaretBox(offset, up)
				if found && float64(dir)*(frame.Y+float64(next.Origin.Y)-caret.Y) > 0.5 {
					return current.pos + 1 + current.docOf(offset), up, true
				}
			}
		}
	}
	target, box := v.adjacentBlock(current, bounds, x, dir)
	if target == nil {
		return 0, false, false
	}
	y := box.Height
	if dir > 0 {
		y = 0
	}
	offset, upstream, _ := target.ref.TextCaretAt(core.Point{X: core.Points(x - box.X), Y: core.Points(y)})
	return target.pos + 1 + target.docOf(offset), upstream, true
}

// leafAt is the atom block at a point.
func (v *rv) leafAt(x, y float64) *block {
	for _, l := range v.leaves {
		if r, ok := v.boxOf(l); ok && x >= r.X && x < r.X+r.Width && y >= r.Y && y < r.Y+r.Height {
			return l
		}
	}
	return nil
}

func (v *rv) selectionRects() []Rect2 {
	sel := v.s.State().Selection
	switch sel.(type) {
	case *CellSelection, *NodeSelection:
		return nil
	}
	if sel.Empty() {
		return nil
	}
	return v.rangeRects(sel.From(), sel.To())
}

// rangeRects returns the visual line boxes of the document range from..to in content coordinates.
func (v *rv) rangeRects(from, to int) []Rect2 {
	if from >= to {
		return nil
	}
	var out []Rect2
	for _, b := range v.textblocks {
		start, end := b.pos+1, b.pos+1+b.nowNode.Content.Size
		if end < from {
			continue
		}
		if start > to {
			break
		}
		frame, ok := v.boxOf(b)
		if !ok {
			continue
		}
		a, z := b.textOf(max(from, start)-start), b.textOf(min(to, end)-start)
		boxes := b.ref.TextRangeBoxes(a, z)
		for _, box := range boxes {
			out = append(out, Rect2{frame.X + float64(box.Origin.X), frame.Y + float64(box.Origin.Y), float64(box.Size.Width), float64(box.Size.Height)})
		}
		// A selected line break shows as a sliver.
		if len(boxes) == 0 || to > end {
			if c, ok := b.ref.TextCaretBox(z, false); ok {
				out = append(out, Rect2{frame.X + float64(c.Origin.X), frame.Y + float64(c.Origin.Y), 4, float64(c.Size.Height)})
			}
		}
	}
	return out
}

// SelectionRect implements Geometry: the union of the selection's lines, or
// of its cells, or the node it holds.
func (v *rv) SelectionRect() (Rect2, bool) {
	var boxes []Rect2
	switch s := v.s.State().Selection.(type) {
	case *CellSelection:
		table := s.AnchorCell.Node(-1)
		start := s.AnchorCell.Start(-1)
		m := TableMapOf(table)
		cells := m.CellsInRect(m.RectBetween(s.AnchorCell.Pos-start, s.HeadCell.Pos-start))
		for _, t := range v.tables {
			if t.nowNode != table {
				continue
			}
			for _, k := range t.kids.GetUntracked() {
				if slices.Contains(cells, k.pos-start) {
					if r, ok := v.boxOf(k); ok {
						boxes = append(boxes, r)
					}
				}
			}
		}
	case *NodeSelection:
		for _, l := range v.leaves {
			if l.pos == s.From() {
				if r, ok := v.boxOf(l); ok {
					boxes = append(boxes, r)
				}
			}
		}
		if len(boxes) == 0 {
			// An inline node's selection reaches across the atom.
			if a, ok := v.caretAt(s.From()); ok {
				z, have := v.caretAt(s.To())
				if !have || z.Y != a.Y {
					z = a
				}
				boxes = append(boxes, Rect2{a.X, min(a.Y, z.Y), z.X + z.Width - a.X, max(a.Height, z.Y+z.Height-a.Y)})
			}
		}
	default:
		boxes = v.selectionRects()
		if len(boxes) == 0 {
			if r, ok := v.caretAt(s.Head()); ok {
				boxes = []Rect2{r}
			}
		}
	}
	if len(boxes) == 0 {
		return Rect2{}, false
	}
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, b := range boxes {
		x0, y0, x1, y1 = min(x0, b.X), min(y0, b.Y), max(x1, b.X+b.Width), max(y1, b.Y+b.Height)
	}
	return Rect2{x0, y0, x1 - x0, y1 - y0}, true
}

// revealKind is what a pending scroll shows.
type revealKind uint8

const (
	revealNone revealKind = iota
	// revealHead is the selection's head, wherever it is by then.
	revealHead
	// revealPos is the document position pos.
	revealPos
	// revealOffsetY is the scroll offset y.
	revealOffsetY
)

// revealReq is a pending scroll of the editor's scroll view, and of the ones
// around it unless inside says else: following the selection's head (from
// Transaction.ScrollIntoView), or to a position or offset (from
// Ref.RevealPosition and Ref.ScrollTo).
type revealReq struct {
	kind     revealKind
	pos      int
	y        core.Points
	align    core.ScrollAlignment
	animated bool
	inside   bool
}

// scheduleReveal records req and schedules applyReveal after the next layout
// pass so height changes (such as wrapped paragraphs or images) have settled.
func (v *rv) scheduleReveal(req revealReq) {
	v.revealGen++
	v.revealReq = req
	v.revealScheduled = true
	gen := v.revealGen
	v.content.Measure(func(_, _ core.Bounds, ok bool) {
		if v.revealGen != gen {
			return
		}
		v.revealScheduled = false
		if ok {
			v.applyReveal()
		}
	})
}

// followShrinks keeps the caret in view as the editor's box gets shorter, as
// when the software keyboard opens over the page, but never brings back a
// caret the user scrolled out of view. It leaves the scroll views around the
// editor alone: an editor as tall as its document gets shorter with every
// line deleted, wherever the user reads.
func (v *rv) followShrinks() {
	last := core.Points(0)
	v.cx.Effect(func() {
		height := v.viewport.Get().Height
		before := last
		last = height
		if height <= 0 || height >= before {
			return
		}
		v.cx.Untrack(func() {
			if !v.focused.Get() || v.revealReq.kind != revealNone {
				return
			}
			r, ok := v.caretAt(v.s.State().Selection.Head())
			top := v.contentTop() + r.Y - float64(v.scrollY.Get())
			if ok && top+r.Height > 0 && top < float64(before) {
				v.scheduleReveal(revealReq{kind: revealHead, align: core.ScrollAlignNearest, inside: true})
			}
		})
	})
}

// reportContentSize gives OnContentSizeChange the document's size: the width
// it is laid out at, to the end of its last block, as the content box itself
// is at least as tall as the viewport.
func (v *rv) reportContentSize() {
	if v.p.OnContentSizeChange == nil {
		return
	}
	last := core.Size{}
	report := func() {
		inner, ok := v.content.ContentBox()
		kids := v.root.kids.Get()
		if !ok || len(kids) == 0 {
			return
		}
		end, ok := v.boxOf(kids[len(kids)-1])
		if !ok {
			return
		}
		size := core.Size{Width: inner.Size.Width, Height: max(core.Points(end.Y+end.Height)-inner.Origin.Y, 0)}
		if size.Width > 0 && size != last {
			last = size
			v.p.OnContentSizeChange(size)
		}
	}
	v.cx.Effect(func() {
		v.geo.Get()
		v.cx.Untrack(report)
	})
	v.cx.Effect(func() {
		// A change is laid out by the next commit; one that only takes a
		// block away moves nothing that reports it.
		v.rev.Get()
		v.cx.Untrack(func() {
			v.content.Measure(func(_, _ core.Bounds, ok bool) {
				if ok {
					v.cx.Untrack(report)
				}
			})
		})
	})
}

func (v *rv) viewportHeight() float64 {
	if f, ok := v.vs.Frame(); ok && f.Size.Height > 0 {
		return float64(f.Size.Height)
	}
	return float64(v.viewport.GetUntracked().Height)
}

// contentTop is where the content box starts in its scroll view.
func (v *rv) contentTop() float64 {
	f, _ := v.content.Frame()
	return float64(f.Origin.Y)
}

// scrollInside scrolls the document to y, as far as it goes, and returns
// where that is.
func (v *rv) scrollInside(y, height float64, animated bool) float64 {
	if f, ok := v.content.Frame(); ok {
		y = min(y, float64(f.Origin.Y+f.Size.Height)-height)
	}
	to := core.Points(max(y, 0))
	if to != v.scrollY.GetUntracked() {
		v.vs.ScrollTo(core.Point{Y: to}, animated)
		if !animated {
			v.scrollY.Set(to)
		}
	}
	return float64(to)
}

// revealRect returns the content-space rectangle for pos, clamping out-of-range
// positions and resolving structural block boundaries to the nearest visual box
// without changing the session's selection.
func (v *rv) revealRect(pos int) (Rect2, bool) {
	doc := v.s.State().Doc
	pos = max(0, min(pos, doc.Content.Size))
	if r, ok := v.caretAt(pos); ok {
		return r, true
	}
	if sel := SelectionNear(doc.Resolve(pos), 1); sel != nil {
		if r, ok := v.caretAt(sel.Head()); ok {
			return r, true
		}
	}
	if b := findBlockAt(v.root, pos); b != nil {
		if r, ok := v.boxOf(b); ok {
			return r, true
		}
	}
	return v.gapBox(pos)
}

// applyReveal scrolls the pending reveal target into view once layout has settled.
func (v *rv) applyReveal() {
	req := v.revealReq
	if req.kind == revealNone {
		return
	}
	height := v.viewportHeight()
	if height <= 0 {
		return
	}
	if req.kind == revealOffsetY {
		v.revealReq = revealReq{}
		v.scrollInside(float64(req.y), height, req.animated)
		return
	}
	pos := req.pos
	if req.kind == revealHead {
		pos = v.s.State().Selection.Head()
	}
	r, ok := v.revealRect(pos)
	if !ok {
		if v.s.State().Doc.ChildCount() == 0 {
			v.revealReq = revealReq{}
		}
		return
	}
	v.revealReq = revealReq{}

	top := v.contentTop() + r.Y
	at := float64(v.scrollY.GetUntracked())
	m := v.p.ScrollMargin
	if to, ok := revealOffset(at, height, top, r.Height, req.align, float64(m.Top), float64(m.Bottom)); ok {
		at = v.scrollInside(to, height, req.animated)
	}
	if !req.inside {
		v.revealAround(r, top-at, height, req)
	}
}

// revealAround scrolls the scroll views around the editor to r, now at top in
// its own, so an editor as tall as its document follows its caret in the page.
func (v *rv) revealAround(r Rect2, top, height float64, req revealReq) {
	// Of several views of the session, the page follows the one with the
	// focus, not each in turn.
	if req.kind == revealHead && !v.focused.GetUntracked() && len(v.s.views) > 1 {
		return
	}
	y0, y1 := max(top-revealClear, 0), min(top+r.Height+revealClear, height)
	if y1 <= y0 {
		return
	}
	v.vs.RevealBox(core.Bounds{Origin: core.Point{X: core.Points(r.X), Y: core.Points(y0)}, Size: core.Size{Width: core.Points(r.Width), Height: core.Points(y1 - y0)}},
		core.RevealOptions{Vertical: req.align, Horizontal: core.ScrollAlignNearest, Animated: req.animated})
}

// revealClear is how far clear of the viewport's edges a reveal leaves what it
// shows.
const revealClear = 4

// revealOffset is where a viewport height tall at y scrolls to show the box
// from top, h tall: to its start, middle or end as align says, else to the
// nearest edge, revealClear of it, with marginTop and marginBottom kept clear
// on top of that. Margins larger than the room the box leaves shrink in
// proportion. ok is false when the box is where align says already.
func revealOffset(y, height, top, h float64, align core.ScrollAlignment, marginTop, marginBottom float64) (to float64, ok bool) {
	mt, mb := max(marginTop, 0), max(marginBottom, 0)
	if room := max(height-h, 0); mt+mb > room {
		scale := room / (mt + mb)
		mt, mb = mt*scale, mb*scale
	}
	// Within the margins, as with none.
	y, height = y+mt, height-mt-mb
	start, end := top-revealClear, top+h+revealClear-height
	switch align {
	case core.ScrollAlignStart:
		to = start
	case core.ScrollAlignCenter:
		to = top + h/2 - height/2
	case core.ScrollAlignEnd:
		to = end
	default:
		switch {
		case start < y:
			to = start
		case end > y:
			// Taller than the viewport: its start.
			to = min(start, end)
		default:
			return 0, false
		}
	}
	return to - mt, to != y
}

// eachBlock calls f on every block under b in document order, until f
// returns false.
func eachBlock(b *block, f func(*block) bool) bool {
	for _, k := range b.kids.GetUntracked() {
		if !f(k) || !eachBlock(k, f) {
			return false
		}
	}
	return true
}

// gapBox is a gap's place: the top of the block after it, else the bottom
// of the one before.
func (v *rv) gapBox(pos int) (Rect2, bool) {
	var after, before *block
	eachBlock(v.root, func(b *block) bool {
		if b.pos == pos && after == nil {
			after = b
		}
		if b.pos+b.nowNode.NodeSize() == pos {
			before = b
		}
		return b.pos <= pos
	})
	if after != nil {
		if r, ok := v.boxOf(after); ok {
			return Rect2{r.X, r.Y, 0, 0}, true
		}
	}
	if before != nil {
		if r, ok := v.boxOf(before); ok {
			return Rect2{r.X, r.Y + r.Height, 0, 0}, true
		}
	}
	return Rect2{}, false
}

// gapAt is the gap a point is in: above, between or below the blocks of
// the container it falls in, where a gap cursor may stand.
func (v *rv) gapAt(x, y float64) (int, bool) { return v.gapIn(v.root, x, y) }

func (v *rv) gapIn(b *block, x, y float64) (int, bool) {
	kids := b.kids.GetUntracked()
	valid := func(pos int) (int, bool) { return pos, GapCursorValid(v.s.State().Doc.Resolve(pos)) }
	if tableRole(b.typ) == "table" {
		for _, c := range kids {
			if r, ok := v.boxOf(c); ok && x >= r.X && x < r.X+r.Width && y >= r.Y && y < r.Y+r.Height {
				return v.gapIn(c, x, y)
			}
		}
		return 0, false
	}
	for _, k := range kids {
		r, ok := v.boxOf(k)
		if !ok {
			continue
		}
		if y < r.Y {
			return valid(k.pos)
		}
		if y < r.Y+r.Height {
			if k.typ.IsTextblock() || k.typ.IsAtom() {
				return 0, false
			}
			return v.gapIn(k, x, y)
		}
	}
	if n := len(kids); n > 0 {
		last := kids[n-1]
		return valid(last.pos + last.nowNode.NodeSize())
	}
	return 0, false
}
