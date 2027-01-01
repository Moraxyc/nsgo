package base_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestResizablePanelsShareTheGroupAndResizeByDragsAndSteps(t *testing.T) {
	var reports [][]core.Points
	var first []core.Points
	var sidebar *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		sidebar = core.NewSignal(cx, true)
		return base.ResizablePanelGroup{TestID: "group", HandleLabel: "Resize", Style: core.Style{Width: core.Pt(600), Height: core.Pt(100)},
			OnResize:    func(sizes []core.Points) { reports = append(reports, sizes) },
			HandleStyle: core.Style{Background: core.RGB(0x888888)},
			Panels: []base.ResizablePanel{
				{TestID: "a", Size: func() core.Points { return 200 }, MinSize: 150, MaxSize: 300,
					OnResize: func(size core.Points) { first = append(first, size) }},
				{TestID: "b"},
				{TestID: "c", Size: func() core.Points { return 120 }, Visible: sidebar.Get},
			}}
	}, nsgotest.Size(700, 400))
	width := func(id string) core.Points { return app.Find("id:" + id).Frame.Size.Width }
	if a, b, c := width("a"), width("b"), width("c"); a != 200 || b != 280 || c != 120 {
		t.Fatalf("panels %v %v %v, want 200, the rest and 120", a, b, c)
	}
	handle := app.Find("id:group-handle-0")
	if handle.Props.Role != core.RoleAdjustable || handle.Props.Label != "Resize" || handle.Props.Value.Now != 200 {
		t.Errorf("handle props %+v", handle.Props)
	}
	if line := handle.Children[0]; line.Frame.Size.Width != 1 || line.Frame.Size.Height != 100 {
		t.Errorf("the line is %v", line.Frame.Size)
	}
	// The band lies over the boundary within the group, where platforms
	// give it its cursor and track the pointer, and takes no room.
	if f := handle.Frame; f.Origin.X != 199 || f.Size.Width != 3 || handle.Parent.Props.TestID != "group" {
		t.Errorf("the band is at %v in %q, want 3 points over the boundary at 200, in the group", f, handle.Parent.Props.TestID)
	}
	if handle.Style.Cursor != core.CursorColResize {
		t.Errorf("the band's cursor is %v, want the column resize cursor", handle.Style.Cursor)
	}
	if x := handle.Children[0].Frame.Origin.X + handle.Frame.Origin.X; x != 200 {
		t.Errorf("the line is at %v, want on the boundary", x)
	}
	app.Pan("id:group-handle-0", core.Point{X: 30}, core.Point{X: 60})
	if a, b := width("a"), width("b"); a != 260 || b != 220 {
		t.Errorf("after a drag of 60: %v %v", a, b)
	}
	app.Pan("id:group-handle-0", core.Point{X: 200})
	if a := width("a"); a != 300 {
		t.Errorf("past its maximum: %v", a)
	}
	if len(reports) != 2 || !slices.Equal(reports[0], []core.Points{260, 220, 120}) || !slices.Equal(first, []core.Points{260, 300}) {
		t.Errorf("reports %v, first %v", reports, first)
	}
	app.AccessibilityAction("id:group-handle-0", core.ActionDecrement)
	if a := width("a"); a != 290 {
		t.Errorf("a step back: %v", a)
	}
	sidebar.Set(false)
	app.Settle()
	if app.Exists("id:group-handle-1") || width("b") != 310 {
		t.Errorf("hiding the last panel: handle 1 %v, b %v", app.Exists("id:group-handle-1"), width("b"))
	}
	sidebar.Set(true)
	app.Settle()
	if c := width("c"); c != 120 {
		t.Errorf("shown again at %v, want the size it wanted", c)
	}
}

func TestResizeHandleReportsItsDrag(t *testing.T) {
	var log []core.Points
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(200), Height: core.Pt(100)}, Children: []core.Node{
			base.ResizeHandle{TestID: "edge", Edge: base.HandleTrailing,
				OnDragMove: func(d core.Points) { log = append(log, d) },
				OnDragEnd:  func(d core.Points) { log = append(log, -d) }},
		}}
	})
	if f := app.Find("id:edge"); f.Frame.Origin.X != 197 || f.Frame.Size.Width != 3 || f.Children[0].Frame.Origin.X != 2 {
		t.Errorf("the band at %v, its line at %v, want hugging the trailing edge from inside, the line on it",
			f.Frame, f.Children[0].Frame)
	}
	app.Pan("id:edge", core.Point{X: -10}, core.Point{X: -25})
	if !slices.Equal(log, []core.Points{-10, -25, 25}) {
		t.Errorf("log %v", log)
	}
}

