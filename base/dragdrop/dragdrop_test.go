package dragdrop_test

import (
	"math"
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

func TestDragHitsAnimatedTargetMidAnimation(t *testing.T) {
	t.Run("animated value", func(t *testing.T) {
		var tx *core.AnimatedValue
		var cxRoot *core.Scope
		var got dragdrop.Event
		drops := 0
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			cxRoot = cx
			tx = core.NewAnimatedValue(cx, 0)
			return dragdrop.Area{Children: []core.Node{
				core.View{Style: core.Style{Width: core.Pt(400), Height: core.Pt(240)}, Children: []core.Node{
					dragdrop.Source{View: core.View{TestID: "source", Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Width: core.Pt(60), Height: core.Pt(60)}}, Data: func() any { return "card" }},
					dragdrop.Target{View: core.View{TestID: "target", Style: core.Style{
						Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(100), Width: core.Pt(80), Height: core.Pt(60),
						Animated: &core.AnimatedStyle{TranslateX: tx},
					}}, OnDrop: func(e dragdrop.Event) {
						drops++
						got = e
					}},
				}},
			}}
		}, nsgotest.Size(400, 240), nsgotest.ManualFrames())

		app.Post(func() {
			cxRoot.StartAnimation(core.Timing(tx, 200, core.TimingConfig{Duration: 400 * time.Millisecond, Easing: core.BezierEasing(core.Linear)}), nil)
		})
		app.Settle()
		app.Advance(200 * time.Millisecond)

		// Dropping on the committed layout rect (20, 120) misses while the target is at X=100..180.
		finger := app.Touch("source", core.Point{X: 20, Y: 20})
		finger.Move(core.Point{X: 20, Y: 120})
		finger.Lift()
		if drops != 0 {
			t.Fatalf("drop on stale committed position delivered %d drops, want 0", drops)
		}

		// Dropping on the mid-animation presented position hits with exact target-local coordinates
		// matching the clock at release (finger.Touch/Move/Lift advance display frames).
		finger = app.Touch("source", core.Point{X: 20, Y: 20})
		finger.Move(core.Point{X: 160, Y: 120})
		finger.Lift()
		if drops != 1 || got.Data != "card" || got.Position.X <= 0 || got.Position.X >= 80 || math.Abs(float64(got.Position.Y-20)) > 1.5 {
			t.Fatalf("mid-animation drop: drops=%d event=%+v, want hit inside target with local Y~20", drops, got)
		}
	})

	t.Run("style transition and layout animation", func(t *testing.T) {
		var moved, shifted *core.Signal[bool]
		var layoutTarget core.Ref
		var trDrop, layoutDrop dragdrop.Event
		trDrops, layoutDrops := 0, 0
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			moved, shifted = core.NewSignal(cx, false), core.NewSignal(cx, false)
			return dragdrop.Area{Children: []core.Node{
				core.View{Style: core.Style{Width: core.Pt(400), Height: core.Pt(260)}, Children: []core.Node{
					dragdrop.Source{View: core.View{TestID: "source", Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Width: core.Pt(60), Height: core.Pt(60)}}, Data: func() any { return "item" }},
					dragdrop.Target{View: core.View{TestID: "tr-target", StyleFunc: func() core.Style {
						s := core.Style{
							Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(80), Width: core.Pt(80), Height: core.Pt(50),
							Transition: core.Transition{Duration: 400 * time.Millisecond, Easing: core.Linear},
						}
						if moved.Get() {
							s.Transform = core.Transform{TranslateX: 200}
						}
						return s
					}}, OnDrop: func(e dragdrop.Event) { trDrops++; trDrop = e }},
					core.View{Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(160), Direction: core.Row}, Children: []core.Node{
						core.View{StyleFunc: func() core.Style {
							w := core.Points(0)
							if shifted.Get() {
								w = 200
							}
							return core.Style{Width: core.Pt(w), Height: core.Pt(50)}
						}},
						dragdrop.Target{View: core.View{Ref: &layoutTarget, TestID: "layout-target", Style: core.Style{Width: core.Pt(80), Height: core.Pt(50)}},
							OnDrop: func(e dragdrop.Event) { layoutDrops++; layoutDrop = e }},
					}},
				}},
			}}
		}, nsgotest.Size(400, 260), nsgotest.ManualFrames())

		app.Post(func() {
			moved.Set(true)
			shifted.Set(true)
			layoutTarget.AnimateLayout(core.LayoutAnimation{Update: &core.LayoutTransition{Curve: core.LayoutLinear, Duration: 400 * time.Millisecond}})
		})
		app.Settle()
		app.Advance(200 * time.Millisecond)

		finger := app.Touch("source", core.Point{X: 20, Y: 20})
		finger.Move(core.Point{X: 150, Y: 100})
		finger.Lift()
		if trDrops != 1 || trDrop.Position.X <= 0 || trDrop.Position.X >= 80 || math.Abs(float64(trDrop.Position.Y-20)) > 1.5 {
			t.Fatalf("style transition drop = %d, %+v; want hit inside target with local Y~20", trDrops, trDrop)
		}

		finger = app.Touch("source", core.Point{X: 20, Y: 20})
		finger.Move(core.Point{X: 165, Y: 180})
		finger.Lift()
		if layoutDrops != 1 || layoutDrop.Position.X <= 0 || layoutDrop.Position.X >= 80 || math.Abs(float64(layoutDrop.Position.Y-20)) > 1.5 {
			t.Fatalf("layout animation drop = %d, %+v; want hit inside target with local Y~20", layoutDrops, layoutDrop)
		}
	})
}

