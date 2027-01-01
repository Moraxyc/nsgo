package dragdrop_test

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base/dragdrop"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func start(t *testing.T, build func(*core.Scope) core.Node) *nsgotest.App {
	t.Helper()
	return nsgotest.Start(t, build, nsgotest.Size(400, 300), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
}

func TestDragTransfersSelectedValuesAndPreservesSourceAndPreview(t *testing.T) {
	var got any
	var sequence []string
	var ended dragdrop.Result
	var data *core.Signal[[]int]
	app := start(t, func(cx *core.Scope) core.Node {
		data = core.NewSignalFunc(cx, []int{2, 5}, slices.Equal[[]int])
		return dragdrop.Area{Children: []core.Node{
			core.View{Style: core.Style{Direction: core.Row, Gap: 40}, Children: []core.Node{
				dragdrop.Source{View: core.View{TestID: "source", Label: "Films", Style: core.Style{Width: core.Pt(80), Height: core.Pt(80)}, Children: []core.Node{core.Text{Content: "Poster", TestID: "poster"}}}, Data: func() any { return append([]int(nil), data.Get()...) }, Preview: func(value any) core.Node { return core.Text{Content: "Two films", TestID: "preview"} }, OnStart: func(any) { sequence = append(sequence, "start") }, OnEnd: func(r dragdrop.Result) { ended = r; sequence = append(sequence, "end") }},
				dragdrop.Target{View: core.View{TestID: "target", Style: core.Style{Width: core.Pt(100), Height: core.Pt(100)}}, OnEnter: func(dragdrop.Event) { sequence = append(sequence, "enter") }, OnDrop: func(e dragdrop.Event) { got = e.Data; sequence = append(sequence, "drop") }, OnLeave: func(dragdrop.Event) { sequence = append(sequence, "leave") }},
			}},
		}}
	})
	source, poster := app.Find("source").ID, app.Find("poster").ID
	finger := app.Touch("source", core.Point{X: 20, Y: 20})
	finger.Move(core.Point{X: 30, Y: 20})
	if !app.Exists("preview") || app.Find("source").ID != source || app.Find("poster").ID != poster {
		t.Fatal("drag remounted source or did not show preview")
	}
	preview := app.Find("preview").ID
	app.Post(func() { data.Set([]int{9}) })
	app.Settle()
	finger.Move(core.Point{X: 140, Y: 30})
	if app.Find("preview").ID != preview {
		t.Fatal("moving the preview remounted its content")
	}
	finger.Lift()
	if !reflect.DeepEqual(got, []int{2, 5}) || !ended.Dropped || ended.Target == nil {
		t.Fatalf("drop=%v result=%+v", got, ended)
	}
	if !reflect.DeepEqual(sequence, []string{"start", "enter", "drop", "leave", "end"}) {
		t.Fatalf("callback order=%v", sequence)
	}
	if app.Exists("preview") || app.Find("source").ID != source || app.Find("poster").ID != poster {
		t.Fatal("finished drag lost source or retained preview")
	}
}

func TestDragThresholdLeavesClickAndCancellationNeverDrops(t *testing.T) {
	pressed, dropped, ended := 0, 0, 0
	app := start(t, func(*core.Scope) core.Node {
		return dragdrop.Area{Children: []core.Node{core.View{Style: core.Style{Direction: core.Row, Gap: 40}, Children: []core.Node{
			dragdrop.Source{View: core.View{TestID: "source", Style: core.Style{Width: core.Pt(80), Height: core.Pt(80)}, OnPress: func(core.PressEvent) { pressed++ }}, Data: func() any { return 1 }, OnEnd: func(r dragdrop.Result) {
				ended++
				if r.Dropped {
					t.Error("cancelled drag reported a drop")
				}
			}},
			dragdrop.Target{View: core.View{TestID: "target", Style: core.Style{Width: core.Pt(80), Height: core.Pt(80)}}, OnDrop: func(dragdrop.Event) { dropped++ }},
		}}}}
	})
	app.Drag("source", core.Point{X: 2})
	if pressed != 1 || ended != 0 {
		t.Fatalf("short movement pressed=%d ended=%d", pressed, ended)
	}
	for _, escape := range []bool{false, true} {
		finger := app.Touch("source", core.Point{X: 20, Y: 20})
		finger.Move(core.Point{X: 140, Y: 30})
		if escape {
			app.Key("escape")
			finger.Lift()
		} else {
			finger.Cancel()
		}
	}
	if pressed != 1 || dropped != 0 || ended != 2 {
		t.Fatalf("cancel pressed=%d dropped=%d ended=%d", pressed, dropped, ended)
	}
}