func TestResizeHandleTakesItsThickness(t *testing.T) {
	var moved core.Points
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(200), Height: core.Pt(100)}, Children: []core.Node{
			base.ResizeHandle{TestID: "edge", Edge: base.HandleLeading, Thickness: 8,
				OnDragMove: func(d core.Points) { moved = d }},
		}}
	})
	if f := app.Find("id:edge"); f.Frame.Origin.X != 0 || f.Frame.Size.Width != 8 || f.Children[0].Frame.Origin.X != 0 {
		t.Errorf("the band at %v, its line at %v, want 8 points hugging the leading edge", f.Frame, f.Children[0].Frame)
	}
	app.Pan("id:edge", core.Point{X: 12})
	if moved != 12 {
		t.Errorf("moved %v, want 12", moved)
	}
}

func TestResizablePanelsFollowTheDragInRightToLeft(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.ResizablePanelGroup{TestID: "group", Style: core.Style{Width: core.Pt(600), Height: core.Pt(100)},
			Panels: []base.ResizablePanel{{TestID: "a", Size: func() core.Points { return 200 }}, {TestID: "b"}}}
	})
	app.SetEnvironment(core.Environment{RTL: true})
	if a := app.Find("id:a").Frame; a.Origin.X != 400 {
		t.Fatalf("the first panel is at %v, want on the right in right-to-left", a)
	}
	app.Pan("id:group-handle-0", core.Point{X: -50})
	if w := app.Find("id:a").Frame.Size.Width; w != 250 {
		t.Errorf("first panel %v wide, want a drag toward it from the right to grow it", w)
	}
}

func TestVerticalPanelsHaveRowResizeHandles(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.ResizablePanelGroup{TestID: "group", Axis: base.Vertical, Style: core.Style{Width: core.Pt(300), Height: core.Pt(400)},
			Panels: []base.ResizablePanel{{TestID: "top"}, {TestID: "bottom"}}}
	})
	h := app.Find("id:group-handle-0")
	if h.Style.Cursor != core.CursorRowResize || h.Frame.Origin.Y != 199 || h.Frame.Size.Height != 3 {
		t.Errorf("handle %v with cursor %v", h.Frame, h.Style.Cursor)
	}
	app.Pan("id:group-handle-0", core.Point{Y: 40})
	if a, b := app.Find("id:top").Frame.Size.Height, app.Find("id:bottom").Frame.Size.Height; a != 240 || b != 160 {
		t.Errorf("after a drag of 40: %v and %v", a, b)
	}
}

func TestHandleThumbsCenterOnTheLineAndKeepTheirTransform(t *testing.T) {
	thumb := core.Style{Width: core.Pt(3), Height: core.Pt(44), Transform: core.Transform{ScaleY: 0.5}}
	for _, axis := range []base.Axis{base.Horizontal, base.Vertical} {
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			return base.ResizablePanelGroup{TestID: "group", Axis: axis, HandleThumbStyle: thumb,
				Style:  core.Style{Width: core.Pt(300), Height: core.Pt(400)},
				Panels: []base.ResizablePanel{{TestID: "a"}, {TestID: "b"}}}
		})
		h := app.Find("id:group-handle-0")
		line, over := h.Children[0].Frame, h.Children[1]
		turn := float32(0)
		if axis == base.Vertical {
			turn = 90
		}
		mid := core.Point{X: line.Origin.X + line.Size.Width/2, Y: line.Origin.Y + line.Size.Height/2}
		at := core.Point{X: over.Frame.Origin.X + 0.5, Y: over.Frame.Origin.Y + 0.5}
		across, along := at.X-mid.X, at.Y-mid.Y
		if axis == base.Vertical {
			across, along = along, across
		}
		if across != 0 || along < -0.5 || along > 0.5 || over.Style.Transform.Rotate != turn {
			t.Errorf("axis %v: the thumb's point at %v turned %v, want the line's middle %v turned %v",
				axis, at, over.Style.Transform.Rotate, mid, turn)
		}
		// Upright, before any turn, the thumb straddles the point exactly.
		f, s := over.Children[0].Frame, over.Children[0].Style
		if f.Origin.X+f.Size.Width/2 != 0.5 || s.Transform.ScaleY != 0.5 {
			t.Errorf("axis %v: the thumb at %v with %+v, want centered on the line keeping the app's transform", axis, f, s.Transform)
		}
	}
}

