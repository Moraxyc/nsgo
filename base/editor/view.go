package editor

import (
	"cmp"
	"math"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/base/internal/syntax"
	"github.com/nsgo-dev/nsgo/base/locales"
	"github.com/nsgo-dev/nsgo/core"
)

// The view: a vertical Scroll of a row of the gutter and the text area (a
// horizontal Scroll unless it always wraps). The rows' box takes presses,
// hovers and drags, and holds its layers back to front: the active lines,
// the lines' decorations, search matches, selections, matching brackets,
// the rows in view (a Text each), the definition link, the carets, the
// placeholder and a touch selection's handles. A native Input, the sink,
// sits at the primary caret, so input methods and soft keyboards work
// there.

// rect is a box of a layer in the rows' box, styled by class and style.
type rect struct {
	x, y, w, h float32
	style      *core.Style
	class      string
}

// joinClasses returns a's classes then b's, which win.
func joinClasses(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + " " + b
}

func at(x, y, w, h float32) core.Style {
	return core.Style{Position: core.Absolute, Left: core.Pt(core.Points(x)), Top: core.Pt(core.Points(y)),
		Width: core.Pt(core.Points(w)), Height: core.Pt(core.Points(h))}
}

func merge(styles ...core.Style) core.Style {
	var out core.Style
	for _, s := range styles {
		if !s.IsZero() {
			out = out.Merge(s)
		}
	}
	return out
}

// Render implements core.Node.
func (p Editor) Render(cx *core.Scope) core.Node {
	e := newEd(cx, p)
	e.listed = core.NewMemo(cx, e.completionShown)
	text := e.textArea()
	if !p.SoftWrap || p.SoftWrapFunc != nil {
		// Where the text area starts in the editor (past the gutter): the
		// editor's ScrollbarInset counts from the editor's left.
		left := core.NewSignal(cx, core.Points(0))
		text = core.Scroll{Horizontal: true, Ref: e.hs, Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1)},
			BehaviorFunc: func() core.ScrollBehavior {
				// Wrapped text is as wide as the viewport: it scrolls as the View it has with SoftWrap, not at all.
				return core.ScrollBehavior{
					ScrollbarInset:            textBarInset(e.barInset(), left.Get()),
					KeyboardShouldPersistTaps: core.KeyboardTapsAlways,
					NoScroll:                  e.wraps.Get(),
				}
			},
			OnLayout: func(b core.Bounds) { left.Set(b.Origin.X) },
			OnScroll: func(ev core.ScrollEvent) { e.scrollX.Set(ev.Offset.X) }, Children: []core.Node{text}}
	} else {
		text = core.View{Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1)}, Children: []core.Node{text}}
	}
	styleFunc := func() core.Style {
		e.textRev.Get()
		var st core.Style
		if p.Style.FontSize == 0 {
			st.FontSize = e.font.Size
		}
		if e.autoHeight() {
			// The editor grows with its text.
			st.Height = core.Pt(core.Points(e.rootHeight()))
		}
		if p.StyleFunc != nil {
			st = merge(st, p.StyleFunc())
		}
		return st
	}
	return core.View{
		Class:     p.Class,
		Style:     merge(core.Style{Overflow: core.Hidden, FontFamily: e.font.Family}, p.Style),
		StyleFunc: styleFunc,
		TestID:    p.TestID, OnLayout: p.OnLayout, Tooltip: p.Tooltip,
		Children: []core.Node{
			e.sinkView(), // under the text, whose selection handles take the touches on it
			core.Scroll{
				Ref: e.vs, TestID: "editor-scroll",
				Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)},
				BehaviorFunc: func() core.ScrollBehavior {
					return core.ScrollBehavior{
						ScrollbarInset:            e.barInset(),
						KeyboardShouldPersistTaps: core.KeyboardTapsAlways,
					}
				},
				OnScroll: func(ev core.ScrollEvent) { e.scrollY.Set(ev.Offset.Y) },
				OnLayout: func(b core.Bounds) { e.viewport.Set(b.Size) },
				Children: []core.Node{core.View{
					Style: core.Style{Direction: core.Row},
					StyleFunc: func() core.Style {
						e.textRev.Get()
						e.viewport.Get()
						return core.Style{Height: core.Pt(core.Points(e.contentHeight()))}
					},
					Children: []core.Node{e.gutter(), text},
				}},
			},
			e.overviewRuler(),
			e.completionList(),
			core.Show{When: func() bool { return e.focused.Get() && e.composing.Get() == "" }, Then: func(cx *core.Scope) core.Node {
				e.keys(cx)
				return core.Group{}
			}},
			e.tabKeys(),
			// Tab and Shift+Tab walk a snippet's placeholders, over the
			// editor's keys; the list and an inline completion shown since
			// win over them.
			core.Show{When: func() bool { return e.focused.Get() && e.composing.Get() == "" && e.snipOn.Get() && !e.isReadOnly() }, Then: func(cx *core.Scope) core.Node {
				cx.OnKeyWith("tab", core.KeyOptions{When: core.KeyAlways}, func() { e.snippetTab(false) })
				cx.OnKeyWith("shift+tab", core.KeyOptions{When: core.KeyAlways}, func() { e.snippetTab(true) })
				return core.Group{}
			}},
			// Tab takes an inline completion, over the editor's keys.
			core.Show{When: func() bool { return e.focused.Get() && e.inline.Get() != "" && !e.isReadOnly() }, Then: func(cx *core.Scope) core.Node {
				cx.OnKeyWith("tab", core.KeyOptions{When: core.KeyAlways}, e.acceptInline)
				return core.Group{}
			}},
			// Escape is bound only while the editor has a use for it, so
			// any other goes on to what is around it, such as a dialog.
			core.Show{When: func() bool { return e.escape() != nil }, Then: func(cx *core.Scope) core.Node {
				cx.OnKeyWith("escape", core.KeyOptions{When: core.KeyAlways}, func() {
					if step := core.Untracked(cx, e.escape); step != nil {
						step()
					}
				})
				return core.Group{}
			}},
		},
	}
}

// barInset is the editor's ScrollbarInset, none below 0.
func (e *ed) barInset() core.Edges {
	in := e.p.ScrollbarInset
	if e.p.ScrollbarInsetFunc != nil {
		in = e.p.ScrollbarInsetFunc()
	}
	return core.Edges{Top: max(in.Top, 0), Right: max(in.Right, 0), Bottom: max(in.Bottom, 0), Left: max(in.Left, 0)}
}

// textBarInset is the horizontal scroll view's ScrollbarInset: the
// editor's in, measured from the editor's edges, for a text area starting
// left past the editor's left (the gutter's width). Its bar runs along the
// bottom between the ends, so the top is the vertical bar's alone, and
// the gutter already keeps the bar that far from the left.
func textBarInset(in core.Edges, left core.Points) core.Edges {
	return core.Edges{Right: in.Right, Bottom: in.Bottom, Left: max(in.Left-left, 0)}
}

// rowSlots recycles a pool of row views over a sliding display-row window.
// Each slot s in [0, count) renders the display row r in [start, end) with
// r % count == s, or -1 when unused. While count is unchanged, rows that stay
// in the window keep their slot and newly visible rows reuse vacated slots in
// place without creating, deleting or reordering native views.
type rowSlots struct {
	window *core.Memo[[2]int]
	count  *core.Memo[int]
}

func newRowSlots(cx *core.Scope, window *core.Memo[[2]int]) rowSlots {
	pool := 0
	count := core.NewMemo(cx, func() int {
		r := window.Get()
		need := max(r[1]-r[0], 0)
		switch {
		case need == 0:
			pool = 0
		case need > pool:
			pool = need
		case pool > need*2+32:
			pool = need
		}
		return pool
	})
	return rowSlots{window: window, count: count}
}

// list returns the stable slot indices [0, count) for core.Each. It subscribes
// only to count so scrolling within a warmed-up pool never re-runs Each.
func (s rowSlots) list() []int {
	out := make([]int, s.count.Get())
	for i := range out {
		out[i] = i
	}
	return out
}

// item returns a memo of the display row currently assigned to slot, or -1.
func (s rowSlots) item(cx *core.Scope, slot int) *core.Memo[int] {
	return core.NewMemo(cx, func() int {
		w := s.window.Get()
		return slotItem(slot, s.count.Get(), w[0], w[1])
	})
}

// slotItem returns the display row in [start, end) whose index mod count equals
// slot, or -1 when slot has no active row.
func slotItem(slot, count, start, end int) int {
	if count <= 0 || slot < 0 || slot >= count || start >= end {
		return -1
	}
	if start < 0 {
		start = 0
	}
	item := start + (slot+count-start%count)%count
	if item >= end {
		return -1
	}
	return item
}

func (e *ed) gutter() core.Node {
	s, c := e.styles, &e.p.Classes
	reach := core.NewMemo(e.cx, e.reach)
	return core.View{
		Class: c.Gutter,
		StyleFunc: func() core.Style {
			e.textRev.Get()
			return merge(core.Style{Width: core.Pt(core.Points(e.gutterWidth())), FlexShrink: core.NoShrink}, s().Gutter)
		},
		Children: []core.Node{core.Each(e.rowSlots.list, func(slot int) int { return slot }, func(cx *core.Scope, slot func() int, _ func() int) core.Node {
			row := e.rowSlots.item(cx, core.Untracked(cx, slot))
			line := core.NewMemo(cx, func() int {
				e.textRev.Get()
				r := row.Get()
				if r < 0 || r >= e.st.disp.count() {
					return -1
				}
				d := e.st.disp.row(r, e.st.r())
				if d.block != nil || d.start != 0 {
					return -1 // a block row or wrapped line's continuation
				}
				return d.line
			})
			active := core.NewMemo(cx, func() bool {
				e.selRev.Get()
				l := line.Get()
				if l < 0 {
					return false
				}
				for _, sel := range e.st.sels {
					if sel.head.line == l {
						return true
					}
				}
				return false
			})
			rowH := func() float32 {
				if e.uniform {
					return e.lh
				}
				r := row.Get()
				if r < 0 {
					return e.lh
				}
				return e.rowHeight(r)
			}
			children := []core.Node{e.gutterMarks(cx, row.Get, reach.Get)}
			if !e.p.NoLineNumbers {
				number := core.Text{
					ImportantForAccessibility: core.ImportantNo,
					ContentFunc: func() string {
						if l := line.Get(); l >= 0 {
							return itoa(l + 1)
						}
						return ""
					},
					Class: c.LineNumber,
					ClassFunc: func() string {
						if c.ActiveLineNumber != "" && active.Get() {
							return c.ActiveLineNumber
						}
						return ""
					},
					StyleFunc: func() core.Style {
						e.textRev.Get()
						// The gutter is as wide as the digits, which rounding to the pixel grid can cut below: a number that wraps draws its last digit on the next line's.
						st := merge(core.Style{FlexGrow: 1, TextAlign: core.TextAlignEnd, WhiteSpace: core.WhiteSpaceNoWrap, LineHeight: e.styleHeight(rowH())}, s().LineNumber)
						if active.Get() {
							st = merge(st, s().ActiveLineNumber)
						}
						return st
					},
				}
				if press := e.p.OnLineNumberPress; press == nil {
					children = append(children, number)
				} else {
					// A text that takes presses is a Tab stop, one a line on the way out of the editor, so a view takes them.
					children = append(children, core.View{Style: core.Style{Direction: core.Row, FlexGrow: 1}, NoFocus: true, Children: []core.Node{number},
						OnPress: func(core.PressEvent) {
							if l := line.GetUntracked(); l >= 0 {
								press(l)
							}
						}})
				}
			}
			if !e.p.NoFolding {
				folded := core.NewMemo(cx, func() bool {
					e.textRev.Get()
					l := line.Get()
					return l >= 0 && slices.ContainsFunc(e.st.folded, func(f foldRange) bool { return f.start == l })
				})
				// folds says the line starts a fold, folded or not.
				folds := core.NewMemo(cx, func() bool {
					e.textRev.Get()
					l := line.Get()
					return folded.Get() || l >= 0 && e.st.canFoldLine(l)
				})
				children = append(children, core.View{
					Class: c.FoldMarker,
					StyleFunc: func() core.Style {
						e.textRev.Get()
						st := merge(core.Style{Width: core.Pt(core.Points(e.lh)), AlignItems: core.AlignCenter}, s().FoldMarker)
						if !folds.Get() {
							// It keeps its room and takes no presses.
							st.Visibility = core.VisibilityHidden
						}
						return st
					},
					Role: core.RoleButton,
					LabelFunc: func() string {
						switch {
						case folded.Get():
							return locales.EditorUnfoldLine(cx, line.Get()+1)
						case folds.Get():
							return locales.EditorFoldLine(cx, line.Get()+1)
						}
						return ""
					},
					OnPress: func(core.PressEvent) {
						if l := line.GetUntracked(); l >= 0 {
							e.fold(l, !folded.GetUntracked())
						}
					},
					NoFocus: true,
					Children: []core.Node{core.Text{ImportantForAccessibility: core.ImportantNo, ContentFunc: func() string {
						switch {
						case folded.Get():
							return "›"
						case folds.Get():
							return "⌄"
						}
						return ""
					}, StyleFunc: func() core.Style {
						e.textRev.Get()
						return core.Style{LineHeight: e.styleHeight(rowH())}
					}}},
				})
			}
			return core.View{
				StyleFunc: func() core.Style {
					e.textRev.Get()
					r := row.Get()
					if r < 0 || r >= e.st.disp.count() {
						return core.Style{Display: core.DisplayNone}
					}
					padding := core.Edges{Left: 12 + core.Points(e.stripWidth()), Right: 4}
					if e.p.NoLineNumbers && e.p.NoFolding {
						padding = core.Edges{}
					}
					return core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0), Top: core.Pt(core.Points(e.rowTop(r))),
						Height: core.Pt(core.Points(e.rowHeight(r))), Direction: core.Row, Padding: padding}
				},
				Children: children,
			}
		})},
	}
}

