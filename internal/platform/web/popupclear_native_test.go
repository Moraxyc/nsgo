//go:build js && wasm

package web

import (
	"math"
	"syscall/js"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
)

// A button's menu opens under it, or above it where it does not fit below, from the button's leading edge, or against its trailing one where that leaves the window (#6976). A menu opened at a point keeps ending at the point. Run in a browser: nsgo test -target web.
func TestPopupMenuClearsItsButton(t *testing.T) {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		t.Skip("no document here: run with nsgo test -target web")
	}
	e := engine.Start(alertTestPlatform{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{})
	defer e.Close()
	host := doc.Call("createElement", "div")
	setStyle(host, map[string]string{"position": "fixed", "inset": "0"})
	doc.Get("body").Call("appendChild", host)
	defer host.Call("remove")
	width, height := js.Global().Get("innerWidth").Float(), js.Global().Get("innerHeight").Float()
	entries := []driver.MenuEntry{{ID: 1, Label: "Open"}, {ID: 2, Label: "Paste"}, {ID: 3, Label: "Duplicate the selection"}, {ID: 4, Label: "Print"}}
	const w, h = 100, 32
	for _, rtl := range []bool{false, true} {
		// open returns the menu's edges.
		open := func(from driver.Bounds) (left, top, right, bottom float64) {
			s := &surface{doc: doc, engine: e, host: host, rtl: rtl}
			it := driver.NewPopupMenuItem(1, from, entries)
			s.showPopup(&it)
			defer s.closePopup()
			r := s.popup.panels[0].el.Call("getBoundingClientRect")
			return r.Get("left").Float(), r.Get("top").Float(), r.Get("right").Float(), r.Get("bottom").Float()
		}
		for _, c := range []struct {
			name  string
			x, y  float64
			above bool
			// toLeft is whether the menu lies against the button's right edge.
			toLeft bool
		}{
			{"top", width/2 - w/2, 100, false, rtl},
			{"bottom", width/2 - w/2, height - 60, true, rtl},
			{"right", width - 10 - w, 100, false, true},
			{"bottom right", width - 10 - w, height - 60, true, true},
			{"left", 10, 100, false, false},
			{"bottom left", 10, height - 60, true, false},
		} {
			left, top, right, bottom := open(driver.Bounds{Origin: driver.Point{X: driver.Points(c.x), Y: driver.Points(c.y)}, Size: driver.Size{Width: w, Height: h}})
			got, want := [2]float64{left, top}, [2]float64{c.x, c.y + h}
			if c.toLeft {
				got[0], want[0] = right, c.x+w
			}
			if c.above {
				got[1], want[1] = bottom, c.y
			}
			if math.Abs(got[0]-want[0]) > 1 || math.Abs(got[1]-want[1]) > 1 {
				t.Errorf("rtl %v, %s: the menu is at (%.1f, %.1f) to (%.1f, %.1f) for a button at (%.1f, %.1f) to (%.1f, %.1f)", rtl, c.name, left, top, right, bottom, c.x, c.y, c.x+w, c.y+h)
			}
		}
		at := driver.Point{X: driver.Points(width / 2), Y: driver.Points(height - 20)}
		if _, _, _, bottom := open(driver.Bounds{Origin: at}); math.Abs(bottom-float64(at.Y)) > 1 {
			t.Errorf("rtl %v: a menu opened at %v ends at %.1f", rtl, at, bottom)
		}
	}
}
