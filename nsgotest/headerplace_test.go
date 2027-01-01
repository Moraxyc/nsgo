package nsgotest

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// barSurface is a phone's surface, whose system bar has the header views at places, or cannot say where with err.
type barSurface struct {
	recordingSurface
	places map[driver.NodeID]driver.Point
	err    error
	// buttons are the middles of the system's buttons that stand for views.
	buttons map[driver.NodeID]driver.Point
}

func (s *barSurface) HeaderButton(id driver.NodeID) (driver.Point, bool) {
	at, ok := s.buttons[id]
	return at, ok
}

func (s *barSurface) PlacedViews(ids []driver.NodeID) (map[driver.NodeID]driver.Point, error) {
	places := map[driver.NodeID]driver.Point{}
	for _, id := range ids {
		if at, ok := s.places[id]; ok {
			places[id] = at
		}
	}
	return places, s.err
}

// The core lays header views out at 0, 0 and the platform places them in its bar, so a target's steps must press where the bar has them, not the surface's corner (#6063).
func TestTargetFindsHeaderViewsInTheSystemBar(t *testing.T) {
	button := func(id string) core.Node {
		return core.View{Style: core.Style{Padding: core.All(4)}, Children: []core.Node{
			core.View{TestID: id, Style: core.Style{Width: core.Pt(40), Height: core.Pt(20)}, OnPress: func(core.PressEvent) {}, OnPan: func(core.PanEvent) {}},
		}}
	}
	a := Start(t, func(*core.Scope) core.Node {
		return core.Stack{Style: core.Style{FlexGrow: 1}, Children: []core.Node{core.Screen{Title: "Inbox", TestID: "page", HeaderLeft: button("close"), HeaderRight: button("add"),
			Children: []core.Node{core.View{TestID: "under", Style: core.Style{FlexGrow: 1}, OnPress: func(core.PressEvent) {}}}}}}
	}, Size(400, 800), Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, HeaderHeight: 44, LargeHeaderHeight: 96}))
	screen := a.Find("id:page").Screen
	surface := &barSurface{places: map[driver.NodeID]driver.Point{screen.Left: {X: 16, Y: 50}, screen.Right: {X: 336, Y: 50}}}
	a.target = &target{a: a, surface: surface}
	defer func() { a.target = nil }()
	a.Settle()

	a.Press("id:close")
	a.Press("id:add")
	if want := []driver.Point{{X: 40, Y: 64}, {X: 360, Y: 64}}; !slices.Equal(surface.presses, want) {
		t.Fatalf("presses landed at %v, want %v", surface.presses, want)
	}
	a.PressAt("id:add", core.Point{X: 1, Y: 2})
	if want := (driver.Point{X: 341, Y: 56}); surface.presses[2] != want {
		t.Errorf("the press at a point landed at %v, want %v", surface.presses[2], want)
	}
	a.Pan("id:add", core.Point{X: -10})
	if want := []driver.Point{{X: 360, Y: 64}, {X: 350, Y: 64}}; len(surface.drags) != 1 || !slices.Equal(surface.drags[0], want) {
		t.Errorf("the pan went along %v, want %v", surface.drags, want)
	}
	add := a.Find("id:add")
	if want := (core.Bounds{Origin: core.Point{X: 340, Y: 54}, Size: core.Size{Width: 40, Height: 20}}); add.Bounds() != want || add.WindowFrame() != want {
		t.Errorf("Bounds = %v and WindowFrame = %v, want %v", add.Bounds(), add.WindowFrame(), want)
	}
	if v := a.pressableAt(driver.Point{X: 360, Y: 64}); v != add {
		t.Errorf("the point in the bar finds %v, want the header's button", v)
	}
	if v := a.pressableAt(driver.Point{X: 200, Y: 400}); v != a.Find("id:under") {
		t.Errorf("the point below the bar finds %v, want the content", v)
	}

	// The bar shows a button of the system's in the place of one of the app's.
	surface.places = map[driver.NodeID]driver.Point{screen.Left: {X: 16, Y: 50}}
	surface.buttons = map[driver.NodeID]driver.Point{add.ID: {X: 372, Y: 72}}
	a.Settle()
	a.Press("id:add")
	if at := surface.presses[len(surface.presses)-1]; at != surface.buttons[add.ID] {
		t.Errorf("the press landed at %v, want the system's button at %v", at, surface.buttons[add.ID])
	}
	surface.buttons = nil

	// The bar no longer shows the trailing view: its place is unknown, so no step may act for it.
	presses := len(surface.presses)
	for _, tc := range []struct {
		name, want string
		err        error
	}{
		{name: "not shown", want: "the screen's header does not show the view"},
		{name: "no answer", want: "the runtime closed", err: errors.New("the runtime closed")},
	} {
		delete(surface.places, screen.Right)
		surface.err = tc.err
		a.Settle()
		for step, run := range map[string]func(){
			"Press":     func() { a.Press("id:add") },
			"PressAt":   func() { a.PressAt("id:add", core.Point{}) },
			"LongPress": func() { a.LongPress("id:add") },
			"Pan":       func() { a.Pan("id:add", core.Point{X: -10}) },
		} {
			msg := fails(t, func(tb testing.TB) {
				a.t = tb
				defer func() { a.t = t }()
				run()
			})
			if !strings.Contains(msg, tc.want) || !strings.Contains(msg, "id:add") {
				t.Errorf("%s, %s: failed with %q, want it to say %q", tc.name, step, msg, tc.want)
			}
		}
	}
	if len(surface.presses) != presses || len(surface.drags) != 1 {
		t.Errorf("steps on a view the bar does not show pressed %v and dragged %v", surface.presses[presses:], surface.drags[1:])
	}
}

