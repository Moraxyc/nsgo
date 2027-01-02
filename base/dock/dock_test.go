package dock_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/base/dock"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// surface is v's frame in the surface.
func surface(v *nsgotest.View) core.Bounds {
	b := v.Frame
	for p := v.Parent; p != nil; p = p.Parent {
		b.Origin.X += p.Frame.Origin.X - p.Offset.X
		b.Origin.Y += p.Frame.Origin.Y - p.Offset.Y
	}
	return b
}

func center(b core.Bounds) core.Point {
	return core.Point{X: b.Origin.X + b.Size.Width/2, Y: b.Origin.Y + b.Size.Height/2}
}

func dockApp(t *testing.T, width core.Points, layouts *[]dock.Layout, events *[]string) (*nsgotest.App, *dock.AreaRef) {
	ref := new(dock.AreaRef)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return dock.Area{Ref: ref, TestID: "dock", Style: core.Style{Width: core.Pt(width), Height: core.Pt(600)},
			Compact: func() bool { return width < 600 },
			DefaultLayout: dock.Layout{
				Center: dock.Split(base.Horizontal, dock.Tabs("editor", "notes"), dock.Tabs("preview")),
				Left:   &dock.Region{Root: dock.Tabs("files"), Size: 200},
			},
			Panels: map[string]dock.PanelOptions{"editor": {NoClose: true}, "preview": {NoClose: true}, "files": {NoClose: true}},
			RenderPanel: func(cx *core.Scope, key string) core.Node {
				return core.View{TestID: "panel-" + key, Style: core.Style{FlexGrow: 1},
					Children: []core.Node{base.Input{TestID: "input-" + key}}}
			},
			OnLayoutChange:      func(l dock.Layout) { *layouts = append(*layouts, l) },
			OnPanelActiveChange: func(k string, on bool) { *events = append(*events, k+map[bool]string{true: "+", false: "-"}[on]) },
			OnPanelRemove:       func(k string) { *events = append(*events, "remove "+k) },
			OnDockOpenChange: func(p dock.Placement, open bool) {
				*events = append(*events, p.String()+map[bool]string{true: " open", false: " closed"}[open])
			},
		}
	}, nsgotest.Size(width, 600), nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop}))
	return app, ref
}

func TestDockAreaShowsItsRegionsAndRearrangesThem(t *testing.T) {
	var layouts []dock.Layout
	var events []string
	app, ref := dockApp(t, 1000, &layouts, &events)
	if w := app.Find("id:panel-files").Parent.Parent.Frame.Size.Width; w != 200 {
		t.Errorf("left dock content %v wide", w)
	}
	if app.Exists("id:panel-notes") || !app.Exists("id:panel-editor") || !app.Exists("id:panel-preview") {
		t.Fatal("each group shows its displayed panel only")
	}
	app.Type("id:input-editor", "kept")
	app.Press("label:notes")
	if !app.Exists("id:panel-notes") || len(layouts) != 1 || layouts[0].Center.Children[0].Active != 1 {
		t.Fatalf("selecting a tab: layouts %d", len(layouts))
	}
	if !slices.Equal(events, []string{"editor-", "notes+"}) {
		t.Errorf("events %q", events)
	}
	app.Press("label:editor")
	if got := app.Find("id:input-editor").Text; got != "kept" {
		t.Errorf("the editor has %q after switching tabs, want its state kept", got)
	}

	// A drag into the middle of the other group's content merges.
	from := center(surface(app.Find("label:editor")))
	to := center(surface(app.Find("id:panel-preview")))
	app.Drag("label:editor", core.Point{X: 10}, core.Point{X: to.X - from.X, Y: to.Y - from.Y})
	last := layouts[len(layouts)-1]
	if g := last.Center.Children[1]; !slices.Equal(g.Panels, []string{"preview", "editor"}) || g.Active != 1 {
		t.Fatalf("after a merge: %+v", last.Center)
	}
	// A drag to the bottom of the left dock's content splits it.
	from = center(surface(app.Find("label:notes")))
	files := surface(app.Find("id:panel-files"))
	to = core.Point{X: files.Origin.X + files.Size.Width/2, Y: files.Origin.Y + files.Size.Height - 10}
	app.Drag("label:notes", core.Point{X: 10}, core.Point{X: to.X - from.X, Y: to.Y - from.Y})
	last = layouts[len(layouts)-1]
	if last.Left.Root.Tabs || last.Left.Root.Axis != base.Vertical || last.Left.Root.Children[1].Panels[0] != "notes" {
		t.Fatalf("after a split in the dock: %+v", last.Left.Root)
	}

	ref.ToggleDock(dock.Left)
	app.Settle()
	if app.Exists("id:panel-files") || !layouts[len(layouts)-1].Left.Closed {
		t.Error("the closed dock still shows")
	}
	if events[len(events)-1] != "left closed" {
		t.Errorf("events %q", events)
	}
	ref.ToggleZoom(group(ref, "preview"))
	app.Settle()
	if app.Exists("id:panel-preview") == app.Exists("id:panel-editor") || zoomed(ref) != group(ref, "preview") {
		t.Error("zooming shows more than one group")
	}
	ref.ToggleZoom(0)
	app.Settle()
	ref.ClosePanel("editor") // not closable
	app.Settle()
	if !app.Exists("label:editor") {
		t.Error("a panel that is not closable closed")
	}
}

func TestDockAreaIsCompactWhenTheAppSaysSo(t *testing.T) {
	var layouts []dock.Layout
	var events []string
	app, ref := dockApp(t, 390, &layouts, &events)
	if app.Exists("id:panel-files") {
		t.Error("the dock shows at compact width")
	}
	if !slices.Equal(events, []string{"left closed"}) {
		t.Errorf("events %q, want the dock reported hidden", events)
	}
	if app.Exists("id:panel-preview") || !app.Exists("id:panel-editor") || !app.Exists("label:preview") {
		t.Fatal("the compact center does not show one group with every center panel's tab")
	}
	app.Press("label:preview")
	if !app.Exists("id:panel-preview") || app.Exists("id:panel-editor") {
		t.Error("selecting another group's panel did not make its group the current one")
	}
	ref.ToggleDock(dock.Left)
	app.Settle()
	app.Advance(300 * time.Millisecond)
	if !app.Exists("id:panel-files") {
		t.Error("the dock is not presented as a drawer")
	}
	for _, l := range layouts {
		if l.Left.Closed {
			t.Error("presenting a drawer changed the layout's open")
		}
	}
}

func TestDockPanelsKeepTheirStateAsTheyMove(t *testing.T) {
	var layouts []dock.Layout
	var events []string
	app, ref := dockApp(t, 1000, &layouts, &events)
	app.Type("id:input-editor", "kept")
	editor := app.Find("id:panel-editor").ID
	kept := func(when string) {
		t.Helper()
		if v := app.Find("id:panel-editor"); v.ID != editor || app.Find("id:input-editor").Text != "kept" {
			t.Errorf("%s: the editor was made again (%v) or lost its text %q", when, v.ID != editor, app.Find("id:input-editor").Text)
		}
	}
	// Merged into the other group.
	from := center(surface(app.Find("label:editor")))
	to := center(surface(app.Find("id:panel-preview")))
	app.Drag("label:editor", core.Point{X: 10}, core.Point{X: to.X - from.X, Y: to.Y - from.Y})
	kept("merged into another group")
	// Split off into the left dock.
	from = center(surface(app.Find("label:editor")))
	files := surface(app.Find("id:panel-files"))
	to = core.Point{X: files.Origin.X + files.Size.Width/2, Y: files.Origin.Y + files.Size.Height - 10}
	app.Drag("label:editor", core.Point{X: 10}, core.Point{X: to.X - from.X, Y: to.Y - from.Y})
	if last := layouts[len(layouts)-1]; last.Left.Root.Tabs {
		t.Fatalf("the editor did not move into the dock: %+v", last.Left.Root)
	}
	kept("moved into a dock")
	ref.ToggleZoom(group(ref, "editor"))
	app.Settle()
	ref.ToggleZoom(group(ref, "editor"))
	app.Settle()
	kept("zoomed and back")

	// A closed panel goes for good.
	ref.ClosePanel("notes")
	app.Settle()
	ref.AddPanel("notes", dock.Center, 0)
	app.Settle()
	ref.SelectPanel("notes")
	app.Settle()
	if app.Find("id:input-notes").Text != "" {
		t.Error("a panel added again kept the state of the one closed")
	}
}