func TestLongPressActivationIsExplicit(t *testing.T) {
	drops := 0
	app := start(t, func(*core.Scope) core.Node {
		return dragdrop.Area{Children: []core.Node{core.View{Style: core.Style{Direction: core.Row, Gap: 40}, Children: []core.Node{
			dragdrop.Source{Activation: dragdrop.AfterLongPress, View: core.View{TestID: "source", DelayLongPress: 200 * time.Millisecond, Style: core.Style{Width: core.Pt(80), Height: core.Pt(80)}}, Data: func() any { return 1 }},
			dragdrop.Target{View: core.View{TestID: "target", Style: core.Style{Width: core.Pt(80), Height: core.Pt(80)}}, OnDrop: func(dragdrop.Event) { drops++ }},
		}}}}
	})
	app.DragTo("source", "target")
	if drops != 0 {
		t.Fatal("movement started a long-press source early")
	}
	finger := app.Touch("source", core.Point{X: 20, Y: 20})
	app.Advance(250 * time.Millisecond)
	finger.Move(core.Point{X: 140, Y: 30})
	finger.Lift()
	if drops != 1 {
		t.Fatalf("long press delivered %d drops", drops)
	}
}

func TestRemovingSourceTargetOrAreaBalancesLifecycle(t *testing.T) {
	for _, removed := range []string{"source", "target", "area"} {
		t.Run(removed, func(t *testing.T) {
			var visible *core.Signal[bool]
			enters, leaves, drops, ends := 0, 0, 0, 0
			app := start(t, func(cx *core.Scope) core.Node {
				visible = core.NewSignal(cx, true)
				source := dragdrop.Source{View: core.View{TestID: "source", Label: "Film", Style: core.Style{Width: core.Pt(80), Height: core.Pt(80)}}, Data: func() any { return 1 }, Preview: func(any) core.Node { return core.Text{Content: "Moving", TestID: "preview"} }, OnEnd: func(r dragdrop.Result) {
					ends++
					if r.Dropped {
						t.Error("removal completed a drop")
					}
				}}
				target := dragdrop.Target{View: core.View{TestID: "target", Style: core.Style{Width: core.Pt(80), Height: core.Pt(80)}}, OnEnter: func(dragdrop.Event) { enters++ }, OnLeave: func(dragdrop.Event) { leaves++ }, OnDrop: func(dragdrop.Event) { drops++ }}
				var from, to core.Node = source, target
				if removed == "source" {
					from = core.Show{When: visible.Get, Then: func(*core.Scope) core.Node { return source }}
				}
				if removed == "target" {
					to = core.Show{When: visible.Get, Then: func(*core.Scope) core.Node { return target }}
				}
				area := dragdrop.Area{Children: []core.Node{core.View{Style: core.Style{Direction: core.Row, Gap: 40}, Children: []core.Node{from, to}}}}
				if removed == "area" {
					return core.Show{When: visible.Get, Then: func(*core.Scope) core.Node { return area }}
				}
				return area
			})
			finger := app.Touch("source", core.Point{X: 20, Y: 20})
			finger.Move(core.Point{X: 140, Y: 30})
			if enters != 1 {
				t.Fatal("drag did not reach target")
			}
			app.Post(func() { visible.Set(false) })
			app.Settle()
			if leaves != 1 {
				t.Fatalf("removing %s left %d leave notifications", removed, leaves)
			}
			finger.Lift()
			if drops != 0 || ends != 1 || app.Exists("preview") {
				t.Fatalf("removing %s: drops=%d ends=%d", removed, drops, ends)
			}
		})
	}
}

