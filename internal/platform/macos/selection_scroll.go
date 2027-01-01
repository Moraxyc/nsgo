//go:build darwin && !ios

package macos

import (
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/textselect"
)

const (
	// selectionScroll is how far a drag past a scroll view's edge scrolls
	// it a 60 Hz frame, per point past the edge, and selectionScrollMax
	// the most.
	selectionScroll    = 0.4
	selectionScrollMax = 40
)

// selectionScrollSpeed scrolls only past the edge, faster the further, as AppKit's autoscroll: does, where Windows and Linux begin inside it.
func selectionScrollSpeed(at, length float32) float32 {
	past := min(at, 0) + max(at-length, 0)
	return min(max(past*selectionScroll, -selectionScrollMax), selectionScrollMax) * 60
}

// scrollAround returns the innermost scroll view at loc, a point of the window, if any. It outlives the text pressed in it, which a list may unmount as it scrolls away.
func (s *surface) scrollAround(loc apple.CGPoint) *view {
	for n := s.hitTestAt(loc, true); n != 0 && n != s.native; n = n.Send(selSuperview) {
		v := views[n]
		if v == nil {
			continue
		}
		for ; v != nil; v = v.up {
			if s.alive(v) {
				return v
			}
			if adopted(v) {
				return nil
			}
		}
		return nil
	}
	return nil
}

// selectionScrollTree is the tree a drag from source scrolls in, up to the root of the window or popup it shows in.
func (s *surface) selectionScrollTree(source *view) textselect.ScrollTree[*view] {
	root := source
	for root.up != nil && !adopted(root) {
		root = root.up
	}
	return textselect.ScrollTree[*view]{
		Root: root,
		Parent: func(v *view) (*view, bool) {
			if v == root {
				return nil, false
			}
			return v.up, v.up != nil
		},
		Deleted:  func(v *view) bool { return int(v.id) >= len(s.views) || s.views[v.id] != v },
		IsScroll: s.alive,
		Style:    func(v *view) *driver.ViewStyle { return v.viewStyle() },
		Config:   func(v *view) *driver.ScrollConfig { return &v.sc.config },
		Offset:   func(v *view) driver.Point { return v.sc.at },
		ClampOffset: func(v *view, p driver.Point) driver.Point {
			if v.zooms() {
				return v.clampAt(p, v.sc.zoom)
			}
			lo, hi := v.limits()
			v.setMain(&p, min(max(v.main(p), lo), hi))
			return p
		},
		Size:  func(v *view) driver.Size { return v.frame.Size },
		Into:  func(v *view, p driver.Point) driver.Point { return driverPoint(v.windowPoint(cgPoint(p))) },
		Out:   func(v *view, p driver.Point) driver.Point { return driverPoint(v.outOfView(cgPoint(p))) },
		Speed: selectionScrollSpeed,
	}
}

// autoscrollSelection scrolls, for a frame of dt, the innermost scroll view
// around a selection's press that can move toward a drag past its edge,
// extending the selection, and reports whether it does or waits to: one the
// user scrolls, or that springs back from past its edge, moves on its own first.
func (s *surface) autoscrollSelection(dt time.Duration) bool {
	sl := s.selecting
	if sl == nil || !sl.dragging || sl.scroll == nil {
		return false
	}
	v, to := s.selectionScrollTree(sl.scroll).ScrollTarget(sl.scroll, driverPoint(sl.at), dt)
	if v == nil {
		return false
	}
	if v.sc.phase.kind != atRest || v.sc.resampled.Active() {
		return true
	}
	v.cancelScrollFollow()
	v.showIndicator() // the user's drag moves the view
	v.moveZoom(to, v.sc.zoom)
	v.commit()
	sl.drag()
	return true
}
