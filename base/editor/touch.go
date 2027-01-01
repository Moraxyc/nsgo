package editor

import (
	"math"

	"github.com/nsgo-dev/nsgo/core"
)

const (
	// touchSweepSlop is how far a long press's finger moves, in points,
	// before it transitions into a continuous word-by-word selection sweep.
	touchSweepSlop = 4.0
	// touchHandleWidth is the width of a selection handle's touch target.
	touchHandleWidth = 32.0
	// touchKnobRoom is the vertical room above the start handle or below the
	// end handle for the circular knob.
	touchKnobRoom = 16.0
	// touchKnobSize is the knob's diameter.
	touchKnobSize = 10.0
	// touchStemWidth is the vertical bar width drawn along the selection edge.
	touchStemWidth = 2.0
	// touchHandleSlop expands a handle's touch hit box outward away from the
	// opposite handle.
	touchHandleSlop = 8.0
)

type touchHandleDrag struct {
	// fixed is the opposite selection endpoint locked when the handle drag begins.
	fixed pos
	// anchor is the dragged endpoint's line midpoint in box coordinates at grant.
	anchor core.Point
	// origin is the finger's PagePosition at grant.
	origin core.Point
	// top is box.Origin.Y at grant, compensating for scrolling during drag.
	top core.Points
}

type touchState struct {
	drag       *touchHandleDrag
	loupe      bool
	hasSweep   bool
	sweepFrom  pos
	sweepTo    pos
	pressPage  core.Point
	sweeping   bool
	menuOnLift bool
	dragged    bool
	menuOpen   bool
}

func nearTouchPoint(a, b core.Point, slop float64) bool {
	dx, dy := float64(a.X-b.X), float64(a.Y-b.Y)
	return dx*dx+dy*dy <= slop*slop
}

// sweepSelectionPos keeps the initial long-pressed range [wordFrom, wordTo]
// anchored and extends forward to atTo or backward to atFrom.
func sweepSelectionPos(wordFrom, wordTo, atFrom, atTo pos) (anchor, head pos) {
	switch {
	case wordTo.less(atTo):
		return wordFrom, atTo
	case atFrom.less(wordFrom):
		return wordTo, atFrom
	default:
		return wordFrom, wordTo
	}
}

// handleSelectionPos computes the selection when dragging a handle to p with
// the opposite end pinned at fixed. It returns ok=false if p == fixed so a
// handle stops at the opposite end instead of collapsing the selection to empty
// before the finger crosses over to invert it.
func handleSelectionPos(fixed, p pos) (selection, bool) {
	if p == fixed {
		return selection{}, false
	}
	return selection{anchor: fixed, head: p, goal: -1}, true
}

func (e *ed) clearTouchInteraction() {
	e.touch.drag = nil
	e.touch.hasSweep = false
	e.touch.sweeping = false
	e.touch.menuOnLift = false
	e.hideLoupe()
	e.closeEditMenu()
}

func (e *ed) touchDown() {
	e.touch.dragged = false
	e.touch.hasSweep = false
	e.touch.sweeping = false
	e.touch.menuOnLift = false
	e.hideLoupe()
}

func (e *ed) touchUp() {
	if !e.touch.sweeping {
		e.touch.hasSweep = false
		e.hideLoupe()
	}
	open := e.touch.menuOnLift && !e.touch.sweeping
	e.touch.menuOnLift = false
	if open {
		e.openEditMenu()
		e.contextMenuAt()
	}
}

func (e *ed) sweepArmed(page core.Point) bool {
	return e.touch.hasSweep && !nearTouchPoint(e.touch.pressPage, page, touchSweepSlop)
}

func (e *ed) beginSweep() {
	e.touch.sweeping = true
	e.touch.menuOnLift = false
	e.closeEditMenu()
}

