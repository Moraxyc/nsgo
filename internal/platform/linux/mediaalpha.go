//go:build linux && !android

package linux

// The opacity of the pictures images and videos show, for those that ask a painted window to take the pointer by it (HitTestAlpha). The compositor routes the pointer by the surface's input region, so the region holds the opaque part of each picture as rectangles: made when the picture, its place or its clip changes, never as the pointer moves, and read from pixels already in memory, never back from the GPU.

import (
	"math"
	"slices"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// maxAlphaRects bounds the rectangles one picture gives the region, each of which Wayland sends in a request: a noisier picture gives coarser ones.
const maxAlphaRects = 2048

// maxAlphaCells bounds the points sampled for one picture, one a point unless it is larger than a million.
const maxAlphaCells = 1 << 20

// alphaPixels are a picture's alpha bytes: pixel x, y's is at pix[at+y*row+x*step]. A nil pix is opaque throughout.
type alphaPixels struct {
	width, height int
	pix           []byte
	at, step, row int
}

// pictureAlpha is where a view shows an opted-in picture and its alpha. The zero one shows nothing yet.
type pictureAlpha struct {
	alphaPixels
	fit driver.Bounds
	// min is the least alpha that takes the pointer.
	min byte
	// pic and frame, or contents, name the pixels.
	pic      *picture
	frame    int
	contents uint64
}

func (a *pictureAlpha) hit(p driver.Point) bool {
	x, y, ok := driver.ImagePixelAt(a.fit, p, a.width, a.height)
	return ok && (a.pix == nil || a.pix[a.at+y*a.row+x*a.step] >= a.min)
}

// alphaMin returns the least alpha byte that is at least threshold, from 0 to 1.
func alphaMin(threshold float32) byte {
	b := 0
	for b < 255 && float32(b)/255 < threshold {
		b++
	}
	return byte(b)
}

// pictureAlpha returns the picture v takes the pointer by in a painted window; ok is false when v's whole bounds take it, as they do unless v asks, over a background or border, and until a video has a frame.
func (v *view) pictureAlpha() (a pictureAlpha, ok bool) {
	switch {
	case v.kind == driver.KindImage && v.imageConfig().HitTestAlpha > 0:
	case v.video != nil && v.video.config.HitTestAlpha > 0 && !v.video.config.Controls:
	default:
		return a, false
	}
	if driver.Painted(driver.KindView, v.shownStyle(), 0, 0) {
		return a, false
	}
	size := v.shownFrame().Size
	if v.video != nil {
		return v.video.pictureAlpha(size)
	}
	s := &v.source
	if s.pic == nil {
		s = &v.placeholder
	}
	if s.pic == nil {
		return a, true
	}
	c := v.imageConfig()
	a.min, a.pic = alphaMin(c.HitTestAlpha), s.pic
	a.fit = c.ResizeMode.Fit(natural(s), size, c.Position)
	a.alphaPixels = s.pic.alphaPixels(s.frame)
	if s.pic.frames != nil {
		a.frame = s.frame
	}
	return a, true
}

// alphaPixels returns the alpha of p's frame i.
func (p *picture) alphaPixels(i int) alphaPixels {
	a := alphaPixels{width: p.width, height: p.height}
	if p.data != nil && p.data.native != nil && p.data.native.freed.Load() {
		return a
	}
	pix := p.pix
	if i < len(p.frames) {
		pix = p.frames[i].Pix
	}
	if len(pix) >= 4*p.width*p.height {
		a.pix, a.at, a.step, a.row = pix, 3, 4, 4*p.width
	}
	return a
}

// pictureAlpha is view.pictureAlpha for a video in a view of size.
func (vd *video) pictureAlpha(size driver.Size) (a pictureAlpha, ok bool) {
	if vd.stream == 0 || !vd.firstFrameReady {
		return a, false
	}
	natural := driver.Size{Width: driver.Points(gdkPaintableGetIntrinsicWidth(vd.stream)), Height: driver.Points(gdkPaintableGetIntrinsicHeight(vd.stream))}
	if natural.Width <= 0 || natural.Height <= 0 {
		return a, false
	}
	mode := vd.config.ResizeMode
	if mode == driver.Center {
		mode = driver.ScaleDown // as contentFit
	}
	a.fit = mode.Fit(natural, size, driver.ObjectPosition{})
	a.min, a.contents = alphaMin(vd.config.HitTestAlpha), vd.contents
	a.width, a.height = 1, 1
	if p := vd.player; p != nil {
		if px := p.alphaPixels(vd.contents); px.pix != nil {
			a.alphaPixels = px
		}
	}
	return a, true
}

// alphaRects are the rectangles a view's picture last gave the input region, and what they were made of.
type alphaRects struct {
	key   alphaKey
	rects []cairoRectInt
	// cells is regionRects' memory, kept for a noisy video's next frame.
	cells []bool
}

type alphaKey struct {
	area          cairoRectInt
	corners       [4]driver.Point
	fit           driver.Bounds
	min           byte
	width, height int
	pic           *picture
	frame         int
	contents      uint64
}

// alphaRects returns the cells of area, in the surface's coordinates, where a takes the pointer. The view tree starts at ox, oy of the surface.
func (v *view) alphaRects(a *pictureAlpha, area cairoRectInt, ox, oy float64) []cairoRectInt {
	if area.width <= 0 || area.height <= 0 || a.width == 0 {
		return nil
	}
	local := func(x, y float64) driver.Point {
		return v.surfacePoint(driver.Point{X: driver.Points(x - ox), Y: driver.Points(y - oy)})
	}
	x0, y0 := float64(area.x), float64(area.y)
	w, h := float64(area.width), float64(area.height)
	key := alphaKey{area: area, fit: a.fit, min: a.min, width: a.width, height: a.height, pic: a.pic, frame: a.frame, contents: a.contents,
		corners: [4]driver.Point{local(x0, y0), local(x0+w, y0), local(x0, y0+h), local(x0+w, y0+h)}}
	if r := v.alphaRegion; r != nil && r.key == key {
		return r.rects
	}
	sample := v.alphaSampler(a, key.corners, w, h)
	if sample == nil {
		box := driver.Bounds{Size: v.shownFrame().Size}
		sample = func(x, y, step float64, hits []bool) {
			for i := range hits {
				p := local(x0+x+float64(i)*step, y0+y)
				hits[i] = box.Contains(p) && a.hit(p)
			}
		}
	}
	cell := int32(1)
	for int(area.width/cell)*int(area.height/cell) > maxAlphaCells {
		cell *= 2
	}
	r := v.alphaRegion
	if r == nil {
		r = &alphaRects{}
		v.alphaRegion = r
	}
	r.key = key
	r.rects, r.cells = regionRects(area, cell, maxAlphaRects, sample, r.cells)
	return r.rects
}

// alphaSampler returns what reports which points of a row take the pointer by a, from x, y of an area of w by h, step apart, whose corners are c in v; nil under perspective, when the corners do not give the points between them.
func (v *view) alphaSampler(a *pictureAlpha, c [4]driver.Point, w, h float64) func(x, y, step float64, hits []bool) {
	flat := func(a, b, c, d driver.Points) bool { return math.Abs(float64(d-b-c+a)) < 0.01 }
	if !flat(c[0].X, c[1].X, c[2].X, c[3].X) || !flat(c[0].Y, c[1].Y, c[2].Y, c[3].Y) {
		return nil
	}
	// The picture's pixels per point of v, and those inside both the picture and v.
	px, py := float64(a.width)/float64(a.fit.Size.Width), float64(a.height)/float64(a.fit.Size.Height)
	left, top := float64(a.fit.Origin.X), float64(a.fit.Origin.Y)
	size := v.shownFrame().Size
	minX, maxX := max(-left*px, 0), min((float64(size.Width)-left)*px, float64(a.width))
	minY, maxY := max(-top*py, 0), min((float64(size.Height)-top)*py, float64(a.height))
	startX, startY := (float64(c[0].X)-left)*px, (float64(c[0].Y)-top)*py
	acrossX, acrossY := float64(c[1].X-c[0].X)/w*px, float64(c[1].Y-c[0].Y)/w*py
	downX, downY := float64(c[2].X-c[0].X)/h*px, float64(c[2].Y-c[0].Y)/h*py
	// An upright picture's rows share their columns: the alpha byte's place in a row, or -1 beside the picture.
	var columns []int
	var columnsX, columnsStep float64
	return func(x, y, step float64, hits []bool) {
		if acrossY == 0 && downX == 0 && a.pix != nil {
			if len(columns) != len(hits) || columnsX != x || columnsStep != step {
				columns, columnsX, columnsStep = make([]int, len(hits)), x, step
				for i := range columns {
					columns[i] = -1
					if u := startX + (x+float64(i)*step)*acrossX; u >= minX && u < maxX {
						columns[i] = a.at + int(u)*a.step
					}
				}
			}
			v := startY + y*downY
			if v < minY || v >= maxY {
				clear(hits)
				return
			}
			row := a.pix[int(v)*a.row:]
			for i, at := range columns {
				hits[i] = at >= 0 && row[at] >= a.min
			}
			return
		}
		atX, atY := startX+x*acrossX+y*downX, startY+x*acrossY+y*downY
		stepX, stepY := step*acrossX, step*acrossY
		for i := range hits {
			u, v := atX+float64(i)*stepX, atY+float64(i)*stepY
			hits[i] = u >= minX && u < maxX && v >= minY && v < maxY && (a.pix == nil || a.pix[a.at+int(v)*a.row+int(u)*a.step] >= a.min)
		}
	}
}

// regionRects returns the cells of area whose centers sample hits, as rectangles: a row's runs, each joined with the same run of the row above. sample tells which of a row's points, from x, y of area and step apart, hit. Past limit rectangles the cells double until they fit, each taking the pointer where any of the four in it did, so a picture finer than its cells never lets the pointer through whole. cells is memory to use again, or nil; the one used is returned.
func regionRects(area cairoRectInt, cell int32, limit int, sample func(x, y, step float64, hits []bool), cells []bool) ([]cairoRectInt, []bool) {
	cols, rows := int((area.width+cell-1)/cell), int((area.height+cell-1)/cell)
	half := float64(cell) / 2
	line := make([]bool, cols)
	point := func(y int) []bool {
		sample(half, float64(int32(y)*cell)+half, float64(cell), line)
		return line
	}
	rects, ok := joinRects(area, cell, rows, limit, point)
	if ok {
		return rects, cells
	}
	// read is the finer row y: sampled the first time, and then the cells'.
	read, fine := point, cols
	for !ok {
		n := (fine + 1) / 2
		halved := (rows + 1) / 2
		if len(cells) < n*halved {
			cells = make([]bool, n*halved)
		}
		// Halving in place is safe, as a coarse row is written after the finer ones it covers are read.
		row := make([]bool, n)
		for y := range halved {
			clear(row)
			for k := 2 * y; k < min(2*y+2, rows); k++ {
				for x, hit := range read(k) {
					row[x/2] = row[x/2] || hit
				}
			}
			copy(cells[y*n:], row)
		}
		cell, fine, rows = 2*cell, n, halved
		read = func(y int) []bool { return cells[y*n : (y+1)*n] }
		rects, ok = joinRects(area, cell, rows, limit, read)
	}
	return rects, cells
}

// joinRects returns the rectangles of the rows cells that read tells, or ok false once they pass limit, which a single cell never does.
func joinRects(area cairoRectInt, cell int32, rows, limit int, read func(y int) []bool) (rects []cairoRectInt, ok bool) {
	// above and row index the rectangles that reach the row above and this one.
	var above, row []int
	for at := range rows {
		y, hits := int32(at)*cell, read(at)
		row = row[:0]
		next := 0
		for i := 0; i < len(hits); i++ {
			if !hits[i] {
				continue
			}
			start := int32(i) * cell
			for i < len(hits) && hits[i] {
				i++
			}
			run := cairoRectInt{area.x + start, area.y + y, min(int32(i)*cell, area.width) - start, min(cell, area.height-y)}
			for next < len(above) && rects[above[next]].x < run.x {
				next++
			}
			if next < len(above) && rects[above[next]].x == run.x && rects[above[next]].width == run.width {
				rects[above[next]].height += run.height
				row = append(row, above[next])
				continue
			}
			if len(rects) >= limit {
				return nil, false
			}
			rects = append(rects, run)
			row = append(row, len(rects)-1)
		}
		above, row = row, above
	}
	return slices.Clip(rects), true
}

// gstMapInfo is GstMapInfo.
type gstMapInfo struct {
	memory        uintptr
	flags         uint32
	data          uintptr
	size, maxSize uintptr
	userData      [4]uintptr
	reserved      [4]uintptr
}

// gstAlphaFrame is the frame a video's sink holds, mapped to read its alpha.
type gstAlphaFrame struct {
	contents       uint64 // the stream's contents it was read for
	sample, buffer uintptr
	info           gstMapInfo
	pixels         alphaPixels
}

func (f *gstAlphaFrame) release() {
	if f.buffer != 0 {
		videoGST.unmap(f.buffer, &f.info)
	}
	if f.sample != 0 {
		videoGST.miniUnref(f.sample)
	}
	*f = gstAlphaFrame{}
}

// alphaPixels returns the alpha of the frame showing, the stream's contents; pix is nil when the frame has none or is not in system memory. They last until the next frame.
func (p *gstVideo) alphaPixels(contents uint64) alphaPixels {
	if p.appSink {
		return p.pixels
	}
	f := &p.alpha
	if f.contents == contents || p.sink == 0 {
		return f.pixels
	}
	f.release()
	f.contents = contents
	gObjectGet(p.sink, cstr("last-sample"), &f.sample, uintptr(0))
	if f.sample == 0 {
		return f.pixels
	}
	caps, buf := videoGST.sampleCaps(f.sample), videoGST.sampleBuffer(f.sample)
	if caps == 0 || buf == 0 {
		return f.pixels
	}
	if features := videoGST.capsFeatures(caps, 0); features != 0 && videoGST.hasFeature(features, cstr("memory:SystemMemory")) == 0 {
		return f.pixels
	}
	s := videoGST.capsStructure(caps, 0)
	var width, height int32
	if videoGST.structureInt(s, cstr("width"), &width) == 0 || videoGST.structureInt(s, cstr("height"), &height) == 0 || width <= 0 || height <= 0 {
		return f.pixels
	}
	plane, at, step := gstAlphaPlane(goString(videoGST.structureString(s, cstr("format"))))
	if plane < 0 {
		return f.pixels
	}
	offset, row := 0, int(width)*step
	if meta := videoGST.videoMeta(buf); meta != 0 {
		m := (*gstVideoPlane)(cPointer(meta))
		offset, row = int(m.offset[plane]), int(m.stride[plane])
	} else if plane > 0 {
		return f.pixels
	}
	const read = 1 // GST_MAP_READ
	if row < int(width)*step || videoGST.mapBuffer(buf, &f.info, read) == 0 {
		return f.pixels
	}
	f.buffer = buf
	if need := offset + row*(int(height)-1) + int(width)*step; need <= int(f.info.size) {
		f.pixels = alphaPixels{width: int(width), height: int(height), pix: unsafe.Slice((*byte)(cPointer(f.info.data)), f.info.size),
			at: offset + at, step: step, row: row}
	}
	return f.pixels
}

// gstAlphaPlane returns the plane of a raw video format that holds alpha, the first alpha byte in it and the bytes from one to the next, or plane -1 when it has none.
func gstAlphaPlane(format string) (plane, at, step int) {
	switch format {
	case "RGBA", "BGRA":
		return 0, 3, 4
	case "ARGB", "ABGR", "AYUV":
		return 0, 0, 4
	case "A420", "A422", "A444":
		return 3, 0, 1
	}
	return -1, 0, 0
}