func TestDockAreaRefEditsTheLayout(t *testing.T) {
	var layouts []dock.Layout
	var events []string
	app, ref := dockApp(t, 1000, &layouts, &events)
	app.Type("id:input-editor", "kept")
	left, right := group(ref, "editor"), group(ref, "preview")
	if left == 0 || right == 0 || left == right || group(ref, "missing") != 0 {
		t.Fatalf("groups %v %v", left, right)
	}
	last := func() dock.Layout { return layouts[len(layouts)-1] }
	ref.MovePanel("editor", dock.Target{Group: right, Before: "preview"})
	app.Settle()
	if g := last().Center.Children[1]; !slices.Equal(g.Panels, []string{"editor", "preview"}) || g.Active != 0 {
		t.Fatalf("moved before preview: %+v", last().Center)
	}
	if app.Find("id:input-editor").Text != "kept" {
		t.Error("a moved panel lost its state")
	}
	ref.MovePanel("notes", dock.Target{Group: right, NoActivate: true})
	app.Settle()
	if g := last().Center; len(g.Children) != 1 || !slices.Equal(g.Children[0].Panels, []string{"editor", "preview", "notes"}) || g.Children[0].Active != 0 {
		t.Fatalf("moved last without displaying it: %+v", g)
	}
	ref.SplitAt(right, "notes", core.PlaceBottom)
	app.Settle()
	if c := last().Center.Children[0]; c.Tabs || c.Axis != base.Vertical || c.Children[1].Panels[0] != "notes" {
		t.Fatalf("split below: %+v", c)
	}
	ref.MovePanel("files", dock.Target{Group: group(ref, "notes"), Side: core.PlaceRight, Size: 120})
	app.Settle()
	if c := last().Center.Children[0].Children[1]; c.Tabs || c.Axis != base.Horizontal || c.Sizes[1] != 120 || last().Left != nil && len(last().Left.Root.Panels) != 0 {
		t.Fatalf("split right of notes at 120: %+v, left %+v", c, last().Left)
	}
	ref.SelectTab(right, 1)
	app.Settle()
	if !app.Exists("id:panel-preview") || app.Exists("id:panel-editor") {
		t.Error("selecting the second tab did not display preview")
	}
	ref.RemovePanel("editor") // not closable, removed all the same
	app.Settle()
	if group(ref, "editor") != 0 || events[len(events)-1] != "remove editor" {
		t.Errorf("removing: events %q", events)
	}
	ref.AddPanel("terminal", dock.Bottom, 150)
	app.Settle()
	if b := last().Bottom; b == nil || b.Size != 150 || b.Root.Panels[0] != "terminal" {
		t.Fatalf("a new bottom dock: %+v", b)
	}
	ref.SetDockSize(dock.Bottom, 40)
	app.Settle()
	if b := last().Bottom; b.Size != base.PanelMinSize {
		t.Errorf("dock size %v, want at least the minimum", b.Size)
	}
	ref.AddPanel("preview", dock.Bottom, 0)
	app.Settle()
	if b := last().Bottom; !slices.Equal(b.Root.Panels, []string{"terminal", "preview"}) || group(ref, "preview") != group(ref, "terminal") {
		t.Errorf("a held panel added to a dock moves there: %+v", b.Root)
	}
}

func TestDockPanelsKeepTheirStateAcrossTheCompactPresentation(t *testing.T) {
	ref := new(dock.AreaRef)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return dock.Area{Ref: ref, TestID: "dock", Style: core.Style{FlexGrow: 1},
			Compact: func() bool { return cx.Env().Window().Width < 600 },
			DefaultLayout: dock.Layout{
				Center: dock.Tabs("editor"),
				Left:   &dock.Region{Root: dock.Tabs("files"), Size: 200},
			},
			RenderPanel: func(cx *core.Scope, key string) core.Node {
				return core.View{TestID: "panel-" + key, Style: core.Style{FlexGrow: 1},
					Children: []core.Node{base.Input{TestID: "input-" + key}}}
			},
		}
	}, nsgotest.Size(1000, 600), nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop}))
	app.Type("id:input-files", "kept")
	files := app.Find("id:panel-files").ID
	kept := func(when string) {
		t.Helper()
		if v := app.Find("id:panel-files"); v.ID != files || app.Find("id:input-files").Text != "kept" {
			t.Errorf("%s: the dock's panel was made again (%v) or lost its text %q", when, v.ID != files, app.Find("id:input-files").Text)
		}
	}
	app.Resize(390, 600)
	app.Settle()
	if app.Exists("id:panel-files") {
		t.Fatal("the dock shows at compact width")
	}
	ref.ToggleDock(dock.Left)
	app.Settle()
	app.Advance(300 * time.Millisecond)
	kept("in the drawer")
	ref.ToggleDock(dock.Left)
	app.Settle()
	app.Advance(300 * time.Millisecond)
	ref.ToggleDock(dock.Left)
	app.Settle()
	app.Advance(300 * time.Millisecond)
	kept("in the drawer again")
	app.Resize(1000, 600)
	app.Settle()
	kept("back at full width")
}

// group is the tab group holding key, 0 for none.
func group(ref *dock.AreaRef, key string) uint64 {
	g, _ := ref.GroupOf(key)
	return g
}

// zoomed is the zoomed tab group, 0 for none.
func zoomed(ref *dock.AreaRef) uint64 {
	g, _ := ref.ZoomedGroup()
	return g
}

// adjustableHandles returns every adjustable handle view under dock sorted by surface origin.
func adjustableHandles(app *nsgotest.App) []*nsgotest.View {
	var out []*nsgotest.View
	var walk func(*nsgotest.View)
	walk = func(v *nsgotest.View) {
		if v.Props.Role == core.RoleAdjustable {
			out = append(out, v)
		}
		for _, c := range v.Children {
			walk(c)
		}
	}
	walk(app.Find("id:dock"))
	slices.SortFunc(out, func(a, b *nsgotest.View) int {
		fa, fb := surface(a), surface(b)
		if fa.Origin.X != fb.Origin.X {
			if fa.Origin.X < fb.Origin.X {
				return -1
			}
			return 1
		}
		if fa.Origin.Y < fb.Origin.Y {
			return -1
		}
		if fa.Origin.Y > fb.Origin.Y {
			return 1
		}
		return 0
	})
	return out
}

func TestDockAreaReportsSplitDividerDragProgress(t *testing.T) {
	var drags []dock.DividerDrag
	var layouts []dock.Layout
	var order []string
	ref := new(dock.AreaRef)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		center := dock.Split(base.Horizontal, dock.Tabs("editor"), dock.Tabs("preview"), dock.Tabs("outline"))
		center.Sizes = []core.Points{300, 300, 200}
		return dock.Area{Ref: ref, TestID: "dock", Style: core.Style{Width: core.Pt(800), Height: core.Pt(600)},
			DefaultLayout: dock.Layout{Center: center},
			HandleLabel:   "Resize",
			RenderPanel: func(cx *core.Scope, key string) core.Node {
				return core.View{TestID: "panel-" + key, Style: core.Style{FlexGrow: 1}}
			},
			OnDividerDrag: func(d dock.DividerDrag) {
				order = append(order, "drag")
				drags = append(drags, dock.DividerDrag{
					Region: d.Region, ID: d.ID, Index: d.Index, Axis: d.Axis, Phase: d.Phase,
					Sizes: slices.Clone(d.Sizes),
				})
			},
			OnLayoutChange: func(l dock.Layout) {
				order = append(order, "layout")
				layouts = append(layouts, l)
			},
		}
	}, nsgotest.Size(800, 600), nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop}))

	splitID := ref.Layout().Center.ID
	handles := adjustableHandles(app)
	if len(handles) != 2 {
		t.Fatalf("got %d split handles, want 2", len(handles))
	}
	dockOrigin := surface(app.Find("id:dock")).Origin
	handlePoint := func(h *nsgotest.View) core.Point {
		c := center(surface(h))
		return core.Point{X: c.X - dockOrigin.X, Y: c.Y - dockOrigin.Y}
	}

	// Plain click on a split handle does not emit OnDividerDrag or OnLayoutChange.
	pt0 := handlePoint(handles[0])
	f := app.Touch("id:dock", pt0)
	f.Lift()
	if len(drags) != 0 || len(layouts) != 0 {
		t.Fatalf("plain click emitted drags=%+v layouts=%d, want none", drags, len(layouts))
	}

	// Dragging the first split divider emits live progress and commits once at drag end.
	f = app.Touch("id:dock", pt0)
	f.Move(core.Point{X: pt0.X + 40, Y: pt0.Y})
	if len(layouts) != 0 {
		t.Fatalf("OnLayoutChange fired mid-drag (%d times), want only at drag end", len(layouts))
	}
	if len(drags) != 1 || drags[0].Phase != core.GestureBegan {
		t.Fatalf("after first move: drags = %+v, want 1 GestureBegan", drags)
	}
	f.Move(core.Point{X: pt0.X + 80, Y: pt0.Y})
	if len(layouts) != 0 {
		t.Fatalf("OnLayoutChange fired on second move (%d times), want only at drag end", len(layouts))
	}
	if len(drags) != 2 || drags[1].Phase != core.GestureChanged {
		t.Fatalf("after second move: drags = %+v, want GestureChanged", drags)
	}
	f.Lift()

	if len(layouts) != 1 {
		t.Fatalf("got %d OnLayoutChange calls, want 1", len(layouts))
	}
	if len(drags) != 3 {
		t.Fatalf("got %d OnDividerDrag calls (%+v), want 3", len(drags), drags)
	}
	wantPhases := []core.GesturePhase{core.GestureBegan, core.GestureChanged, core.GestureEnded}
	wantSizes := [][]core.Points{{340, 260, 200}, {380, 220, 200}, {380, 220, 200}}
	for i := range drags {
		d := drags[i]
		if d.Region != dock.Center || d.ID != splitID || d.Index != 0 || d.Axis != base.Horizontal || d.Phase != wantPhases[i] || !slices.Equal(d.Sizes, wantSizes[i]) {
			t.Errorf("drag[%d] = %+v, want region=Center id=%d index=0 horizontal phase=%v sizes=%v",
				i, d, splitID, wantPhases[i], wantSizes[i])
		}
	}
	if !slices.Equal(layouts[0].Center.Sizes, []core.Points{380, 220, 200}) {
		t.Errorf("committed sizes = %v, want [380 220 200]", layouts[0].Center.Sizes)
	}
	if !slices.Equal(order, []string{"drag", "drag", "layout", "drag"}) {
		t.Errorf("callback order = %v, want [drag drag layout drag]", order)
	}

	// Dragging out and back to the starting size emits GestureEnded without OnLayoutChange.
	drags, layouts = nil, nil
	handles = adjustableHandles(app)
	pt1 := handlePoint(handles[1])
	f = app.Touch("id:dock", pt1)
	f.Move(core.Point{X: pt1.X - 30, Y: pt1.Y})
	f.Move(pt1)
	f.Lift()
	if len(layouts) != 0 {
		t.Errorf("dragging back to start fired OnLayoutChange %d times, want 0", len(layouts))
	}
	if len(drags) != 3 || drags[0].Index != 1 || drags[0].Phase != core.GestureBegan || drags[1].Phase != core.GestureChanged || drags[2].Phase != core.GestureEnded ||
		!slices.Equal(drags[2].Sizes, []core.Points{380, 220, 200}) {
		t.Errorf("round-trip drags = %+v, want index=1 began/changed/ended at [380 220 200]", drags)
	}

	// Escape during a split divider drag cancels cleanly without firing OnLayoutChange.
	drags, layouts = nil, nil
	f = app.Touch("id:dock", pt1)
	f.Move(core.Point{X: pt1.X - 50, Y: pt1.Y})
	app.Key("escape")
	f.Move(core.Point{X: pt1.X - 90, Y: pt1.Y})
	f.Lift()
	if len(layouts) != 0 {
		t.Errorf("Escape fired OnLayoutChange %d times, want 0", len(layouts))
	}
	if len(drags) != 2 || drags[0].Phase != core.GestureBegan || drags[1].Phase != core.GestureCancelled ||
		!slices.Equal(drags[1].Sizes, []core.Points{380, 220, 200}) {
		t.Errorf("escape drags = %+v, want began then cancelled at [380 220 200]", drags)
	}
}

