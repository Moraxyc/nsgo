package nsgotest

import (
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// scrollStart returns where in box, the part of scroll that shows, a gesture that scrolls it by step starts: the middle, or, where a view there takes the gesture for itself, the nearest point that none does. A gesture that moved nothing from the points of tried starts elsewhere.
func (a *App) scrollStart(scroll *View, box driver.Bounds, step driver.Point, tried []driver.Point) driver.Point {
	mid := driver.Point{X: box.Origin.X + box.Size.Width/2, Y: box.Origin.Y + box.Size.Height/2}
	if len(tried) == 0 && a.scrollsAt(scroll, mid) {
		return mid
	}
	// The middle of each strip between the edges of the views that take gestures, and points beside the middle for what the model does not know of.
	xs := []driver.Points{box.Origin.X, box.Origin.X + box.Size.Width}
	ys := []driver.Points{box.Origin.Y, box.Origin.Y + box.Size.Height}
	for _, v := range a.views {
		if !takesScroll(v) || !v.within(scroll) || v == scroll {
			continue
		}
		f := v.zoomedFrame()
		if f.Origin.X >= xs[1] || f.Origin.X+f.Size.Width <= xs[0] || f.Origin.Y >= ys[1] || f.Origin.Y+f.Size.Height <= ys[0] {
			continue
		}
		xs = append(xs, min(max(f.Origin.X, xs[0]), xs[1]), min(max(f.Origin.X+f.Size.Width, xs[0]), xs[1]))
		ys = append(ys, min(max(f.Origin.Y, ys[0]), ys[1]), min(max(f.Origin.Y+f.Size.Height, ys[0]), ys[1]))
	}
	best, bestClear, bestCost := mid, false, math.Inf(1)
	for _, y := range startsBetween(ys, mid.Y) {
		for _, x := range startsBetween(xs, mid.X) {
			p := driver.Point{X: x, Y: y}
			if slices.Contains(tried, p) {
				continue
			}
			clear := a.scrollsAt(scroll, p)
			// A finger moves against step: one that starts by the edge it moves to has less of the viewport to cross.
			cost := math.Hypot(float64(x-mid.X), float64(y-mid.Y)) +
				shortOf(x, step.X, box.Origin.X, box.Size.Width) + shortOf(y, step.Y, box.Origin.Y, box.Size.Height)
			if clear && !bestClear || clear == bestClear && cost < bestCost {
				best, bestClear, bestCost = p, clear, cost
			}
		}
	}
	return best
}

// scrollsAt reports whether a gesture at the surface point p reaches scroll before a view that takes it.
func (a *App) scrollsAt(scroll *View, p driver.Point) bool {
	for v := a.viewAt(p, func(*View) bool { return true }); v != nil; v = v.Parent {
		if v == scroll {
			return true
		}
		if takesScroll(v) {
			return false
		}
	}
	return false // something over scroll
}

// takesScroll reports whether v may keep a scroll gesture that starts on it from the scroll view around it: it scrolls itself, hosts a view of the platform's that may, or hears the gesture. An input of several lines does even with nothing to scroll, as AppKit's text view does.
func takesScroll(v *View) bool {
	switch v.Kind {
	case KindInput:
		return v.Input.Multiline
	case KindScroll:
		return !v.Scroll.Behavior.NoScroll
	case KindWeb, KindNative:
		return true
	}
	return v.Events.Has(driver.EventWheel) || v.Events.Has(driver.EventPan)
}

// startsBetween returns the middles of the strips between edges, whose first two are the outermost, with mid and a point near each end.
func startsBetween(edges []driver.Points, mid driver.Points) []driver.Points {
	near := (edges[1] - edges[0]) / 8
	out := []driver.Points{mid, edges[0] + near, edges[1] - near}
	slices.Sort(edges)
	for i, end := range edges[1:] {
		if start := edges[i]; end-start >= 2 {
			out = append(out, start+(end-start)/2)
		}
	}
	return out
}

// shortOf returns how much of step a finger at at cannot make within a viewport's size from start.
func shortOf(at, step, start, size driver.Points) float64 {
	room := at - start
	if step < 0 {
		room = start + size - at
	}
	return max(0, math.Abs(float64(step))-float64(room))
}