func TestRenderHandleFollowsTheHandlesState(t *testing.T) {
	var drawn []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.ResizablePanelGroup{TestID: "group", Style: core.Style{Width: core.Pt(600), Height: core.Pt(100)},
			RenderHandle: func(cx *core.Scope, h base.ResizeHandleContext) core.Node {
				drawn = append(drawn, fmt.Sprint(h.Index, " ", h.State))
				return core.View{TestID: fmt.Sprint("grip-", h.Index, "-", h.State), Style: core.Style{Width: core.Pt(1), Height: core.Pt(8)}}
			},
			Panels: []base.ResizablePanel{{TestID: "a"}, {TestID: "b"}, {TestID: "c"}}}
	}, nsgotest.Size(700, 400))
	if !app.Exists("id:grip-0-idle") || !app.Exists("id:grip-1-idle") {
		t.Fatalf("drawn %v, want each handle's content in its line", drawn)
	}
	if grip := app.Find("id:grip-1-idle"); grip.Parent != app.Find("id:group-handle-1").Children[0] {
		t.Errorf("the content is in %+v, want the handle's line", grip.Parent.Props)
	}
	app.Hover("id:group-handle-0")
	app.HoverOut()
	drawn = nil
	app.Drag("id:group-handle-0", core.Point{X: 20}, core.Point{X: 40}, core.Point{X: 60})
	if !slices.Equal(drawn, []string{"0 pressed", "0 dragging", "0 idle"}) {
		t.Errorf("a drag drew %v, want once per state, never per move", drawn)
	}
	if w := app.Find("id:a").Frame.Size.Width; w != 260 {
		t.Errorf("the first panel is %v wide after the drag, want 260", w)
	}
}

func TestResizeHandleReportsItsState(t *testing.T) {
	var states []base.ResizeHandleState
	idleColor, dragColor := core.RGB(0x555555), core.RGB(0x0088ff)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pt(200), Height: core.Pt(100)}, Children: []core.Node{
			base.ResizeHandle{TestID: "edge", Edge: base.HandleTrailing,
				Style: core.Style{Background: idleColor},
				StyleOf: func(s base.ResizeHandleState) core.Style {
					if s == base.HandleDragging {
						return core.Style{Background: dragColor}
					}
					return core.Style{}
				},
				RenderHandle: func(_ *core.Scope, s base.ResizeHandleState) core.Node {
					return core.View{TestID: "edge-" + s.String(), Style: core.Style{Width: core.Pt(1), Height: core.Pt(4)}}
				},
				OnStateChange: func(s base.ResizeHandleState) { states = append(states, s) }},
		}}
	})
	app.Hover("id:edge")
	app.HoverOut()
	if !slices.Equal(states, []base.ResizeHandleState{base.HandleHovered, base.HandleIdle}) {
		t.Errorf("states %v, want hovered then idle", states)
	}
	states = nil
	f := app.Touch("id:edge", core.Point{X: 1, Y: 50})
	f.Move(core.Point{X: -60, Y: 50})
	if got := app.Find("id:edge").Children[0].Style.Background; got != dragColor || !app.Exists("id:edge-dragging") {
		t.Fatalf("mid-drag outside 3pt band: line=%#x exists(edge-dragging)=%v, want %#x and true",
			got, app.Exists("id:edge-dragging"), dragColor)
	}
	f.Lift()
	if !slices.Equal(states, []base.ResizeHandleState{base.HandlePressed, base.HandleDragging, base.HandleIdle}) {
		t.Errorf("drag states %v, want pressed, dragging, idle", states)
	}
}