func TestDockAreaReportsDockEdgeDividerDragProgress(t *testing.T) {
	var drags []dock.DividerDrag
	var layouts []dock.Layout
	var order []string
	ref := new(dock.AreaRef)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return dock.Area{Ref: ref, TestID: "dock", Style: core.Style{Width: core.Pt(1000), Height: core.Pt(600)},
			DefaultLayout: dock.Layout{
				Center: dock.Tabs("editor"),
				Left:   &dock.Region{Root: dock.Tabs("files"), Size: 200},
				Bottom: &dock.Region{Root: dock.Tabs("terminal"), Size: 150},
			},
			HandleLabel: "Resize",
			RenderPanel: func(cx *core.Scope, key string) core.Node {
				return core.View{TestID: "panel-" + key, Style: core.Style{FlexGrow: 1}}
			},
			OnDividerDrag: func(d dock.DividerDrag) {
				order = append(order, "drag")
				drags = append(drags, dock.DividerDrag{
					Region: d.Region, ID: d.ID, Index: d.Index, Axis: d.Axis, Phase: d.Phase,
					Sizes: slices.Clone(d.Sizes),
				})
			},
			OnLayoutChange: func(l dock.Layout) {
				order = append(order, "layout")
				layouts = append(layouts, l)
			},
		}
	}, nsgotest.Size(1000, 600), nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop}))

	findHandle := func(cursor core.Cursor) *nsgotest.View {
		for _, h := range adjustableHandles(app) {
			if h.Style.Cursor == cursor {
				return h
			}
		}
		t.Fatalf("no adjustable handle with cursor %v", cursor)
		return nil
	}
	dockOrigin := surface(app.Find("id:dock")).Origin
	handlePoint := func(h *nsgotest.View) core.Point {
		c := center(surface(h))
		return core.Point{X: c.X - dockOrigin.X, Y: c.Y - dockOrigin.Y}
	}

	// Plain click on left dock edge handle emits nothing.
	leftPt := handlePoint(findHandle(core.CursorColResize))
	f := app.Touch("id:dock", leftPt)
	f.Lift()
	if len(drags) != 0 || len(layouts) != 0 {
		t.Fatalf("plain click on dock edge emitted drags=%+v layouts=%d, want none", drags, len(layouts))
	}

	// Dragging left dock edge emits live progress and commits once at drag end.
	f = app.Touch("id:dock", leftPt)
	f.Move(core.Point{X: leftPt.X + 30, Y: leftPt.Y})
	if len(layouts) != 0 {
		t.Fatalf("OnLayoutChange fired mid-drag on dock edge")
	}
	f.Move(core.Point{X: leftPt.X + 60, Y: leftPt.Y})
	f.Lift()
	if len(layouts) != 1 || layouts[0].Left.Size != 260 {
		t.Fatalf("left dock layouts = %+v, want one commit at 260", layouts)
	}
	wantLeft := []dock.DividerDrag{
		{Region: dock.Left, ID: 0, Index: 0, Axis: base.Horizontal, Phase: core.GestureBegan, Sizes: []core.Points{230}},
		{Region: dock.Left, ID: 0, Index: 0, Axis: base.Horizontal, Phase: core.GestureChanged, Sizes: []core.Points{260}},
		{Region: dock.Left, ID: 0, Index: 0, Axis: base.Horizontal, Phase: core.GestureEnded, Sizes: []core.Points{260}},
	}
	if len(drags) != len(wantLeft) {
		t.Fatalf("left dock drags = %+v, want %+v", drags, wantLeft)
	}
	for i, w := range wantLeft {
		if drags[i].Region != w.Region || drags[i].ID != w.ID || drags[i].Index != w.Index || drags[i].Axis != w.Axis ||
			drags[i].Phase != w.Phase || !slices.Equal(drags[i].Sizes, w.Sizes) {
			t.Errorf("left drag[%d] = %+v, want %+v", i, drags[i], w)
		}
	}
	if !slices.Equal(order, []string{"drag", "drag", "layout", "drag"}) {
		t.Errorf("callback order = %v, want [drag drag layout drag]", order)
	}

	// Dragging bottom dock edge upward grows it vertically.
	drags, layouts = nil, nil
	bottomPt := handlePoint(findHandle(core.CursorRowResize))
	f = app.Touch("id:dock", bottomPt)
	f.Move(core.Point{X: bottomPt.X, Y: bottomPt.Y - 25})
	f.Move(core.Point{X: bottomPt.X, Y: bottomPt.Y - 50})
	f.Lift()
	if len(layouts) != 1 || layouts[0].Bottom.Size != 200 {
		t.Fatalf("bottom dock layouts = %+v, want one commit at 200", layouts)
	}
	if len(drags) != 3 || drags[0].Region != dock.Bottom || drags[0].Axis != base.Vertical ||
		!slices.Equal(drags[0].Sizes, []core.Points{175}) || !slices.Equal(drags[1].Sizes, []core.Points{200}) ||
		drags[2].Phase != core.GestureEnded || !slices.Equal(drags[2].Sizes, []core.Points{200}) {
		t.Errorf("bottom dock drags = %+v", drags)
	}

	// Dragging left dock edge out and back to its starting size still emits GestureEnded without OnLayoutChange.
	drags, layouts = nil, nil
	leftPt = handlePoint(findHandle(core.CursorColResize))
	f = app.Touch("id:dock", leftPt)
	f.Move(core.Point{X: leftPt.X + 40, Y: leftPt.Y})
	f.Move(leftPt)
	f.Lift()
	if len(layouts) != 0 {
		t.Errorf("round-trip dock drag fired OnLayoutChange %d times, want 0", len(layouts))
	}
	if len(drags) != 3 || drags[0].Phase != core.GestureBegan || drags[1].Phase != core.GestureChanged ||
		drags[2].Phase != core.GestureEnded || !slices.Equal(drags[2].Sizes, []core.Points{260}) {
		t.Errorf("round-trip dock drags = %+v", drags)
	}
}

func TestDockAreaCancelsActiveDividerDragOnUnmount(t *testing.T) {
	var drags []dock.DividerDrag
	var compact *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		compact = core.NewSignal(cx, false)
		return dock.Area{TestID: "dock", Style: core.Style{Width: core.Pt(800), Height: core.Pt(600)},
			Compact: compact.Get,
			DefaultLayout: dock.Layout{
				Center: dock.Tabs("editor"),
				Left:   &dock.Region{Root: dock.Tabs("files"), Size: 200},
			},
			HandleLabel: "Resize",
			RenderPanel: func(cx *core.Scope, key string) core.Node {
				return core.View{TestID: "panel-" + key, Style: core.Style{FlexGrow: 1}}
			},
			OnDividerDrag: func(d dock.DividerDrag) {
				drags = append(drags, dock.DividerDrag{
					Region: d.Region, ID: d.ID, Index: d.Index, Axis: d.Axis, Phase: d.Phase,
					Sizes: slices.Clone(d.Sizes),
				})
			},
		}
	}, nsgotest.Size(800, 600), nsgotest.Environment(core.Environment{Idiom: core.IdiomDesktop}))

	handles := adjustableHandles(app)
	if len(handles) != 1 {
		t.Fatalf("got %d handles, want 1", len(handles))
	}
	dockOrigin := surface(app.Find("id:dock")).Origin
	c := center(surface(handles[0]))
	pt := core.Point{X: c.X - dockOrigin.X, Y: c.Y - dockOrigin.Y}
	f := app.Touch("id:dock", pt)
	f.Move(core.Point{X: pt.X + 30, Y: pt.Y})
	if len(drags) != 1 || drags[0].Phase != core.GestureBegan {
		t.Fatalf("before unmount: drags = %+v", drags)
	}
	// Switching to compact presentation unmounts the full dock view mid-drag.
	compact.Set(true)
	app.Settle()
	f.Lift()
	if len(drags) != 2 || drags[1].Region != dock.Left || drags[1].Phase != core.GestureCancelled || !slices.Equal(drags[1].Sizes, []core.Points{200}) {
		t.Fatalf("after unmount: drags = %+v, want GestureCancelled at [200]", drags)
	}
}

