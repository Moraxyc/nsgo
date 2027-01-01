//go:build darwin

package apple

import (
	"math"
	"strings"

	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// LayerBounds measures the border box through Core Animation's presentation hierarchy, including transforms and moving native scroll containers.
func LayerBounds(layer, root objc.ID) (driver.Bounds, bool) {
	m, size, ok := LayerGeometry(layer, root)
	if !ok {
		return driver.Bounds{}, false
	}
	var quad [4]driver.Point
	for i, p := range [4]driver.Point{{}, {X: size.Width}, {X: size.Width, Y: size.Height}, {Y: size.Height}} {
		x, y := m.Apply(float64(p.X), float64(p.Y))
		quad[i] = driver.Point{X: driver.Points(x), Y: driver.Points(y)}
	}
	return driver.PointBounds(quad)
}

// LayerGeometry retains the native viewport's presentation transform and size.
func LayerGeometry(layer, root objc.ID) (driver.Matrix3D, driver.Size, bool) {
	if layer == 0 || root == 0 {
		return driver.Matrix3D{}, driver.Size{}, false
	}
	if a, b := layer.Send(Sel("presentationLayer")), root.Send(Sel("presentationLayer")); a != 0 && b != 0 {
		layer, root = a, b
	}
	return layerGeometry(layer, root)
}

// layerGeometryUncommitted reports whether layer's geometry in root has changed since Core Animation last committed: the presentation layers show the committed state until the next commit, so geometry read now is stale.
func layerGeometryUncommitted(layer, root objc.ID) bool {
	if layer == 0 || root == 0 {
		return false
	}
	a, b := layer.Send(Sel("presentationLayer")), root.Send(Sel("presentationLayer"))
	if a == 0 || b == 0 {
		return false
	}
	pm, ps, pok := layerGeometry(a, b)
	m, size, ok := layerGeometry(layer, root)
	return pok != ok || ps != size || pm != m
}

func layerGeometry(layer, root objc.ID) (driver.Matrix3D, driver.Size, bool) {
	b := objc.Send[CGRect](layer, Sel("bounds"))
	r := objc.Send[CGRect](root, Sel("bounds"))
	var points [4]driver.Point
	for i, p := range [4]CGPoint{b.Origin, {X: b.Origin.X + b.Size.Width, Y: b.Origin.Y},
		{X: b.Origin.X + b.Size.Width, Y: b.Origin.Y + b.Size.Height}, {X: b.Origin.X, Y: b.Origin.Y + b.Size.Height}} {
		at := objc.Send[CGPoint](layer, Sel("convertPoint:toLayer:"), p, root)
		points[i] = driver.Point{X: driver.Points(at.X - r.Origin.X), Y: driver.Points(at.Y - r.Origin.Y)}
	}
	size := driver.Size{Width: driver.Points(b.Size.Width), Height: driver.Points(b.Size.Height)}
	m, ok := driver.MatrixFromQuad(points, size)
	return m, size, ok
}

// LayerGeometryAnimating asks only about animations that move the border box; an opacity-only animation needs no geometry refresh.
func LayerGeometryAnimating(layer objc.ID) bool { return layerGeometryAnimating(layer, false) }

// LayerGeometryEnding reports finite geometry animations that an app test waits for, leaving endless keyframes out of its settling barrier.
func LayerGeometryEnding(layer objc.ID) bool { return layerGeometryAnimating(layer, true) }

// AnimationEnding reports whether animation on layer is a finite Core Animation
// that has not yet passed its active duration in layer's local media time.
// Core Animation can retain completed removedOnCompletion animations in
// animationKeys on occluded or background windows until a later display commit;
// checking local media time against beginTime + activeDuration avoids treating
// already-finished animations as still running.
func AnimationEnding(layer, animation objc.ID) bool {
	return animationRunning(layer, animation, true)
}

func animationEndless(animation objc.ID) bool {
	repeat := objc.Send[float32](animation, Sel("repeatCount"))
	duration := objc.Send[float64](animation, Sel("duration"))
	repeatDuration := objc.Send[float64](animation, Sel("repeatDuration"))
	return repeat >= 1e6 || duration >= 1e6 || repeatDuration >= 1e6 ||
		math.IsInf(float64(repeat), 0) || math.IsInf(duration, 0) || math.IsInf(repeatDuration, 0)
}

func animationRunning(layer, animation objc.ID, finite bool) bool {
	// A layer whose time stands still plays nothing: UIRefreshControl keeps its spokes' animations on one and moves them by the pull.
	if layer == 0 || animation == 0 || objc.Send[float32](layer, Sel("speed")) == 0 {
		return false
	}
	repeat := objc.Send[float32](animation, Sel("repeatCount"))
	duration := objc.Send[float64](animation, Sel("duration"))
	repeatDuration := objc.Send[float64](animation, Sel("repeatDuration"))
	endless := repeat >= 1e6 || duration >= 1e6 || repeatDuration >= 1e6 ||
		math.IsInf(float64(repeat), 0) || math.IsInf(duration, 0) || math.IsInf(repeatDuration, 0)
	if finite && endless {
		return false
	}
	if !endless {
		begin := objc.Send[float64](animation, Sel("beginTime"))
		speed := objc.Send[float32](animation, Sel("speed"))
		if begin > 0 && speed > 0 && !math.IsNaN(begin) {
			layerTime := objc.Send[float64](layer, Sel("convertTime:fromLayer:"), caCurrentMediaTime(), objc.ID(0))
			active := repeatDuration
			if active <= 0 {
				dur := duration
				if dur <= 0 {
					// Core Animation's implicit default duration (kCATransactionAnimationDuration).
					dur = 0.25
				}
				reps := float64(repeat)
				if reps <= 0 {
					reps = 1
				}
				active = dur * reps
				if objc.Send[bool](animation, Sel("autoreverses")) {
					active *= 2
				}
			}
			if !math.IsNaN(layerTime) && !math.IsNaN(active) && layerTime >= begin+active/float64(speed) {
				return false
			}
		}
	}
	return true
}

func layerGeometryAnimating(layer objc.ID, finite bool) bool {
	if layer == 0 {
		return false
	}
	keys := layer.Send(Sel("animationKeys"))
	for i, count := uint(0), keys.Send(Sel("count")); i < uint(count); i++ {
		key := keys.Send(Sel("objectAtIndex:"), i)
		anim := layer.Send(Sel("animationForKey:"), key)
		if animationRunning(layer, anim, finite) && geometryAnimation(anim, finite) {
			return true
		}
	}
	return false
}

func geometryAnimation(animation objc.ID, finite bool) bool {
	if animation == 0 {
		return false
	}
	if finite && animationEndless(animation) {
		return false
	}
	if objc.Send[bool](animation, Sel("respondsToSelector:"), Sel("keyPath")) {
		path := GoString(animation.Send(Sel("keyPath")))
		if strings.HasPrefix(path, "transform") || strings.HasPrefix(path, "position") || strings.HasPrefix(path, "bounds") || strings.HasPrefix(path, "anchorPoint") {
			return true
		}
	}
	if objc.Send[bool](animation, Sel("respondsToSelector:"), Sel("animations")) {
		children := animation.Send(Sel("animations"))
		for i, count := uint(0), children.Send(Sel("count")); i < uint(count); i++ {
			if geometryAnimation(children.Send(Sel("objectAtIndex:"), i), finite) {
				return true
			}
		}
	}
	return false
}

// NativeViews yields a surface's mounted views, each ID with its native view, for the geometry helpers below that macOS and iOS share.
type NativeViews = func(yield func(driver.NodeID, objc.ID) bool)

// ReportLayerGeometry sends observer the presented geometry of each view's layer in root's coordinates, when it observes, and reports whether a layer still animates its geometry or has geometry Core Animation has not committed yet, so the surface keeps its frames coming and reports again once the presentation catches up: a non-animated change such as setContentOffset: moves the presentation layers only at the next commit, and nothing else would report it.
func ReportLayerGeometry(observer *driver.GeometryObserver, root objc.ID, views NativeViews) bool {
	if !observer.Active() {
		return false
	}
	geometry := map[driver.NodeID]driver.ViewGeometry{}
	uncommitted := false
	for id, native := range views {
		layer := native.Send(objc.RegisterName("layer"))
		if m, size, ok := LayerGeometry(layer, root); ok {
			geometry[id] = driver.ViewGeometry{Frame: driver.Bounds{Size: size}, Matrix: m}
		}
		uncommitted = uncommitted || layerGeometryUncommitted(layer, root)
	}
	observer.Notify(driver.ProjectGeometry(geometry))
	return uncommitted || LayersAnimating(observer, views)
}

// LayersAnimating reports whether, while observer observes, a view's layer still animates its geometry.
func LayersAnimating(observer *driver.GeometryObserver, views NativeViews) bool {
	if !observer.Active() {
		return false
	}
	for _, native := range views {
		if LayerGeometryAnimating(native.Send(objc.RegisterName("layer"))) {
			return true
		}
	}
	return false
}

// LayersEnding reports whether a view's layer runs a finite geometry animation, which a test waits for.
func LayersEnding(views NativeViews) bool {
	for _, native := range views {
		if LayerGeometryEnding(native.Send(objc.RegisterName("layer"))) {
			return true
		}
	}
	return false
}
