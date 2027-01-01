//go:build android && nsgotest

package android

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// actionCancel is MotionEvent.ACTION_CANCEL.
const actionCancel = 3

// magnified drives a finger over an app and reads what the system's magnifier shows.
type magnified struct {
	t    *testing.T
	live *testSurface
}

func (m magnified) finger(action int, x, y core.Points) {
	m.t.Helper()
	if err := m.live.do(map[string]any{"op": "motion", "action": action, "pointers": []map[string]any{{"ID": 0, "X": x, "Y": y}}}); err != nil {
		m.t.Fatal(err)
	}
}

// at is the middle of what the magnifier shows, in the surface's points, and false while none shows.
func (m magnified) at() (driver.Point, bool) {
	m.t.Helper()
	data, err := m.live.ask(map[string]any{"op": "magnifier"})
	if err != nil {
		m.t.Fatal(err)
	}
	var p driver.Point
	if data == "" {
		return p, false
	}
	if err := json.Unmarshal([]byte(data), &p); err != nil {
		m.t.Fatal(err)
	}
	return p, true
}

// shows waits for the magnifier over x, y.
func (m magnified) shows(what string, x, y core.Points) {
	m.t.Helper()
	var p driver.Point
	var ok bool
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if p, ok = m.at(); ok && math.Abs(float64(p.X-x)) < 2 && math.Abs(float64(p.Y-y)) < 2 {
			return
		}
	}
	m.t.Errorf("%s: the magnifier shows %v (%v), want %v, %v", what, p, ok, x, y)
}

// gone waits for the magnifier to leave.
func (m magnified) gone(what string) {
	m.t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if _, ok := m.at(); !ok {
			return
		}
	}
	m.t.Errorf("%s: the magnifier still shows", what)
}

// The system's magnifier shows over the end of a selection a long press or a handle moves, where the text is drawn, and goes with what ends the touch.
func TestLongPressSelectionMagnifies(t *testing.T) {
	var hidden *core.Signal[bool]
	scaled := at(80, 300, 200, 40) // shows from 0 to 400 and 280 to 360
	scaled.Transform = core.Transform{Scale: 2, TranslateX: 20}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		hidden = core.NewSignal(cx, false)
		word := func(label string, st core.Style) core.Node {
			st.AlignItems = core.AlignStart
			return core.View{Style: st, Selectable: true, Children: []core.Node{core.Text{Label: label, Content: "Magnified", Style: core.Style{FontSize: 20}}}}
		}
		return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			core.View{StyleFunc: func() core.Style {
				if hidden.Get() {
					return core.Style{Display: core.DisplayNone}
				}
				return core.Style{}
			}, Children: []core.Node{word("plain", at(80, 160, 200, 40))}},
			word("scaled", scaled),
		}}
	})
	m := magnified{t, testhost.Current().(*host).live}
	b := app.Find("label:plain").Bounds()
	right, bottom, middle := b.Origin.X+b.Size.Width, b.Origin.Y+b.Size.Height, b.Origin.Y+b.Size.Height/2

	m.finger(actionDown, right-10, middle)
	m.gone("before the long press")
	m.shows("held", right-10, middle)
	m.finger(actionUp, right-10, middle)
	m.gone("lifted")

	handle := func() {
		t.Helper()
		m.finger(actionDown, right+4, bottom+8)
		m.shows("a handle taken", right, middle)
	}
	handle()
	m.finger(actionMove, right-30, bottom+8)
	time.Sleep(200 * time.Millisecond)
	if p, ok := m.at(); !ok || p.X > right-10 {
		t.Errorf("a handle dragged: the magnifier shows %v (%v), want it moved left of %v", p, ok, right-10)
	}
	m.finger(actionMove, right+4, bottom+8)
	m.shows("a handle dragged back", right, middle)
	m.finger(actionCancel, right+4, bottom+8)
	m.gone("cancelled")

	handle()
	app.Post(func() { hidden.Set(true) })
	app.Settle()
	m.gone("hidden")
	m.finger(actionCancel, right+4, bottom+8)
	app.Post(func() { hidden.Set(false) })
	app.Settle()

	// The scaled text's layout box, as its view shows it: twice as large around the middle, 20 points to the right.
	b = app.Find("label:scaled").Bounds()
	x, y := 180+(b.Origin.X+b.Size.Width-180)*2+20, 320+(b.Origin.Y+b.Size.Height/2-320)*2
	m.finger(actionDown, x-10, y)
	m.shows("held on scaled text", x-10, y)
	m.finger(actionUp, x-10, y)
	m.gone("lifted from scaled text")
	m.finger(actionDown, 40, 600)
	m.finger(actionUp, 40, 600)
}

// A custom text control's caret is magnified where its view draws it, until the control hides it or leaves.
func TestLongPressSelectControlMagnifies(t *testing.T) {
	var plain, turned core.Ref
	var there *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		there = core.NewSignal(cx, true)
		spun := at(80, 300, 200, 40) // shows from 160 to 200 and 220 to 420
		spun.Transform = core.Transform{Rotate: 90}
		return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			core.Show{When: there.Get, Then: func(*core.Scope) core.Node { return core.View{Ref: &plain, Style: at(80, 160, 200, 40)} }},
			core.View{Ref: &turned, Style: spun},
		}}
	})
	m := magnified{t, testhost.Current().(*host).live}
	show := func(r *core.Ref, x, y core.Points, caret core.Bounds) {
		app.Post(func() { r.ShowTextLoupe(core.Point{X: x, Y: y}, caret) })
		app.Settle()
	}
	caret := func(x, y core.Points) core.Bounds {
		return core.Bounds{Origin: core.Point{X: x, Y: y}, Size: core.Size{Width: 2, Height: 20}}
	}
	show(&plain, 120, 220, caret(119, 170))
	m.shows("at the caret", 120, 180)
	show(&plain, 150, 220, caret(149, 170))
	m.shows("moved", 150, 180)
	show(&plain, 150, 220, core.Bounds{})
	m.shows("without a caret", 150, 220)
	app.Post(plain.HideTextLoupe)
	app.Settle()
	m.gone("hidden by the control")
	// 50 points along the turned line and 20 down it: 50 down from its top and in its middle.
	show(&turned, 210, 272, caret(129, 310))
	m.shows("on a turned line", 180, 272)
	show(&plain, 120, 220, caret(119, 170))
	m.shows("in another control", 120, 180)
	app.Post(func() { there.Set(false) })
	app.Settle()
	m.gone("removed")
	show(&turned, 210, 272, caret(129, 310))
	m.shows("before the window leaves", 180, 272)
	if err := m.live.BlurWindow(); err != nil {
		t.Fatal(err)
	}
	m.gone("paused")
}