// boxWidth is the rows' box's width.
func (e *ed) boxWidth() float32 {
	vp := e.viewport.Get()
	w := float32(vp.Width) - e.gutterWidth()
	if e.softWrap() {
		return w
	}
	wpx := e.widestPx
	if wpx == 0 && e.widest > 0 {
		wpx = float32(e.widest) * e.charW
	}
	if compW := e.compLinePx(); compW > wpx {
		wpx = compW
	}
	return max(wpx+2*e.charW+2*pad, w)
}

func (e *ed) textArea() core.Node {
	s, c := e.styles, &e.p.Classes
	desktop := core.Untracked(e.cx, e.cx.Env().Desktop)
	box := core.View{
		Ref:                       e.box,
		ImportantForAccessibility: core.ImportantNo,
		Class:                     c.Content,
		StyleFunc: func() core.Style {
			e.textRev.Get()
			return merge(core.Style{Width: core.Pt(core.Points(e.boxWidth())), Height: core.Pt(core.Points(e.contentHeight())),
				Cursor: core.CursorText}, s().Content)
		},
		OnMouseMove: func(ev core.MouseEvent) {
			if ev.PressedButton == core.MouseButtonNone {
				e.pointer(ev.Position, ev.PagePosition, ev.Modifiers)
			}
		},
		OnMouseLeave: func(core.MouseEvent) { e.pointerLeft() },
		OnContextMenu: func(ev core.ContextMenuEvent) {
			if e.p.OnContextMenu != nil {
				e.p.OnContextMenu(ContextMenuEvent{Position: e.position(e.posAt(ev.Position)), At: ev.PagePosition})
			}
		},
		NoFocus: true,
		TestID:  "editor-text",
	}
	if desktop {
		box.OnPressDown = func(ev core.PressEvent) {
			e.pressDown(ev.Position, ev.Clicks, ev.Modifiers)
			e.sinkRef.Focus()
			e.textPress(ev.Position, ev.PagePosition, ev.Modifiers, ev.Clicks)
		}
		// Only a press of the text drags: claiming one of a block's control
		// would cancel its press for a pointer that moves a little. The
		// touch starts before its press is reported, so its start forgets
		// the press before.
		box.Responder = &core.Responder{Claims: []core.TouchClaim{
			{Capture: true, Ask: func(core.ResponderEvent) bool { e.unit = 0; return false }},
			{OnMove: true, Ask: func(core.ResponderEvent) bool { return e.unit != 0 }}},
			OnMove:      func(ev core.ResponderEvent) { e.dragMove(ev.Position) },
			OnRelease:   func(core.ResponderEvent) { e.dragEnd() },
			OnTerminate: func(core.ResponderEvent) { e.dragEnd() }}
	} else {
		box.OnPressDown = func(core.PressEvent) { e.touchDown() }
		box.OnPressUp = func(core.PressEvent) { e.touchUp() }
		box.OnPress = func(ev core.PressEvent) {
			e.tap(ev.Position)
			e.textPress(ev.Position, ev.PagePosition, ev.Modifiers, max(ev.Clicks, 1))
		}
		box.OnLongPress = func(ev core.PressEvent) { e.longPressAt(ev.Position, ev.PagePosition) }
		box.Responder = &core.Responder{
			Claims:      []core.TouchClaim{{OnMove: true, Ask: func(ev core.ResponderEvent) bool { return e.sweepArmed(ev.PagePosition) }}},
			Keep:        true,
			OnGrant:     func(ev core.ResponderEvent) { e.beginSweep(); e.sweepTo(ev.PagePosition) },
			OnMove:      func(ev core.ResponderEvent) { e.sweepTo(ev.PagePosition) },
			OnRelease:   func(core.ResponderEvent) { e.endSweep() },
			OnTerminate: func(core.ResponderEvent) { e.endSweep() },
		}
	}
	box.Children = []core.Node{
		e.layer(func() []rect { return e.lineRects() }, true),
		e.layer(func() []rect { return e.rulerRects() }, c.Ruler != ""),
		e.layer(func() []rect { return e.guideRects() }, c.IndentGuide != ""),
		e.layer(func() []rect { return e.matchRects() }, c.SearchMatch != "" || c.CurrentSearchMatch != ""),
		e.layer(func() []rect { return e.selectionRects() }, c.Selection != ""),
		e.layer(func() []rect { return e.bracketRects() }, c.MatchingBracket != ""),
		core.Each(e.rowSlots.list, func(slot int) int { return slot }, func(cx *core.Scope, slot func() int, _ func() int) core.Node {
			sidx := core.Untracked(cx, slot)
			row := e.rowSlots.item(cx, sidx)
			rev := core.NewSignal(cx, 0)
			if e.slotRevs == nil {
				e.slotRevs = make(map[int]*core.Signal[int], 128)
			}
			e.slotRevs[sidx] = rev
			text := new(core.Ref)
			if e.slotRefs == nil {
				e.slotRefs = make(map[int]*core.Ref, 128)
			}
			e.slotRefs[sidx] = text
			cx.Cleanup(func() {
				if e.slotRevs[sidx] == rev {
					delete(e.slotRevs, sidx)
				}
				if e.slotRefs[sidx] == text {
					delete(e.slotRefs, sidx)
					e.clearSlotGeo(sidx)
				}
			})
			textRow := core.NewMemo(cx, func() int {
				e.textRev.Get()
				r := row.Get()
				if r < 0 || r >= e.st.disp.count() {
					return -1
				}
				if len(e.blocks) > 0 && e.st.disp.row(r, e.st.r()).block != nil {
					return -1
				}
				return r
			})
			return core.View{
				Class: c.Line,
				StyleFunc: func() core.Style {
					e.textRev.Get()
					e.marksRev.Get()
					r := textRow.Get()
					if r < 0 {
						return core.Style{Display: core.DisplayNone}
					}
					return merge(core.Style{Position: core.Absolute, Left: core.Pt(0), Right: core.Pt(0),
						Top: core.Pt(core.Points(e.rowTop(r))), Height: core.Pt(core.Points(e.rowHeight(r)))}, s().Line)
				},
				Children: []core.Node{core.Text{
					Ref:                       text,
					ImportantForAccessibility: core.ImportantNo,
					MaxLines:                  1,
					SpansFunc: func() []core.Span {
						rev.Get()
						r := textRow.Get()
						if r < 0 {
							e.clearSlotGeo(sidx)
							return nil
						}
						return e.rowSpansForSlot(sidx, r)
					},
					OnLayout: func(b core.Bounds) {
						e.rowSlotLaidOut(sidx, float32(b.Size.Width), true)
					},
					OnTextLayout: func(lines []core.TextLine) {
						var w float32
						if len(lines) > 0 {
							w = float32(lines[0].Bounds.Size.Width)
						}
						e.rowSlotLaidOut(sidx, w, false)
					},
					StyleFunc: func() core.Style {
						e.textRev.Get()
						e.marksRev.Get()
						base := core.Style{Position: core.Absolute, Left: core.Pt(pad), Top: core.Pt(0), LineHeight: e.styleHeight(e.lh),
							WhiteSpace: core.WhiteSpaceNoWrap}
						if e.uniform && len(e.lineMetrics) == 0 {
							return base
						}
						r := textRow.Get()
						if r < 0 || r >= e.st.disp.count() {
							return base
						}
						base.LineHeight = e.styleHeight(e.rowHeight(r))
						d := e.st.disp.row(r, e.st.r())
						if d.block == nil {
							return merge(base, e.lineTextStyle(d.line))
						}
						return base
					},
				}},
			}
		}),
		e.glyphs(),
		e.replacementLayer(),
		e.inlayLayer(),
		e.blockLayer(),
		e.layer(func() []rect { return e.linkRects() }, c.DefinitionLink != ""),
		e.layer(func() []rect { return e.caretRects() }, c.Caret != ""),
		e.inlineView(),
		core.Show{When: func() bool {
			e.textRev.Get()
			return e.p.Placeholder != "" && e.composing.Get() == "" && e.st.r().lines() == 1 && e.st.line(0) == ""
		},
			Then: func(cx *core.Scope) core.Node {
				return core.Text{Content: e.p.Placeholder, MaxLines: 1, Class: c.Placeholder, Style: core.Style{Position: core.Absolute, Left: core.Pt(pad),
					Top: core.Pt(0), LineHeight: e.styleHeight(e.lh)}, StyleFunc: func() core.Style { return s().Placeholder }}
			}},
		e.handles(),
	}
	return box
}

var editorLayerHiddenStyle = core.Style{Display: core.DisplayNone}

func rectStyle(r rect) core.Style {
	if r.style == nil {
		return at(r.x, r.y, r.w, r.h)
	}
	s := *r.style
	if s.Position == 0 {
		s.Position = core.Absolute
	}
	if s.Left == (core.Length{}) {
		s.Left = core.Pt(core.Points(r.x))
	}
	if s.Top == (core.Length{}) {
		s.Top = core.Pt(core.Points(r.y))
	}
	if s.Width == (core.Length{}) {
		s.Width = core.Pt(core.Points(r.w))
	}
	if s.Height == (core.Length{}) {
		s.Height = core.Pt(core.Points(r.h))
	}
	return s
}

