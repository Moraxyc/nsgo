//go:build android && nsgotest

package android

import (
	"math"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// keyboardLayout is a page that can lay out for the software keyboard its focused field brings up.
type keyboardLayout struct {
	*keyboardRotation
	field, scroll core.Ref
	post          func(func())
	dismiss       func()
	// room is what the page leaves free at its bottom.
	room *core.Signal[core.Points]
}

// openKeyboardLayout shows page and waits until the keyboard is up.
func openKeyboardLayout(t *testing.T, page func(p *keyboardLayout) core.Node) *keyboardLayout {
	t.Helper()
	var covered atomic.Uint64
	var window atomic.Pointer[driver.Size]
	window.Store(&driver.Size{})
	p := &keyboardLayout{keyboardRotation: &keyboardRotation{t: t}}
	s, err := testhost.Current().Open(func(cx *core.Scope) core.Node {
		p.post, p.dismiss = cx.Post, cx.DismissKeyboard
		p.room = core.NewSignal[core.Points](cx, 0)
		cx.Effect(func() { covered.Store(math.Float64bits(float64(cx.Env().KeyboardHeight()))) })
		cx.Effect(func() { size := cx.Env().Window(); window.Store(&size) })
		return page(p)
	}, testhost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	p.s = s.(*testSurface)
	p.keyboard = func() float64 { return math.Float64frombits(covered.Load()) }
	p.size = func() driver.Size { return *window.Load() }
	p.toEnd = func() {
		p.post(func() { p.scroll.ScrollTo(core.Point{}, false) })
		p.s.Sync()
		p.post(func() { p.scroll.ScrollTo(core.Point{Y: 10000}, false) })
	}
	p.settle(false)
	return p
}

// layOut has the page leave room free at its bottom, and waits until it does.
func (p *keyboardLayout) layOut(room float64) {
	p.room.Set(core.Points(room))
	p.s.Sync()
	p.settle(false)
}

// checkEnds checks the end of the page with the keyboard as it is, away, and opened anew. The page leaves room free at its bottom, keyboard or not.
func (p *keyboardLayout) checkEnds(room float64) {
	p.t.Helper()
	p.checkEnd()
	p.post(p.dismiss)
	if !waitKeyboard(func() bool { return p.keyboard() == 0 }) {
		p.t.Fatal("the keyboard stayed up")
	}
	p.checkEndAt(float64(p.size().Height) - room)
	p.post(p.field.Focus)
	p.settle(false)
	p.checkEnd()
}

func (p *keyboardLayout) input() core.Node {
	return core.Input{Ref: &p.field, TestID: "field", AutoFocus: true, Style: core.Style{Height: core.Pt(48)}}
}

func (p *keyboardLayout) rows() []core.Node {
	return []core.Node{p.input(), core.View{Style: core.Style{Height: core.Pt(2000)}}, keyboardEnd()}
}

// The scroll view has the room the keyboard takes of it as the keyboard comes up. A page that then ends above the keyboard leaves nothing for it to cover, and one that goes behind it again does.
func TestLayoutForKeyboardResizesScroll(t *testing.T) {
	p := openKeyboardLayout(t, func(p *keyboardLayout) core.Node {
		return core.View{
			StyleFunc: func() core.Style {
				return core.Style{FlexGrow: 1, Padding: core.Edges{Bottom: p.room.Get()}}
			},
			Children: []core.Node{core.Scroll{Ref: &p.scroll, TestID: "scroll", Style: fillStyle, Children: p.rows()}},
		}
	})
	keyboard := p.keyboard()
	p.checkEnd()
	p.layOut(keyboard)
	p.checkEnds(keyboard)
	p.layOut(0)
	p.checkEnds(0)
}

// A scroll view of a fixed height is moved, and not laid out itself.
func TestLayoutForKeyboardMovesScroll(t *testing.T) {
	p := openKeyboardLayout(t, func(p *keyboardLayout) core.Node {
		return core.View{
			StyleFunc: func() core.Style {
				return core.Style{FlexGrow: 1, JustifyContent: core.JustifyEnd, Padding: core.Edges{Bottom: p.room.Get()}}
			},
			Children: []core.Node{core.View{Children: []core.Node{
				core.Scroll{Ref: &p.scroll, TestID: "scroll", Style: core.Style{Height: core.Pt(360)}, Children: p.rows()},
			}}},
		}
	})
	keyboard := p.keyboard()
	p.checkEnd()
	p.layOut(keyboard)
	p.checkEnd()
	p.layOut(0)
	p.checkEnd()
}

// A bottom padding of the keyboard's height animates with the keyboard.
func TestLayoutForKeyboardFollowsItsMotion(t *testing.T) {
	p := openKeyboardLayout(t, func(p *keyboardLayout) core.Node {
		return core.View{
			Style: core.Style{FlexGrow: 1, PaddingEnv: core.EnvEdges{Bottom: core.EnvKeyboard}},
			Children: []core.Node{core.Scroll{Ref: &p.scroll, TestID: "scroll", Style: fillStyle, Children: []core.Node{
				core.View{Style: core.Style{Height: core.Pt(1200)}}, p.input(), core.View{Style: core.Style{Height: core.Pt(1200)}}, keyboardEnd(),
			}}},
		}
	})
	p.check("with the keyboard up")
	p.checkEnds(0)
}

// The field at the end of the page is where the platform would pull the offset back as the scroll view takes a new size without the room it needs there.
func TestLayoutForKeyboardKeepsFocusedField(t *testing.T) {
	p := openKeyboardLayout(t, func(p *keyboardLayout) core.Node {
		return core.View{
			StyleFunc: func() core.Style {
				return core.Style{FlexGrow: 1, Padding: core.Edges{Bottom: p.room.Get()}}
			},
			Children: []core.Node{core.Scroll{Ref: &p.scroll, TestID: "scroll", Style: fillStyle, Children: []core.Node{
				core.View{Style: core.Style{Height: core.Pt(1200)}}, p.input(), core.View{Style: core.Style{Height: core.Pt(12)}},
			}}},
		}
	})
	p.check("with the keyboard up")
	rest, full, keyboard := p.box("field"), p.box("scroll").Height, p.keyboard()
	for _, room := range []float64{keyboard, 0, keyboard / 2, keyboard, 0} {
		p.room.Set(core.Points(room))
		p.s.Sync()
		var far float64
		for end := time.Now().Add(700 * time.Millisecond); time.Now().Before(end); time.Sleep(4 * time.Millisecond) {
			if d := p.box("field").Y - rest.Y; math.Abs(d) > math.Abs(far) {
				far = d
			}
		}
		if math.Abs(far) > 1 {
			t.Errorf("the field moved by %v as the page left %v of the keyboard's %v free", far, room, keyboard)
		}
		if scroll := p.box("scroll"); math.Abs(scroll.Height-(full-room)) > 1 {
			t.Fatalf("the scroll view is %v high, want %v", scroll.Height, full-room)
		}
		p.check("laid out")
	}
}