func TestClosestAcceptingTargetAndStationaryDisabledTarget(t *testing.T) {
	var accept, disabled *core.Signal[bool]
	var drops []string
	app := start(t, func(cx *core.Scope) core.Node {
		accept, disabled = core.NewSignal(cx, true), core.NewSignal(cx, false)
		return dragdrop.Area{Children: []core.Node{core.View{Style: core.Style{Direction: core.Row, Gap: 40}, Children: []core.Node{
			dragdrop.Source{View: core.View{TestID: "source", Style: core.Style{Width: core.Pt(80), Height: core.Pt(80)}}, Data: func() any { return "film" }},
			dragdrop.Target{View: core.View{TestID: "outer", Style: core.Style{Width: core.Pt(100), Height: core.Pt(100)}, Children: []core.Node{
				dragdrop.Target{View: core.View{TestID: "inner", Disabled: disabled.Get, Style: core.Style{Width: core.Pt(80), Height: core.Pt(80)}}, Accept: func(any) bool { return accept.Get() }, OnDrop: func(dragdrop.Event) { drops = append(drops, "inner") }},
			}}, OnDrop: func(dragdrop.Event) { drops = append(drops, "outer") }},
		}}}}
	})
	app.DragTo("source", "inner")
	app.Post(func() { accept.Set(false) })
	app.Settle()
	app.DragTo("source", "inner")
	if !reflect.DeepEqual(drops, []string{"inner", "outer"}) {
		t.Fatalf("target selection=%v", drops)
	}
	finger := app.Touch("source", core.Point{X: 20, Y: 20})
	finger.Move(core.Point{X: 140, Y: 30})
	app.Post(func() { disabled.Set(true) })
	app.Settle()
	finger.Lift()
	if len(drops) != 2 {
		t.Fatal("drop passed through a newly disabled descendant")
	}
}

func TestDragCancelsNestedControlPressAndRetainsItsNormalAction(t *testing.T) {
	presses, drops := 0, 0
	app := start(t, func(*core.Scope) core.Node {
		return dragdrop.Area{Children: []core.Node{core.View{Style: core.Style{Direction: core.Row, Gap: 40}, Children: []core.Node{
			dragdrop.Source{View: core.View{TestID: "source", Style: core.Style{Width: core.Pt(80), Height: core.Pt(80)}, Children: []core.Node{
				core.View{TestID: "control", Role: core.RoleButton, Style: core.Style{Width: core.Pt(80), Height: core.Pt(80)}, OnPress: func(core.PressEvent) { presses++ }},
			}}, Data: func() any { return 1 }},
			dragdrop.Target{View: core.View{TestID: "target", Style: core.Style{Width: core.Pt(80), Height: core.Pt(80)}}, OnDrop: func(dragdrop.Event) { drops++ }},
		}}}}
	})
	app.Press("control")
	app.DragTo("source", "target")
	if presses != 1 || drops != 1 {
		t.Fatalf("nested control presses=%d drops=%d", presses, drops)
	}
}

func TestPreviewStaysWithSourcesModalAndInheritsItsContext(t *testing.T) {
	key := core.NewKey[string]("drag preview context", "outside")
	app := start(t, func(*core.Scope) core.Node {
		return dragdrop.Area{Children: []core.Node{core.Modal{TestID: "modal", Children: []core.Node{core.Func(func(cx *core.Scope) core.Node {
			key.Provide(cx, "inside")
			return core.View{Style: core.Style{Direction: core.Row, Gap: 40}, Children: []core.Node{
				dragdrop.Source{View: core.View{TestID: "source", Style: core.Style{Width: core.Pt(80), Height: core.Pt(80)}}, Data: func() any { return 1 }, Preview: func(any) core.Node {
					return core.Func(func(cx *core.Scope) core.Node { return core.Text{TestID: "preview", Content: key.Use(cx)} })
				}},
				dragdrop.Target{View: core.View{TestID: "target", Style: core.Style{Width: core.Pt(80), Height: core.Pt(80)}}, OnDrop: func(dragdrop.Event) {}},
			}}
		})}}}}
	})
	finger := app.Touch("source", core.Point{X: 20, Y: 20})
	finger.Move(core.Point{X: 40, Y: 30})
	if got := app.Find("id:modal >> id:preview"); got.Text != "inside" {
		t.Fatalf("preview lost source context: %q", got.Text)
	}
	finger.Cancel()
}

