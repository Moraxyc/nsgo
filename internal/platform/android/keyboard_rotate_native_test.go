//go:build android && nsgotest

package android

import (
	"encoding/json"
	"math"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// keyboardRotation is a page that puts its field lower in portrait than in landscape, as a header that gives way to the content does, and scrolls in both.
type keyboardRotation struct {
	t        *testing.T
	s        *testSurface
	turn     func(core.Orientation)
	keyboard func() float64
	size     func() driver.Size
	toEnd    func()
	scrolls  atomic.Int32
}

// openKeyboardRotation shows the page in portrait with its field, below under the top of the page, focused.
func openKeyboardRotation(t *testing.T, below core.Points) *keyboardRotation {
	t.Helper()
	p := &keyboardRotation{t: t}
	var covered atomic.Uint64
	var window atomic.Pointer[driver.Size]
	var orientation *core.Signal[core.Orientation]
	var scroll core.Ref
	s, err := testhost.Current().Open(func(cx *core.Scope) core.Node {
		orientation = core.NewSignal[core.Orientation](cx, core.OrientationPortrait)
		p.toEnd = func() { cx.Post(func() { scroll.ScrollTo(core.Point{Y: 10000}, false) }) }
		cx.Effect(func() { covered.Store(math.Float64bits(float64(cx.Env().KeyboardHeight()))) })
		cx.Effect(func() { size := cx.Env().Window(); window.Store(&size) })
		portrait := func() bool { size := cx.Env().Window(); return size.Height > size.Width }
		return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			core.Each(func() []core.Orientation { return []core.Orientation{orientation.Get()} },
				func(o core.Orientation) core.Orientation { return o },
				func(cx *core.Scope, o func() core.Orientation, _ func() int) core.Node {
					cx.RequestOrientation(o())
					return nil
				}),
			core.View{StyleFunc: func() core.Style {
				if portrait() {
					return core.Style{Height: core.Pt(240)}
				}
				return core.Style{Height: core.Pt(40)}
			}},
			core.Scroll{Ref: &scroll, TestID: "scroll", Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0)}, OnScroll: func(core.ScrollEvent) { p.scrolls.Add(1) },
				Children: []core.Node{
					core.View{Style: core.Style{Height: core.Pt(below)}},
					core.Input{TestID: "field", AutoFocus: true, Style: core.Style{Height: core.Pt(48)}},
					core.View{Style: core.Style{Height: core.Pt(1200)}},
					core.View{TestID: "end", Style: core.Style{Height: core.Pt(20), Background: core.RGB(0x3366cc)}},
				}},
		}}
	}, testhost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	p.s = s.(*testSurface)
	p.keyboard = func() float64 { return math.Float64frombits(covered.Load()) }
	p.size = func() driver.Size {
		if size := window.Load(); size != nil {
			return *size
		}
		return driver.Size{}
	}
	p.turn = func(o core.Orientation) { orientation.Set(o); p.s.Sync() }
	return p
}

type keyboardBox struct{ X, Y, Width, Height float64 }

func (p *keyboardRotation) box(testID string) keyboardBox {
	p.t.Helper()
	boxes := p.boxes(testID)
	if len(boxes) != 1 {
		p.t.Fatalf("%d views show %s, want 1", len(boxes), testID)
	}
	return boxes[0]
}

func (p *keyboardRotation) boxes(testID string) []keyboardBox {
	p.t.Helper()
	data, err := p.s.ask(map[string]any{"op": "view-metrics", "testID": testID})
	if err != nil {
		p.t.Fatal(err)
	}
	var out []keyboardBox
	if err := json.Unmarshal([]byte(data), &out); err != nil {
		p.t.Fatal(err)
	}
	return out
}

// settle waits until the window has the orientation with its keyboard up and nothing has moved for a while.
func (p *keyboardRotation) settle(landscape bool) {
	p.t.Helper()
	up := func() bool {
		size := p.size()
		return size.Width > 0 && (size.Width > size.Height) == landscape && p.keyboard() > 0
	}
	if !waitKeyboard(up) {
		p.t.Skipf("the device shows no keyboard in a window of %v (landscape %v)", p.size(), landscape)
	}
	type state struct {
		field, scroll keyboardBox
		keyboard      float64
	}
	var last state
	since := time.Now()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		now := state{p.box("field"), p.box("scroll"), p.keyboard()}
		if now != last || !up() {
			last, since = now, time.Now()
		}
		if time.Since(since) > time.Second {
			return
		}
	}
	p.t.Fatal("the page did not come to rest")
}

// check fails unless the field is between the top of its scroll view and the keyboard.
func (p *keyboardRotation) check(when string) {
	p.t.Helper()
	field, scroll := p.box("field"), p.box("scroll")
	top := float64(p.size().Height) - p.keyboard()
	p.t.Logf("%s: field %+v, scroll %+v, keyboard from %v", when, field, scroll, top)
	if field.Y < scroll.Y-1 || field.Y+field.Height > top+1 {
		p.t.Errorf("%s: the field is at %v to %v, want it between the scroll view's top at %v and the keyboard at %v", when, field.Y, field.Y+field.Height, scroll.Y, top)
	}
}

// checkEnd scrolls to the end of the page, which stops on the keyboard: the scroll view has just the room the keyboard takes of it.
func (p *keyboardRotation) checkEnd() {
	p.t.Helper()
	p.checkEndAt(float64(p.size().Height) - p.keyboard())
}

func (p *keyboardRotation) checkEndAt(bottom float64) {
	p.t.Helper()
	p.toEnd()
	var end []keyboardBox
	if !waitKeyboard(func() bool {
		end = p.boxes("end")
		return len(end) == 1 && math.Abs(end[0].Y+end[0].Height-bottom) <= 1
	}) {
		p.t.Errorf("scrolled to its end, the page's last view is at %+v, want its bottom at %v", end, bottom)
	}
}

// The insets of a rotation come while the views are still where the old size put them, so a scroll measured then takes the field away from where the new layout shows it.
func TestRotatingKeepsFocusedFieldInView(t *testing.T) {
	p := openKeyboardRotation(t, 20)
	p.settle(false)
	p.check("in portrait")
	if n := p.scrolls.Load(); n != 0 {
		t.Errorf("the keyboard scrolled a field it does not cover %d times", n)
	}
	p.turn(core.OrientationLandscape)
	p.settle(true)
	p.check("turned to landscape")
	if y := p.box("field").Y - p.box("scroll").Y; math.Abs(y-20) > 1 {
		t.Errorf("the page scrolled a field the keyboard does not cover: it is %v below the scroll view's top, want 20", y)
	}
	p.checkEnd()
	p.turn(core.OrientationPortrait)
	p.settle(false)
	p.check("turned back to portrait")
}

// A field the keyboard covers is scrolled above it in each orientation.
func TestRotatingScrollsCoveredFieldAboveKeyboard(t *testing.T) {
	p := openKeyboardRotation(t, 300)
	p.settle(false)
	p.check("in portrait")
	p.turn(core.OrientationLandscape)
	p.settle(true)
	p.check("turned to landscape")
	p.turn(core.OrientationPortrait)
	p.settle(false)
	p.check("turned back to portrait")
}