func TestResizablePanelGroupHandleStyleOfAndGroupDataDragging(t *testing.T) {
	idleLine, hoverLine, pressLine, dragLine := core.RGB(0x333333), core.RGB(0x777777), core.RGB(0x2255bb), core.RGB(0x0088ff)
	idleThumb, dragThumb := core.RGB(0x444444), core.RGB(0x00cc88)
	var changes []base.ResizeHandleContext
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.ResizablePanelGroup{
			TestID:      "group",
			Style:       core.Style{Width: core.Pt(600), Height: core.Pt(100)},
			HandleStyle: core.Style{Background: idleLine},
			HandleStyleOf: func(h base.ResizeHandleContext) core.Style {
				switch h.State {
				case base.HandleHovered:
					return core.Style{Background: hoverLine}
				case base.HandlePressed:
					return core.Style{Background: pressLine}
				case base.HandleDragging:
					return core.Style{Background: dragLine}
				default:
					return core.Style{}
				}
			},
			HandleThumbClass: "w-1 h-6 group-data-dragging:w-2",
			HandleThumbStyleOf: func(h base.ResizeHandleContext) core.Style {
				if h.State == base.HandleDragging {
					return core.Style{Background: dragThumb}
				}
				return core.Style{Background: idleThumb}
			},
			OnHandleStateChange: func(h base.ResizeHandleContext) {
				changes = append(changes, h)
			},
			Panels: []base.ResizablePanel{
				{TestID: "a", Size: func() core.Points { return 200 }},
				{TestID: "b", Size: func() core.Points { return 200 }},
				{TestID: "c"},
			},
		}
	}, nsgotest.Size(700, 200))

	line := func(i int) *nsgotest.View { return app.Find(fmt.Sprintf("id:group-handle-%d", i)).Children[0] }
	thumb := func(i int) *nsgotest.View {
		return app.Find(fmt.Sprintf("id:group-handle-%d", i)).Children[1].Children[0]
	}

	app.Hover("id:group-handle-0")
	if line(0).Style.Background != hoverLine || line(1).Style.Background != idleLine {
		t.Fatalf("hover colors = %#x / %#x, want %#x / %#x", line(0).Style.Background, line(1).Style.Background, hoverLine, idleLine)
	}
	f := app.Touch("id:group-handle-0", core.Point{X: 1, Y: 50})
	if line(0).Style.Background != pressLine || line(1).Style.Background != idleLine {
		t.Fatalf("press colors = %#x / %#x, want %#x / %#x", line(0).Style.Background, line(1).Style.Background, pressLine, idleLine)
	}
	f.Move(core.Point{X: 90, Y: 50})
	if line(0).Style.Background != dragLine || thumb(0).Style.Background != dragThumb || thumb(0).Frame.Size.Width != 8 {
		t.Fatalf("drag outside 3pt band: line=%#x thumb=%#x thumbW=%v, want %#x / %#x / 8",
			line(0).Style.Background, thumb(0).Style.Background, thumb(0).Frame.Size.Width, dragLine, dragThumb)
	}
	if line(1).Style.Background != idleLine || thumb(1).Style.Background != idleThumb {
		t.Fatalf("sibling handle changed during drag: line=%#x thumb=%#x", line(1).Style.Background, thumb(1).Style.Background)
	}
	f.Lift()
	app.HoverOut()
	want := []base.ResizeHandleContext{
		{Index: 0, Axis: base.Horizontal, State: base.HandleHovered},
		{Index: 0, Axis: base.Horizontal, State: base.HandlePressed},
		{Index: 0, Axis: base.Horizontal, State: base.HandleDragging},
		{Index: 0, Axis: base.Horizontal, State: base.HandleIdle},
	}
	if !slices.Equal(changes, want) {
		t.Fatalf("OnHandleStateChange = %+v, want %+v", changes, want)
	}
}

// Escape during a drag puts the panels back as the drag found them.
func TestResizableEscapeCancelsADrag(t *testing.T) {
	var reports int
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.ResizablePanelGroup{TestID: "group", HandleLabel: "Resize", Style: core.Style{Width: core.Pt(600), Height: core.Pt(100)},
			OnResize: func([]core.Points) { reports++ },
			Panels:   []base.ResizablePanel{{TestID: "a", Size: func() core.Points { return 200 }}, {TestID: "b"}}}
	}, nsgotest.Size(700, 400))
	width := func(id string) core.Points { return app.Find("id:" + id).Frame.Size.Width }
	f := app.Touch("id:group-handle-0", core.Point{X: 1, Y: 50})
	f.Move(core.Point{X: 31, Y: 50})
	f.Move(core.Point{X: 61, Y: 50})
	if a := width("a"); a == 200 {
		t.Fatalf("the drag left the first panel at %v", a)
	}
	app.Key("escape")
	f.Move(core.Point{X: 91, Y: 50})
	f.Lift()
	if a, b := width("a"), width("b"); a != 200 || b != 400 || reports != 0 {
		t.Errorf("after Escape: %v %v and %d reports, want 200 400 and none", a, b, reports)
	}
}

