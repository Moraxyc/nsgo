//go:build android && nsgotest

package android

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// TalkBack's context click and its double tap and hold, a long click, open the context menu of the view they are on or of the nearest around it, and of a canvas's node beside that node; a view with none offers neither (#5752).
func TestTouchRoutingOfAScreenReadersMenu(t *testing.T) {
	ready := make(chan *core.Scope, 1)
	menus := make(chan core.ContextMenuEvent, 4)
	open := func(e core.ContextMenuEvent) { menus <- e }
	window, err := testhost.Current().Open(func(cx *core.Scope) core.Node {
		ready <- cx
		return core.View{Children: []core.Node{
			core.View{OnContextMenu: open, Style: core.Style{Padding: core.All(20)}, Children: []core.Node{
				core.View{TestID: "row", Label: "Row", Role: core.RoleButton, OnPress: func(core.PressEvent) {}, Style: core.Style{Width: core.Pt(120), Height: core.Pt(40)}},
			}},
			core.View{OnContextMenu: open, Children: []core.Node{
				core.Canvas{TestID: "chart", Label: "Sales", Style: core.Style{Width: core.Pt(200), Height: core.Pt(100)}, Draw: func(d *core.Drawing, _ core.Size) {
					d.Node(core.CanvasNode{ID: "bar", Label: "March", Bounds: core.Bounds{Origin: core.Point{X: 50, Y: 30}, Size: core.Size{Width: 20, Height: 40}}})
				}},
			}},
			core.View{TestID: "plain", Label: "Plain", Style: core.Style{Width: core.Pt(40), Height: core.Pt(40)}},
			core.View{Disabled: func() bool { return true }, OnContextMenu: open, TestID: "off", Label: "Off", Style: core.Style{Width: core.Pt(40), Height: core.Pt(40)}},
		}}
	}, testhost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s := window.(*testSurface)
	defer s.s.engine.Close()
	<-ready
	s.Sync()
	ask := func(op map[string]any, want string) {
		t.Helper()
		op["op"] = "access-menu"
		deadline := time.Now().Add(5 * time.Second)
		for {
			got, err := s.ask(op)
			if err == nil && got == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%v answered %s, %v, want %s", op, got, err, want)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	const yes, no = `{"offered":true,"done":true}`, `{"offered":false,"done":false}`
	menu := func(what string, x, bottom core.Points) {
		t.Helper()
		select {
		case e := <-menus:
			if !e.Keyboard || e.PagePosition.X < x || e.PagePosition.X > x+2 || e.PagePosition.Y < bottom-2 || e.PagePosition.Y > bottom {
				t.Errorf("%s: the menu opens at %+v, want just inside (%v, %v)", what, e, x, bottom)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: no menu", what)
		}
	}
	for _, long := range []bool{false, true} {
		ask(map[string]any{"testID": "row", "long": long}, yes)
		menu("the row", 20, 60)
		ask(map[string]any{"testID": "chart", "part": 0, "long": long}, yes)
		menu("the canvas's node", 50, 80+70)
		ask(map[string]any{"testID": "plain", "long": long}, no)
		ask(map[string]any{"testID": "off", "long": long}, no)
	}
	if len(menus) != 0 {
		t.Errorf("%d menus too many", len(menus))
	}
}

// Offering a context menu leaves TalkBack's stops and what each reads as they are without one: a pressable still reads the texts in it, a row of what scrolls its own, and layout stays none; only stops offer the menu (#5752).
func TestTouchRoutingMenuLeavesScreenReaderStops(t *testing.T) {
	press := func(core.PressEvent) {}
	line := func(s string) core.Node { return core.Text{Content: s} }
	pages := map[string]func() core.Node{
		"a pressable with two texts": func() core.Node {
			return core.View{OnPress: press, Children: []core.Node{line("A"), line("B")}}
		},
		"a pressable with nested layout and a button": func() core.Node {
			return core.View{OnPress: press, Children: []core.Node{core.View{Children: []core.Node{line("A"), line("B")}}, core.View{OnPress: press, Label: "More", Style: core.Style{Width: core.Pt(20), Height: core.Pt(20)}}}}
		},
		"plain layout": func() core.Node {
			return core.View{Children: []core.Node{line("A"), core.View{Children: []core.Node{line("B"), line("C")}}}}
		},
		"a labelled group": func() core.Node {
			return core.View{Label: "Group", Children: []core.Node{line("A"), line("B")}}
		},
		"one accessible view": func() core.Node {
			return core.View{Accessible: true, Children: []core.Node{line("A"), line("B")}}
		},
		"a busy group": func() core.Node {
			return core.View{Busy: func() bool { return true }, Children: []core.Node{line("A"), line("B")}}
		},
		"rows in a scroll view": func() core.Node {
			return core.Scroll{Style: core.Style{Height: core.Pt(200)}, Children: []core.Node{
				line("A"),
				core.View{OnContextMenu: func(core.ContextMenuEvent) {}, Children: []core.Node{line("B"), line("C")}},
				core.View{OnPress: press, Children: []core.Node{line("D"), line("E")}},
			}}
		},
		"a canvas whose node has no action": func() core.Node {
			return core.Canvas{Label: "Sales", OnAccessibilityAction: func(core.CanvasActionEvent) {}, Style: core.Style{Width: core.Pt(200), Height: core.Pt(60)}, Draw: func(d *core.Drawing, _ core.Size) {
				d.Node(core.CanvasNode{ID: "bar", Label: "March", Bounds: core.Bounds{Size: core.Size{Width: 20, Height: 40}}})
			}}
		},
		"a canvas": func() core.Node {
			return core.Canvas{Label: "Sales", Style: core.Style{Width: core.Pt(200), Height: core.Pt(60)}, Draw: func(d *core.Drawing, _ core.Size) {
				d.Node(core.CanvasNode{ID: "bar", Label: "March", Bounds: core.Bounds{Size: core.Size{Width: 20, Height: 40}}})
			}}
		},
	}
	type stop struct {
		Reads      string
		Menu, Long bool
	}
	type step struct {
		name string
		menu bool
	}
	ready := make(chan *core.Scope, 1)
	var shown *core.Signal[step]
	window, err := testhost.Current().Open(func(cx *core.Scope) core.Node {
		shown = core.NewSignal(cx, step{})
		ready <- cx
		return core.Dynamic(func(*core.Scope) core.Node {
			at := shown.Get()
			if at.name == "" {
				return core.View{}
			}
			v := core.View{TestID: "page", Children: []core.Node{pages[at.name]()}}
			// Without the menu, the view listens to what makes it as important to TalkBack.
			if at.menu {
				v.OnContextMenu = func(core.ContextMenuEvent) {}
			} else {
				v.OnWheel = func(core.WheelEvent) bool { return false }
			}
			return core.View{Children: []core.Node{v}}
		})
	}, testhost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s := window.(*testSurface)
	defer s.s.engine.Close()
	cx := <-ready
	for name := range pages {
		stops := func(menu bool) []stop {
			t.Helper()
			for _, at := range []step{{}, {name, menu}} {
				cx.Post(func() { shown.Set(at) })
				s.Sync()
			}
			reply, err := s.ask(map[string]any{"op": "access-stops", "testID": "page"})
			var got []stop
			if err != nil || json.Unmarshal([]byte(reply), &got) != nil {
				t.Fatalf("%s: %v %s", name, err, reply)
			}
			return got
		}
		without, with := stops(false), stops(true)
		t.Logf("%s: %+v without, %+v with", name, without, with)
		reads := func(s []stop) (all []string) {
			for _, s := range s {
				all = append(all, s.Reads)
			}
			return
		}
		if len(without) == 0 || !slices.Equal(reads(without), reads(with)) {
			t.Errorf("%s: with a context menu the stops are %q, want %q", name, reads(with), reads(without))
		}
	}
}
