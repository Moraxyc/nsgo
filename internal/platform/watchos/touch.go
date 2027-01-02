//go:build ios

package watchos

import (
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// The host reports the one touch a watch has, on the whole surface;
// touch_logic.go finds the views it reaches, as the Linux backend does for its
// pointer: presses and long presses of the innermost view that takes
// them, and pans of the innermost that pans, which hold the scroll views
// around it still while they move.

func hostTouch(phase uint8, x, y, t float64) {
	if s == nil || !s.inputGate.allowTouch(s.test != nil, phase) {
		return
	}
	at := driver.Point{X: driver.Points(x), Y: driver.Points(y)}
	switch phase {
	case touchBegan:
		s.touchDown(at, t)
	case touchMoved:
		s.touchMove(at, t)
	case touchEnded:
		s.touchUp(at, t, false)
	case touchCancelled:
		s.touchUp(at, t, true)
	}
	s.flush()
}

func (s *surface) touchEnv() touchEnv {
	return touchEnv{
		tree: &s.watchTree,
		after: func(delay time.Duration, fn func()) {
			time.AfterFunc(delay, func() {
				apple.OnMain(func() {
					fn()
					s.flush()
				})
			})
		},
		report: func(n *watchNode, ev driver.Event) {
			if v := viewOf(n); v != nil {
				v.report(ev)
			}
		},
		dispatch: func(ev driver.Event) {
			if s.engine != nil {
				s.engine.Dispatch(ev)
			}
		},
		indexAt: func(n *watchNode, p driver.Point) int {
			if v := viewOf(n); v != nil {
				return v.indexAt(p)
			}
			return -1
		},
		isField: func(n *watchNode) bool {
			v := viewOf(n)
			return v != nil && v.field != nil
		},
		inputDisabled: s.viewInputDisabled,
		crown:         &s.crown,
	}
}

func (s *surface) touchDown(at driver.Point, t float64) { s.watchTouch.down(s.touchEnv(), at, t) }
func (s *surface) touchMove(at driver.Point, t float64) { s.watchTouch.move(s.touchEnv(), at, t) }
func (s *surface) touchUp(at driver.Point, t float64, cancelled bool) {
	s.watchTouch.up(s.touchEnv(), at, t, cancelled)
}
func (s *surface) touchesTaken() { s.watchTouch.touchesTaken(s.touchEnv()) }
func (s *surface) cancelPress()  { s.watchTouch.cancelPress(s.touchEnv()) }
func (s *surface) blockNative(v *view) {
	var n *watchNode
	if v != nil {
		n = v.watchNode
	}
	s.watchTouch.blockNative(s.touchEnv(), n)
}

// hit returns the innermost view under p that match takes, p in the
// coordinates of v's parent's content, the child drawn on top first.
func hit(v *view, p driver.Point, match func(*view) bool) *view {
	if v == nil {
		return nil
	}
	return viewOf(v.s.hitNode(v.watchNode, p, time.Now(), func(n *watchNode) bool {
		vw := viewOf(n)
		return vw != nil && match(vw)
	}))
}

// local is surface point at in v's coordinates.
func (s *surface) local(v *view, at driver.Point) driver.Point {
	return s.localNode(v.watchNode, at, time.Now())
}

// indexAt is the byte offset of the character at p in a text view, for
// presses on its links, or -1.
func (v *view) indexAt(p driver.Point) int {
	if v.layout == nil || v.kind != driver.KindText {
		return -1
	}
	return v.layout.IndexAt(cgPoint(p), cgRect(v.box))
}