func TestResizablePanelGroupReportsDragProgress(t *testing.T) {
	var drags []base.ResizeDrag
	var order []string
	var reports [][]core.Points
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.ResizablePanelGroup{TestID: "group", HandleLabel: "Resize", Style: core.Style{Width: core.Pt(600), Height: core.Pt(100)},
			OnDrag: func(d base.ResizeDrag) {
				order = append(order, fmt.Sprintf("drag:%d:%d", d.Index, d.Phase))
				drags = append(drags, base.ResizeDrag{Index: d.Index, Axis: d.Axis, Phase: d.Phase, Sizes: slices.Clone(d.Sizes)})
				// Mutating the slice handed to the app must not corrupt internal state.
				if len(d.Sizes) > 0 {
					d.Sizes[0] = -1
				}
			},
			OnResize: func(sizes []core.Points) {
				order = append(order, "resize")
				reports = append(reports, sizes)
			},
			Panels: []base.ResizablePanel{
				{TestID: "a", Size: func() core.Points { return 200 }, MinSize: 150, MaxSize: 300},
				{TestID: "b"},
				{TestID: "c", Size: func() core.Points { return 120 }},
			}}
	}, nsgotest.Size(700, 400))
	width := func(id string) core.Points { return app.Find("id:" + id).Frame.Size.Width }

	// Plain click does not emit drag or resize callbacks.
	app.Press("id:group-handle-0")
	if len(drags) != 0 || len(reports) != 0 {
		t.Fatalf("plain click emitted drags=%+v reports=%v, want none", drags, reports)
	}

	// Live drag reports began, changed, then commit (OnResize) followed by ended.
	app.Pan("id:group-handle-0", core.Point{X: 30}, core.Point{X: 60})
	wantDrags := []base.ResizeDrag{
		{Index: 0, Axis: base.Horizontal, Phase: core.GestureBegan, Sizes: []core.Points{230, 250, 120}},
		{Index: 0, Axis: base.Horizontal, Phase: core.GestureChanged, Sizes: []core.Points{260, 220, 120}},
		{Index: 0, Axis: base.Horizontal, Phase: core.GestureEnded, Sizes: []core.Points{260, 220, 120}},
	}
	if len(drags) != len(wantDrags) {
		t.Fatalf("got %d drags %+v, want %+v", len(drags), drags, wantDrags)
	}
	for i, w := range wantDrags {
		if drags[i].Index != w.Index || drags[i].Axis != w.Axis || drags[i].Phase != w.Phase || !slices.Equal(drags[i].Sizes, w.Sizes) {
			t.Errorf("drag[%d] = %+v, want %+v", i, drags[i], w)
		}
	}
	if len(reports) != 1 || !slices.Equal(reports[0], []core.Points{260, 220, 120}) {
		t.Errorf("reports = %v, want one commit of [260 220 120]", reports)
	}
	wantOrder := []string{
		fmt.Sprintf("drag:0:%d", core.GestureBegan),
		fmt.Sprintf("drag:0:%d", core.GestureChanged),
		"resize",
		fmt.Sprintf("drag:0:%d", core.GestureEnded),
	}
	if !slices.Equal(order, wantOrder) {
		t.Errorf("callback order = %v, want %v", order, wantOrder)
	}

	// Second handle reports Index 1.
	drags, reports = nil, nil
	app.Pan("id:group-handle-1", core.Point{X: -20})
	if len(drags) != 2 || drags[0].Index != 1 || drags[0].Phase != core.GestureBegan || drags[1].Phase != core.GestureEnded ||
		!slices.Equal(drags[1].Sizes, []core.Points{260, 200, 140}) {
		t.Errorf("second handle drags = %+v", drags)
	}

	// Clamped moves do not emit duplicate GestureChanged events.
	drags, reports = nil, nil
	app.Pan("id:group-handle-0", core.Point{X: 200}, core.Point{X: 250})
	if len(drags) != 2 || drags[0].Phase != core.GestureBegan || drags[1].Phase != core.GestureEnded ||
		!slices.Equal(drags[0].Sizes, []core.Points{300, 160, 140}) {
		t.Errorf("clamped drags = %+v, want began and ended only at [300 160 140]", drags)
	}

	// Dragging out and back to the starting size restores visual size, emits GestureEnded, and skips OnResize.
	drags, reports = nil, nil
	app.Pan("id:group-handle-0", core.Point{X: -40}, core.Point{X: 0})
	if w := width("a"); w != 300 {
		t.Errorf("panel a width = %v after dragging back to start, want 300", w)
	}
	if len(reports) != 0 {
		t.Errorf("dragging back to start committed %v, want no OnResize", reports)
	}
	if len(drags) != 3 || drags[0].Phase != core.GestureBegan || drags[1].Phase != core.GestureChanged || drags[2].Phase != core.GestureEnded ||
		!slices.Equal(drags[2].Sizes, []core.Points{300, 160, 140}) {
		t.Errorf("round-trip drags = %+v, want began/changed/ended back at [300 160 140]", drags)
	}

	// Escape cancels the drag, reverts sizes, emits GestureCancelled once, and skips OnResize.
	drags, reports = nil, nil
	f := app.Touch("id:group-handle-0", core.Point{X: 1, Y: 50})
	f.Move(core.Point{X: -39, Y: 50})
	app.Key("escape")
	f.Move(core.Point{X: -79, Y: 50})
	f.Lift()
	if len(reports) != 0 || width("a") != 300 {
		t.Errorf("after Escape: width=%v reports=%v, want 300 and none", width("a"), reports)
	}
	if len(drags) < 2 || drags[0].Phase != core.GestureBegan || drags[len(drags)-1].Phase != core.GestureCancelled ||
		!slices.Equal(drags[len(drags)-1].Sizes, []core.Points{300, 160, 140}) {
		t.Errorf("escape drags = %+v, want ending with GestureCancelled at [300 160 140]", drags)
	}

	// System gesture cancellation reverts sizes, emits GestureCancelled, and skips OnResize.
	drags, reports = nil, nil
	handleID := app.Find("id:group-handle-0").ID
	app.Report(nsgotest.Event{Kind: nsgotest.EventPan, ID: handleID, Phase: core.GestureBegan, Point: core.Point{X: -40}})
	app.Report(nsgotest.Event{Kind: nsgotest.EventPan, ID: handleID, Phase: core.GestureCancelled, Point: core.Point{X: -40}})
	if len(reports) != 0 || width("a") != 300 {
		t.Errorf("after Cancel: width=%v reports=%v, want 300 and none", width("a"), reports)
	}
	if len(drags) != 2 || drags[0].Phase != core.GestureBegan || drags[1].Phase != core.GestureCancelled ||
		!slices.Equal(drags[1].Sizes, []core.Points{300, 160, 140}) {
		t.Errorf("cancel drags = %+v, want began then GestureCancelled at [300 160 140]", drags)
	}
}