func (e *ed) sweepTo(page core.Point) {
	if !e.touch.hasSweep {
		return
	}
	box, ok := e.box.Bounds()
	if !ok {
		return
	}
	at := core.Point{X: page.X - box.Origin.X, Y: page.Y - box.Origin.Y}
	p := e.posAt(at)
	a, b := e.st.lang.wordAt(e.st.line(p.line), p.col)
	atFrom, atTo := pos{p.line, a}, pos{p.line, b}
	if a == b {
		atFrom, atTo = p, p
	}
	anchor, head := sweepSelectionPos(e.touch.sweepFrom, e.touch.sweepTo, atFrom, atTo)
	next := selection{anchor: anchor, head: head, goal: -1}
	cur := e.st.primary()
	if len(e.st.sels) == 1 && cur.anchor == next.anchor && cur.head == next.head {
		e.showLoupe(page, cur.head)
		return
	}
	e.st.setSels([]selection{next})
	e.touchSel = &next
	e.selRev.Update(inc)
	e.reveal(head, false)
	e.showLoupe(page, head)
	e.reportSelection()
}

func (e *ed) endSweep() {
	swept := e.touch.hasSweep
	e.touch.sweeping = false
	e.touch.hasSweep = false
	e.hideLoupe()
	if swept {
		e.touch.dragged = true
		e.openEditMenu()
		e.contextMenuAt()
	}
}

// showLoupe shows or moves the platform's text selection loupe for a touch
// handle drag at page over position p.
func (e *ed) showLoupe(page core.Point, p pos) {
	box, ok := e.box.Bounds()
	if !ok {
		return
	}
	row := e.st.disp.rowOf(p)
	caret := core.Bounds{
		Origin: core.Point{X: box.Origin.X + core.Points(e.xOf(p)), Y: box.Origin.Y + core.Points(e.rowTop(row))},
		Size:   core.Size{Width: touchStemWidth, Height: core.Points(e.rowHeight(row))},
	}
	e.touch.loupe = true
	e.box.ShowTextLoupe(page, caret)
}

func (e *ed) hideLoupe() {
	if !e.touch.loupe {
		return
	}
	e.touch.loupe = false
	e.box.HideTextLoupe()
}

// handleUnder reports whether a finger that landed at page on the start's handle (start), or the end's, takes the start's: the two overlap around a short selection, where the one whose middle is nearer takes the finger.
func (e *ed) handleUnder(start bool, page core.Point) bool {
	box, ok := e.box.Bounds()
	if !ok {
		return start
	}
	at := core.Point{X: page.X - box.Origin.X, Y: page.Y - box.Origin.Y}
	// away is how far at is from the middle of a handle, and whether it is on it.
	away := func(start bool) (float64, bool) {
		sel := e.st.primary()
		p, lift := sel.end(), 0.0
		if start {
			p, lift = sel.start(), touchKnobRoom
		}
		row := e.st.disp.rowOf(p)
		h := float64(e.rowHeight(row)) + touchKnobRoom
		dx, dy := float64(at.X)-float64(e.xOf(p)), float64(at.Y)-(float64(e.rowTop(row))-lift+h/2)
		return math.Hypot(dx, dy), math.Abs(dx) <= touchHandleWidth/2 && math.Abs(dy) <= h/2
	}
	mine, _ := away(start)
	if its, on := away(!start); on && its < mine {
		return !start
	}
	return start
}

func (e *ed) beginHandleDrag(start bool, page core.Point) {
	sel := e.st.primary()
	if sel.empty() {
		return
	}
	fixed, moving := sel.end(), sel.start()
	if !start {
		fixed, moving = sel.start(), sel.end()
	}
	row := e.st.disp.rowOf(moving)
	anchor := core.Point{
		X: core.Points(e.xOf(moving)),
		Y: core.Points(e.rowTop(row) + e.rowHeight(row)/2),
	}
	box, _ := e.box.Bounds()
	e.closeEditMenu()
	e.touch.drag = &touchHandleDrag{
		fixed:  fixed,
		anchor: anchor,
		origin: page,
		top:    box.Origin.Y,
	}
	e.showLoupe(page, moving)
}

