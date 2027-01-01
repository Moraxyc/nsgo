//go:build darwin

package apple

import (
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// LayoutHost supplies a backend's native views and placement to the shared layout transition lifecycle. Now is the frame clock; Start is when a new frame motion on a transition starts, which UIKit moves back to when the keyboard started moving.
type LayoutHost[V comparable] struct {
	Motions map[V]*LayoutMotion
	Ghosts  *[]*LayoutGhost
	Native  func(V) objc.ID
	Framed  func(V) bool
	Frame   func(V) driver.Bounds
	Shift   func(V) driver.Point
	Place   func(V, driver.Bounds)
	Restyle func(V)
	Disable func(V)
	Now     func() time.Duration
	Start   func(*driver.LayoutTransition) time.Duration
	Tick    func()
}

func (host LayoutHost[V]) motion(v V) *LayoutMotion {
	if m := host.Motions[v]; m != nil {
		return m
	}
	m := &LayoutMotion{}
	host.Motions[v] = m
	return m
}

// SetFrame animates a changed frame from where it shows on the transition the item carries, retargeting a running motion with its velocity or onto the curve of a keyboard already moving, and turns a running motion toward a frame that continues it.
func (host LayoutHost[V]) SetFrame(v V, item *driver.MountItem) {
	frame, m := host.Frame(v), host.Motions[v]
	target := frame
	if m != nil && m.Frame != nil {
		target = m.Frame.Target()
	}
	if item.Frame == target && host.Framed(v) {
		return
	}
	if transition := item.Transition(); transition != nil && host.Framed(v) {
		m = host.motion(v)
		now, start := host.Now(), host.Start(transition)
		switch {
		case m.Frame == nil:
			motion := driver.StartLayoutMotion(frame, item.Frame, *transition, start)
			m.Frame = &motion
		case transition.Curve == driver.LayoutKeyboard && start < now:
			m.Frame.Join(item.Frame, *transition, start, now)
		default:
			m.Frame.Retarget(item.Frame, *transition, now)
		}
		host.Tick()
		return
	}
	if m != nil && m.Frame != nil && item.Continues() {
		m.Frame.Redirect(item.Frame)
		return
	}
	if m != nil {
		m.Frame = nil
	}
	host.Place(v, item.Frame)
}

// Appear starts an inserted view appearing on transition, unless nil.
func (host LayoutHost[V]) Appear(v V, transition *driver.LayoutTransition) {
	if transition == nil {
		return
	}
	m := host.motion(v)
	m.Appear, m.AppearStart, m.AppearFirstFrame = transition, host.Now(), transition.Curve != driver.LayoutKeyboard
	host.Tick()
}

// Match moves a replacement from its predecessor's box in the new parent on transition, unless nil.
func (host LayoutHost[V]) Match(v, old V, transition *driver.LayoutTransition) {
	var zero V
	if transition == nil || old == zero || !host.Framed(old) || !host.Framed(v) {
		return
	}
	native, previous := host.Native(v), host.Native(old)
	parent := native.Send(layoutSuperview)
	if parent == 0 || previous.Send(layoutSuperview) == 0 {
		return
	}
	r := objc.Send[CGRect](parent, sel("convertRect:fromView:"), objc.Send[CGRect](previous, selBounds), previous)
	shift := host.Shift(v)
	from := driver.Bounds{
		Origin: driver.Point{X: driver.Points(r.Origin.X) - shift.X, Y: driver.Points(r.Origin.Y) - shift.Y},
		Size:   driver.Size{Width: driver.Points(r.Size.Width), Height: driver.Points(r.Size.Height)},
	}
	previous.Send(selSetHidden, true)
	m := host.motion(v)
	m.Appear = nil
	motion := driver.StartLayoutMotion(from, host.Frame(v), *transition, host.Start(transition))
	m.Frame = &motion
	host.Place(v, from)
	host.Restyle(v)
	host.Tick()
}

// Vanish retains a deleted view while it leaves on transition, unless nil, and lets UIKit disable its input.
func (host LayoutHost[V]) Vanish(v V, transition *driver.LayoutTransition) bool {
	if transition == nil || !host.Framed(v) {
		return false
	}
	native := host.Native(v)
	if native.Send(layoutSuperview) == 0 {
		return false
	}
	native.Send(sel("retain"))
	if host.Disable != nil {
		host.Disable(v)
	}
	*host.Ghosts = append(*host.Ghosts, NewLayoutGhost(native, transition, host.Now()))
	host.Tick()
	return true
}