func TestResizableDoubleClickRestoresTheTwoPanelsBesideTheHandle(t *testing.T) {
	var reports [][]core.Points
	var bSizes []core.Points
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.ResizablePanelGroup{TestID: "group", Style: core.Style{Width: core.Pt(600), Height: core.Pt(100)},
			OnResize: func(sizes []core.Points) { reports = append(reports, sizes) },
			Panels: []base.ResizablePanel{
				{TestID: "a", Size: func() core.Points { return 100 }},
				{TestID: "b", Size: func() core.Points { return 200 }, OnResize: func(size core.Points) { bSizes = append(bSizes, size) }},
				{TestID: "c"},
			}}
	}, nsgotest.Size(700, 400))
	width := func(id string) core.Points { return app.Find("id:" + id).Frame.Size.Width }
	app.Pan("id:group-handle-1", core.Point{X: 50})
	app.Pan("id:group-handle-0", core.Point{X: 20})
	if a, b, c := width("a"), width("b"), width("c"); a != 120 || b != 230 || c != 250 {
		t.Fatalf("after the drags: %v %v %v, want 120 230 250", a, b, c)
	}
	reports, bSizes = nil, nil

	app.DoublePress("id:group-handle-1")
	app.Settle()
	if a, b, c := width("a"), width("b"), width("c"); a != 120 || b != 200 || c != 280 {
		t.Errorf("after a double click: %v %v %v, want a kept at 120, b back at 200 and c the rest", a, b, c)
	}
	if len(reports) != 1 || !slices.Equal(reports[0], []core.Points{120, 200, 280}) || !slices.Equal(bSizes, []core.Points{200}) {
		t.Errorf("reports %v, b's %v, want the restored sizes once", reports, bSizes)
	}

	// Restored panels have nothing more to restore.
	app.DoublePress("id:group-handle-1")
	app.Settle()
	if len(reports) != 1 {
		t.Errorf("a second double click reported %v", reports[1:])
	}
}