func TestPreviewStaysAboveOverlaysTheDragOpens(t *testing.T) {
	var menu *core.Signal[bool]
	var dropped, menuCancelled int
	app := start(t, func(cx *core.Scope) core.Node {
		menu = core.NewSignal(cx, false)
		return dragdrop.Area{Children: []core.Node{
			dragdrop.Source{View: core.View{TestID: "source", Style: core.Style{Width: core.Pt(80), Height: core.Pt(80)}}, Data: func() any { return 1 },
				Preview: func(any) core.Node { return core.Text{TestID: "preview", Content: "Dragged"} },
				OnStart: func(any) { menu.Set(true) }},
			core.Show{When: menu.Get, Then: func(*core.Scope) core.Node {
				return core.Overlay{OnCancel: func() { menuCancelled++; menu.Set(false) }, Children: []core.Node{
					core.View{TestID: "menu", Style: core.Style{Position: core.Absolute, Left: core.Pt(100), Top: core.Pt(0), Width: core.Pt(200), Height: core.Pt(200)}, Children: []core.Node{
						dragdrop.Target{View: core.View{TestID: "menu-target", Style: core.Style{Width: core.Pt(120), Height: core.Pt(120)}},
							OnDrop: func(dragdrop.Event) { dropped++ }},
					}},
				}}
			}},
		}}
	})
	finger := app.Touch("source", core.Point{X: 20, Y: 20})
	finger.Move(core.Point{X: 40, Y: 30})
	// hosted is the view's place among the views its root hosts.
	hosted := func(id string) int {
		v := app.Find(id)
		for v.Parent.Parent != nil {
			v = v.Parent
		}
		return slices.Index(v.Parent.Children, v)
	}
	if p, m := hosted("preview"), hosted("menu"); p < m {
		t.Fatalf("preview hosted at %d below the menu the drag opened at %d", p, m)
	}
	// Escape cancels the drag first (unmounting the preview) rather than dismissing the opened menu.
	app.Key("escape")
	finger.Lift()
	if app.Exists("preview") || menuCancelled != 0 || !menu.GetUntracked() {
		t.Fatalf("escape during drag: preview=%v menuCancelled=%d menuOpen=%v", app.Exists("preview"), menuCancelled, menu.GetUntracked())
	}
	app.Post(func() { menu.Set(false) })
	app.Settle()
	// The Topmost preview lets pointer hit-testing reach drop targets inside the opened menu.
	finger = app.Touch("source", core.Point{X: 20, Y: 20})
	finger.Move(core.Point{X: 150, Y: 50})
	finger.Lift()
	if dropped != 1 || app.Exists("preview") {
		t.Fatalf("drop on opened menu target: dropped=%d preview=%v", dropped, app.Exists("preview"))
	}
}

// TestLongPressAllowsAFingerToTremble moves during the hold: a finger within 8 points still holds the source and past them does not, while a pen gives up at Threshold.
func TestLongPressAllowsAFingerToTremble(t *testing.T) {
	starts := 0
	app := start(t, func(*core.Scope) core.Node {
		return dragdrop.Area{Children: []core.Node{dragdrop.Source{Activation: dragdrop.AfterLongPress, Data: func() any { return 1 }, OnStart: func(any) { starts++ },
			View: core.View{TestID: "source", Style: core.Style{Width: core.Pt(80), Height: core.Pt(80)}}}}}
	})
	pen := core.PointerState{Pointer: core.PointerPen, Pressure: 0.5}
	for _, c := range []struct {
		name  string
		moves core.Points
		pen   bool
		want  int
	}{{"finger 5", 5, false, 1}, {"finger 8", 8, false, 1}, {"finger 9", 9, false, 0}, {"pen 3", 3, true, 1}, {"pen 5", 5, true, 0}} {
		starts = 0
		at := core.Point{X: 20, Y: 20}
		var finger *nsgotest.Finger
		if c.pen {
			finger = app.TouchWith("source", at, pen)
		} else {
			finger = app.Touch("source", at)
		}
		app.Advance(100 * time.Millisecond)
		finger.Move(core.Point{X: 20 + c.moves, Y: 20})
		app.Advance(600 * time.Millisecond)
		finger.Move(core.Point{X: 70, Y: 20})
		finger.Lift()
		if starts != c.want {
			t.Errorf("%s points during the hold: %d drags, want %d", c.name, starts, c.want)
		}
	}
}

// TestNestedSourcesDragTheInnermostHeld holds a source inside another: the inner one drags, unless only the outer one's shorter hold is over.
func TestNestedSourcesDragTheInnermostHeld(t *testing.T) {
	var started []string
	app := start(t, func(*core.Scope) core.Node {
		source := func(id string, size core.Points, delay time.Duration, children ...core.Node) core.Node {
			return dragdrop.Source{Activation: dragdrop.AfterLongPress, Data: func() any { return id }, OnStart: func(any) { started = append(started, id) },
				View: core.View{TestID: id, DelayLongPress: delay, Style: core.Style{Width: core.Pt(size), Height: core.Pt(size)}, Children: children}}
		}
		return dragdrop.Area{Children: []core.Node{source("outer", 160, 300*time.Millisecond, source("inner", 80, 600*time.Millisecond))}}
	})
	for _, c := range []struct {
		id   string
		at   core.Point
		hold time.Duration
		want string
	}{{"inner", core.Point{X: 20, Y: 20}, 700 * time.Millisecond, "inner"}, {"inner", core.Point{X: 20, Y: 20}, 400 * time.Millisecond, "outer"},
		{"outer", core.Point{X: 120, Y: 120}, 700 * time.Millisecond, "outer"}} {
		started = nil
		finger := app.Touch(c.id, c.at)
		app.Advance(c.hold)
		finger.Move(core.Point{X: c.at.X + 30, Y: c.at.Y})
		finger.Lift()
		if len(started) != 1 || started[0] != c.want {
			t.Errorf("%s held %v started %q, want %q alone", c.id, c.hold, started, c.want)
		}
	}
}