func TestDockOpenedInTheTurnAreaBecomesCompactIsPresented(t *testing.T) {
	var events []string
	var narrow *core.Signal[bool]
	var layout *core.Signal[dock.Layout]
	ref := new(dock.AreaRef)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		narrow = core.NewSignal(cx, false)
		layout = core.NewSignalFunc(cx, dock.Layout{
			Center: dock.Split(base.Horizontal, dock.Tabs("a", "b"), dock.Tabs("c")),
			Left:   &dock.Region{Root: dock.Tabs("files"), Size: 200, Closed: true},
		}, nil)
		leftOpen := func() bool {
			l := layout.Get()
			return l.Left != nil && !l.Left.Closed
		}
		return core.View{
			Style: core.Style{Width: core.Pt(800), Height: core.Pt(600)},
			Children: []core.Node{
				dock.Area{
					Ref:            ref,
					TestID:         "dock",
					Style:          core.Style{FlexGrow: 1},
					Layout:         layout.Get,
					Compact:        func() bool { return narrow.Get() || leftOpen() },
					OnLayoutChange: func(next dock.Layout) { layout.Set(next) },
					OnDockOpenChange: func(p dock.Placement, open bool) {
						events = append(events, p.String()+map[bool]string{true: " open", false: " closed"}[open])
					},
					RenderPanel: func(cx *core.Scope, key string) core.Node {
						return core.View{TestID: "panel-" + key, Style: core.Style{FlexGrow: 1},
							Children: []core.Node{core.Text{Content: "Panel " + key}}}
					},
				},
				core.View{
					TestID:  "open-left",
					Style:   core.Style{Width: core.Pt(20), Height: core.Pt(20)},
					OnPress: func(core.PressEvent) { ref.SetDockOpen(dock.Left, true) },
				},
			},
		}
	}, nsgotest.Size(800, 600), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))

	if app.Exists("id:panel-files") {
		t.Fatal("closed left dock should not show initially")
	}
	// Opening the left dock makes Compact true in the same turn: the drawer
	// presents immediately on the first press.
	app.Press("id:open-left")
	app.Advance(300 * time.Millisecond)
	if !app.Exists("id:panel-files") {
		t.Fatal("dock opened in the turn the area became compact did not present")
	}
	if !slices.Contains(events, "left open") {
		t.Errorf("events = %q, want left open", events)
	}
}

func TestDockBecomingCompactWithoutSameTurnOpenPresentsNothing(t *testing.T) {
	var narrow *core.Signal[bool]
	ref := new(dock.AreaRef)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		narrow = core.NewSignal(cx, false)
		return dock.Area{
			Ref:     ref,
			TestID:  "dock",
			Style:   core.Style{Width: core.Pt(800), Height: core.Pt(600)},
			Compact: narrow.Get,
			DefaultLayout: dock.Layout{
				Center: dock.Split(base.Horizontal, dock.Tabs("a", "b"), dock.Tabs("c")),
				Left:   &dock.Region{Root: dock.Tabs("files"), Size: 200, Closed: true},
			},
			RenderPanel: func(cx *core.Scope, key string) core.Node {
				return core.View{TestID: "panel-" + key, Style: core.Style{FlexGrow: 1}}
			},
		}
	}, nsgotest.Size(800, 600), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))

	// Open the left dock in full presentation in turn 1 (compact stays false).
	ref.SetDockOpen(dock.Left, true)
	app.Settle()
	if !app.Exists("id:panel-files") {
		t.Fatal("left dock should show in full presentation")
	}
	// Becoming compact on a later turn presents no dock.
	narrow.Set(true)
	app.Settle()
	app.Advance(300 * time.Millisecond)
	if app.Exists("id:panel-files") || app.Exists("id:panel-c") {
		t.Fatal("entering compact on a later turn should hide the dock and collapse center")
	}
	// Present the drawer in compact, leave compact, then re-enter compact:
	// leaving compact resets presented so re-entering presents nothing.
	ref.SetDockOpen(dock.Left, true)
	app.Settle()
	app.Advance(300 * time.Millisecond)
	if !app.Exists("id:panel-files") {
		t.Fatal("drawer should open in compact")
	}
	narrow.Set(false)
	app.Settle()
	narrow.Set(true)
	app.Settle()
	app.Advance(300 * time.Millisecond)
	if app.Exists("id:panel-files") {
		t.Fatal("re-entering compact should not re-present a previously open drawer")
	}
}

func TestDockEscapeCancelsTabDrag(t *testing.T) {
	var layouts []dock.Layout
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return dock.Area{
			TestID: "dock",
			Style:  core.Style{Width: core.Pt(1000), Height: core.Pt(600)},
			DefaultLayout: dock.Layout{
				Center: dock.Split(base.Horizontal, dock.Tabs("a", "b"), dock.Tabs("c")),
			},
			RenderTab: func(cx *core.Scope, tab dock.Tab) core.Node {
				return core.View{TestID: "tab-" + tab.Key, Style: core.Style{Width: core.Pt(80), Height: core.Pt(24)},
					Children: []core.Node{core.Text{Content: tab.Key}}}
			},
			RenderPanel: func(cx *core.Scope, key string) core.Node {
				return core.View{TestID: "panel-" + key, Style: core.Style{FlexGrow: 1},
					Children: []core.Node{base.Input{TestID: "input-" + key}}}
			},
			RenderDropIndicator: func(cx *core.Scope, d dock.DropIndicator) core.Node {
				return core.View{TestID: "drop-indicator", Style: core.Style{FlexGrow: 1}}
			},
			OnLayoutChange: func(l dock.Layout) { layouts = append(layouts, l) },
		}
	}, nsgotest.Size(1000, 600), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))

	// Focus a text input to verify Escape still cancels a tab drag (KeyAlways).
	app.Focus("id:input-a")

	tabA := center(surface(app.Find("id:tab-a")))
	panelC := center(surface(app.Find("id:panel-c")))
	f := app.Touch("id:dock", tabA)
	f.Move(core.Point{X: tabA.X + 10, Y: tabA.Y})
	f.Move(panelC)
	if !app.Exists("id:drop-indicator") {
		t.Fatal("drop indicator did not appear during tab drag")
	}

	app.Key("escape")
	if app.Exists("id:drop-indicator") {
		t.Fatal("Escape did not clear the drop indicator")
	}
	// Further pointer moves and release move nothing.
	f.Move(core.Point{X: panelC.X + 10, Y: panelC.Y})
	f.Lift()
	if len(layouts) != 0 {
		t.Fatalf("cancelled tab drag changed layout %d times, want 0", len(layouts))
	}

	// A subsequent drag drops as usual.
	app.Drag("id:tab-a", core.Point{X: 10}, core.Point{X: panelC.X - tabA.X, Y: panelC.Y - tabA.Y})
	if len(layouts) != 1 || !slices.Equal(layouts[0].Center.Children[1].Panels, []string{"c", "a"}) {
		t.Fatalf("subsequent drag failed: layouts = %+v", layouts)
	}
}