func TestResizableDoubleClickAsksForTheDefaultOfASizeTheAppKeeps(t *testing.T) {
	var reports [][]core.Points
	resets := 0
	var room *core.Signal[core.Points]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		kept := core.NewSignal(cx, core.Points(200))
		room = core.NewSignal(cx, core.Points(600))
		return base.ResizablePanelGroup{TestID: "group", Style: core.Style{Height: core.Pt(100)},
			StyleFunc: func() core.Style { return core.Style{Width: core.Pt(room.Get())} },
			OnResize:  func(sizes []core.Points) { reports = append(reports, sizes) },
			Panels: []base.ResizablePanel{
				{TestID: "a"},
				{TestID: "b", Size: kept.Get, OnResize: kept.Set, OnReset: func() { resets++; kept.Set(200) }},
			}}
	}, nsgotest.Size(900, 400))
	width := func(id string) core.Points { return app.Find("id:" + id).Frame.Size.Width }
	app.Pan("id:group-handle-0", core.Point{X: -50})
	if a, b := width("a"), width("b"); a != 350 || b != 250 {
		t.Fatalf("after the drag: %v %v, want 350 250", a, b)
	}
	reports = nil
	app.DoublePress("id:group-handle-0")
	app.Settle()
	if a, b := width("a"), width("b"); a != 400 || b != 200 || resets != 1 {
		t.Errorf("after a double click: %v %v and %d resets, want 400 200 and 1", a, b, resets)
	}
	if len(reports) != 1 || !slices.Equal(reports[0], []core.Points{400, 200}) {
		t.Errorf("reports %v, want the restored sizes once", reports)
	}

	// A reset that changes nothing is not reported, not with the next change of the group either.
	app.DoublePress("id:group-handle-0")
	app.Settle()
	app.Post(func() { room.Set(700) })
	app.Settle()
	if resets != 2 || len(reports) != 1 {
		t.Errorf("a reset at the default: %d resets and the reports %v, want 2 and no new one", resets, reports[1:])
	}
}

func TestResizableResetKeepsADefaultThatSharesTheRoom(t *testing.T) {
	var kept *core.Signal[core.Points]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		kept = core.NewSignal(cx, core.Points(0))
		return base.ResizablePanelGroup{TestID: "group", Style: core.Style{Width: core.Pt(600), Height: core.Pt(100)}, Panels: []base.ResizablePanel{
			{TestID: "a"},
			{TestID: "b", Size: kept.Get, OnResize: kept.Set, OnReset: func() { kept.Set(0) }},
		}}
	}, nsgotest.Size(900, 400))
	app.Pan("id:group-handle-0", core.Point{X: -50})
	if got := kept.GetUntracked(); got != 350 {
		t.Fatalf("the drag stored %v, want 350", got)
	}
	app.DoublePress("id:group-handle-0")
	app.Settle()
	if b := app.Find("id:b").Frame.Size.Width; b != 300 || kept.GetUntracked() != 0 {
		t.Errorf("after a double click: width %v and %v stored, want 300 and the default 0", b, kept.GetUntracked())
	}
}

func TestResizableDoubleClickSharesTheRoomBetweenUnsizedPanels(t *testing.T) {
	var reports [][]core.Points
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return base.ResizablePanelGroup{TestID: "group", Axis: base.Vertical, Style: core.Style{Width: core.Pt(100), Height: core.Pt(400)},
			OnResize: func(sizes []core.Points) { reports = append(reports, sizes) },
			Panels:   []base.ResizablePanel{{TestID: "a"}, {TestID: "b"}}}
	}, nsgotest.Size(400, 600))
	height := func(id string) core.Points { return app.Find("id:" + id).Frame.Size.Height }
	app.Pan("id:group-handle-0", core.Point{Y: -60})
	if a, b := height("a"), height("b"); a != 140 || b != 260 {
		t.Fatalf("after the drag: %v %v, want 140 260", a, b)
	}
	app.DoublePress("id:group-handle-0")
	app.Settle()
	if a, b := height("a"), height("b"); a != 200 || b != 200 {
		t.Errorf("after a double click: %v %v, want the room shared", a, b)
	}
	if len(reports) != 2 || !slices.Equal(reports[1], []core.Points{200, 200}) {
		t.Errorf("reports %v", reports)
	}
}