func TestStationaryDragTracksMovingTargetUnderPointer(t *testing.T) {
	var tx *core.AnimatedValue
	var cxRoot *core.Scope
	enters, moves, leaves, drops := 0, 0, 0, 0
	var dropEvent dragdrop.Event
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cxRoot = cx
		tx = core.NewAnimatedValue(cx, 0)
		return dragdrop.Area{Children: []core.Node{
			core.View{Style: core.Style{Width: core.Pt(400), Height: core.Pt(240)}, Children: []core.Node{
				dragdrop.Source{View: core.View{TestID: "source", Style: core.Style{Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(0), Width: core.Pt(60), Height: core.Pt(60)}}, Data: func() any { return "token" }},
				dragdrop.Target{View: core.View{TestID: "target", Style: core.Style{
					Position: core.Absolute, Left: core.Pt(0), Top: core.Pt(100), Width: core.Pt(80), Height: core.Pt(60),
					Animated: &core.AnimatedStyle{TranslateX: tx},
				}},
					OnEnter: func(dragdrop.Event) { enters++ },
					OnMove:  func(dragdrop.Event) { moves++ },
					OnLeave: func(dragdrop.Event) { leaves++ },
					OnDrop:  func(e dragdrop.Event) { drops++; dropEvent = e },
				},
			}},
		}}
	}, nsgotest.Size(400, 240), nsgotest.ManualFrames())

	// Begin drag and hold the pointer stationary at X=140, Y=120 while target starts at X=0..80.
	finger := app.Touch("source", core.Point{X: 20, Y: 20})
	finger.Move(core.Point{X: 140, Y: 120})
	if enters != 0 || leaves != 0 {
		t.Fatalf("before target moved: enters=%d leaves=%d", enters, leaves)
	}

	// Animate target from X=0 to X=240 over 400ms (at 200ms it covers X=120..200, under X=140).
	app.Post(func() {
		cxRoot.StartAnimation(core.Timing(tx, 240, core.TimingConfig{Duration: 400 * time.Millisecond, Easing: core.BezierEasing(core.Linear)}), nil)
	})
	app.Settle()
	app.Advance(200 * time.Millisecond)
	if enters != 1 || moves == 0 || leaves != 0 {
		t.Fatalf("while moving target passed under stationary pointer: enters=%d moves=%d leaves=%d", enters, moves, leaves)
	}

	// Release while the moving target is under the stationary pointer: drops with accurate local X
	// (finger.Lift advances one 16.67ms display frame, moving the target ~10pt further right).
	finger.Lift()
	if drops != 1 || leaves != 1 || dropEvent.Data != "token" || math.Abs(float64(dropEvent.Position.X-10)) > 2 {
		t.Fatalf("drop under stationary pointer: drops=%d leaves=%d event=%+v", drops, leaves, dropEvent)
	}
}