// layer is a layer of boxes, each a view styled by its part. Slots are pooled
// up to a high-water mark with per-slot signals so varying highlight counts
// (e.g. live find across keystrokes) reuse mounted views and only update slots
// whose rect actually changed or toggled visibility.
func (e *ed) layer(rects func() []rect, hasClass bool) core.Node {
	list := core.NewMemoFunc(e.cx, rects, slices.Equal)
	var slots []*core.Signal[rect]
	var idxCache []int
	active := 0
	count := core.NewSignal(e.cx, 0)
	e.cx.Effect(func() {
		all := list.Get()
		n := len(all)
		e.cx.Untrack(func() {
			pool := len(slots)
			switch {
			case n > pool:
				for len(slots) < n {
					slots = append(slots, core.NewSignal(e.cx, rect{}))
				}
				count.Set(len(slots))
			case pool > max(n*4, 512):
				keep := max(n, 256)
				clear(slots[keep:pool])
				slots = slots[:keep]
				if active > keep {
					active = keep
				}
				count.Set(keep)
			}
			for i := range n {
				slots[i].Set(all[i])
			}
			for i := n; i < active; i++ {
				slots[i].Set(rect{})
			}
			active = n
		})
	})
	return core.Each(func() []int {
		n := count.Get()
		if len(idxCache) != n {
			idxCache = make([]int, n)
			for i := range idxCache {
				idxCache[i] = i
			}
		}
		return idxCache
	}, func(i int) int { return i }, func(cx *core.Scope, i func() int, _ func() int) core.Node {
		slot := core.Untracked(cx, i)
		sig := slots[slot]
		v := core.View{
			PointerEvents: core.PointerEventsNone,
			StyleFunc: func() core.Style {
				r := sig.Get()
				if r.style == nil && r.class == "" {
					return editorLayerHiddenStyle
				}
				return rectStyle(r)
			},
		}
		if hasClass {
			v.ClassFunc = func() string {
				return sig.Get().class
			}
		}
		return v
	})
}

// spanRects is the boxes of the text from a to b on the rows made, a
// character's width past a line's end when the range goes on.
func (e *ed) spanRects(a, b pos, style *core.Style, class string, out []rect) []rect {
	s, end := e.windowRows()
	return e.rowRects(a, b, s, end, style, class, out)
}

// slotGeoState tracks the row text most recently sent to a mounted row slot's
// core.Text so non-ASCII geometry queries only read layouts that match current text.
type slotGeoState struct {
	row             int
	line            int
	start           int
	end             int
	marksRev        int
	tab             int
	text            string
	comp            string
	compAt          int
	laidWidth       float32
	nonASCII        bool
	pending         bool
	collapsedSpaces bool
}

// rowIsRenderedASCII reports whether all rendered bytes of l[start:end]
// (excluding hidden and replaced shapes, which emit nothing or ASCII spaces)
// are single-byte ASCII.
func rowIsRenderedASCII(l string, start, end int, shapes []shape) bool {
	if isASCII(l[start:end]) {
		return true
	}
	if len(shapes) == 0 {
		return false
	}
	i, si := start, 0
	for i < end {
		for si < len(shapes) && shapes[si].to <= i {
			si++
		}
		if si < len(shapes) && shapes[si].from <= i {
			i = min(shapes[si].to, end)
			continue
		}
		if l[i] >= utf8.RuneSelf {
			return false
		}
		i++
	}
	return true
}

func rowIsRenderedASCIIComp(l string, start, end int, shapes []shape, rc rowComp) bool {
	return (rc.text == "" || isASCII(rc.text)) && rowIsRenderedASCII(l, start, end, shapes)
}

func spansHaveCollapsedSpaces(spans []core.Span) bool {
	started := false
	prevSpace := false
	for _, sp := range spans {
		s := sp.Content
		for i := range len(s) {
			if s[i] == ' ' {
				if !started || prevSpace {
					return true
				}
				prevSpace = true
			} else {
				prevSpace = false
			}
			started = true
		}
	}
	return prevSpace
}

func (e *ed) clearSlotGeo(sidx int) {
	if e.slotGeo != nil {
		delete(e.slotGeo, sidx)
	}
}

func (e *ed) rowSpansForSlot(sidx, row int) []core.Span {
	spans := e.rowSpans(row)
	rd := e.st.r()
	if row < 0 || row >= e.st.disp.count() {
		e.clearSlotGeo(sidx)
		return spans
	}
	d := e.st.disp.row(row, rd)
	if d.block != nil {
		e.clearSlotGeo(sidx)
		return spans
	}
	l := rd.line(d.line)
	end := min(d.end, len(l))
	start := min(max(d.start, 0), end)
	seg := l[start:end]
	rc := e.rowCompOn(row, d, l)
	if rowIsRenderedASCIIComp(l, start, end, e.shapesIn(d.line), rc) {
		e.clearSlotGeo(sidx)
		return spans
	}
	mr := e.marksRev.GetUntracked()
	collapsed := !e.preservesSpaces && spansHaveCollapsedSpaces(spans)
	compAt := -1
	if rc.text != "" {
		compAt = rc.at
	}
	next := slotGeoState{
		row:             row,
		line:            d.line,
		start:           start,
		end:             end,
		marksRev:        mr,
		tab:             e.st.tab,
		text:            seg,
		comp:            rc.text,
		compAt:          compAt,
		nonASCII:        true,
		pending:         true,
		collapsedSpaces: collapsed,
	}
	if e.slotGeo == nil {
		e.slotGeo = make(map[int]slotGeoState, 32)
	}
	if prev, ok := e.slotGeo[sidx]; ok && !prev.pending &&
		prev.row == next.row && prev.line == next.line && prev.start == next.start && prev.end == next.end &&
		prev.marksRev == next.marksRev && prev.tab == next.tab && prev.text == next.text &&
		prev.comp == next.comp && prev.compAt == next.compAt && prev.collapsedSpaces == next.collapsedSpaces {
		return spans
	}
	e.slotGeo[sidx] = next
	return spans
}

func (e *ed) rowSlotLaidOut(sidx int, w float32, fromFrame bool) {
	sg, ok := e.slotGeo[sidx]
	if !e.measuredAll && (!ok || sg.comp == "") {
		e.widen(w)
	}
	if !ok || !sg.nonASCII {
		return
	}
	if fromFrame {
		if !sg.pending && w == sg.laidWidth {
			return
		}
		sg.laidWidth = w
	} else if !sg.pending {
		return
	}
	sg.pending = false
	e.slotGeo[sidx] = sg
	if sg.comp != "" {
		if !e.softWrap() && w > e.compLaidPx+0.5 {
			e.compLaidPx = w
			e.textRev.Update(inc)
		}
	} else {
		e.widen(w)
	}
	e.geoRev.Update(inc)
}

// widen lets the text scroll sideways to a row w wide.
func (e *ed) widen(w float32) {
	if !e.softWrap() && w > e.widestPx+0.5 {
		e.widestPx = w
		e.textRev.Update(inc)
	}
}

// mountedRowRef returns the laid-out Text ref for row when it is mounted in
// the visible row-slot pool and its layout matches the current row text.
func (e *ed) mountedRowRef(row int, d dispRow, l string) *core.Ref {
	if len(e.slotRefs) == 0 || e.rowSlots.window == nil || e.rowSlots.count == nil {
		return nil
	}
	w := e.rowSlots.window.GetUntracked()
	count := e.rowSlots.count.GetUntracked()
	if count <= 0 || row < w[0] || row >= w[1] {
		return nil
	}
	sidx := row % count
	sg, ok := e.slotGeo[sidx]
	rc := e.rowCompOn(row, d, l)
	compAt := -1
	if rc.text != "" {
		compAt = rc.at
	}
	if !ok || sg.pending || sg.collapsedSpaces || sg.row != row || sg.line != d.line || sg.start != d.start || sg.end != min(d.end, len(l)) ||
		sg.tab != e.st.tab || sg.marksRev != e.marksRev.GetUntracked() || sg.text != l[min(max(d.start, 0), len(l)):min(d.end, len(l))] ||
		sg.comp != rc.text || sg.compAt != compAt {
		return nil
	}
	return e.slotRefs[sidx]
}

// rowUTF16 maps byte offset targetByte at edge on display row d to its UTF-16
// code unit offset in the row's rendered core.Text, matching rowSpansRuns.
func rowUTF16(l string, d dispRow, shapes []shape, inlays []inlay, tab int, ownsEnd bool, targetByte int, edge colEdge) int {
	return rowUTF16Comp(l, d, shapes, inlays, rowComp{}, 0, tab, ownsEnd, targetByte, edge)
}

func rowUTF16Comp(l string, d dispRow, shapes []shape, inlays []inlay, rc rowComp, innerU16, tab int, ownsEnd bool, targetByte int, edge colEdge) int {
	end := min(d.end, len(l))
	start := min(max(d.start, 0), end)
	targetByte = min(max(targetByte, start), end)
	col := colOfComp(l, shapes, inlays, rc, 0, tab, start, edgeStart)
	u, i, si, ii := 0, start, 0, 0
	compDone := rc.text == ""
	for {
		if i < end || ownsEnd {
			for ii < len(inlays) && inlays[ii].at < i {
				ii++
			}
			for ; ii < len(inlays) && inlays[ii].at == i && inlays[ii].before; ii++ {
				if i == targetByte && edge == edgeStart {
					return u
				}
				u += inlays[ii].cols
				col += inlays[ii].cols
			}
			if !compDone && i == rc.at {
				compDone = true
				if i == targetByte && edge == edgeStart {
					return u
				}
				if i == targetByte && edge == edgeCaret {
					_, _, cUnits := compPrefixMetrics(rc.text, col, tab, 0, 0, innerU16)
					return u + cUnits
				}
				cCols, _, cUnits := compPrefixMetrics(rc.text, col, tab, 0, 0, math.MaxInt)
				col += cCols
				u += cUnits
			}
			for ; ii < len(inlays) && inlays[ii].at == i; ii++ {
				if i == targetByte && (edge == edgeStart || edge == edgeCaret) {
					return u
				}
				u += inlays[ii].cols
				col += inlays[ii].cols
			}
		}
		if i >= targetByte {
			return u
		}
		for si < len(shapes) && shapes[si].to <= i {
			si++
		}
		if si < len(shapes) && shapes[si].from <= i {
			sh := shapes[si]
			stop := min(sh.to, targetByte)
			if sh.hidden {
				i = stop
				continue
			}
			for i < stop {
				c, n := utf8.DecodeRuneInString(l[i:stop])
				w := runeCols(c, col, tab)
				col += w
				u += w
				i += n
			}
			continue
		}
		c, n := utf8.DecodeRuneInString(l[i:targetByte])
		if c == '\t' {
			w := tab - col%tab
			col += w
			u += w
		} else {
			col += runeCols(c, col, tab)
			u += utf16RuneLen(c)
		}
		i += n
	}
}

// rowByteAtUTF16 maps a UTF-16 offset in the row's rendered core.Text back to
// the corresponding byte offset in l within [d.start, end].
func rowByteAtUTF16(l string, d dispRow, end int, shapes []shape, inlays []inlay, tab int, ownsEnd bool, targetU int) int {
	return rowByteAtUTF16Comp(l, d, end, shapes, inlays, rowComp{}, tab, ownsEnd, targetU)
}

func rowByteAtUTF16Comp(l string, d dispRow, end int, shapes []shape, inlays []inlay, rc rowComp, tab int, ownsEnd bool, targetU int) int {
	rowEnd := min(d.end, len(l))
	start := min(max(d.start, 0), rowEnd)
	end = min(max(end, start), rowEnd)
	col := colOfComp(l, shapes, inlays, rc, 0, tab, start, edgeStart)
	u, i, si, ii := 0, start, 0, 0
	compDone := rc.text == ""
	for {
		if i < rowEnd || ownsEnd {
			for ii < len(inlays) && inlays[ii].at < i {
				ii++
			}
			for ; ii < len(inlays) && inlays[ii].at == i && inlays[ii].before; ii++ {
				u += inlays[ii].cols
				col += inlays[ii].cols
			}
			if !compDone && i == rc.at {
				compDone = true
				cCols, _, cUnits := compPrefixMetrics(rc.text, col, tab, 0, 0, math.MaxInt)
				col += cCols
				u += cUnits
			}
			for ; ii < len(inlays) && inlays[ii].at == i; ii++ {
				u += inlays[ii].cols
				col += inlays[ii].cols
			}
		}
		if i >= end {
			return end
		}
		if targetU < u {
			return i
		}
		for si < len(shapes) && shapes[si].to <= i {
			si++
		}
		if si < len(shapes) && shapes[si].from <= i {
			sh := shapes[si]
			if sh.hidden {
				i = min(sh.to, end)
				continue
			}
			c, n := utf8.DecodeRuneInString(l[i:end])
			w := runeCols(c, col, tab)
			if targetU < u+(w+1)/2 {
				return i
			}
			col += w
			u += w
			i += n
			continue
		}
		c, n := utf8.DecodeRuneInString(l[i:end])
		if c == '\t' {
			w := tab - col%tab
			if targetU < u+(w+1)/2 {
				return i
			}
			col += w
			u += w
			i += n
			continue
		}
		w := utf16RuneLen(c)
		if targetU < u+w {
			return i
		}
		col += runeCols(c, col, tab)
		u += w
		i += n
	}
}

