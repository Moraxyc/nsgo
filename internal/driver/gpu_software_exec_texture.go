package driver

import (
	"math"

	"github.com/nsgo-dev/nsgo/internal/shaderir"
)

// argFloat returns lane l of an argument of kind k as a float, or 0 for an argument the call leaves out.
func (e *softExec) argFloat(r int32, k shaderir.BasicType, l int) float32 {
	switch {
	case r < 0:
		return 0
	case k == shaderir.Int:
		return float32(int32(e.u[int(r)+l]))
	case k == shaderir.Uint:
		return float32(e.u[int(r)+l])
	}
	return e.f[int(r)+l]
}

// argInt returns lane l of an integer argument, or 0 for one the call leaves out.
func (e *softExec) argInt(r int32, k shaderir.BasicType, l int) int {
	switch {
	case r < 0:
		return 0
	case k == shaderir.Uint:
		return int(e.u[int(r)+l])
	}
	return int(int32(e.u[int(r)+l]))
}

func (e *softExec) floats3(r *[3]int32, l int) (v [3]float32) {
	for k, reg := range r {
		if reg >= 0 {
			v[k] = e.f[int(reg)+l]
		}
	}
	return v
}

// texOut writes a texture access's result to the registers something reads.
func (e *softExec) texOut(t *softTexAccess, l int, c *[4]float32) {
	for k, r := range t.out {
		if r >= 0 {
			e.f[int(r)+l] = c[k]
		}
	}
}

// sample runs a texture sample of any kind.
func (e *softExec) sample(t *softTexAccess, b *softTexBound) {
	tex := b.tex
	if t.fn == shaderir.TextureSampleCompare || t.fn == shaderir.TextureSampleCompareLevel {
		for l := e.lo; l < e.hi; l++ {
			if e.skips(l) {
				continue
			}
			uv := e.floats3(&t.coord, l)
			var c [4]float32
			c[0] = sampleSoftCompare(tex, &b.desc, uv[0], uv[1], e.argFloat(t.args[0], t.argKinds[0], l), e.argInt(t.off[0], shaderir.Int, l), e.argInt(t.off[1], shaderir.Int, l))
			e.texOut(t, l, &c)
		}
		return
	}
	if tex == nil {
		opaque := [4]float32{0, 0, 0, 1}
		for l := e.lo; l < e.hi; l++ {
			e.texOut(t, l, &opaque)
		}
		return
	}
	implicit := isSoftImplicitLOD(t.fn)
	if t.fn == shaderir.TextureSample && !(b.needLOD && e.quads) && t.off[0] < 0 && e.samplePlain(t, b) {
		return
	}
	cube, is3D, array := tex.desc.Dimension == GPUDimCube, tex.desc.Dimension == GPUDim3D, tex.desc.Dimension == GPUDim2DArray
	arg := 0
	if array {
		arg = 1 // the layer comes first
	}
	for l := e.lo; l < e.hi; l++ {
		if e.skips(l) {
			continue
		}
		coord := e.floats3(&t.coord, l)
		at := softSampleAt{u: coord[0], v: coord[1], w: coord[2]}
		switch {
		case cube:
			at.layer, at.u, at.v = cubeDirToFaceUV(coord[0], coord[1], coord[2])
		case array && t.args[0] >= 0:
			at.layer = uint32(min(max(int(e.argFloat(t.args[0], t.argKinds[0], l)), 0), int(max(tex.layers, 1))-1))
		}
		var lod float32
		if implicit && b.needLOD && e.quads {
			q, lane := l&^3, l&3
			row, col := lane>>1, lane&1
			var ddx, ddy [4]float32
			for k, r := range t.coord {
				if r >= 0 {
					ddx[k] = e.quadDiff(int(r), q, 2*row, 2*row+1, 2*(1-row), 2*(1-row)+1)
					ddy[k] = e.quadDiff(int(r), q, col, col+2, 1-col, 1-col+2)
				}
			}
			lod = softSampleLOD(tex, coord, at.layer, ddx, ddy)
		}
		switch t.fn {
		case shaderir.TextureSampleLevel:
			lod = e.argFloat(t.args[arg], t.argKinds[arg], l)
		case shaderir.TextureSampleBias:
			lod += clampRange(e.argFloat(t.args[arg], t.argKinds[arg], l), -16.0, 15.99)
		case shaderir.TextureSampleGrad:
			dx, dy := e.floats3(&t.ddx, l), e.floats3(&t.ddy, l)
			lod = softSampleLOD(tex, coord, at.layer, [4]float32{dx[0], dx[1], dx[2]}, [4]float32{dy[0], dy[1], dy[2]})
		}
		if !cube && t.off[0] >= 0 {
			at.offX, at.offY = e.argInt(t.off[0], shaderir.Int, l), e.argInt(t.off[1], shaderir.Int, l)
			if is3D {
				at.offZ = e.argInt(t.off[2], shaderir.Int, l)
			}
		}
		c := sampleSoftTexture(tex, &b.desc, at, lod)
		e.texOut(t, l, &c)
	}
}