func TestDockEscapeInCompactDrawerCancelsDragBeforeDismissing(t *testing.T) {
	var layouts []dock.Layout
	ref := new(dock.AreaRef)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return dock.Area{
			Ref:     ref,
			TestID:  "dock",
			Style:   core.Style{Width: core.Pt(400), Height: core.Pt(600)},
			Compact: func() bool { return true },
			DefaultLayout: dock.Layout{
				Center: dock.Split(base.Horizontal, dock.Tabs("a", "b"), dock.Tabs("c")),
				Left:   &dock.Region{Root: dock.Tabs("files", "search"), Size: 240},
			},
			DrawerStyle: core.Style{Width: core.Pt(240)},
			RenderTab: func(cx *core.Scope, tab dock.Tab) core.Node {
				return core.View{TestID: "tab-" + tab.Key, Style: core.Style{Width: core.Pt(80), Height: core.Pt(24)},
					Children: []core.Node{core.Text{Content: tab.Key}}}
			},
			RenderPanel: func(cx *core.Scope, key string) core.Node {
				return core.View{TestID: "panel-" + key, Style: core.Style{FlexGrow: 1}}
			},
			RenderDropIndicator: func(cx *core.Scope, d dock.DropIndicator) core.Node {
				return core.View{TestID: "drop-indicator", Style: core.Style{FlexGrow: 1}}
			},
			OnLayoutChange: func(l dock.Layout) { layouts = append(layouts, l) },
		}
	}, nsgotest.Size(400, 600), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))

	// Without a drag, Escape dismisses the drawer.
	ref.ToggleDock(dock.Left)
	app.Settle()
	app.Advance(300 * time.Millisecond)
	if !app.Exists("id:panel-files") {
		t.Fatal("left drawer did not open")
	}
	app.Key("escape")
	app.Advance(300 * time.Millisecond)
	if app.Exists("id:panel-files") {
		t.Fatal("Escape without a drag did not dismiss the drawer")
	}

	// Reopen drawer; during a drag of its tab, Escape cancels the drag and keeps the drawer open.
	ref.ToggleDock(dock.Left)
	app.Settle()
	app.Advance(300 * time.Millisecond)
	tabFiles := center(surface(app.Find("id:tab-files")))
	tabSearch := center(surface(app.Find("id:tab-search")))
	f := app.Touch("id:dock", tabFiles)
	f.Move(core.Point{X: tabFiles.X + 10, Y: tabFiles.Y})
	f.Move(core.Point{X: tabSearch.X + 20, Y: tabSearch.Y})
	if !app.Exists("id:drop-indicator") {
		t.Fatal("drop indicator did not appear while dragging drawer tab")
	}
	app.Key("escape")
	app.Advance(300 * time.Millisecond)
	f.Lift()
	if app.Exists("id:drop-indicator") {
		t.Fatal("Escape did not cancel the drawer tab drag")
	}
	if !app.Exists("id:panel-files") {
		t.Fatal("Escape during a tab drag dismissed the compact drawer")
	}
	if len(layouts) != 0 {
		t.Fatalf("cancelled drawer tab drag mutated layout: %+v", layouts)
	}

	// Back during a drawer tab drag also cancels the drag and keeps the drawer open.
	f = app.Touch("id:dock", tabFiles)
	f.Move(core.Point{X: tabFiles.X + 10, Y: tabFiles.Y})
	f.Move(core.Point{X: tabSearch.X + 20, Y: tabSearch.Y})
	app.Back()
	app.Advance(300 * time.Millisecond)
	f.Lift()
	if !app.Exists("id:panel-files") || len(layouts) != 0 {
		t.Fatal("Back during a tab drag dismissed the drawer or mutated layout")
	}

	// Now with no drag running, Escape dismisses the drawer again.
	app.Key("escape")
	app.Advance(300 * time.Millisecond)
	if app.Exists("id:panel-files") {
		t.Fatal("Escape after cancelled drag did not dismiss the drawer")
	}
}

func TestDockTabReleasedOutsideWindowIsReported(t *testing.T) {
	type outsideReport struct {
		key string
		pt  core.Point
		ok  bool
	}
	startWith := func(env core.Environment, inModal bool) (*nsgotest.App, *[]outsideReport, *[]dock.Layout) {
		var reports []outsideReport
		var layouts []dock.Layout
		area := func(cx *core.Scope) core.Node {
			return dock.Area{
				TestID: "dock",
				Style:  core.Style{Width: core.Pt(800), Height: core.Pt(400)},
				DefaultLayout: dock.Layout{
					Center: dock.Split(base.Horizontal, dock.Tabs("a", "b"), dock.Tabs("c")),
				},
				RenderTab: func(cx *core.Scope, tab dock.Tab) core.Node {
					return core.View{TestID: "tab-" + tab.Key, Style: core.Style{Width: core.Pt(80), Height: core.Pt(24)},
						Children: []core.Node{core.Text{Content: tab.Key}}}
				},
				RenderPanel: func(cx *core.Scope, key string) core.Node {
					return core.View{TestID: "panel-" + key, Style: core.Style{FlexGrow: 1}}
				},
				OnLayoutChange: func(l dock.Layout) { layouts = append(layouts, l) },
				OnPanelDropOutside: func(key string, pt core.Point, ok bool) {
					reports = append(reports, outsideReport{key: key, pt: pt, ok: ok})
				},
			}
		}
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			if inModal {
				return core.View{
					Style: core.Style{Width: core.Pt(1000), Height: core.Pt(600)},
					Children: []core.Node{
						core.Modal{Children: []core.Node{area(cx)}},
					},
				}
			}
			return core.View{
				Style:    core.Style{Width: core.Pt(1000), Height: core.Pt(600)},
				Children: []core.Node{area(cx)},
			}
		}, nsgotest.Size(1000, 600), nsgotest.Environment(env))
		return app, &reports, &layouts
	}

	// macOS with a 28pt title bar over 1000x600 content at window origin (100, 50).
	macApp, macReports, macLayouts := startWith(core.Environment{
		OS:          core.OSMacOS,
		Idiom:       core.IdiomDesktop,
		WindowFrame: core.WindowFrame{X: 100, Y: 50, Width: 1000, Height: 628, Move: true},
	}, false)
	tabA := center(surface(macApp.Find("id:tab-a")))
	// Release past left edge (-20, 120): screenPoint = (100 - 20, 50 + 28 + 120) = (80, 198).
	macApp.Drag("id:tab-a", core.Point{X: 10}, core.Point{X: -20 - tabA.X, Y: 120 - tabA.Y})
	// Release past bottom edge (500, 640): screenPoint = (600, 718).
	tabB := center(surface(macApp.Find("id:tab-b")))
	macApp.Drag("id:tab-b", core.Point{X: 10}, core.Point{X: 500 - tabB.X, Y: 640 - tabB.Y})
	// Release inside window below the 400pt-tall area (500, 520): silent.
	macApp.Drag("id:tab-a", core.Point{X: 10}, core.Point{X: 500 - tabA.X, Y: 520 - tabA.Y})
	// Drag outside, cancel with Escape, then lift: silent.
	f := macApp.Touch("id:dock", tabA)
	f.Move(core.Point{X: tabA.X + 10, Y: tabA.Y})
	f.Move(core.Point{X: -30, Y: 100})
	macApp.Key("escape")
	f.Lift()

	if len(*macLayouts) != 0 {
		t.Fatalf("outside drops mutated layout: %+v", *macLayouts)
	}
	wantMac := []outsideReport{
		{key: "a", pt: core.Point{X: 80, Y: 198}, ok: true},
		{key: "b", pt: core.Point{X: 600, Y: 718}, ok: true},
	}
	if !slices.Equal(*macReports, wantMac) {
		t.Fatalf("macOS outside reports = %+v, want %+v", *macReports, wantMac)
	}

	// Windows with 8pt side/bottom borders and 31pt title bar: origin offset (+8, +31).
	winApp, winReports, _ := startWith(core.Environment{
		OS:          core.OSWindows,
		Idiom:       core.IdiomDesktop,
		WindowFrame: core.WindowFrame{X: 200, Y: 100, Width: 1016, Height: 639, Move: true},
	}, false)
	tabA = center(surface(winApp.Find("id:tab-a")))
	winApp.Drag("id:tab-a", core.Point{X: 10}, core.Point{X: -10 - tabA.X, Y: 200 - tabA.Y})
	wantWin := []outsideReport{{key: "a", pt: core.Point{X: 198, Y: 331}, ok: true}}
	if !slices.Equal(*winReports, wantWin) {
		t.Fatalf("Windows outside reports = %+v, want %+v", *winReports, wantWin)
	}

	// Linux Wayland (Move == false) reports the drop with ok == false.
	waylandApp, waylandReports, _ := startWith(core.Environment{
		OS:    core.OSLinux,
		Idiom: core.IdiomDesktop,
	}, false)
	tabA = center(surface(waylandApp.Find("id:tab-a")))
	waylandApp.Drag("id:tab-a", core.Point{X: 10}, core.Point{X: -10 - tabA.X, Y: 100 - tabA.Y})
	wantWayland := []outsideReport{{key: "a", ok: false}}
	if !slices.Equal(*waylandReports, wantWayland) {
		t.Fatalf("Linux Wayland outside reports = %+v, want %+v", *waylandReports, wantWayland)
	}

	// Linux X11 (Move == true) reports screen coordinates.
	x11App, x11Reports, _ := startWith(core.Environment{
		OS:          core.OSLinux,
		Idiom:       core.IdiomDesktop,
		WindowFrame: core.WindowFrame{X: 40, Y: 60, Width: 1000, Height: 600, Move: true},
	}, false)
	tabA = center(surface(x11App.Find("id:tab-a")))
	x11App.Drag("id:tab-a", core.Point{X: 10}, core.Point{X: -15 - tabA.X, Y: 80 - tabA.Y})
	wantX11 := []outsideReport{{key: "a", pt: core.Point{X: 25, Y: 140}, ok: true}}
	if !slices.Equal(*x11Reports, wantX11) {
		t.Fatalf("Linux X11 outside reports = %+v, want %+v", *x11Reports, wantX11)
	}

	// Terminal (Simulated == true) and Web report nothing.
	for _, tc := range []struct {
		name string
		env  core.Environment
	}{
		{"terminal", core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, Simulated: true}},
		{"web", core.Environment{OS: core.OSWeb, Idiom: core.IdiomDesktop}},
	} {
		a, rep, _ := startWith(tc.env, false)
		pt := center(surface(a.Find("id:tab-a")))
		a.Drag("id:tab-a", core.Point{X: 10}, core.Point{X: -20 - pt.X, Y: 100 - pt.Y})
		if len(*rep) != 0 {
			t.Errorf("%s reported outside drop %+v, want none", tc.name, *rep)
		}
	}

	// Inside a Modal reports nothing.
	modalApp, modalReports, _ := startWith(core.Environment{
		OS:          core.OSMacOS,
		Idiom:       core.IdiomDesktop,
		WindowFrame: core.WindowFrame{X: 100, Y: 50, Width: 1000, Height: 600, Move: true},
	}, true)
	tabA = center(surface(modalApp.Find("id:tab-a")))
	modalApp.Drag("id:tab-a", core.Point{X: 10}, core.Point{X: -20 - tabA.X, Y: 100 - tabA.Y})
	if len(*modalReports) != 0 {
		t.Fatalf("modal area reported outside drop %+v, want none", *modalReports)
	}
}