// rowWidthFallback estimates the X offset (without pad) of targetByte at edge
// on row d using cw and ww when the row's Text is not mounted or laid out yet.
func rowWidthFallback(l string, d dispRow, shapes []shape, inlays []inlay, tab int, ownsEnd bool, targetByte int, edge colEdge, cw, ww float32) float32 {
	return rowWidthFallbackComp(l, d, shapes, inlays, rowComp{}, 0, tab, ownsEnd, targetByte, edge, cw, ww)
}

func rowWidthFallbackComp(l string, d dispRow, shapes []shape, inlays []inlay, rc rowComp, innerU16, tab int, ownsEnd bool, targetByte int, edge colEdge, cw, ww float32) float32 {
	end := min(d.end, len(l))
	start := min(max(d.start, 0), end)
	targetByte = min(max(targetByte, start), end)
	col := colOfComp(l, shapes, inlays, rc, 0, tab, start, edgeStart)
	var x float32
	i, si, ii := start, 0, 0
	compDone := rc.text == ""
	for {
		if i < end || ownsEnd {
			for ii < len(inlays) && inlays[ii].at < i {
				ii++
			}
			for ; ii < len(inlays) && inlays[ii].at == i && inlays[ii].before; ii++ {
				if i == targetByte && edge == edgeStart {
					return x
				}
				col += inlays[ii].cols
				x += float32(inlays[ii].cols) * cw
			}
			if !compDone && i == rc.at {
				compDone = true
				if i == targetByte && edge == edgeStart {
					return x
				}
				if i == targetByte && edge == edgeCaret {
					_, cPx, _ := compPrefixMetrics(rc.text, col, tab, cw, ww, innerU16)
					return x + cPx
				}
				cCols, cPx, _ := compPrefixMetrics(rc.text, col, tab, cw, ww, math.MaxInt)
				col += cCols
				x += cPx
			}
			for ; ii < len(inlays) && inlays[ii].at == i; ii++ {
				if i == targetByte && (edge == edgeStart || edge == edgeCaret) {
					return x
				}
				col += inlays[ii].cols
				x += float32(inlays[ii].cols) * cw
			}
		}
		if i >= targetByte {
			return x
		}
		for si < len(shapes) && shapes[si].to <= i {
			si++
		}
		if si < len(shapes) && shapes[si].from <= i {
			sh := shapes[si]
			stop := min(sh.to, targetByte)
			if sh.hidden {
				i = stop
				continue
			}
			for i < stop {
				c, n := utf8.DecodeRuneInString(l[i:stop])
				w := runeCols(c, col, tab)
				col += w
				x += float32(w) * cw
				i += n
			}
			continue
		}
		c, n := utf8.DecodeRuneInString(l[i:targetByte])
		switch {
		case c == '\t':
			w := tab - col%tab
			col += w
			x += float32(w) * cw
		case wide(c):
			col += 2
			x += ww
		default:
			col++
			x += cw
		}
		i += n
	}
}

// rowByteAtXFallback finds the byte offset in [d.start, end] nearest targetX
// (without pad) when a non-ASCII row is not mounted or laid out yet.
func rowByteAtXFallback(l string, d dispRow, end int, shapes []shape, inlays []inlay, tab int, ownsEnd bool, targetX, cw, ww float32) int {
	return rowByteAtXFallbackComp(l, d, end, shapes, inlays, rowComp{}, tab, ownsEnd, targetX, cw, ww)
}

func rowByteAtXFallbackComp(l string, d dispRow, end int, shapes []shape, inlays []inlay, rc rowComp, tab int, ownsEnd bool, targetX, cw, ww float32) int {
	rowEnd := min(d.end, len(l))
	start := min(max(d.start, 0), rowEnd)
	end = min(max(end, start), rowEnd)
	col := colOfComp(l, shapes, inlays, rc, 0, tab, start, edgeStart)
	var x float32
	i, si, ii := start, 0, 0
	compDone := rc.text == ""
	for {
		xBefore := x
		if i < rowEnd || ownsEnd {
			for ii < len(inlays) && inlays[ii].at < i {
				ii++
			}
			for ; ii < len(inlays) && inlays[ii].at == i && inlays[ii].before; ii++ {
				col += inlays[ii].cols
				x += float32(inlays[ii].cols) * cw
			}
			if !compDone && i == rc.at {
				compDone = true
				cCols, cPx, _ := compPrefixMetrics(rc.text, col, tab, cw, ww, math.MaxInt)
				col += cCols
				x += cPx
			}
			for ; ii < len(inlays) && inlays[ii].at == i; ii++ {
				col += inlays[ii].cols
				x += float32(inlays[ii].cols) * cw
			}
		}
		if i >= end {
			return end
		}
		if x > xBefore && targetX < x {
			return i
		}
		for si < len(shapes) && shapes[si].to <= i {
			si++
		}
		if si < len(shapes) && shapes[si].from <= i {
			sh := shapes[si]
			if sh.hidden {
				i = min(sh.to, end)
				continue
			}
			c, n := utf8.DecodeRuneInString(l[i:end])
			w := runeCols(c, col, tab)
			px := float32(w) * cw
			if targetX < x+px/2 {
				return i
			}
			col += w
			x += px
			i += n
			continue
		}
		c, n := utf8.DecodeRuneInString(l[i:end])
		var px float32
		switch {
		case c == '\t':
			w := tab - col%tab
			col += w
			px = float32(w) * cw
		case wide(c):
			col += 2
			px = ww
		default:
			col++
			px = cw
		}
		if targetX < x+px/2 {
			return i
		}
		x += px
		i += n
	}
}

// rowXAt returns the X coordinate in the rows' box (including pad) of byteCol
// at edge on display row row. Pure-ASCII rows use O(1) column multiplication;
// non-ASCII rows query their laid-out core.Text ref when mounted.
func (e *ed) rowXAt(row int, d dispRow, l string, shapes []shape, inlays []inlay, byteCol int, edge colEdge) float32 {
	end := min(d.end, len(l))
	start := min(max(d.start, 0), end)
	cw := e.lineCharW(d.line)
	rc := e.rowCompOn(row, d, l)
	innerU16 := 0
	if rc.text != "" {
		innerU16 = e.innerCaretUTF16()
	}
	if rowIsRenderedASCIIComp(l, start, end, shapes, rc) {
		base := colOfComp(l, shapes, inlays, rc, 0, e.st.tab, start, edgeStart)
		return pad + float32(colOfComp(l, shapes, inlays, rc, innerU16, e.st.tab, byteCol, edge)-base)*cw
	}
	owns := e.ownsEnd(row)
	if ref := e.mountedRowRef(row, d, l); ref != nil {
		u := rowUTF16Comp(l, d, shapes, inlays, rc, innerU16, e.st.tab, owns, byteCol, edge)
		if box, ok := ref.TextCaretBox(u, false); ok {
			return pad + float32(box.Origin.X)
		}
	}
	return pad + rowWidthFallbackComp(l, d, shapes, inlays, rc, innerU16, e.st.tab, owns, byteCol, edge, cw, e.lineWideW(d.line))
}

// rowRects is the boxes of the text from a to b on rows from to to.
func (e *ed) rowRects(a, b pos, from, to int, style *core.Style, class string, out []rect) []rect {
	if e.st.disp.count() == 0 || from >= to {
		return out
	}
	r := e.st.r()
	first := max(e.st.disp.rowOf(a), from)
	last := min(e.st.disp.rowOf(b), to-1)
	for row := first; row <= last; row++ {
		d := e.st.disp.row(row, r)
		y, h := e.rowTop(row), e.rowHeight(row)
		if d.block != nil {
			if !d.block.inserted && a.line <= d.block.endLine && b.line >= d.block.startLine {
				w := max(e.boxWidth()-pad, e.charW)
				out = append(out, rect{pad, y, w, h, style, class})
			}
			continue
		}
		if !e.st.disp.visibleLine(d.line) {
			continue
		}
		l := r.line(d.line)
		rowEnd := min(d.end, len(l))
		start := min(max(d.start, 0), rowEnd)
		cw := e.lineCharW(d.line)
		shapes, inlays := e.shapesIn(d.line), e.inlaysIn(d.line)
		owns := e.ownsEnd(row)
		rc := e.rowCompOn(row, d, l)
		if rowIsRenderedASCIIComp(l, start, rowEnd, shapes, rc) {
			base := colOfComp(l, shapes, inlays, rc, 0, e.st.tab, start, edgeStart)
			// Measure on this row: a wrapped row's end is the next row's start,
			// whose inlays show on the next row. The boxes pass behind the
			// inlays inside the range and leave out those at its ends.
			xAt := func(col int, edge colEdge) float32 {
				return pad + float32(colOfComp(l, shapes, inlays, rc, 0, e.st.tab, col, edge)-base)*cw
			}
			x0 := float32(pad)
			if a.line == d.line && a.col >= start {
				x0 = xAt(a.col, edgeChar)
			}
			var x1 float32
			switch {
			case b.line == d.line && b.col <= rowEnd:
				x1 = xAt(b.col, edgeStart)
			case !owns:
				x1 = xAt(rowEnd, edgeStart)
			default:
				x1 = xAt(rowEnd, edgeChar)
				if rowEnd == len(l) {
					x1 += cw / 2
				}
			}
			if x1 > x0 {
				out = append(out, rect{x0, y, x1 - x0, h, style, class})
			}
			continue
		}
		if ref := e.mountedRowRef(row, d, l); ref != nil {
			u0 := 0
			if a.line == d.line && a.col >= start {
				u0 = rowUTF16Comp(l, d, shapes, inlays, rc, 0, e.st.tab, owns, a.col, edgeChar)
			}
			var u1 int
			trailing := false
			switch {
			case b.line == d.line && b.col <= rowEnd:
				u1 = rowUTF16Comp(l, d, shapes, inlays, rc, 0, e.st.tab, owns, b.col, edgeStart)
			case !owns:
				u1 = rowUTF16Comp(l, d, shapes, inlays, rc, 0, e.st.tab, owns, rowEnd, edgeStart)
			default:
				u1 = rowUTF16Comp(l, d, shapes, inlays, rc, 0, e.st.tab, owns, rowEnd, edgeChar)
				trailing = rowEnd == len(l)
			}
			if u1 > u0 {
				if boxes := ref.TextRangeBoxes(u0, u1); len(boxes) > 0 {
					for i, bx := range boxes {
						rx := pad + float32(bx.Origin.X)
						rw := float32(bx.Size.Width)
						if trailing && i == len(boxes)-1 {
							rw += cw / 2
						}
						if rw > 0 {
							out = append(out, rect{rx, y, rw, h, style, class})
						}
					}
					continue
				}
			} else if trailing {
				if bx, ok := ref.TextCaretBox(u0, false); ok {
					out = append(out, rect{pad + float32(bx.Origin.X), y, cw / 2, h, style, class})
					continue
				}
			} else {
				continue
			}
		}
		ww := e.lineWideW(d.line)
		xAt := func(col int, edge colEdge) float32 {
			return pad + rowWidthFallbackComp(l, d, shapes, inlays, rc, 0, e.st.tab, owns, col, edge, cw, ww)
		}
		x0 := float32(pad)
		if a.line == d.line && a.col >= start {
			x0 = xAt(a.col, edgeChar)
		}
		var x1 float32
		switch {
		case b.line == d.line && b.col <= rowEnd:
			x1 = xAt(b.col, edgeStart)
		case !owns:
			x1 = xAt(rowEnd, edgeStart)
		default:
			x1 = xAt(rowEnd, edgeChar)
			if rowEnd == len(l) {
				x1 += cw / 2
			}
		}
		if x1 > x0 {
			out = append(out, rect{x0, y, x1 - x0, h, style, class})
		}
	}
	return out
}

