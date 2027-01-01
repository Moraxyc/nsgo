package editor

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestTouchLongPressSweepForwardAndBackward(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless unit test")
	}
	var ref Ref
	text := "alpha beta gamma delta\nsecond line of code\nthird line of code\n"
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return Editor{
			Ref:           &ref,
			DefaultValue:  text,
			ReadOnly:      true,
			NoLineNumbers: true,
			Style:         core.Style{Width: core.Pt(400), Height: core.Pt(300), FontSize: 16},
		}
	}, nsgotest.Environment(core.Environment{OS: core.OSIOS}), nsgotest.Size(400, 300))
	app.WaitFor("id:editor-text", 3*time.Second)

	edView := app.Find("id:editor-text")
	// Long press on "beta" on line 0 and hold, then sweep forward onto line 1 ("line"),
	// then sweep backward past "beta" onto "alpha".
	e := ref.e
	betaX := core.Points(e.xOf(pos{0, 8}))
	line0Y := core.Points(e.rowTop(0) + e.rowHeight(0)/2)
	line1X := core.Points(e.xOf(pos{1, 9}))
	line1Y := core.Points(e.rowTop(1) + e.rowHeight(1)/2)
	alphaX := core.Points(e.xOf(pos{0, 2}))

	box, _ := e.box.Bounds()
	downPage := core.Point{X: box.Origin.X + betaX, Y: box.Origin.Y + line0Y}

	// Simulate long-press without lifting, then sweep forward and backward.
	app.Post(func() {
		e.touchDown()
		e.longPressAt(core.Point{X: betaX, Y: line0Y}, downPage)
	})
	app.Settle()

	if got := ref.SelectedText(); got != "beta" {
		t.Fatalf("after long press selected %q, want %q", got, "beta")
	}
	if !e.touch.hasSweep {
		t.Fatalf("expected long press to arm sweep")
	}

	// Move past sweepSlop onto line 1 ("line") -> forward sweep should keep "beta" start.
	fwdPage := core.Point{X: box.Origin.X + line1X, Y: box.Origin.Y + line1Y}
	if !e.sweepArmed(fwdPage) {
		t.Fatalf("expected sweepArmed=true after moving to %v from %v", fwdPage, downPage)
	}
	app.Post(func() {
		e.beginSweep()
		e.sweepTo(fwdPage)
	})
	app.Settle()

	wantFwd := "beta gamma delta\nsecond line"
	if got := ref.SelectedText(); got != wantFwd {
		t.Fatalf("forward sweep selected %q, want %q", got, wantFwd)
	}

	// Continue sweeping backward past "beta" to "alpha" -> anchor flips to end of "beta".
	bwdPage := core.Point{X: box.Origin.X + alphaX, Y: box.Origin.Y + line0Y}
	app.Post(func() {
		e.sweepTo(bwdPage)
		e.endSweep()
	})
	app.Settle()

	wantBwd := "alpha beta"
	if got := ref.SelectedText(); got != wantBwd {
		t.Fatalf("backward sweep selected %q, want %q", got, wantBwd)
	}
	_ = edView
}

func TestTouchHandleDragInvertsWithoutPushingAnchor(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless unit test")
	}
	var ref Ref
	text := "line zero here\nline one here\nline two here\nline three here\nline four here\n"
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return Editor{
			Ref:           &ref,
			DefaultValue:  text,
			ReadOnly:      true,
			NoLineNumbers: true,
			Style:         core.Style{Width: core.Pt(400), Height: core.Pt(300), FontSize: 16},
		}
	}, nsgotest.Environment(core.Environment{OS: core.OSIOS}), nsgotest.Size(400, 300))
	app.WaitFor("id:editor-text", 3*time.Second)

	e := ref.e
	// Start with lines 2..3 selected: "line two here\nline three here"
	app.Post(func() {
		sel := selection{anchor: pos{2, 0}, head: pos{3, 15}, goal: -1}
		e.st.setSels([]selection{sel})
		e.touchSel = &sel
		e.selRev.Update(inc)
		e.sinkRef.Focus()
	})
	app.Settle()

	box, _ := e.box.Bounds()
	endY := box.Origin.Y + core.Points(e.rowTop(3)+e.rowHeight(3)/2)
	endX := box.Origin.X + core.Points(e.xOf(pos{3, 15}))
	line1Y := box.Origin.Y + core.Points(e.rowTop(1)+e.rowHeight(1)/2)
	line0Y := box.Origin.Y + core.Points(e.rowTop(0)+e.rowHeight(0)/2)
	line0X := box.Origin.X + core.Points(e.xOf(pos{0, 0}))

	// Grab the END handle (start=false) and drag UPWARD past line 2 across multiple move frames
	// (line 1 -> line 0). The original start (pos{2, 0}) MUST stay pinned as the new end!
	app.Post(func() {
		e.beginHandleDrag(false, core.Point{X: endX, Y: endY})
		e.handleDragTo(core.Point{X: line0X, Y: line1Y})
		e.handleDragTo(core.Point{X: line0X, Y: line0Y})
		e.endHandleDrag()
	})
	app.Settle()

	sel := e.st.primary()
	if sel.start() != (pos{0, 0}) || sel.end() != (pos{2, 0}) {
		t.Fatalf("dragging end handle above start pushed anchor: got start=%+v end=%+v, want start={0,0} end={2,0} (text=%q)",
			sel.start(), sel.end(), ref.SelectedText())
	}

	// Now grab the START handle (start=true, currently at {0,0}) and drag DOWNWARD past {2,0}
	// across multiple frames (line 3 -> line 4). The original end (pos{2, 0}) MUST stay pinned!
	startY := box.Origin.Y + core.Points(e.rowTop(0)+e.rowHeight(0)/2)
	line3Y := box.Origin.Y + core.Points(e.rowTop(3)+e.rowHeight(3)/2)
	line4Y := box.Origin.Y + core.Points(e.rowTop(4)+e.rowHeight(4)/2)
	line4EndX := box.Origin.X + core.Points(e.xOf(pos{4, 14}))
	app.Post(func() {
		e.beginHandleDrag(true, core.Point{X: line0X, Y: startY})
		e.handleDragTo(core.Point{X: line4EndX, Y: line3Y})
		e.handleDragTo(core.Point{X: line4EndX, Y: line4Y})
		e.endHandleDrag()
	})
	app.Settle()

	sel = e.st.primary()
	if sel.start() != (pos{2, 0}) || sel.end() != (pos{4, 14}) {
		t.Fatalf("dragging start handle below end pushed anchor: got start=%+v end=%+v, want start={2,0} end={4,14} (text=%q)",
			sel.start(), sel.end(), ref.SelectedText())
	}

	// Dragging a handle right onto the pinned anchor must NOT collapse selection to empty.
	app.Post(func() {
		e.beginHandleDrag(false, core.Point{X: line4EndX, Y: line4Y})
		e.handleDragTo(core.Point{X: box.Origin.X + core.Points(e.xOf(pos{2, 0})), Y: box.Origin.Y + core.Points(e.rowTop(2)+e.rowHeight(2)/2)})
		e.endHandleDrag()
	})
	app.Settle()
	if e.st.primary().empty() {
		t.Fatalf("dragging handle onto fixed anchor unexpectedly collapsed selection to empty")
	}
}

