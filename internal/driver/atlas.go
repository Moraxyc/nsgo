package driver

import "slices"

// AtlasTransform is a 2×3 affine transform for one DrawAtlas sprite, matching
// Drawing.Transform(A, B, C, D, TX, TY): local point (x, y), with (0, 0) at
// the source rectangle's top-left corner, maps to
// (A*x + C*y + TX, B*x + D*y + TY). Negative A or D mirrors the sprite;
// unequal magnitudes scale each axis independently. AtlasTransform{A: 1, D: 1}
// is the identity.
type AtlasTransform struct {
	A, B, C, D float32
	TX, TY     float32
}

// AtlasSprite is one tile drawn by Drawing.DrawAtlas: its source rectangle
// in the image's points, its 2×3 affine transform, and an optional multiply
// color.
//
// Color multiplies the sprite's sRGB and alpha channels before compositing,
// matching DrawTintedImageFrom. Its zero value is opaque white (0xffffffff),
// matching CanvasVertex.Color; RGB(0xffffff) is also white, RGBA(0xffffff, a)
// fades without tinting, and RGBA(0xffffff, 0) draws nothing. Transparent
// black (RGBA(0x000000, 0), ParseColor("transparent") or
// ParseColor("#00000000")) is that zero value too and so draws opaque white:
// use RGBA(0xffffff, 0) instead.
type AtlasSprite struct {
	Rect      Bounds
	Transform AtlasTransform
	Color     Color
}

// AtlasSprites holds the immutable records of one DrawAtlas operation.
type AtlasSprites []AtlasSprite

// DrawAtlas draws tiles from img in one operation, in the order given.
// Source bounds are in the image's own points, as with DrawImageFrom. Each
// sprite's Transform acts on a tile starting at (0, 0) at its source size.
// Invalid rectangles and non-finite or singular transforms are skipped. The
// drawing copies the sprite data into its Sprites buffer so callers may reuse
// their slice on the next frame.
// Under an operator that clears around what is drawn, such as CompositeCopy, the sprites are drawn over each other first, and what they make meets the canvas once.
func (d *Drawing) DrawAtlas(img ImageSource, sprites []AtlasSprite) *Drawing {
	if len(sprites) == 0 || img.Empty() {
		return d
	}
	start := len(d.Sprites)
	d.Sprites = slices.Grow(d.Sprites, len(sprites))
	for _, s := range sprites {
		r, t := s.Rect, s.Transform
		det := float64(t.A)*float64(t.D) - float64(t.B)*float64(t.C)
		if r.Size.Width <= 0 || r.Size.Height <= 0 || det == 0 || !finite(det) ||
			!finite(float64(r.Origin.X)) || !finite(float64(r.Origin.Y)) ||
			!finite(float64(r.Size.Width)) || !finite(float64(r.Size.Height)) ||
			!finite(float64(t.A)) || !finite(float64(t.B)) ||
			!finite(float64(t.C)) || !finite(float64(t.D)) ||
			!finite(float64(t.TX)) || !finite(float64(t.TY)) {
			continue
		}
		d.Sprites = append(d.Sprites, s)
	}
	count := len(d.Sprites) - start
	if count == 0 {
		return d
	}
	return d.op(DrawOp{Kind: DrawAtlas, data: d.addSpan(d.addImage(img), int32(start), int32(count))})
}