// samplePlain samples the first level of a two-dimensional color texture, as most samples do, and reports whether it could. It computes what sampleSoftTexture does at level 0.
func (e *softExec) samplePlain(t *softTexAccess, b *softTexBound) bool {
	tex := b.tex
	if tex.desc.Dimension != GPUDim2D || tex.depth != nil || tex.color == nil || tex.samples > 1 || b.minLOD > 0 || t.coord[1] < 0 {
		return false
	}
	base := tex.level(0, 0)
	w, h := int(base.desc.Width), int(base.desc.Height)
	pix := base.color
	if len(pix) < w*h*4 || b.desc.MagFilter != GPUFilterLinear {
		return false
	}
	fw, fh := float32(w), float32(h)
	us, vs := e.f[t.coord[0]:][:e.p.lanes], e.f[t.coord[1]:][:e.p.lanes]
	for l := e.lo; l < e.hi; l++ {
		if e.skips(l) {
			continue
		}
		u, v := wrapCoord(us[l], b.desc.AddressU), wrapCoord(vs[l], b.desc.AddressV)
		fx := u*fw - 0.5
		fy := v*fh - 0.5
		x0 := int(math.Floor(float64(fx)))
		y0 := int(math.Floor(float64(fy)))
		tx := fx - float32(x0)
		ty := fy - float32(y0)
		x1, y1 := x0+1, y0+1
		if uint(x0) >= uint(w) || uint(x1) >= uint(w) {
			x0, x1 = wrapTexelIdx(x0, w, b.desc.AddressU), wrapTexelIdx(x1, w, b.desc.AddressU)
		}
		if uint(y0) >= uint(h) || uint(y1) >= uint(h) {
			y0, y1 = wrapTexelIdx(y0, h, b.desc.AddressV), wrapTexelIdx(y1, h, b.desc.AddressV)
		}
		c00 := pix[(y0*w+x0)*4:][:4]
		c10 := pix[(y0*w+x1)*4:][:4]
		c01 := pix[(y1*w+x0)*4:][:4]
		c11 := pix[(y1*w+x1)*4:][:4]
		for ch, r := range t.out {
			if r >= 0 {
				top := lerp2(c00[ch], c10[ch], tx)
				bot := lerp2(c01[ch], c11[ch], tx)
				e.f[int(r)+l] = lerp2Near(top, bot, ty)
			}
		}
	}
	return true
}

func (e *softExec) texLoad(t *softTexAccess, b *softTexBound) {
	array := b.tex != nil && b.tex.desc.Dimension == GPUDim2DArray
	for l := e.lo; l < e.hi; l++ {
		if e.skips(l) {
			continue
		}
		var at [3]int
		for k, r := range t.coord {
			at[k] = e.argInt(r, t.coordKind, l)
		}
		var layer float32
		extra := 0
		if array {
			layer = e.argFloat(t.args[0], t.argKinds[0], l)
			extra = 1
		}
		c := loadSoftTexel(b.tex, at, int(layer), int(e.argFloat(t.args[extra], t.argKinds[extra], l)), e.argInt(t.args[extra], t.argKinds[extra], l))
		e.texOut(t, l, &c)
	}
}

func (e *softExec) texSize(t *softTexAccess, b *softTexBound) {
	for l := e.lo; l < e.hi; l++ {
		size := softTextureSize(b.tex, int(e.argFloat(t.args[0], t.argKinds[0], l)))
		for k, r := range t.out[:3] {
			if r >= 0 {
				e.u[int(r)+l] = size[k]
			}
		}
	}
}

func (e *softExec) texStore(t *softTexAccess, b *softTexBound) {
	for l := e.lo; l < e.hi; l++ {
		if e.skips(l) {
			continue
		}
		var at [3]int
		for k, r := range t.coord {
			at[k] = e.argInt(r, t.coordKind, l)
		}
		var c [4]float32
		for k, r := range t.val {
			if r >= 0 {
				c[k] = e.f[int(r)+l]
			}
		}
		storeSoftTexel(b.tex, at, c)
	}
}