func (e *ed) lineRects() []rect {
	e.selRev.Get()
	e.marksRev.Get()
	var out []rect
	w := e.boxWidth()
	s, end := e.windowRows()
	n := e.st.disp.count()
	r := e.st.r()
	emitLine := func(line int, style *core.Style, class string) {
		if !e.st.disp.visibleLine(line) {
			return
		}
		for row := e.st.disp.lineRow(line); row < n; row++ {
			d := e.st.disp.row(row, r)
			if d.block != nil || d.line != line {
				break
			}
			if row >= s && row < end {
				out = append(out, rect{0, e.rowTop(row), w, e.rowHeight(row), style, class})
			}
		}
	}
	if !e.p.NoActiveLine {
		seen := map[int]bool{}
		for _, sel := range e.st.sels {
			if !sel.empty() || seen[sel.head.line] {
				continue
			}
			seen[sel.head.line] = true
			emitLine(sel.head.line, &e.styles().ActiveLine, e.p.Classes.ActiveLine)
		}
	}
	if e.hasLineBoxes {
		for i := range e.marks {
			m := &e.marks[i]
			if m.deco == nil || m.deco.Block || !hasLineBoxStyle(&m.deco.LineStyle) && m.deco.LineClass == "" {
				continue
			}
			toLine := lastLine(m)
			for line := m.from.line; line <= toLine; line++ {
				emitLine(line, &m.deco.LineStyle, m.deco.LineClass)
			}
		}
	}
	return out
}

func (e *ed) currentMatchStyle(st *Styles) *core.Style {
	if e.curMatchPtr != nil && e.curMatchSrc == st {
		return e.curMatchPtr
	}
	merged := merge(st.SearchMatch, st.CurrentSearchMatch)
	e.curMatchSrc = st
	e.curMatchPtr = &merged
	return e.curMatchPtr
}

func (e *ed) matchRects() []rect {
	e.matchRev.Get()
	e.selRev.Get()
	e.geoRev.Get()
	e.imeRev.Get()
	if len(e.matches) == 0 || e.st.disp.count() == 0 {
		e.matchRectLast = nil
		return nil
	}
	current := e.currentMatch()
	s, end := e.windowRows()
	r := e.st.r()
	from := e.st.disp.row(min(s, e.st.disp.count()-1), r).line
	to := e.st.disp.row(max(min(end, e.st.disp.count())-1, 0), r).line
	i := matchAfter(e.matches, pos{from, 0})
	if len(e.matches) > 0 && e.matches[0].from.line >= from {
		i = 0
		for i < len(e.matches) && e.matches[i].from.line < from {
			i++
		}
	}
	st := e.styles()
	matchStyle := &st.SearchMatch
	matchClass := e.p.Classes.SearchMatch
	curClass := ""
	if current >= 0 {
		curClass = joinClasses(matchClass, e.p.Classes.CurrentSearchMatch)
	}
	spare := e.matchRectSpareIdx
	out := e.matchRectBuf[spare][:0]
	for ; i < len(e.matches) && e.matches[i].from.line <= to; i++ {
		style, class := matchStyle, matchClass
		if i == current {
			style, class = e.currentMatchStyle(st), curClass
		}
		out = e.spanRects(e.matches[i].from, e.matches[i].to, style, class, out)
	}
	e.matchRectBuf[spare] = out
	if slices.Equal(out, e.matchRectLast) {
		return e.matchRectLast
	}
	e.matchRectLast = out
	e.matchRectSpareIdx = spare ^ 1
	return out
}

func (e *ed) selectionRects() []rect {
	e.selRev.Get()
	e.marksRev.Get()
	e.geoRev.Get()
	e.imeRev.Get()
	e.composing.Get()
	var out []rect
	for _, sel := range e.st.sels {
		if !sel.empty() {
			out = e.spanRects(sel.start(), sel.end(), &e.styles().Selection, e.p.Classes.Selection, out)
		}
	}
	if e.composing.GetUntracked() != "" {
		s, end := e.windowRows()
		out = e.compSelectionRects(s, end, out)
	}
	return out
}

func (e *ed) bracketRects() []rect {
	e.selRev.Get()
	e.marksRev.Get()
	e.geoRev.Get()
	e.imeRev.Get()
	if !e.focused.Get() || e.styles().MatchingBracket.IsZero() && e.p.Classes.MatchingBracket == "" {
		return nil
	}
	p := e.st.primary()
	if !p.empty() {
		return nil
	}
	a, b, ok := e.st.matchingBracket(p.head)
	if !ok {
		return nil
	}
	var out []rect
	for _, x := range []span{a, b} {
		out = e.spanRects(x.from, x.to, &e.styles().MatchingBracket, e.p.Classes.MatchingBracket, out)
	}
	return out
}

func (e *ed) linkRects() []rect {
	if !e.hasLink.Get() {
		return nil
	}
	e.marksRev.Get()
	e.geoRev.Get()
	e.imeRev.Get()
	l := e.link.Get()
	var out []rect
	for _, r := range e.spanRects(l.from, l.to, &e.styles().DefinitionLink, e.p.Classes.DefinitionLink, nil) {
		out = append(out, rect{r.x, r.y + r.h - 2, r.w, 1, r.style, r.class})
	}
	return out
}

func (e *ed) caretRects() []rect {
	e.selRev.Get()
	e.marksRev.Get()
	e.geoRev.Get()
	e.imeRev.Get()
	if !e.focused.Get() || e.st.disp.count() == 0 {
		return nil
	}
	s, end := e.windowRows()
	if e.composing.Get() != "" {
		if _, _, hasRange := e.innerSelectionUTF16(); hasRange {
			return nil
		}
		h := e.st.primary().head
		row := e.st.disp.rowOf(h)
		if row < s || row >= end {
			return nil
		}
		return []rect{{e.xOf(h), e.rowTop(row), 1, e.rowHeight(row), &e.styles().Caret, e.p.Classes.Caret}}
	}
	var out []rect
	for _, sel := range e.st.sels {
		row := e.st.disp.rowOf(sel.head)
		if row < s || row >= end {
			continue
		}
		out = append(out, rect{e.xOf(sel.head), e.rowTop(row), 1, e.rowHeight(row), &e.styles().Caret, e.p.Classes.Caret})
	}
	return out
}

// rowSpans is row's text in runs of one style: the highlighting's kind,
// the decorations' and the diagnostics' over it, tabs as spaces.
func (e *ed) rowSpans(row int) []core.Span { return e.rowSpansRuns(row, nil) }

// rowRun is a part of a row's line, bytes a to b, that its text shows as UTF-16 units from to to.
type rowRun struct{ a, b, from, to int }

// tabSpaces provides zero-allocation space slices for tab expansion up to 32 columns.
const tabSpaces = "                                "

func spaces(n int) string {
	if n <= len(tabSpaces) {
		return tabSpaces[:n]
	}
	return strings.Repeat(" ", n)
}

func expandTabs(seg string, col, tab int) (string, int) {
	var text strings.Builder
	text.Grow(len(seg) + tab)
	for i := 0; i < len(seg); {
		if b := seg[i]; b < utf8.RuneSelf {
			if b == '\t' {
				n := tab - col%tab
				text.WriteString(spaces(n))
				col += n
			} else {
				text.WriteByte(b)
				col++
			}
			i++
			continue
		}
		c, sz := utf8.DecodeRuneInString(seg[i:])
		text.WriteString(seg[i : i+sz])
		col += runeCols(c, col, tab)
		i += sz
	}
	return text.String(), col
}

func expandTabSeg(seg string, col, tab int) (string, int) {
	if strings.IndexByte(seg, '\t') >= 0 {
		return expandTabs(seg, col, tab)
	}
	for i := 0; i < len(seg); {
		if b := seg[i]; b < utf8.RuneSelf {
			col++
			i++
			continue
		}
		c, sz := utf8.DecodeRuneInString(seg[i:])
		col += runeCols(c, col, tab)
		i += sz
	}
	return seg, col
}