func TestResizableKeyboardDividerTabOrderAndSteps(t *testing.T) {
	for _, tc := range []struct {
		name string
		os   core.OS
		axis base.Axis
		rtl  bool
	}{
		{"macos-horizontal", core.OSMacOS, base.Horizontal, false},
		{"windows-horizontal", core.OSWindows, base.Horizontal, false},
		{"linux-horizontal", core.OSLinux, base.Horizontal, false},
		{"web-horizontal", core.OSWeb, base.Horizontal, false},
		{"windows-vertical", core.OSWindows, base.Vertical, false},
		{"windows-horizontal-rtl", core.OSWindows, base.Horizontal, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reports int
			var lastFocus string
			var locked *core.Signal[bool]
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				locked = core.NewSignal(cx, false)
				stop := func(id string) core.Node {
					return core.View{
						TestID:    id,
						Focusable: func() bool { return true },
						OnFocus:   func() { lastFocus = id },
						Style:     core.Style{Width: core.Pt(80), Height: core.Pt(24)},
						Children:  []core.Node{core.Text{Content: id}},
					}
				}
				return core.View{Style: core.Style{Width: core.Pt(260), Height: core.Pt(260)}, Children: []core.Node{
					stop("before"),
					base.ResizablePanelGroup{
						TestID:      "group",
						Axis:        tc.axis,
						Disabled:    locked.Get,
						HandleLabel: "Resize panels",
						OnResize:    func([]core.Points) { reports++ },
						Style:       core.Style{Width: core.Pt(240), Height: core.Pt(200)},
						Panels: []base.ResizablePanel{
							{TestID: "first", Size: func() core.Points { return 100 }, MinSize: 70, MaxSize: 115},
							{TestID: "second", MinSize: 35},
						},
					},
					stop("after"),
				}}
			}, nsgotest.Environment(core.Environment{OS: tc.os, Idiom: core.IdiomDesktop, RTL: tc.rtl}), nsgotest.Size(320, 320))

			extent := func() core.Points {
				s := app.Find("id:first").Frame.Size
				if tc.axis == base.Vertical {
					return s.Height
				}
				return s.Width
			}
			inc, dec, other := "right", "left", "down"
			if tc.axis == base.Vertical {
				inc, dec, other = "down", "up", "right"
			} else if tc.rtl {
				inc, dec = "left", "right"
			}

			app.Key("tab")
			if lastFocus != "before" {
				t.Fatalf("first Tab focused %q, want before", lastFocus)
			}
			app.Key("tab")
			if tc.os == core.OSMacOS {
				if lastFocus != "after" {
					t.Fatalf("macOS second Tab focused %q, want after", lastFocus)
				}
				app.Key(inc)
				if extent() != 100 || reports != 0 {
					t.Fatalf("macOS arrow resized panel: extent=%v reports=%d", extent(), reports)
				}
				app.Key("shift+tab")
				if lastFocus != "before" {
					t.Fatalf("macOS Shift+Tab focused %q, want before", lastFocus)
				}
				return
			}

			if !app.Find("id:group-handle-0").Focused {
				t.Fatal("second Tab did not focus the enabled divider")
			}
			app.Key(inc)
			if extent() != 110 || reports != 1 {
				t.Fatalf("after first step: extent=%v reports=%d, want 110 and 1", extent(), reports)
			}
			app.Key(other)
			if extent() != 110 || reports != 1 {
				t.Fatalf("off-axis key changed panel: extent=%v reports=%d", extent(), reports)
			}
			app.Key(inc)
			if extent() != 115 || reports != 2 {
				t.Fatalf("after clamped step: extent=%v reports=%d, want 115 and 2", extent(), reports)
			}
			app.Key(inc)
			if extent() != 115 || reports != 2 {
				t.Fatalf("step at max limit emitted extra report: extent=%v reports=%d", extent(), reports)
			}
			app.Key(dec)
			if extent() != 105 || reports != 3 {
				t.Fatalf("after decrease step: extent=%v reports=%d, want 105 and 3", extent(), reports)
			}
			app.Key("tab")
			if lastFocus != "after" {
				t.Fatalf("Tab off divider focused %q, want after", lastFocus)
			}
			app.Key(inc)
			if extent() != 105 || reports != 3 {
				t.Fatalf("arrow while unfocused resized panel: extent=%v reports=%d", extent(), reports)
			}
			app.Key("shift+tab")
			if !app.Find("id:group-handle-0").Focused {
				t.Fatal("Shift+Tab from after did not return to divider")
			}
			app.Key(dec)
			if extent() != 95 || reports != 4 {
				t.Fatalf("after Shift+Tab decrease: extent=%v reports=%d, want 95 and 4", extent(), reports)
			}

			// Disabled group skips the divider in Tab order.
			app.Post(func() { locked.Set(true) })
			app.Settle()
			app.Focus("id:before")
			app.Key("tab")
			if lastFocus != "after" {
				t.Fatalf("Tab across disabled divider focused %q, want after", lastFocus)
			}
		})
	}
}