func TestDockCompactDrawerAndBackdropStayInsideAreaFrame(t *testing.T) {
	sidebarPresses := 0
	var sidebarW *core.Signal[core.Points]
	ref := new(dock.AreaRef)
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		sidebarW = core.NewSignal(cx, core.Points(200))
		return core.View{
			Style: core.Style{Width: core.Pt(600), Height: core.Pt(500)},
			Children: []core.Node{
				core.View{Style: core.Style{Height: core.Pt(40)}},
				core.View{
					Style: core.Style{Direction: core.Row, Height: core.Pt(300)},
					Children: []core.Node{
						core.View{
							TestID:    "sidebar",
							StyleFunc: func() core.Style { return core.Style{Width: core.Pt(sidebarW.Get()), Height: core.Pt(300)} },
							OnPress:   func(core.PressEvent) { sidebarPresses++ },
						},
						core.View{
							Style: core.Style{Width: core.Pt(300), Height: core.Pt(300)},
							Children: []core.Node{
								dock.Area{
									Ref:         ref,
									TestID:      "dock",
									Style:       core.Style{Width: core.Pt(300), Height: core.Pt(300)},
									Compact:     func() bool { return true },
									DrawerStyle: core.Style{Width: core.Pt(160)},
									SheetStyle:  core.Style{Height: core.Pt(120)},
									DefaultLayout: dock.Layout{
										Center: dock.Tabs("editor"),
										Left:   &dock.Region{Root: dock.Tabs("files"), Size: 160},
										Bottom: &dock.Region{Root: dock.Tabs("terminal"), Size: 120},
									},
									RenderPanel: func(cx *core.Scope, key string) core.Node {
										return core.View{TestID: "panel-" + key, Style: core.Style{FlexGrow: 1}}
									},
								},
							},
						},
					},
				},
			},
		}
	}, nsgotest.Size(600, 500), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))

	ref.ToggleDock(dock.Left)
	app.Settle()
	app.Advance(300 * time.Millisecond)

	filesBox := surface(app.Find("id:panel-files"))
	if filesBox.Origin.X < 200 || filesBox.Origin.Y < 40 || filesBox.Origin.X+filesBox.Size.Width > 500 || filesBox.Origin.Y+filesBox.Size.Height > 340 {
		t.Fatalf("drawer panel bounds = %+v, want inside area frame [200..500, 40..340]", filesBox)
	}

	// Pressing the sidebar reaches it and does not dismiss the drawer.
	app.Press("id:sidebar")
	app.Advance(300 * time.Millisecond)
	if sidebarPresses != 1 {
		t.Fatalf("sidebar presses = %d, want 1", sidebarPresses)
	}
	if !app.Exists("id:panel-files") {
		t.Fatal("pressing sidebar outside the area dismissed the drawer")
	}

	// Moving the area via its ancestor updates the drawer's frame in the same commit.
	sidebarW.Set(120)
	app.Settle()
	movedBox := surface(app.Find("id:panel-files"))
	if movedBox.Origin.X < 120 || movedBox.Origin.X >= 140 {
		t.Fatalf("moved drawer panel bounds = %+v, want Origin.X at area's new left edge 120", movedBox)
	}

	// Pressing the backdrop inside the area (to the right of the 160pt drawer) dismisses it.
	app.PressAt("id:dock", core.Point{X: 260, Y: 150})
	app.Advance(300 * time.Millisecond)
	if app.Exists("id:panel-files") {
		t.Fatal("pressing the backdrop inside the area did not dismiss the drawer")
	}

	// Bottom sheet stays inside the area frame and accounts for the area's 160pt bottom offset on keyboard lift.
	ref.ToggleDock(dock.Bottom)
	app.Settle()
	app.Advance(300 * time.Millisecond)
	termBox := surface(app.Find("id:panel-terminal"))
	if termBox.Origin.X < 120 || termBox.Origin.Y+termBox.Size.Height > 340 {
		t.Fatalf("bottom sheet panel bounds = %+v, want inside area frame [120..420, 40..340]", termBox)
	}
	// A 100pt keyboard is below the area's bottom edge (160pt above window bottom), so sheet does not move.
	app.SetEnvironment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, KeyboardHeight: 100})
	app.Settle()
	if got := surface(app.Find("id:panel-terminal")); got != termBox {
		t.Fatalf("sheet moved under non-overlapping 100pt keyboard: got %+v, want %+v", got, termBox)
	}
	// A 260pt keyboard overlaps the area by 100pt (260 - 160), lifting the sheet by 100pt.
	app.SetEnvironment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, KeyboardHeight: 260})
	app.Settle()
	lifted := surface(app.Find("id:panel-terminal"))
	if lifted.Origin.Y != termBox.Origin.Y-100 {
		t.Fatalf("sheet Y with 260pt keyboard = %v, want %v (lifted by 100pt)", lifted.Origin.Y, termBox.Origin.Y-100)
	}
}

func TestDockControlledLayoutKeepsContainerIDsAndRefillsEmptyCenter(t *testing.T) {
	var layout *core.Signal[dock.Layout]
	ref := new(dock.AreaRef)
	written := func(firstWidth core.Points) dock.Layout {
		center := dock.Split(base.Horizontal, dock.Tabs("a", "b"), dock.Tabs("c"))
		center.Sizes = []core.Points{firstWidth, 0}
		return dock.Layout{Center: center}
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		layout = core.NewSignalFunc(cx, written(400), nil)
		return dock.Area{
			Ref:            ref,
			TestID:         "dock",
			Style:          core.Style{Width: core.Pt(1000), Height: core.Pt(600)},
			Layout:         layout.Get,
			OnLayoutChange: func(next dock.Layout) { layout.Set(next) },
			RenderPanel: func(cx *core.Scope, key string) core.Node {
				return core.View{TestID: "panel-" + key, Style: core.Style{FlexGrow: 1},
					Children: []core.Node{base.Input{TestID: "input-" + key}}}
			},
			RenderEmpty: func(cx *core.Scope) core.Node {
				return core.Text{TestID: "empty-center", Content: "Empty Center"}
			},
		}
	}, nsgotest.Size(1000, 600), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))

	app.Type("id:input-a", "kept")
	groupA := group(ref, "a")
	groupC := group(ref, "c")
	if groupA == 0 || groupC == 0 || groupA == groupC {
		t.Fatalf("initial groups = %d, %d", groupA, groupC)
	}
	ref.ToggleZoom(groupA)
	app.Settle()

	// App passes a freshly written layout with no IDs and a new slot width.
	layout.Set(written(300))
	app.Settle()
	if got := group(ref, "a"); got != groupA {
		t.Errorf("GroupOf(a) = %d, want %d preserved", got, groupA)
	}
	if got := group(ref, "c"); got != groupC {
		t.Errorf("GroupOf(c) = %d, want %d preserved", got, groupC)
	}
	if got := zoomed(ref); got != groupA {
		t.Errorf("zoomed group = %d, want %d preserved", got, groupA)
	}
	if got := app.Find("id:input-a").Text; got != "kept" {
		t.Errorf("input-a text = %q, want kept", got)
	}

	// Emptying the center shows RenderEmpty, and writing panels back renders them again.
	ref.ToggleZoom(0)
	ref.RemovePanel("a")
	ref.RemovePanel("b")
	ref.RemovePanel("c")
	app.Settle()
	if !app.Exists("id:empty-center") {
		t.Fatal("empty center did not render RenderEmpty")
	}
	layout.Set(written(300))
	app.Settle()
	if app.Exists("id:empty-center") || !app.Exists("id:panel-a") {
		t.Fatal("refilled center did not render panels again")
	}
	app.Press("label:b")
	app.Type("id:input-b", "typed")
	if got := app.Find("id:input-b").Text; got != "typed" {
		t.Errorf("input-b text = %q, want typed", got)
	}
}