func TestTouchEditMenuActionsCopyAndSelectAll(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless unit test")
	}
	var ref Ref
	text := "alpha beta gamma\nsecond line\n"
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return Editor{
			Ref:           &ref,
			DefaultValue:  text,
			ReadOnly:      true,
			NoLineNumbers: true,
			Style:         core.Style{Width: core.Pt(400), Height: core.Pt(200), FontSize: 16},
		}
	}, nsgotest.Environment(core.Environment{OS: core.OSIOS}), nsgotest.Size(400, 200))
	app.WaitFor("id:editor-text", 3*time.Second)

	e := ref.e
	betaX := core.Points(e.xOf(pos{0, 8}))
	line0Y := core.Points(e.rowTop(0) + e.rowHeight(0)/2)
	app.Post(func() {
		e.longPress(core.Point{X: betaX, Y: line0Y})
	})
	app.Settle()

	actions := e.editMenuActions()
	if actions&core.EditCopy == 0 {
		t.Fatalf("expected EditCopy in read-only selection menu actions, got %v", actions)
	}
	if actions&core.EditSelectAll == 0 {
		t.Fatalf("expected EditSelectAll in partial selection menu actions, got %v", actions)
	}
	if actions&(core.EditCut|core.EditPaste) != 0 {
		t.Fatalf("did not expect Cut/Paste in read-only editor menu actions, got %v", actions)
	}

	app.Post(func() { e.editAction(core.EditCopy) })
	app.Settle()
	if app.Clipboard != "beta" {
		t.Fatalf("EditCopy clipboard = %q, want %q", app.Clipboard, "beta")
	}

	app.Post(func() { e.editAction(core.EditSelectAll) })
	app.Settle()
	if got := ref.SelectedText(); got != text {
		t.Fatalf("EditSelectAll selected %q, want %q", got, text)
	}
	if e.editMenuActions()&core.EditSelectAll != 0 {
		t.Fatalf("did not expect EditSelectAll when entire document is already selected")
	}
}

// Around a short selection the handles overlap, the end's on top: a finger takes the one whose middle is nearer.
func TestTouchHandlesOfAShortSelection(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("sets the touch selection headless, as a long press makes it")
	}
	for _, start := range []bool{false, true} {
		var ref Ref
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return Editor{Ref: &ref, DefaultValue: "one hi two\n", NoLineNumbers: true,
				Style: core.Style{Width: core.Pt(400), Height: core.Pt(300), FontSize: 16}}
		}, nsgotest.Environment(core.Environment{OS: core.OSIOS}), nsgotest.Size(400, 300))
		app.WaitFor("id:editor-text", 3*time.Second)
		e := ref.e
		app.Post(func() {
			sel := selection{anchor: pos{0, 4}, head: pos{0, 6}, goal: -1}
			e.st.setSels([]selection{sel})
			e.touchSel = &sel
			e.selRev.Update(inc)
			e.sinkRef.Focus()
		})
		app.Settle()
		top, under := app.Find("id:selection-handle-end").Frame, app.Find("id:selection-handle-start").Frame
		// On the caret, where the editor's field, a point wide, lies under the handles.
		at := core.Point{X: top.Size.Width / 2, Y: top.Size.Height / 2}
		want, from, to := "hi two", pos{0, 6}, pos{0, 10}
		if start {
			at.X += under.Origin.X - top.Origin.X
			at.Y += under.Origin.Y - top.Origin.Y
			want, from, to = "one hi", pos{0, 4}, pos{0, 0}
		}
		finger := app.Touch("id:selection-handle-end", at)
		finger.Move(core.Point{X: at.X + core.Points(e.xOf(to)-e.xOf(from)), Y: at.Y})
		finger.Lift()
		if got := ref.SelectedText(); got != want {
			t.Errorf("the finger on the start's middle %v selected %q, want %q", start, got, want)
		}
	}
}
