package textselect

import (
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

const (
	// AutoScrollProbeInterval is the nominal 60 Hz frame step used to check
	// whether a drag point lies in a scroll viewport's edge band and can move it.
	AutoScrollProbeInterval = 16 * time.Millisecond

	// AutoScrollMaxDelta caps the elapsed time applied in one frame tick so
	// a stalled frame clock does not jump past large stretches of content.
	AutoScrollMaxDelta = 50 * time.Millisecond
)

// Port is the visible part of a scroll viewport, in the points of its scroll view.
type Port struct {
	Left, Top, Right, Bottom driver.Points
}

// Empty reports whether r has no positive area.
func (r Port) Empty() bool { return r.Right <= r.Left || r.Bottom <= r.Top }

// Intersect returns the overlap of r and o.
func (r Port) Intersect(o Port) Port {
	return Port{
		Left:   max(r.Left, o.Left),
		Top:    max(r.Top, o.Top),
		Right:  min(r.Right, o.Right),
		Bottom: min(r.Bottom, o.Bottom),
	}
}

// ScrollTree adapts a desktop backend's view tree for selection edge
// autoscrolling. Into maps a point of the window into a view as it is drawn,
// to infinity where it shows no point of it, and Out maps back.
type ScrollTree[V comparable] struct {
	Root        V
	Parent      func(V) (V, bool)
	Deleted     func(V) bool
	IsScroll    func(V) bool
	Style       func(V) *driver.ViewStyle
	Config      func(V) *driver.ScrollConfig
	Offset      func(V) driver.Point
	ClampOffset func(V, driver.Point) driver.Point
	Size        func(V) driver.Size
	Into, Out   func(V, driver.Point) driver.Point
	// Speed is how fast a drag at at scrolls a visible viewport of length, both
	// along one axis, in points per second: negative back, 0 not at all. Nil is
	// EdgeSpeed.
	Speed func(at, length float32) float32
}

// ScrollPort clips scroll view v's viewport to the root window and any
// clipping or scrollable ancestors, in v's own points.
func (t ScrollTree[V]) ScrollPort(v V) (Port, bool) {
	var zero V
	if v == zero {
		return Port{}, false
	}
	size := t.Size(v)
	r := Port{Right: size.Width, Bottom: size.Height}
	for a, ok := v, true; ok; a, ok = t.Parent(a) {
		st := t.Style(a)
		if t.Deleted(a) || st.Hidden {
			return Port{}, false
		}
		_, hasParent := t.Parent(a)
		if !hasParent && a != t.Root {
			return Port{}, false
		}
		if a != v && hasParent && !t.IsScroll(a) && !st.Clip {
			continue
		}
		x, y, width, height, _ := st.ClipBox(t.Size(a))
		clip, ok := driver.Bounds{Origin: driver.Point{X: driver.Points(x), Y: driver.Points(y)}, Size: driver.Size{Width: driver.Points(width), Height: driver.Points(height)}}, true
		if a != v {
			clip, ok = mapBounds(clip, func(p driver.Point) driver.Point { return t.Into(v, t.Out(a, p)) })
		}
		if !ok {
			return Port{}, false
		}
		r = r.Intersect(Port{
			Left:   clip.Origin.X,
			Top:    clip.Origin.Y,
			Right:  clip.Origin.X + clip.Size.Width,
			Bottom: clip.Origin.Y + clip.Size.Height,
		})
	}
	return r, !r.Empty()
}

// ScrollTarget chooses the innermost scrollable ancestor of source that can
// move toward p, a point of the window, during dt. A clipped inner view uses its visible port, and an
// exhausted one leaves an outer scroll view a chance to move at its own edge.
// It returns the zero value of V when no scroll view should move.
func (t ScrollTree[V]) ScrollTarget(source V, p driver.Point, dt time.Duration) (V, driver.Point) {
	var zero V
	if source == zero || dt <= 0 {
		return zero, driver.Point{}
	}
	seconds := float32(dt.Seconds())
	speed := t.Speed
	if speed == nil {
		speed = EdgeSpeed
	}
	for v, ok := source, true; ok; v, ok = t.Parent(v) {
		if t.Deleted(v) || t.Style(v).Hidden {
			return zero, driver.Point{}
		}
		if !t.IsScroll(v) {
			continue
		}
		cfg := t.Config(v)
		if cfg.Behavior.NoScroll {
			continue
		}
		port, visible := t.ScrollPort(v)
		if !visible {
			continue
		}
		at := t.Into(v, p)
		if !finite(at) {
			continue
		}
		offset := t.Offset(v)
		to := offset
		if cfg.Horizontal || cfg.Zooms() {
			to.X += driver.Points(speed(float32(at.X-port.Left), float32(port.Right-port.Left)) * seconds)
		}
		if !cfg.Horizontal || cfg.Zooms() {
			to.Y += driver.Points(speed(float32(at.Y-port.Top), float32(port.Bottom-port.Top)) * seconds)
		}
		if to == offset {
			continue
		}
		to = t.ClampOffset(v, to)
		if to != offset {
			return v, to
		}
	}
	return zero, driver.Point{}
}

// EdgeSpeed follows the editor's edge-scroll shape: a 16-point band,
// increasing from 12 to 64 points per 16 ms tick, expressed per second so it
// follows the native frame clock independently of the display's refresh rate.
func EdgeSpeed(at, length float32) float32 {
	if length <= 0 {
		return 0
	}
	inner := min(float32(16), length/4)
	past, direction := inner-at, float32(-1)
	if at > length-inner {
		past, direction = at-(length-inner), 1
	} else if at >= inner {
		return 0
	}
	return direction * (12 + min(past/(inner+80), 1)*52) * (1000 / 16.0)
}