func TestDockTabDragCancelsPendingPress(t *testing.T) {
	ref := new(dock.AreaRef)
	outerPresses := 0
	var activeChanges []string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.View{
			TestID:  "host",
			Style:   core.Style{Width: core.Pt(600), Height: core.Pt(400)},
			OnPress: func(core.PressEvent) { outerPresses++ },
			Children: []core.Node{
				dock.Area{
					TestID: "dock",
					Ref:    ref,
					Style:  core.Style{FlexGrow: 1},
					DefaultLayout: dock.Layout{
						Center: dock.Tabs("a", "b"),
					},
					RenderPanel: func(_ *core.Scope, key string) core.Node {
						return core.View{TestID: "panel-" + key, Style: core.Style{FlexGrow: 1}}
					},
					OnPanelActiveChange: func(key string, on bool) {
						if on {
							activeChanges = append(activeChanges, key)
						}
					},
				},
			},
		}
	}, nsgotest.Size(600, 400), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))

	activePanel := func() string {
		g := ref.Layout().Center
		for len(g.Panels) == 0 && len(g.Children) > 0 {
			g = g.Children[0]
		}
		return g.Panels[g.Active]
	}

	// Dragging inactive tab "b" past drag slop, cancelling with Escape, and lifting back over tab "b"
	// must not fire tab "b"'s OnPress or the enclosing host's OnPress.
	tabB := app.Find("label:b")
	mid := core.Point{X: tabB.Frame.Size.Width / 2, Y: tabB.Frame.Size.Height / 2}
	f := app.Touch("label:b", mid)
	f.Move(core.Point{X: mid.X + 25, Y: mid.Y})
	app.Key("escape")
	f.Move(mid)
	f.Lift()
	if got := activePanel(); got != "a" {
		t.Fatalf("cancelled drag of tab b activated %q via OnPress, want \"a\"", got)
	}
	if outerPresses != 0 || len(activeChanges) != 0 {
		t.Fatalf("cancelled drag leaked events: outerPresses=%d activeChanges=%v, want 0/[]", outerPresses, activeChanges)
	}

	// Plain click on tab "b" still activates it normally.
	app.Press("label:b")
	if got := activePanel(); got != "b" {
		t.Fatalf("plain click on tab b: active panel = %q, want \"b\"", got)
	}
}

func TestDockAreaHandleStateFeedbackAcrossSplitAndDockDividers(t *testing.T) {
	idleLine := core.RGB(0x444444)
	hoverLine := core.RGB(0x888888)
	pressLine := core.RGB(0x2266cc)
	dragLine := core.RGB(0x0088ff)

	idleThumb := core.RGB(0x555555)
	hoverThumb := core.RGB(0x999999)
	pressThumb := core.RGB(0x3377dd)
	dragThumb := core.RGB(0x11aaff)

	var states []dock.Handle
	var rendered []dock.Handle
	var drags []dock.DividerDrag
	var layouts []dock.Layout
	ref := new(dock.AreaRef)

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		center := dock.Split(base.Horizontal, dock.Tabs("editor"), dock.Tabs("preview"), dock.Tabs("outline"))
		center.Sizes = []core.Points{250, 250, 200}
		return dock.Area{
			Ref:         ref,
			TestID:      "dock",
			Style:       core.Style{Width: core.Pt(900), Height: core.Pt(600)},
			HandleLabel: "Resize",
			DefaultLayout: dock.Layout{
				Center: center,
				Left:   &dock.Region{Root: dock.Tabs("files"), Size: 200},
				Bottom: &dock.Region{Root: dock.Tabs("terminal"), Size: 150},
			},
			HandleStyle: core.Style{Background: idleLine},
			HandleStyleOf: func(h dock.Handle) core.Style {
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
			HandleThumbStyleOf: func(h dock.Handle) core.Style {
				c := idleThumb
				switch h.State {
				case base.HandleHovered:
					c = hoverThumb
				case base.HandlePressed:
					c = pressThumb
				case base.HandleDragging:
					c = dragThumb
				}
				return core.Style{Width: core.Pt(3), Height: core.Pt(24), Background: c}
			},
			RenderHandle: func(_ *core.Scope, h dock.Handle) core.Node {
				rendered = append(rendered, h)
				return core.View{
					TestID: fmt.Sprintf("grip-%s-%d-%d-%s", h.Region, h.ID, h.Index, h.State),
					Style:  core.Style{Width: core.Pt(1), Height: core.Pt(6)},
				}
			},
			OnHandleStateChange: func(h dock.Handle) {
				states = append(states, h)
			},
			OnDividerDrag: func(d dock.DividerDrag) {
				drags = append(drags, dock.DividerDrag{
					Region: d.Region, ID: d.ID, Index: d.Index, Axis: d.Axis, Phase: d.Phase,
					Sizes: slices.Clone(d.Sizes),
				})
			},
			OnLayoutChange: func(l dock.Layout) {
				layouts = append(layouts, l)
			},
			RenderPanel: func(_ *core.Scope, key string) core.Node {
				return core.View{TestID: "panel-" + key, Style: core.Style{FlexGrow: 1}}
			},
		}
	}, nsgotest.Size(900, 600), nsgotest.Environment(core.Environment{OS: core.OSLinux, Idiom: core.IdiomDesktop}))

	splitID := ref.Layout().Center.ID
	if splitID == 0 {
		t.Fatal("center split ID is 0")
	}

	// Locate each handle by its rendered grip node inside the handle's 1pt line.
	handleOf := func(region dock.Placement, id uint64, index int, state base.ResizeHandleState) *nsgotest.View {
		t.Helper()
		grip := app.Find(fmt.Sprintf("id:grip-%s-%d-%d-%s", region, id, index, state))
		if grip.Parent == nil || grip.Parent.Parent == nil {
			t.Fatalf("grip %s-%d-%d-%s is not nested inside handle line and band", region, id, index, state)
		}
		return grip.Parent.Parent
	}
	lineColor := func(band *nsgotest.View) core.Color { return band.Children[0].Style.Background }
	thumbColor := func(band *nsgotest.View) core.Color {
		if len(band.Children) < 2 || len(band.Children[1].Children) == 0 {
			t.Fatalf("handle %+v missing thumb view", band.Props)
		}
		return band.Children[1].Children[0].Style.Background
	}
	dockOrigin := surface(app.Find("id:dock")).Origin
	bandPoint := func(band *nsgotest.View) core.Point {
		c := center(surface(band))
		return core.Point{X: c.X - dockOrigin.X, Y: c.Y - dockOrigin.Y}
	}
	assertSiblingsIdle := func(skipRegion dock.Placement, skipID uint64, skipIdx int) {
		t.Helper()
		all := []struct {
			r   dock.Placement
			id  uint64
			idx int
		}{
			{dock.Left, 0, 0},
			{dock.Center, splitID, 0},
			{dock.Center, splitID, 1},
			{dock.Bottom, 0, 0},
		}
		for _, item := range all {
			if item.r == skipRegion && item.id == skipID && item.idx == skipIdx {
				continue
			}
			b := handleOf(item.r, item.id, item.idx, base.HandleIdle)
			if got := lineColor(b); got != idleLine {
				t.Fatalf("sibling handle (%s,%d,%d) line = %#x, want idle %#x", item.r, item.id, item.idx, got, idleLine)
			}
			if got := thumbColor(b); got != idleThumb {
				t.Fatalf("sibling handle (%s,%d,%d) thumb = %#x, want idle %#x", item.r, item.id, item.idx, got, idleThumb)
			}
		}
	}

	// 1. Initial mount: all handles are Idle and OnHandleStateChange has not fired.
	assertSiblingsIdle(dock.Right, 0, -1)
	if len(states) != 0 {
		t.Fatalf("initial OnHandleStateChange = %+v, want empty", states)
	}

	// 2. Center split divider 0: Idle -> Hovered -> Pressed -> Dragging (far outside 3pt band) -> Idle.
	rendered, states, drags, layouts = nil, nil, nil, nil
	split0 := handleOf(dock.Center, splitID, 0, base.HandleIdle)
	pt0 := bandPoint(split0)

	app.HoverAt("id:dock", pt0)
	split0 = handleOf(dock.Center, splitID, 0, base.HandleHovered)
	if lineColor(split0) != hoverLine || thumbColor(split0) != hoverThumb {
		t.Fatalf("hovered split0 line=%#x thumb=%#x, want %#x / %#x", lineColor(split0), thumbColor(split0), hoverLine, hoverThumb)
	}
	assertSiblingsIdle(dock.Center, splitID, 0)

	f := app.Touch("id:dock", pt0)
	split0 = handleOf(dock.Center, splitID, 0, base.HandlePressed)
	if lineColor(split0) != pressLine || thumbColor(split0) != pressThumb {
		t.Fatalf("pressed split0 line=%#x thumb=%#x, want %#x / %#x", lineColor(split0), thumbColor(split0), pressLine, pressThumb)
	}
	assertSiblingsIdle(dock.Center, splitID, 0)

	// First pan move (+40pt, well outside the 3pt band) enters Dragging.
	f.Move(core.Point{X: pt0.X + 40, Y: pt0.Y})
	split0 = handleOf(dock.Center, splitID, 0, base.HandleDragging)
	if lineColor(split0) != dragLine || thumbColor(split0) != dragThumb {
		t.Fatalf("dragging (+40pt) split0 line=%#x thumb=%#x, want %#x / %#x", lineColor(split0), thumbColor(split0), dragLine, dragThumb)
	}
	assertSiblingsIdle(dock.Center, splitID, 0)
	rendersAfterBegin := len(rendered)

	// Second pan move (+120pt, 120pt outside the original 3pt band!) keeps Dragging without re-running RenderHandle.
	f.Move(core.Point{X: pt0.X + 120, Y: pt0.Y})
	split0 = handleOf(dock.Center, splitID, 0, base.HandleDragging)
	if lineColor(split0) != dragLine || thumbColor(split0) != dragThumb {
		t.Fatalf("dragging (+120pt outside 3pt band) split0 line=%#x thumb=%#x, want %#x / %#x", lineColor(split0), thumbColor(split0), dragLine, dragThumb)
	}
	if len(rendered) != rendersAfterBegin {
		t.Fatalf("RenderHandle ran on intermediate drag move (%d -> %d), want once per state change", rendersAfterBegin, len(rendered))
	}
	if len(layouts) != 0 {
		t.Fatalf("OnLayoutChange fired mid-drag (%d times), want commit-only", len(layouts))
	}
	assertSiblingsIdle(dock.Center, splitID, 0)

	f.Lift()
	app.HoverOut()
	split0 = handleOf(dock.Center, splitID, 0, base.HandleIdle)
	if lineColor(split0) != idleLine || thumbColor(split0) != idleThumb {
		t.Fatalf("released split0 line=%#x thumb=%#x, want idle %#x / %#x", lineColor(split0), thumbColor(split0), idleLine, idleThumb)
	}
	wantSplit0States := []dock.Handle{
		{Region: dock.Center, ID: splitID, Index: 0, Axis: base.Horizontal, State: base.HandleHovered},
		{Region: dock.Center, ID: splitID, Index: 0, Axis: base.Horizontal, State: base.HandlePressed},
		{Region: dock.Center, ID: splitID, Index: 0, Axis: base.Horizontal, State: base.HandleDragging},
		{Region: dock.Center, ID: splitID, Index: 0, Axis: base.Horizontal, State: base.HandleIdle},
	}
	if !slices.Equal(states, wantSplit0States) {
		t.Fatalf("split0 OnHandleStateChange = %+v, want %+v", states, wantSplit0States)
	}
	if len(layouts) != 1 || !slices.Equal(layouts[0].Center.Sizes, []core.Points{370, 130, 200}) {
		t.Fatalf("split0 OnLayoutChange = %+v, want one commit at [370 130 200]", layouts)
	}
	if len(drags) != 3 || drags[0].Phase != core.GestureBegan || drags[1].Phase != core.GestureChanged || drags[2].Phase != core.GestureEnded {
		t.Fatalf("split0 OnDividerDrag = %+v, want began/changed/ended", drags)
	}

	// 3. Escape mid-drag on sibling split divider 1 immediately restores Idle and cancels without OnLayoutChange.
	states, drags, layouts = nil, nil, nil
	split1 := handleOf(dock.Center, splitID, 1, base.HandleIdle)
	pt1 := bandPoint(split1)
	f = app.Touch("id:dock", pt1)
	f.Move(core.Point{X: pt1.X - 45, Y: pt1.Y})
	split1 = handleOf(dock.Center, splitID, 1, base.HandleDragging)
	if lineColor(split1) != dragLine {
		t.Fatalf("split1 mid-drag line = %#x, want %#x", lineColor(split1), dragLine)
	}
	assertSiblingsIdle(dock.Center, splitID, 1)
	app.Key("escape")
	split1 = handleOf(dock.Center, splitID, 1, base.HandleIdle)
	if lineColor(split1) != idleLine {
		t.Fatalf("split1 after Escape while pointer held = %#x, want idle %#x", lineColor(split1), idleLine)
	}
	f.Move(core.Point{X: pt1.X - 80, Y: pt1.Y})
	f.Lift()
	if len(layouts) != 0 || len(drags) != 2 || drags[1].Phase != core.GestureCancelled {
		t.Fatalf("split1 Escape layouts=%d drags=%+v, want 0 layouts and began/cancelled", len(layouts), drags)
	}

	// 4. Left dock-edge handle (ID=0, Index=0, Horizontal) and Bottom dock-edge handle (ID=0, Index=0, Vertical).
	states, drags, layouts = nil, nil, nil
	leftBand := handleOf(dock.Left, 0, 0, base.HandleIdle)
	leftPt := bandPoint(leftBand)
	app.HoverAt("id:dock", leftPt)
	f = app.Touch("id:dock", leftPt)
	f.Move(core.Point{X: leftPt.X + 35, Y: leftPt.Y})
	f.Move(core.Point{X: leftPt.X + 75, Y: leftPt.Y})
	leftBand = handleOf(dock.Left, 0, 0, base.HandleDragging)
	if lineColor(leftBand) != dragLine || thumbColor(leftBand) != dragThumb {
		t.Fatalf("left dock-edge dragging (+75pt outside band) line=%#x thumb=%#x, want %#x / %#x",
			lineColor(leftBand), thumbColor(leftBand), dragLine, dragThumb)
	}
	assertSiblingsIdle(dock.Left, 0, 0)
	f.Lift()
	app.HoverOut()

	wantLeftStates := []dock.Handle{
		{Region: dock.Left, ID: 0, Index: 0, Axis: base.Horizontal, State: base.HandleHovered},
		{Region: dock.Left, ID: 0, Index: 0, Axis: base.Horizontal, State: base.HandlePressed},
		{Region: dock.Left, ID: 0, Index: 0, Axis: base.Horizontal, State: base.HandleDragging},
		{Region: dock.Left, ID: 0, Index: 0, Axis: base.Horizontal, State: base.HandleIdle},
	}
	if !slices.Equal(states, wantLeftStates) {
		t.Fatalf("left dock-edge OnHandleStateChange = %+v, want %+v", states, wantLeftStates)
	}
	if len(layouts) != 1 || layouts[0].Left.Size != 275 || len(drags) != 3 || drags[2].Phase != core.GestureEnded {
		t.Fatalf("left dock-edge layouts=%+v drags=%+v, want size 275 and began/changed/ended", layouts, drags)
	}

	states, drags, layouts = nil, nil, nil
	bottomBand := handleOf(dock.Bottom, 0, 0, base.HandleIdle)
	bottomPt := bandPoint(bottomBand)
	app.HoverAt("id:dock", bottomPt)
	f = app.Touch("id:dock", bottomPt)
	f.Move(core.Point{X: bottomPt.X, Y: bottomPt.Y - 40})
	bottomBand = handleOf(dock.Bottom, 0, 0, base.HandleDragging)
	if lineColor(bottomBand) != dragLine {
		t.Fatalf("bottom dock-edge dragging (-40pt outside band) line = %#x, want %#x", lineColor(bottomBand), dragLine)
	}
	assertSiblingsIdle(dock.Bottom, 0, 0)
	f.Lift()
	app.HoverOut()

	wantBottomStates := []dock.Handle{
		{Region: dock.Bottom, ID: 0, Index: 0, Axis: base.Vertical, State: base.HandleHovered},
		{Region: dock.Bottom, ID: 0, Index: 0, Axis: base.Vertical, State: base.HandlePressed},
		{Region: dock.Bottom, ID: 0, Index: 0, Axis: base.Vertical, State: base.HandleDragging},
		{Region: dock.Bottom, ID: 0, Index: 0, Axis: base.Vertical, State: base.HandleIdle},
	}
	if !slices.Equal(states, wantBottomStates) {
		t.Fatalf("bottom dock-edge OnHandleStateChange = %+v, want %+v", states, wantBottomStates)
	}
	if len(layouts) != 1 || layouts[0].Bottom.Size != 190 || len(drags) != 2 || drags[1].Phase != core.GestureEnded {
		t.Fatalf("bottom dock-edge layouts=%+v drags=%+v, want size 190 and began/ended", layouts, drags)
	}
}