// rowSpansRuns is rowSpans, appending to runs, when not nil, which bytes of the line each span shows.
func (e *ed) rowSpansRuns(row int, runs *[]rowRun) []core.Span {
	e.textRev.Get()
	e.hlRev.Get()
	e.marksRev.Get()
	palette := syntax.Palette(e.cx)
	r := e.st.r()
	if row < 0 || row >= e.st.disp.count() {
		return nil
	}
	d := e.st.disp.row(row, r)
	if d.block != nil {
		return nil
	}
	l := r.line(d.line)
	if d.end > len(l) {
		d.end = len(l)
	}
	allShapes := e.shapesIn(d.line)
	shapes := allShapes
	toks := e.hl.line(d.line)
	if e.p.NoHighlighting {
		toks = nil
	}
	if len(toks) > 0 {
		// Slice sorted disjoint tokens to those overlapping [d.start, d.end).
		lo := sort.Search(len(toks), func(i int) bool { return toks[i].End > d.start })
		hi := lo + sort.Search(len(toks)-lo, func(i int) bool { return toks[lo+i].Start >= d.end })
		toks = toks[lo:hi]
	}
	inlays := e.inlaysIn(d.line)
	rc := e.rowCompOn(row, d, l)

	// Fast path: syntax-highlighted (or plain) row with no LineSpans, marks,
	// shapes, inlays, composition, or run tracking. Emits spans directly from
	// sorted disjoint tokens with exact capacity and no cuts sorting.
	if runs == nil && rc.text == "" && e.p.LineSpans == nil && len(e.marks) == 0 && len(shapes) == 0 && len(inlays) == 0 {
		folded := len(e.st.folded) > 0 && d.end == len(l) &&
			slices.ContainsFunc(e.st.folded, func(f foldRange) bool { return f.start == d.line && f.end > f.start })
		spanCount := 0
		cur := d.start
		for _, t := range toks {
			ts, te := max(t.Start, cur), min(t.End, d.end)
			if te <= ts {
				continue
			}
			if ts > cur {
				spanCount++
			}
			spanCount++
			cur = te
		}
		if cur < d.end {
			spanCount++
		}
		if folded {
			spanCount++
		}
		if spanCount == 0 {
			return []core.Span{{Content: ""}}
		}
		out := make([]core.Span, 0, spanCount)
		hasTabs := strings.IndexByte(l[d.start:d.end], '\t') >= 0
		col := 0
		if hasTabs && d.start > 0 {
			col = colAt(l, d.start, e.st.tab)
		}
		cur = d.start
		if !hasTabs {
			for _, t := range toks {
				ts, te := max(t.Start, cur), min(t.End, d.end)
				if te <= ts {
					continue
				}
				if ts > cur {
					out = append(out, core.Span{Content: l[cur:ts]})
				}
				idx := len(out)
				out = append(out, core.Span{Content: l[ts:te]})
				out[idx].Style = palette[t.Kind]
				cur = te
			}
			if cur < d.end {
				out = append(out, core.Span{Content: l[cur:d.end]})
			}
		} else {
			for _, t := range toks {
				ts, te := max(t.Start, cur), min(t.End, d.end)
				if te <= ts {
					continue
				}
				if ts > cur {
					var txt string
					txt, col = expandTabSeg(l[cur:ts], col, e.st.tab)
					out = append(out, core.Span{Content: txt})
				}
				var txt string
				txt, col = expandTabSeg(l[ts:te], col, e.st.tab)
				idx := len(out)
				out = append(out, core.Span{Content: txt})
				out[idx].Style = palette[t.Kind]
				cur = te
			}
			if cur < d.end {
				var txt string
				txt, col = expandTabSeg(l[cur:d.end], col, e.st.tab)
				out = append(out, core.Span{Content: txt})
			}
		}
		if folded {
			out = append(out, core.Span{Content: " ⋯ ", Class: e.p.Classes.FoldPlaceholder, Style: e.styles().FoldPlaceholder})
		}
		return out
	}

	// The cuts: token bounds, line spans, marks' bounds and shapes' bounds
	// within the row.
	var cutsBuf [32]int
	cuts := append(cutsBuf[:0], d.start, d.end)
	for _, t := range toks {
		cuts = append(cuts, max(t.Start, d.start), min(t.End, d.end))
	}
	type clampedSpan struct {
		start, end, order int
		sp                *StyledSpan
	}
	var lineSpansBuf [16]clampedSpan
	lineSpans := lineSpansBuf[:0]
	if e.p.LineSpans != nil {
		raw := e.p.LineSpans(d.line, l)
		for i := range raw {
			sp := &raw[i]
			a, b := max(sp.Start, 0), min(sp.End, len(l))
			if a >= b || b <= d.start || a >= d.end || sp.Style.IsZero() && sp.Class == "" {
				continue
			}
			a, b = max(a, d.start), min(b, d.end)
			lineSpans = append(lineSpans, clampedSpan{start: a, end: b, order: len(lineSpans), sp: sp})
			cuts = append(cuts, a, b)
		}
		if len(lineSpans) > 1 {
			slices.SortFunc(lineSpans, func(a, b clampedSpan) int {
				return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(a.order, b.order))
			})
		}
	}
	type clampedMark struct {
		start, end, order int
		m                 mark
	}
	var marksBuf [8]clampedMark
	marks := marksBuf[:0]
	e.visitLineMarks(d.line, func(m *mark) {
		if m.diag == nil && (m.deco.Inlay != "" || m.deco.Style.IsZero() && m.deco.Class == "" && m.deco.Token == "") {
			return
		}
		ms := d.start
		if m.from.line == d.line {
			ms = max(ms, m.from.col)
		}
		me := d.end
		if m.to.line == d.line {
			me = min(me, m.to.col)
		}
		if ms >= me {
			return
		}
		marks = append(marks, clampedMark{start: ms, end: me, order: len(marks), m: *m})
		cuts = append(cuts, ms, me)
	})
	if len(marks) > 1 {
		slices.SortFunc(marks, func(a, b clampedMark) int {
			return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(a.order, b.order))
		})
	}
	if len(shapes) > 0 {
		lo := sort.Search(len(shapes), func(i int) bool { return shapes[i].to > d.start })
		hi := lo + sort.Search(len(shapes)-lo, func(i int) bool { return shapes[lo+i].from >= d.end })
		shapes = shapes[lo:hi]
		for _, s := range shapes {
			cuts = append(cuts, max(s.from, d.start), min(s.to, d.end))
		}
	}
	for _, in := range inlays {
		if in.at >= d.start && in.at <= d.end {
			cuts = append(cuts, in.at)
		}
	}
	if rc.text != "" {
		cuts = append(cuts, rc.at)
	}
	slices.Sort(cuts)
	cuts = slices.Compact(cuts)
	out := make([]core.Span, 0, max(len(cuts)-1, 1))
	units := 0
	emit := func(sp core.Span, a, b int) {
		out = append(out, sp)
		if runs != nil {
			n := utf16Len(sp.Content)
			if a < b {
				*runs = append(*runs, rowRun{a, b, units, units + n})
			}
			units += n
		}
	}
	rowHasTabs := strings.IndexByte(l[d.start:d.end], '\t') >= 0
	trackCol := rowHasTabs || len(shapes) > 0 || (rc.text != "" && strings.IndexByte(rc.text, '\t') >= 0)
	col := 0
	if d.start > 0 && trackCol {
		col = colOf(l, allShapes, inlays, e.st.tab, d.start, edgeStart)
	}
	// Each inlay's columns, as spaces its view draws over, ordered around any
	// inline IME composition at the same byte offset.
	ii := 0
	compDone := rc.text == ""
	emitComp := func() {
		compDone = true
		baseStyle, baseClass := e.compContextStyle(d.line, rc.at, l, toks)
		for _, cp := range compositionPieces(rc.text, e.imeClauses) {
			st := baseStyle
			if cp.hasClause {
				st = merge(st, clauseStyle(cp.clause))
			}
			txt := cp.text
			if strings.IndexByte(txt, '\t') >= 0 {
				var nextCol int
				txt, nextCol = expandTabs(txt, col, e.st.tab)
				col = nextCol
			} else if trackCol {
				for i := 0; i < len(txt); {
					if ch := txt[i]; ch < utf8.RuneSelf {
						col++
						i++
						continue
					}
					c, sz := utf8.DecodeRuneInString(txt[i:])
					col += runeCols(c, col, e.st.tab)
					i += sz
				}
			}
			emit(core.Span{Content: txt, Class: baseClass, Style: st}, 0, 0)
		}
	}
	inlaysAndCompAt := func(at int, allowInlays bool) {
		if allowInlays {
			for ii < len(inlays) && inlays[ii].at < at {
				ii++
			}
			wBefore := 0
			for ; ii < len(inlays) && inlays[ii].at == at && inlays[ii].before; ii++ {
				wBefore += inlays[ii].cols
			}
			if wBefore > 0 {
				emit(core.Span{Content: spaces(wBefore)}, 0, 0)
				col += wBefore
			}
		}
		if !compDone && rc.at == at {
			emitComp()
		}
		if allowInlays {
			wAfter := 0
			for ; ii < len(inlays) && inlays[ii].at == at; ii++ {
				wAfter += inlays[ii].cols
			}
			if wAfter > 0 {
				emit(core.Span{Content: spaces(wAfter)}, 0, 0)
				col += wAfter
			}
		}
	}
	ti, si, lsi, mi := 0, 0, 0, 0
	var activeLS []clampedSpan
	var activeMarks []clampedMark
	for i := 0; i+1 < len(cuts); i++ {
		a, b := cuts[i], cuts[i+1]
		if a < d.start || b > d.end || a >= b {
			continue
		}
		inlaysAndCompAt(a, true)
		for si < len(shapes) && shapes[si].to <= a {
			si++
		}
		if si < len(shapes) && shapes[si].from <= a {
			s := shapes[si]
			b = min(b, s.to)
			if s.hidden {
				// Its columns collapse, so nothing follows them.
				continue
			}
			// A replaced range keeps its columns for its view.
			w := 0
			for _, c := range l[a:b] {
				n := runeCols(c, col, e.st.tab)
				col += n
				w += n
			}
			if w > 0 {
				emit(core.Span{Content: strings.Repeat(" ", w)}, a, b)
			}
			continue
		}
		var style core.Style
		var class string
		for ti < len(toks) && toks[ti].End <= a {
			ti++
		}
		if ti < len(toks) && toks[ti].Start <= a && b <= toks[ti].End {
			style = palette[toks[ti].Kind]
		}
		if len(lineSpans) > 0 {
			k := 0
			for _, ls := range activeLS {
				if ls.end > a {
					activeLS[k] = ls
					k++
				}
			}
			activeLS = activeLS[:k]
			for lsi < len(lineSpans) && lineSpans[lsi].start <= a {
				ls := lineSpans[lsi]
				lsi++
				if ls.end <= a {
					continue
				}
				pos := len(activeLS)
				for pos > 0 && activeLS[pos-1].order > ls.order {
					pos--
				}
				activeLS = append(activeLS, clampedSpan{})
				copy(activeLS[pos+1:], activeLS[pos:])
				activeLS[pos] = ls
			}
			for _, ls := range activeLS {
				style = merge(style, ls.sp.Style)
				class = joinClasses(class, ls.sp.Class)
			}
		}
		if len(marks) > 0 {
			k := 0
			for _, cm := range activeMarks {
				if cm.end > a {
					activeMarks[k] = cm
					k++
				}
			}
			activeMarks = activeMarks[:k]
			for mi < len(marks) && marks[mi].start <= a {
				cm := marks[mi]
				mi++
				if cm.end <= a {
					continue
				}
				pos := len(activeMarks)
				for pos > 0 && activeMarks[pos-1].order > cm.order {
					pos--
				}
				activeMarks = append(activeMarks, clampedMark{})
				copy(activeMarks[pos+1:], activeMarks[pos:])
				activeMarks[pos] = cm
			}
			for _, cm := range activeMarks {
				m := cm.m
				switch {
				case m.deco != nil:
					if k := syntax.KindNamed(string(m.deco.Token)); k != syntax.Plain {
						style = palette[k]
					}
					style = merge(style, m.deco.Style)
					class = joinClasses(class, m.deco.Class)
				case m.diag != nil:
					style = merge(style, e.diagStyle(m.diag))
					class = joinClasses(class, e.diagClass(m.diag))
				}
			}
		}
		seg := l[a:b]
		if !rowHasTabs || strings.IndexByte(seg, '\t') < 0 {
			if trackCol {
				for i := 0; i < len(seg); {
					if ch := seg[i]; ch < utf8.RuneSelf {
						col++
						i++
						continue
					}
					c, sz := utf8.DecodeRuneInString(seg[i:])
					col += runeCols(c, col, e.st.tab)
					i += sz
				}
			}
			emit(core.Span{Content: seg, Class: class, Style: style}, a, b)
			continue
		}
		// Tabs to the next stop, as spaces, each a run of its own.
		var text strings.Builder
		text.Grow(len(seg) + e.st.tab)
		plain, shown, textUnits := a, units, 0
		for i, c := range seg {
			if c != '\t' {
				text.WriteRune(c)
				col += runeCols(c, col, e.st.tab)
				if runs != nil {
					textUnits += utf16RuneLen(c)
				}
				continue
			}
			n := e.st.tab - col%e.st.tab
			if runs != nil {
				at := units + textUnits
				if plain < a+i {
					*runs = append(*runs, rowRun{plain, a + i, shown, at})
				}
				*runs = append(*runs, rowRun{a + i, a + i + 1, at, at + n})
				plain, shown = a+i+1, at+n
			}
			text.WriteString(spaces(n))
			col += n
			if runs != nil {
				textUnits += n
			}
		}
		if runs != nil && plain < b {
			*runs = append(*runs, rowRun{plain, b, shown, units + textUnits})
		}
		emit(core.Span{Content: text.String(), Class: class, Style: style}, 0, 0)
	}
	if (len(inlays) > 0 && e.ownsEnd(row)) || !compDone {
		inlaysAndCompAt(d.end, len(inlays) > 0 && e.ownsEnd(row))
	}
	if folded := slices.ContainsFunc(e.st.folded, func(f foldRange) bool { return f.start == d.line && f.end > f.start }) &&
		d.end == len(l); folded {
		emit(core.Span{Content: " ⋯ ", Class: e.p.Classes.FoldPlaceholder, Style: e.styles().FoldPlaceholder}, 0, 0)
	}
	if len(out) == 0 {
		out = append(out, core.Span{Content: ""})
	}
	return out
}

func (e *ed) diagStyle(d *Diagnostic) core.Style {
	s := e.styles
	var st core.Style
	switch d.Severity {
	case SeverityError:
		st = s().DiagnosticError
	case SeverityWarning:
		st = s().DiagnosticWarning
	case SeverityInfo:
		st = s().DiagnosticInfo
	default:
		st = s().DiagnosticHint
	}
	if d.Has(TagUnnecessary) {
		st = merge(st, s().UnnecessaryText)
	}
	if d.Has(TagDeprecated) {
		// Its line joins the severity's, as one decoration.
		lines := st.TextDecoration
		st = merge(st, s().DeprecatedText)
		if lines&^core.TextDecorationNone != 0 && st.TextDecoration&^core.TextDecorationNone != 0 {
			st.TextDecoration |= lines &^ core.TextDecorationNone
		}
	}
	return st
}

func (e *ed) diagClass(d *Diagnostic) string {
	c := &e.p.Classes
	class := [...]string{SeverityError: c.DiagnosticError, SeverityWarning: c.DiagnosticWarning, SeverityInfo: c.DiagnosticInfo,
		SeverityHint: c.DiagnosticHint}[min(d.Severity, SeverityHint)]
	if d.Has(TagUnnecessary) {
		class = joinClasses(class, c.UnnecessaryText)
	}
	if d.Has(TagDeprecated) {
		class = joinClasses(class, c.DeprecatedText)
	}
	return class
}

