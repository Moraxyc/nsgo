//go:build linux && !android

package linux

import (
	"sync"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Cairo (tried 1.18.4 and 1.18.6) misplaces a picture or gradient drawn with source-in, source-out, destination-in or destination-atop where the clip is more than whole-pixel rectangles: its image backend composites these in a scratch surface of the drawing's bounds, and reads the source shifted by the corner of those bounds (composite_boxes and its kin in cairo-traps-compositor.c). Plain colors are the same everywhere, and copy takes another path.

var (
	canvasCompositeOnce        sync.Once
	cairoGetGroupTarget        func(cr uintptr) uintptr
	cairoResetClip             func(cr uintptr)
	cairoCopyClipRectangleList func(cr uintptr) *cairoRectangleList
	cairoRectangleListDestroy  func(list *cairoRectangleList)
)

// cairoRectangleList is the start of a cairo_rectangle_list_t.
type cairoRectangleList struct{ status int32 }

// misreadsSource reports whether Cairo misplaces what the composite operator draws in some clips.
func (p *canvasPlayer) misreadsSource() bool {
	return p.st.composite.Unbounded() && p.st.composite != driver.CompositeCopy
}

// drawsPicture reports whether op draws with a source that differs from place to place.
func (p *canvasPlayer) drawsPicture(op *driver.DrawOp) bool {
	switch op.Kind {
	case driver.DrawImage, driver.DrawVertices, driver.DrawAtlas, driver.DrawShader, driver.DrawFillText:
		return true // a text's color glyphs are pictures
	case driver.DrawFill:
		return p.st.fillGrad != nil || p.st.shadow.Color&0xff != 0
	case driver.DrawStroke, driver.DrawStrokeText:
		return p.st.strokeGrad != nil || p.st.shadow.Color&0xff != 0
	}
	return false
}

func bindComposites() {
	canvasCompositeOnce.Do(func() {
		reg := purego.RegisterLibFunc
		reg(&cairoGetGroupTarget, cairoLib, "cairo_get_group_target")
		reg(&cairoResetClip, cairoLib, "cairo_reset_clip")
		reg(&cairoCopyClipRectangleList, cairoLib, "cairo_copy_clip_rectangle_list")
		reg(&cairoRectangleListDestroy, cairoLib, "cairo_rectangle_list_destroy")
	})
}

// clipsToRegion reports whether the clip is of whole-pixel rectangles alone.
func (p *canvasPlayer) clipsToRegion() bool {
	bindComposites()
	// Cairo has no list for a turned user space either.
	var m cairoMatrix
	cairoGetMatrix(p.cr, &m)
	device := cairoMatrix{xx: 1, yy: 1}
	cairoSetMatrix(p.cr, &device)
	list := cairoCopyClipRectangleList(p.cr)
	region := list.status == 0
	cairoRectangleListDestroy(list)
	cairoSetMatrix(p.cr, &m)
	return region
}

// unclipped draws with draw on a copy of what the clip's bounds hold, without the clip, and puts the copy back through the clip.
func (p *canvasPlayer) unclipped(draw func()) {
	const operatorSource = 1
	cr, target := p.cr, cairoGetGroupTarget(p.cr)
	cairoPushGroup(cr)
	cairoResetClip(cr)
	cairoSave(cr)
	device := cairoMatrix{xx: 1, yy: 1}
	cairoSetMatrix(cr, &device)
	cairoSetOperator(cr, operatorSource)
	cairoSetSourceSurface(cr, target, 0, 0)
	cairoPaint(cr)
	cairoRestore(cr)
	draw()
	copied := cairoPopGroup(cr)
	cairoSave(cr)
	cairoSetOperator(cr, operatorSource)
	cairoSetSource(cr, copied)
	cairoPaint(cr)
	cairoRestore(cr)
	cairoPatternDestroy(copied)
}

// composed draws with draw as one. Under an operator that clears around what is drawn, what draw leaves on a group of its own, however many parts it takes and faded as they are, meets all that the clip holds once: Cairo's own copy replaces only where a shape covers, by as much as an alpha says, and its others clear only within the rectangle an image is clipped to, once for each part. They draw one color right, and a shadow as they always did. Within draw, composed only draws.
func (p *canvasPlayer) composed(draw func()) {
	plain := !p.picture || p.st.shadow.Color&0xff != 0
	if p.composing || !p.st.composite.Unbounded() || plain && p.st.composite != driver.CompositeCopy {
		draw()
		return
	}
	p.composing = true
	defer func() { p.composing = false }()
	const operatorOver = 2
	cr := p.cr
	bindComposites()
	cairoPushGroup(cr)
	cairoResetClip(cr)
	cairoSetOperator(cr, operatorOver)
	draw()
	drawn := cairoPopGroup(cr)
	cairoSave(cr)
	cairoSetSource(cr, drawn)
	cairoPaint(cr)
	cairoRestore(cr)
	cairoPatternDestroy(drawn)
}

// paintClipped paints cr's source under alpha within a rectangle of its user space it is clipped to. A turned one is a clip that Cairo misplaces the source in too, but not under a mask it cannot tell to be opaque.
func (p *canvasPlayer) paintClipped(cr uintptr, alpha float64) {
	if cr == p.cr && alpha >= 1 && p.misreadsSource() {
		var m cairoMatrix
		cairoGetMatrix(cr, &m)
		if (m.xy != 0 || m.yx != 0) && (m.xx != 0 || m.yy != 0) {
			mask := opaqueMask()
			cairoMask(cr, mask)
			cairoPatternDestroy(mask)
			return
		}
	}
	cairoPaintWithAlpha(cr, alpha)
}

// opaqueMask returns a pattern that is opaque everywhere, which the caller destroys.
func opaqueMask() uintptr {
	const formatA8, extendPad = 2, 3
	surf := cairoImageSurfaceCreate(formatA8, 1, 1)
	if data := cairoImageSurfaceGetData(surf); data != 0 {
		*(*byte)(cPointer(data)) = 0xff
		cairoSurfaceMarkDirty(surf)
	}
	mask := cairoPatternCreateForSurface(surf)
	cairoSurfaceDestroy(surf)
	cairoPatternSetExtend(mask, extendPad)
	return mask
}