// TestOnlyAHeldSourceAsksThePlatformToHold keeps DelayLongPress, which stops the scroll views around at its end, off the sources that wait for no hold.
func TestOnlyAHeldSourceAsksThePlatformToHold(t *testing.T) {
	const own = 200 * time.Millisecond
	data := func() any { return 1 }
	size := core.Style{Width: core.Pt(20), Height: core.Pt(20)}
	press := func(core.PressEvent) {}
	app := start(t, func(*core.Scope) core.Node {
		return dragdrop.Area{Children: []core.Node{
			dragdrop.Source{Activation: dragdrop.AfterLongPress, Data: data, View: core.View{Style: size, TestID: "held"}},
			dragdrop.Source{Activation: dragdrop.AfterLongPress, Data: data, View: core.View{Style: size, TestID: "held own", DelayLongPress: own}},
			dragdrop.Source{Activation: dragdrop.AfterLongPress, View: core.View{Style: size, TestID: "no data", DelayLongPress: own}},
			dragdrop.Source{Data: data, View: core.View{Style: size, TestID: "moved", DelayLongPress: own}},
			dragdrop.Source{Data: data, View: core.View{Style: size, TestID: "moved pressed", DelayLongPress: own, OnLongPress: press}},
		}}
	})
	for id, want := range map[string]time.Duration{"held": 500 * time.Millisecond, "held own": own, "no data": 0, "moved": 0, "moved pressed": own} {
		if got := app.Find("id:" + id).Props.DelayLongPress; got != want {
			t.Errorf("%s: DelayLongPress %v, want %v", id, got, want)
		}
	}
}

// A row dropped far down a list that scrolls: the drag rests at the lower edge, and the rows come to it.
func TestDragHeldAtAnEdgeScrolls(t *testing.T) {
	const rows = 20
	var over []int
	var dropped any
	app := start(t, func(*core.Scope) core.Node {
		list := make([]core.Node, rows)
		for i := range list {
			list[i] = dragdrop.Target{View: core.View{Style: core.Style{Height: core.Pt(40)}}, OnEnter: func(dragdrop.Event) { over = append(over, i) }, OnDrop: func(dragdrop.Event) { dropped = i }}
		}
		return dragdrop.Area{Children: []core.Node{
			dragdrop.Source{View: core.View{TestID: "source", Style: core.Style{Height: core.Pt(40), Width: core.Pt(80)}}, Data: func() any { return "row" }},
			core.Scroll{TestID: "list", Style: core.Style{Height: core.Pt(200)}, Children: list},
		}}
	})
	offset := func() core.Points { return app.Find("list").Offset.Y }
	finger := app.Touch("source", core.Point{X: 20, Y: 20})
	finger.Move(core.Point{X: 20, Y: 140})
	app.Advance(time.Second)
	if offset() != 0 {
		t.Fatalf("a drag in the middle scrolled by %v", offset())
	}
	finger.Move(core.Point{X: 20, Y: 238})
	app.Advance(5 * time.Second)
	if want := core.Points(rows*40 - 200); offset() != want {
		t.Fatalf("held at the lower edge the list is at %v, want its end at %v", offset(), want)
	}
	if !slices.IsSorted(over) || over[len(over)-1] != rows-1 {
		t.Fatalf("the rows that came under the pointer: %v", over)
	}
	finger.Lift()
	if dropped != rows-1 {
		t.Fatalf("dropped on %v, want the last row", dropped)
	}
	app.Advance(time.Second)
	end := offset()
	finger = app.Touch("source", core.Point{X: 20, Y: 20})
	finger.Move(core.Point{X: 20, Y: 45})
	app.Advance(100 * time.Millisecond)
	if offset() >= end {
		t.Fatal("held at the upper edge the list did not go back")
	}
	finger.Cancel()
	stopped := offset()
	app.Advance(time.Second)
	if offset() != stopped {
		t.Fatal("the list goes on after the drag")
	}
}