// caretPage is the primary caret's box in the root view.
func (e *ed) caretPage() core.Bounds {
	b, _ := e.box.Bounds()
	h := e.st.primary().head
	row := e.st.disp.rowOf(h)
	return core.Bounds{Origin: core.Point{X: b.Origin.X + core.Points(e.xOf(h)), Y: b.Origin.Y + core.Points(e.rowTop(row))},
		Size: core.Size{Width: 1, Height: core.Points(e.rowHeight(row))}}
}

// sinkView is the input that takes typing, at the primary caret in the
// editor's box, invisible.
func (e *ed) sinkView() core.Node {
	// Not RGBA(0, 0), which is the unset color: the text would show.
	clear := core.RGBA(0xffffff, 0)
	var document func() core.AccessibilityDocument
	if core.Untracked(e.cx, e.cx.Env().ReadsAccessibilityDocuments) {
		document = e.accessibleDocument
	}
	return core.Input{
		Ref:                   e.sinkRef,
		AccessibilityDocument: document,
		Label:                 e.p.Label,
		Readonly:              e.p.ReadOnly,
		ReadonlyFunc:          e.p.ReadOnlyFunc,
		AutoFocus:             e.p.AutoFocus,
		Value:                 e.sink.Get,
		HideCaret:             true,
		NoAutoCorrect:         true,
		AutoCapitalize:        core.AutoCapitalizeNone,
		PasteBehavior:         core.PasteReport,
		OnPaste: func(p core.PasteEvent) {
			if p.Text != "" {
				e.edit(func() []change {
					return e.st.paste(p.Text, strings.HasSuffix(p.Text, "\n") && e.st.primary().empty() && false)
				})
			}
		},
		OnEditAction: e.editAction,
		OnChange:     e.sinkChanged,
		// A software keyboard's Return and Backspace reach no key binding:
		// Return submits, keeping the keyboard, and Backspace in an empty
		// sink changes nothing.
		SubmitBehavior: core.SubmitBehaviorSubmit,
		OnSubmit: func(string) {
			e.clearSink()
			e.run(Newline)
		},
		OnKeyPress: func(key string) {
			if key == "Backspace" && e.sink.GetUntracked() == "" {
				e.run(DeleteBackward)
			}
		},
		OnCompositionChange: func(c core.Composition) {
			e.resettingComposition = false
			if c.Composing {
				e.setComposition(c)
				return
			}
			if !e.inComposition && e.composing.GetUntracked() == "" {
				return
			}
			compID := e.imeID
			e.inComposition = false
			e.imeID = 0
			e.setComposition(core.Composition{})
			e.st.buf.activeCompID = compID
			e.flushSink()
			e.st.buf.activeCompID = 0
			if compID != 0 {
				e.st.buf.open = false
			}
		},
		OnFocus: func() {
			e.focused.Set(true)
			if e.p.OnFocus != nil {
				e.p.OnFocus()
			}
		},
		OnBlur: func() {
			e.focused.Set(false)
			e.clearTouchInteraction()
			e.endCompletion()
			e.endSnippet()
			if e.p.OnBlur != nil {
				e.p.OnBlur()
			}
		},
		CompositionBox: func() core.Bounds {
			_, _, _, box := e.sinkAnchor()
			return box
		},
		StyleFunc: func() core.Style {
			x, y, rh, _ := e.sinkAnchor()
			h := e.st.r().clamp(e.st.primary().head)
			caret := e.styles().Caret.Background
			if caret.IsDeferred() || caret&0xff == 0 {
				caret = 0
			}
			return core.Style{Position: core.Absolute, Left: core.Pt(core.Points(x)), Top: core.Pt(core.Points(y)),
				Width: core.Pt(1), Height: core.Pt(core.Points(rh)),
				PhysicalEdges: core.PhysicalEdges{Inset: core.SideLeft | core.SideRight},
				Overflow:      core.Hidden,
				Color:         clear, Background: clear, SelectionColor: clear, CaretColor: caret,
				FontSize: e.lineFontSize(h.line), Padding: core.Edges{}, BorderWidth: 0,
				PointerEvents: core.PointerEventsNone}
		},
	}
}

// escape is what Escape does now, one step a press, or nil while the editor
// has no use for it: it closes the completions, drops an inline completion,
// ends a snippet's walk, then leaves one caret. An input method composing
// keeps the key.
func (e *ed) escape() func() {
	if e.composing.Get() != "" {
		return nil
	}
	if e.listed.Get() {
		return e.endCompletion
	}
	if !e.focused.Get() {
		return nil
	}
	if !e.isReadOnly() {
		if e.inline.Get() != "" {
			return e.hideInline
		}
		if e.snipOn.Get() {
			return e.endSnippet
		}
	}
	e.selRev.Get()
	if len(e.st.sels) > 1 || !e.st.primary().empty() {
		return func() { e.run(SingleSelection) }
	}
	return nil
}

// completionShown reports whether the list of completions shows.
func (e *ed) completionShown() bool {
	e.compRev.Get()
	e.selRev.Get()
	if e.isReadOnly() || e.comp.id == 0 || !e.comp.shown {
		return false
	}
	items, _ := e.filtered()
	return len(items) > 0
}

// completionList is the list of completions, below the query's start or
// above it without room, with the selected item's documentation beside.
func (e *ed) completionList() core.Node {
	s, c := e.styles, &e.p.Classes
	return core.Show{When: e.listed.Get, Then: func(cx *core.Scope) core.Node {
		// The list's keys win over the editor's while it shows.
		bind := func(key string, fn func()) {
			cx.OnKeyWith(key, core.KeyOptions{When: core.KeyAlways, Repeat: true}, fn)
		}
		count := func() int { items, _ := e.filtered(); return len(items) }
		step := func(d int) func() {
			return func() {
				n := count()
				e.compSel = ((e.compSel+d)%n + n) % n
				e.compRev.Update(inc)
			}
		}
		acceptSelected := func() {
			items, _ := e.filtered()
			if e.compSel < len(items) {
				e.accept(items[e.compSel])
			}
		}
		bind("up", step(-1))
		bind("down", step(1))
		bind("ctrl+p", step(-1))
		bind("ctrl+n", step(1))
		bind("enter", acceptSelected)
		bind("tab", acceptSelected)
		list := core.NewMemoFunc(cx, func() []int {
			e.compRev.Get()
			e.selRev.Get()
			items, _ := e.filtered()
			out := make([]int, min(len(items), 50))
			for i := range out {
				out[i] = i
			}
			return out
		}, slices.Equal)
		row := func(cx *core.Scope, i func() int, _ func() int) core.Node {
			item := func() (CompletionItem, []int) {
				e.compRev.Get()
				e.selRev.Get()
				items, hits := e.filtered()
				if i() >= len(items) {
					return CompletionItem{}, nil
				}
				return items[i()], hits[i()]
			}
			return core.View{
				Role:  core.RoleMenuItem,
				Class: c.CompletionItem,
				ClassFunc: func() string {
					e.compRev.Get()
					if i() == e.compSel {
						return c.SelectedCompletionItem
					}
					return ""
				},
				StyleFunc: func() core.Style {
					e.compRev.Get()
					st := merge(core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Height: core.Pt(core.Points(e.lh))}, s().CompletionItem)
					if i() == e.compSel {
						st = merge(st, s().SelectedCompletionItem)
					}
					return st
				},
				Selected:     func() bool { e.compRev.Get(); return i() == e.compSel },
				OnMouseEnter: func(core.MouseEvent) { e.compSel = i(); e.compRev.Update(inc) },
				OnPressDown:  func(core.PressEvent) { it, _ := item(); e.accept(it) },
				NoFocus:      true,
				Children: []core.Node{
					core.Text{ContentFunc: func() string { it, _ := item(); return string(it.Kind) }, MaxLines: 1, Class: c.CompletionKind,
						StyleFunc: func() core.Style { return s().CompletionKind }},
					core.Text{MaxLines: 1, Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1)}, SpansFunc: func() []core.Span {
						it, hits := item()
						return matchSpans(it.Label, hits, s().CompletionMatch, c.CompletionMatch)
					}},
					core.Text{ContentFunc: func() string { it, _ := item(); return it.Detail }, MaxLines: 1, Class: c.CompletionDetail,
						Style: core.Style{TextAlign: core.TextAlignEnd}, StyleFunc: func() core.Style { return s().CompletionDetail }},
				},
			}
		}
		doc := func() string {
			e.compRev.Get()
			items, _ := e.filtered()
			if e.compSel < len(items) {
				return items[e.compSel].Documentation
			}
			return ""
		}
		return core.Overlay{
			AnchorBounds: func() core.Bounds {
				e.selRev.Get()
				e.marksRev.Get()
				e.geoRev.Get()
				b := e.caretPage()
				h := e.st.primary().head
				if e.comp.id != 0 && h.line == e.comp.start.line && h.col > e.comp.start.col &&
					e.st.disp.rowOf(e.comp.start) == e.st.disp.rowOf(h) {
					box, _ := e.box.Bounds()
					b.Origin.X = box.Origin.X + core.Points(e.xOf(e.comp.start))
				}
				return b
			},
			Placement: core.PlaceBottom, Align: core.AlignStart, Offset: 2, Margin: 4,
			Children: []core.Node{core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignStart, Gap: 4}, Children: []core.Node{
				core.Scroll{Class: c.CompletionMenu, StyleFunc: func() core.Style {
					e.compRev.Get()
					return merge(core.Style{MaxHeight: core.Pt(core.Points(10 * e.lh)), MinWidth: core.Pt(160), MaxWidth: core.Pt(480)}, s().CompletionMenu)
				},
					Children: []core.Node{core.Each(list.Get, func(i int) int { return i }, row)}},
				core.Show{When: func() bool { return doc() != "" }, Then: func(cx *core.Scope) core.Node {
					return core.View{Class: c.CompletionDocumentation, Style: core.Style{MaxWidth: core.Pt(320)},
						StyleFunc: func() core.Style { return s().CompletionDocumentation },
						Children:  []core.Node{core.Text{ContentFunc: doc}}}
				}},
			}}},
		}
	}}
}

// matchSpans styles the runes at the matched byte offsets in label.
func matchSpans(label string, hits []int, style core.Style, class string) []core.Span {
	if len(hits) == 0 {
		return []core.Span{{Content: label}}
	}
	var out []core.Span
	last := 0
	for _, h := range hits {
		if h > last {
			out = append(out, core.Span{Content: label[last:h]})
		}
		_, n := utf8.DecodeRuneInString(label[h:])
		out = append(out, core.Span{Content: label[h : h+n], Class: class, Style: style})
		last = h + n
	}
	if last < len(label) {
		out = append(out, core.Span{Content: label[last:]})
	}
	return out
}

// tap is a tap on a touch screen: the caret where it lands, the word
// under it on a second tap.
func (e *ed) tap(pt core.Point) {
	if e.touch.dragged {
		e.touch.dragged = false
		return
	}
	if e.inComposition {
		e.endCompositionForApp()
	}
	now := e.cx.Now()
	double := now.Sub(e.lastTap) < doubleTap
	e.lastTap = now
	e.sinkRef.Focus()
	if double {
		e.longPress(pt)
		return
	}
	if e.touchSel != nil && !e.st.primary().empty() && e.touchSel.at(e.posAt(pt)) {
		e.openEditMenu()
		e.contextMenuAt()
		return
	}
	e.st.setSels([]selection{caret(e.posAt(pt))})
	e.moved()
}

// longPress selects the word under the finger, the touch selection with
// handles, and asks for the edit menu over it.
func (e *ed) longPress(pt core.Point) {
	e.selectWordForTouch(pt)
	e.openEditMenu()
	e.contextMenuAt()
}

// longPressAt handles a live long-press gesture on touch screens: selects the
// word under the finger, presents the text loupe over the active endpoint,
// arms a word-by-word sweep while the finger remains down, and defers the edit
// menu until lift or sweep completion.
func (e *ed) longPressAt(pt, page core.Point) {
	e.closeEditMenu()
	e.selectWordForTouch(pt)
	sel := e.st.primary()
	e.touch.pressPage = page
	e.touch.hasSweep = true
	e.touch.sweepFrom = sel.start()
	e.touch.sweepTo = sel.end()
	e.touch.sweeping = false
	e.touch.menuOnLift = true
	e.showLoupe(page, sel.head)
}