// The system places a sheet down the window and the core lays it out at 0, 0, so a step in it goes where the sheet is (#7531).
func TestTargetFindsViewsInTheSystemsSheet(t *testing.T) {
	a := Start(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{FlexGrow: 1, Padding: core.All(20)}, Children: []core.Node{
			core.View{TestID: "under", Style: core.Style{Height: core.Pt(100)}, OnPress: func(core.PressEvent) {}},
			core.Modal{TestID: "sheet", Presentation: core.ModalPageSheet, Animation: core.ModalNone, Children: []core.Node{
				core.View{Style: core.Style{Padding: core.All(24)}, Children: []core.Node{
					core.View{TestID: "add", Style: core.Style{Width: core.Pt(40), Height: core.Pt(20)}, OnPress: func(core.PressEvent) {}},
				}},
			}},
		}}
	}, Size(400, 800), Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}))
	surface := &barSurface{places: map[driver.NodeID]driver.Point{a.Find("id:sheet").ID: {Y: 62}}}
	a.target = &target{a: a, surface: surface}
	defer func() { a.target = nil }()
	a.Settle()

	a.Press("id:add")
	if want := []driver.Point{{X: 44, Y: 96}}; !slices.Equal(surface.presses, want) {
		t.Fatalf("the press landed at %v, want %v", surface.presses, want)
	}
	add := a.Find("id:add")
	if want := (core.Bounds{Origin: core.Point{X: 24, Y: 86}, Size: core.Size{Width: 40, Height: 20}}); add.WindowFrame() != want {
		t.Errorf("WindowFrame = %v, want %v", add.WindowFrame(), want)
	}
	if want := (core.Bounds{Origin: core.Point{X: 24, Y: 24}, Size: core.Size{Width: 40, Height: 20}}); add.Bounds() != want {
		t.Errorf("Bounds = %v, want %v as Ref.Bounds reports", add.Bounds(), want)
	}
	if v := a.pressableAt(driver.Point{X: 44, Y: 96}); v != add {
		t.Errorf("the point in the sheet finds %v, want its button", v)
	}
}

// Headless, each screen header view is a detached root laid out at 0, 0 with no platform bar placing it, so PressAt on one must hit-test within that root rather than missing it or hitting another header root at the same coordinates.
func TestHeadlessPressAtReachesHeaderViews(t *testing.T) {
	var got []string
	var at []core.Point
	button := func(id string) core.Node {
		return core.View{Style: core.Style{Padding: core.All(4)}, Children: []core.Node{
			core.View{TestID: id, Style: core.Style{Width: core.Pt(40), Height: core.Pt(20)},
				OnPress: func(e core.PressEvent) { got, at = append(got, id), append(at, e.Position) }},
		}}
	}
	right := core.View{Style: core.Style{Padding: core.All(4)}, Children: []core.Node{
		core.View{TestID: "add", Style: core.Style{Width: core.Pt(40), Height: core.Pt(20)},
			OnPress: func(e core.PressEvent) { got, at = append(got, "add"), append(at, e.Position) }},
		core.View{TestID: "cover", Style: core.Style{Position: core.Absolute, Top: core.Pt(4), Left: core.Pt(24), Width: core.Pt(20), Height: core.Pt(20)}},
	}}
	app := func(*core.Scope) core.Node {
		return core.Stack{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			core.Screen{Title: "Inbox", HeaderLeft: button("close"), HeaderTitle: button("title"), HeaderRight: right, Children: []core.Node{
				core.View{TestID: "under", Style: core.Style{FlexGrow: 1},
					OnPress: func(e core.PressEvent) { got, at = append(got, "under"), append(at, e.Position) }},
			}},
		}}
	}
	opts := []Option{Size(400, 800), Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone, HeaderHeight: 44, LargeHeaderHeight: 96})}
	a := Start(t, app, opts...)

	a.PressAt("id:close", core.Point{X: 3, Y: 4})
	a.PressAt("id:add", core.Point{X: 3, Y: 4})
	a.PressAt("id:title", core.Point{X: 5, Y: 6})
	a.PressAt("id:under", core.Point{X: 10, Y: 12})
	if want := []string{"close", "add", "title", "under"}; !slices.Equal(got, want) {
		t.Fatalf("PressAt reached %q, want %q", got, want)
	}
	if want := []core.Point{{X: 3, Y: 4}, {X: 3, Y: 4}, {X: 5, Y: 6}, {X: 10, Y: 12}}; !slices.Equal(at, want) {
		t.Fatalf("PressAt positions = %v, want %v", at, want)
	}

	// An unpressable sibling inside the same header root still blocks PressAt, and a point outside misses it.
	for _, pt := range []core.Point{{X: 30, Y: 10}, {X: 100, Y: 100}} {
		msg := fails(t, func(tb testing.TB) {
			Start(tb, app, opts...).PressAt("id:add", pt)
		})
		if !strings.Contains(msg, "nothing pressable at") {
			t.Errorf("PressAt(id:add, %v) failed with %q, want nothing pressable", pt, msg)
		}
	}
}
