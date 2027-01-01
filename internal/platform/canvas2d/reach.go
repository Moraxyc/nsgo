//go:build js && wasm

package canvas2d

import (
	"math"
	"syscall/js"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/canvasmesh"
)

// reach follows the canvas's pixels that a play's ops can reach, so a mesh rasters no others. It is never smaller than what the context's clip leaves, and larger where following the clip would take work of its own: it knows clips to one rectangle, rounded rectangle or ellipse, by the box around them.
type reach struct {
	// clip is the pixels left by the clips so far, base those the play started with, and saved those of the saves not yet restored.
	clip, base canvasmesh.Rect
	saved      []canvasmesh.Rect
	// box is the path's box in the points of the context's transform, while path is pathBox.
	box  canvasmesh.Rect
	path pathKind
}

type pathKind uint8

const (
	pathUnknown pathKind = iota // of several shapes or lines, or drawn under another transform
	pathEmpty
	pathBox // one shape, as wide as its box
)

func newReach() reach {
	return reach{clip: canvasmesh.Everywhere(), base: canvasmesh.Everywhere()}
}

// Within tells the player that only the canvas's pixels from x, y on, w by h of them, show what it draws, as its caller clips to them or they are all the canvas has. A mesh rasters nothing outside them.
func (p *Player) Within(x, y, w, h float64) {
	r := canvasmesh.Rect{X0: x, Y0: y, X1: x + w, Y1: y + h}
	p.reach.base = p.reach.base.Intersect(r)
	p.reach.clip = p.reach.clip.Intersect(r)
}

// play follows op, before the context plays it.
func (r *reach) play(ctx js.Value, op *driver.DrawOp) {
	switch op.Kind {
	case driver.DrawSave:
		r.saved = append(r.saved, r.clip)
	case driver.DrawRestore:
		// A restore past the play's own saves undoes one of its caller's, whose clip Within told.
		r.clip = r.base
		if n := len(r.saved); n > 0 {
			r.clip, r.saved = r.saved[n-1], r.saved[:n-1]
		}
		r.moved()
	case driver.DrawTranslate, driver.DrawScale, driver.DrawRotate, driver.DrawTransform, driver.DrawSetTransform:
		r.moved()
	case driver.DrawBeginPath:
		r.path = pathEmpty
	case driver.DrawRect, driver.DrawRoundRect:
		x, y, w, h := float64(op.X), float64(op.Y), float64(op.W), float64(op.H)
		r.shape(canvasmesh.Rect{X0: min(x, x+w), Y0: min(y, y+h), X1: max(x, x+w), Y1: max(y, y+h)})
	case driver.DrawEllipse:
		x, y, rx, ry := float64(op.X), float64(op.Y), max(float64(op.R()), 0), max(float64(op.RY()), 0)
		r.shape(canvasmesh.Rect{X0: x - rx, Y0: y - ry, X1: x + rx, Y1: y + ry})
	case driver.DrawMoveTo, driver.DrawLineTo, driver.DrawQuadTo, driver.DrawCubicTo, driver.DrawArc:
		r.path = pathUnknown
	case driver.DrawClip:
		if r.path != pathBox {
			return
		}
		m, ok := transformOf(ctx)
		if !ok {
			return
		}
		box := canvasmesh.Map(m, r.box)
		if math.IsNaN(box.X0) || math.IsNaN(box.Y0) || math.IsNaN(box.X1) || math.IsNaN(box.Y1) {
			return
		}
		// A pixel more, for how the browser rounds and smooths the edges.
		r.clip = r.clip.Intersect(box.Grow(1))
	}
}

// shape adds a shape around box to the path.
func (r *reach) shape(box canvasmesh.Rect) {
	if r.path == pathEmpty {
		r.path, r.box = pathBox, box
	} else {
		r.path = pathUnknown
	}
}

// moved forgets the path's box, whose points are those of the transform before.
func (r *reach) moved() {
	if r.path == pathBox {
		r.path = pathUnknown
	}
}

// transformOf returns ctx's transform, false where the context, such as a mini program's, has no getTransform.
func transformOf(ctx js.Value) (m [6]float64, ok bool) {
	if ctx.Get("getTransform").Type() != js.TypeFunction {
		return m, false
	}
	t := ctx.Call("getTransform")
	for i, name := range [6]string{"a", "b", "c", "d", "e", "f"} {
		m[i] = t.Get(name).Float()
	}
	return m, true
}

// view returns the canvas's pixels where an image drawn now shows: those the ops can reach, and with a shadow, which falls beside the image, those the shadow falls from.
func (p *Player) view() canvasmesh.Rect {
	view := p.reach.clip
	number := func(v js.Value) float64 {
		if v.Type() != js.TypeNumber {
			return math.NaN()
		}
		return v.Float()
	}
	if c := p.Ctx.Get("canvas"); c.Truthy() {
		if w, h := number(c.Get("width")), number(c.Get("height")); w >= 0 && h >= 0 {
			view = view.Intersect(canvasmesh.Rect{X1: w, Y1: h})
		}
	}
	x, y, blur := number(p.Ctx.Get("shadowOffsetX")), number(p.Ctx.Get("shadowOffsetY")), number(p.Ctx.Get("shadowBlur"))
	switch {
	case view.Empty() || x == 0 && y == 0 && blur == 0:
		return view
	case math.IsNaN(x) || math.IsNaN(y) || math.IsNaN(blur):
		// The context does not tell its shadow.
		return canvasmesh.Everywhere()
	}
	// The blur's standard deviation is half of shadowBlur, and nothing is left of it four of them away.
	return view.Casting(x, y, 2*blur)
}

// clearsAround reports whether drawing an image clears the canvas around it, so that one that shows nothing still changes the canvas.
func (p *Player) clearsAround() bool {
	mode := p.Ctx.Get("globalCompositeOperation")
	if mode.Type() != js.TypeString {
		return true
	}
	switch mode.String() {
	case "copy", "source-in", "source-out", "destination-in", "destination-atop":
		return true
	}
	return false
}