func (e *ed) selectWordForTouch(pt core.Point) {
	p := e.posAt(pt)
	a, b := e.st.lang.wordAt(e.st.line(p.line), p.col)
	sel := selection{anchor: pos{p.line, a}, head: pos{p.line, b}, goal: -1}
	e.st.setSels([]selection{sel})
	e.moved()
	if !sel.empty() {
		e.touchSel = &sel
	}
	e.selRev.Update(inc)
	e.sinkRef.Focus()
}

func (e *ed) contextMenuAt() {
	if e.p.OnContextMenu == nil || e.touchSel == nil {
		return
	}
	b, ok := e.touchSelectionBounds()
	if !ok {
		return
	}
	e.p.OnContextMenu(ContextMenuEvent{Position: e.position(e.touchSel.head), At: core.Point{X: b.Origin.X + b.Size.Width/2, Y: b.Origin.Y},
		Selection: b})
}

func union(a, b core.Bounds) core.Bounds {
	x0, y0 := min(a.Origin.X, b.Origin.X), min(a.Origin.Y, b.Origin.Y)
	x1 := max(a.Origin.X+a.Size.Width, b.Origin.X+b.Size.Width)
	y1 := max(a.Origin.Y+a.Size.Height, b.Origin.Y+b.Size.Height)
	return core.Bounds{Origin: core.Point{X: x0, Y: y0}, Size: core.Size{Width: x1 - x0, Height: y1 - y0}}
}

// handles are a touch selection's handles: a knob and stem at each end that a
// finger drags with the opposite endpoint pinned at grant.
func (e *ed) handles() core.Node {
	shown := func() bool {
		e.selRev.Get()
		return e.touchSel != nil && e.focused.Get() && len(e.st.sels) == 1 && !e.st.primary().empty()
	}
	return core.Show{When: shown, Then: func(cx *core.Scope) core.Node {
		cx.Cleanup(e.hideLoupe)
		handle := func(start bool) core.Node {
			end := func() pos {
				p := e.st.primary()
				if start {
					return p.start()
				}
				return p.end()
			}
			knob := core.View{
				Class:         e.p.Classes.SelectionHandle,
				PointerEvents: core.PointerEventsNone,
				Style:         core.Style{Width: core.Pt(touchKnobSize), Height: core.Pt(touchKnobSize), CornerRadius: touchKnobSize / 2},
				StyleFunc:     func() core.Style { return e.styles().SelectionHandle },
			}
			slot := core.View{
				PointerEvents: core.PointerEventsNone,
				Style:         core.Style{Height: core.Pt(touchKnobRoom), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
				Children:      []core.Node{knob},
			}
			stem := core.View{
				Class:         e.p.Classes.SelectionHandle,
				PointerEvents: core.PointerEventsNone,
				Style:         core.Style{Width: core.Pt(touchStemWidth), Height: core.Pct(100), CornerRadius: touchStemWidth / 2},
				StyleFunc:     func() core.Style { return e.styles().SelectionHandle },
			}
			line := core.View{
				PointerEvents: core.PointerEventsNone,
				StyleFunc: func() core.Style {
					e.selRev.Get()
					e.marksRev.Get()
					e.geoRev.Get()
					row := e.st.disp.rowOf(end())
					return core.Style{Height: core.Pt(core.Points(e.rowHeight(row))), AlignItems: core.AlignCenter}
				},
				Children: []core.Node{stem},
			}
			kids := []core.Node{line, slot}
			slop := core.Edges{Right: touchHandleSlop, Bottom: touchHandleSlop}
			if start {
				kids = []core.Node{slot, line}
				slop = core.Edges{Top: touchHandleSlop, Left: touchHandleSlop}
			}
			return core.View{
				TestID:  map[bool]string{true: "selection-handle-start", false: "selection-handle-end"}[start],
				HitSlop: slop,
				StyleFunc: func() core.Style {
					e.selRev.Get()
					e.marksRev.Get()
					e.geoRev.Get()
					p := end()
					row := e.st.disp.rowOf(p)
					rh := e.rowHeight(row)
					y := e.rowTop(row)
					if start {
						y -= touchKnobRoom
					}
					return core.Style{
						Position: core.Absolute,
						Left:     core.Pt(core.Points(e.xOf(p) - touchHandleWidth/2)),
						Top:      core.Pt(core.Points(y)),
						Width:    core.Pt(touchHandleWidth),
						Height:   core.Pt(core.Points(rh + touchKnobRoom)),
					}
				},
				Responder: &core.Responder{
					Claims: []core.TouchClaim{{}},
					Keep:   true,
					OnGrant: func(ev core.ResponderEvent) {
						e.beginHandleDrag(e.handleUnder(start, ev.PagePosition), ev.PagePosition)
					},
					OnMove:      func(ev core.ResponderEvent) { e.handleDragTo(ev.PagePosition) },
					OnRelease:   func(core.ResponderEvent) { e.endHandleDrag() },
					OnTerminate: func(core.ResponderEvent) { e.endHandleDrag() },
				},
				Children: kids,
			}
		}
		return core.Group{handle(true), handle(false)}
	}}
}

// Focus gives the editor the keyboard; Blur takes it.
func (r *Ref) Focus() {
	if r.e != nil {
		r.e.sinkRef.Focus()
	}
}

// Blur takes the keyboard from the editor.
func (r *Ref) Blur() {
	if r.e != nil {
		r.e.sinkRef.Blur()
	}
}

// Value returns the text.
func (r *Ref) Value() string {
	if r.e == nil {
		return ""
	}
	return r.e.st.r().text()
}

// SetValue replaces the text, as an edit undo takes back.
func (r *Ref) SetValue(text string) {
	if r.e != nil {
		r.e.replaceText(text, true, true)
	}
}

// SetValueOutsideHistory replaces the text as SetValue does, but adds no
// step to the undo history: what another app or a sync server changed,
// which the user's undo must not take back. The history and the
// selections move through the change, so undo still goes back to the
// user's own edits. The editor's Value does the same.
func (r *Ref) SetValueOutsideHistory(text string) {
	if r.e != nil {
		r.e.replaceText(text, false, true)
	}
}

// Insert types text at each selection as it is.
func (r *Ref) Insert(text string) {
	if r.e != nil {
		r.e.edit(func() []change { return r.e.st.insert(text, false) })
	}
}

// Selections returns every selection, the primary one last.
func (r *Ref) Selections() []Selection {
	if r.e == nil {
		return nil
	}
	return r.e.selections()
}

// SetSelections sets the selections, the last one primary, and scrolls it
// into view.
func (r *Ref) SetSelections(sels []Selection) {
	if r.e == nil {
		return
	}
	if r.e.inComposition {
		r.e.endCompositionForApp()
	}
	out := make([]selection, len(sels))
	for i, s := range sels {
		out[i] = selection{anchor: r.e.pos(s.Anchor), head: r.e.pos(s.Head), goal: -1}
	}
	r.e.st.buf.open = false
	r.e.st.setSels(out)
	r.e.moved()
}

// Run runs a command, as its keys do.
func (r *Ref) Run(c Command) {
	if r.e != nil {
		r.e.run(c)
	}
}

// Replace replaces the current match of Search and selects the next.
func (r *Ref) Replace(with string) {
	if r.e != nil {
		r.e.replace(with)
	}
}

// ReplaceAll replaces every match as one edit and returns how many.
func (r *Ref) ReplaceAll(with string) int {
	if r.e == nil {
		return 0
	}
	return r.e.replaceAll(with)
}

// Fold folds the fold on line (from 0), or the innermost one around it;
// Unfold unfolds it.
func (r *Ref) Fold(line int) {
	if r.e != nil {
		r.e.fold(line, true)
	}
}

// Unfold unfolds the fold on or around line.
func (r *Ref) Unfold(line int) {
	if r.e != nil {
		r.e.fold(line, false)
	}
}

// Folds returns the folded ranges, nested ones included.
func (r *Ref) Folds() []FoldRange {
	if r.e == nil {
		return nil
	}
	return r.e.folds()
}

// SetFolds folds exactly folds.
func (r *Ref) SetFolds(folds []FoldRange) {
	if r.e == nil {
		return
	}
	r.e.st.folded = nil
	for _, f := range folds {
		if f.EndLine > f.StartLine {
			r.e.st.folded = append(r.e.st.folded, foldRange{f.StartLine, f.EndLine})
		}
	}
	r.e.foldsChanged()
}

// CanUndo and CanRedo report whether there is an edit to take back or do
// again.
func (r *Ref) CanUndo() bool { return r.e != nil && len(r.e.st.buf.undo) > 0 }

// CanRedo reports whether there is an undone edit to do again.
func (r *Ref) CanRedo() bool { return r.e != nil && len(r.e.st.buf.redo) > 0 }

// SelectedText returns the primary selection's text.
func (r *Ref) SelectedText() string {
	if r.e == nil {
		return ""
	}
	p := r.e.st.primary()
	return r.e.st.r().slice(p.start(), p.end())
}

// RevealPosition scrolls p into view, unfolding what hides it; to the
// middle with center.
func (r *Ref) RevealPosition(p Position, center bool) {
	if r.e != nil {
		at := r.e.pos(p)
		for _, f := range slices.Clone(r.e.st.folded) {
			if at.line > f.start && at.line <= f.end {
				r.e.fold(f.start, false)
			}
		}
		r.e.reveal(at, center)
	}
}

// GoToLine puts the caret at line's start and scrolls it to the middle.
func (r *Ref) GoToLine(line int) {
	if r.e == nil {
		return
	}
	if r.e.inComposition {
		r.e.endCompositionForApp()
	}
	p := r.e.pos(Position{Line: line})
	r.e.st.setSels([]selection{caret(p)})
	r.e.selRev.Update(inc)
	r.e.reveal(p, true)
	r.e.reportSelection()
}

// CaretBounds returns the primary caret's box; ok is false before the
// editor is laid out.
func (r *Ref) CaretBounds() (b Bounds, ok bool) {
	if r.e == nil {
		return Bounds{}, false
	}
	h := r.e.st.primary().head
	row := r.e.st.disp.rowOf(h)
	return r.e.boxOf(rect{x: r.e.xOf(h), y: r.e.rowTop(row), w: 1, h: r.e.rowHeight(row)})
}

// ShowCompletions asks for completions at the caret.
func (r *Ref) ShowCompletions() {
	if r.e != nil {
		r.e.requestCompletion(CompletionInvoked, "")
	}
}

// PresentCompletions answers completion request id with items, filtered by
// what is typed since; with incomplete, typing on asks again.
func (r *Ref) PresentCompletions(id int, items []CompletionItem, incomplete bool) {
	if r.e == nil || r.e.comp.id != id {
		return
	}
	if r.e.readOnly() {
		r.e.endCompletion()
		return
	}
	r.e.comp.items, r.e.comp.shown, r.e.comp.partial = items, len(items) > 0, incomplete
	if r.e.comp.shown {
		r.e.hideInline()
	}
	r.e.compSel = 0
	r.e.compRev.Update(inc)
}

// HideCompletions closes the completion list.
func (r *Ref) HideCompletions() {
	if r.e != nil {
		r.e.endCompletion()
	}
}

// PresentDefinitionLink answers definition request id, of the pointer, by
// underlining rng as a link until the command key is released or the
// pointer leaves it.
func (r *Ref) PresentDefinitionLink(id int, rng Range) {
	if r.e == nil || r.e.defID != id {
		return
	}
	r.e.link.Set(span{r.e.pos(rng.Start), r.e.pos(rng.End)})
	r.e.hasLink.Set(true)
}

// HideDefinitionLink drops the definition link.
func (r *Ref) HideDefinitionLink() {
	if r.e != nil {
		r.e.hideLink()
	}
}