// TestDockIndicatorEasesWithoutThePreview drags a tab over a group and on to its edge: the drop indicator eases to its new place, and the drag preview stays at the pointer.
func TestDockIndicatorEasesWithoutThePreview(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		box := func(id string) core.Node {
			return core.View{TestID: id, Style: core.Style{Width: core.Pt(80), Height: core.Pt(24), FlexGrow: 1}}
		}
		return dock.Area{
			TestID:              "dock",
			Style:               core.Style{Width: core.Pt(1000), Height: core.Pt(600)},
			DefaultLayout:       dock.Layout{Center: dock.Split(base.Horizontal, dock.Tabs("a", "b"), dock.Tabs("c"))},
			RenderTab:           func(_ *core.Scope, tab dock.Tab) core.Node { return box("tab-" + tab.Key) },
			RenderPanel:         func(_ *core.Scope, key string) core.Node { return box("panel-" + key) },
			RenderDropIndicator: func(*core.Scope, dock.DropIndicator) core.Node { return box("mark") },
			RenderDragPreview:   func(*core.Scope, dock.Tab) core.Node { return box("preview") },
		}
	}, nsgotest.Size(1000, 600), nsgotest.ManualFrames(), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	app.Settle()
	tab, c := center(surface(app.Find("id:tab-a"))), center(surface(app.Find("id:panel-c")))
	edge := core.Point{X: c.X + 240, Y: c.Y}
	f := app.Touch("id:dock", tab)
	f.Move(core.Point{X: tab.X + 10, Y: tab.Y})
	f.Move(c)
	app.Advance(time.Second)
	f.Move(edge)
	app.Advance(60 * time.Millisecond)
	if v := app.Find("id:mark").Parent; v.ShownFrame == v.Frame {
		t.Errorf("the indicator is at %v at once", v.Frame)
	}
	if v := app.Find("id:preview").Parent; v.ShownFrame != v.Frame || v.Frame.Origin != (core.Point{X: edge.X + 8, Y: edge.Y + 8}) {
		t.Errorf("the preview shows at %v, laid out at %v, with the pointer at %v", v.ShownFrame, v.Frame, edge)
	}
	app.Advance(time.Second)
	if v := app.Find("id:mark").Parent; v.ShownFrame != v.Frame {
		t.Errorf("the indicator rests at %v, not at %v", v.ShownFrame, v.Frame)
	}
	f.Lift()
}