func (e *ed) handleDragTo(page core.Point) {
	if e.touch.drag == nil {
		return
	}
	drag := *e.touch.drag
	box, _ := e.box.Bounds()
	scrolled := drag.top - box.Origin.Y
	at := core.Point{
		X: drag.anchor.X + (page.X - drag.origin.X),
		Y: drag.anchor.Y + (page.Y - drag.origin.Y) + scrolled,
	}
	p := e.posAt(at)
	next, ok := handleSelectionPos(drag.fixed, p)
	if !ok {
		e.showLoupe(page, p)
		return
	}
	cur := e.st.primary()
	if len(e.st.sels) == 1 && cur.anchor == next.anchor && cur.head == next.head {
		e.showLoupe(page, cur.head)
		return
	}
	e.st.setSels([]selection{next})
	e.touchSel = &next
	e.selRev.Update(inc)
	e.reveal(p, false)
	e.showLoupe(page, p)
	e.reportSelection()
}

func (e *ed) endHandleDrag() {
	if e.touch.drag == nil {
		return
	}
	e.touch.drag = nil
	e.touch.dragged = true
	e.hideLoupe()
	e.openEditMenu()
	e.contextMenuAt()
}

func (e *ed) touchSelectionBounds() (core.Bounds, bool) {
	if e.touchSel == nil {
		return core.Bounds{}, false
	}
	sel := e.st.primary()
	if sel.empty() {
		return core.Bounds{}, false
	}
	box, ok := e.box.Bounds()
	if !ok {
		return core.Bounds{}, false
	}
	rs := e.spanRects(sel.start(), sel.end(), &e.styles().Selection, e.p.Classes.Selection, nil)
	if len(rs) == 0 {
		return core.Bounds{}, false
	}
	var b core.Bounds
	for i, r := range rs {
		rb := core.Bounds{
			Origin: core.Point{X: box.Origin.X + core.Points(r.x), Y: box.Origin.Y + core.Points(r.y)},
			Size:   core.Size{Width: core.Points(r.w), Height: core.Points(r.h)},
		}
		if i == 0 {
			b = rb
			continue
		}
		b = union(b, rb)
	}
	return b, true
}

func (e *ed) editMenuActions() core.EditAction {
	sel := e.st.primary()
	hasSel := !sel.empty()
	editable := !e.readOnly()
	docEnd := e.st.r().end()
	allSelected := docEnd == (pos{}) || (sel.start() == (pos{}) && sel.end() == docEnd)
	var actions core.EditAction
	if hasSel && editable {
		actions |= core.EditCut
	}
	if hasSel {
		actions |= core.EditCopy
	}
	if editable {
		actions |= core.EditPaste
	}
	if !allSelected {
		actions |= core.EditSelectAll
	}
	return actions
}

func (e *ed) openEditMenu() {
	if core.Untracked(e.cx, e.cx.Env().Desktop) {
		return
	}
	bounds, ok := e.touchSelectionBounds()
	if !ok {
		e.closeEditMenu()
		return
	}
	actions := e.editMenuActions()
	if actions == 0 {
		e.closeEditMenu()
		return
	}
	// Leave vertical room for the start and end handle knobs so the system
	// edit menu does not cover them.
	bounds.Origin.Y -= core.Points(touchKnobRoom)
	bounds.Size.Height += core.Points(touchKnobRoom * 2)
	e.touch.menuOpen = true
	e.sinkRef.OpenEditMenu(bounds, actions)
}

func (e *ed) closeEditMenu() {
	if !e.touch.menuOpen {
		return
	}
	e.touch.menuOpen = false
	e.sinkRef.CloseEditMenu()
}

func (e *ed) editAction(act core.EditAction) {
	e.touch.menuOpen = false
	switch act {
	case core.EditCopy:
		e.run(Copy)
	case core.EditCut:
		if !e.readOnly() {
			e.run(Cut)
		}
	case core.EditPaste:
		if !e.readOnly() {
			e.run(Paste)
		}
	case core.EditSelectAll:
		e.run(SelectAll)
		sel := e.st.primary()
		if !sel.empty() {
			e.touchSel = &sel
			e.selRev.Update(inc)
			e.openEditMenu()
		}
	}
}
