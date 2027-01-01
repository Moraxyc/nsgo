package terminal

import (
	"image"
	"image/draw"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/base/terminal/internal/vt"
	"github.com/nsgo-dev/nsgo/core"
)

// minAnimationInterval bounds the shortest delay between Kitty animation redraws,
// matching Ghostty's 120 Hz pacing floor so overdue or zero-delay frames cannot spin.
const minAnimationInterval = 8 * time.Millisecond

// animationNowMS converts now to milliseconds on a terminal-scoped monotonic
// clock whose epoch stays fixed for the terminal's lifetime. Caller holds t.mu.
func (t *Terminal) animationNowMS(now time.Time) uint64 {
	if t.animEpoch.IsZero() {
		t.animEpoch = now
		return 0
	}
	if d := now.Sub(t.animEpoch); d > 0 {
		if ms := uint64(d / time.Millisecond); ms > t.animLastMS {
			t.animLastMS = ms
		}
	}
	return t.animLastMS
}

// animationDelay returns the wait until nextMS on the same clock as epoch/nowMS,
// accounting for any sub-millisecond remainder and clamping to minAnimationInterval.
func animationDelay(now, epoch time.Time, nowMS, nextMS uint64) time.Duration {
	if nextMS <= nowMS {
		return minAnimationInterval
	}
	const maxDelayMS = uint64(math.MaxInt64 / time.Millisecond)
	delta := time.Duration(min(nextMS-nowMS, maxDelayMS)) * time.Millisecond
	if sub := now.Sub(epoch) - time.Duration(nowMS)*time.Millisecond; sub > 0 && sub < time.Millisecond {
		delta -= sub
	}
	return max(delta, minAnimationInterval)
}

// graphic is a placement snapshot in canvas points, with source coordinates in image pixels. Pixels and placements advance together with the render state.
type graphic struct {
	source                     core.ImageSource
	imageID, placementID       uint32
	z                          int32
	sx, sy, sw, sh, x, y, w, h float32
}

type graphicImage struct {
	generation uint64
	source     core.ImageSource
}

// crop clips the destination and moves the source by the same fraction.
func (g graphic) crop(x, y, w, h float32) (graphic, bool) {
	if g.w <= 0 || g.h <= 0 {
		return g, false
	}
	x0, y0 := max(g.x, x), max(g.y, y)
	x1, y1 := min(g.x+g.w, x+w), min(g.y+g.h, y+h)
	if x1 <= x0 || y1 <= y0 {
		return g, false
	}
	g.sx += (x0 - g.x) * g.sw / g.w
	g.sy += (y0 - g.y) * g.sh / g.h
	g.sw *= (x1 - x0) / g.w
	g.sh *= (y1 - y0) / g.h
	g.x, g.y, g.w, g.h = x0, y0, x1-x0, y1-y0
	return g, true
}

type graphicsSnapshot struct {
	placements   []vt.Placement
	generations  map[uint32]uint64
	rawImages    map[uint32]vt.Image
	cellW, cellH int
}

// captureGraphicsLocked snapshots Kitty placements and any uncached raw image
// bytes while Terminal.mu is held, after BeginUpdate. Decoding and virtual placeholder scanning
// run afterward in finishGraphics, outside Terminal.mu.
func (v *view) captureGraphicsLocked() graphicsSnapshot {
	t := v.t
	var snap graphicsSnapshot
	hidden := false
	for _, p := range t.rs.Placements(t.term) {
		if p.Virtual || p.Visible {
			snap.placements = append(snap.placements, p)
		} else {
			hidden = true
		}
	}
	if hidden && v.layer.hasNext {
		snap.placements = t.nextPlacements(snap.placements)
	}
	if len(snap.placements) == 0 {
		return snap
	}
	snap.cellW, snap.cellH = t.size.cellW, t.size.cellH
	snap.generations = make(map[uint32]uint64, len(snap.placements))
	for _, p := range snap.placements {
		if _, seen := snap.generations[p.ImageID]; seen {
			continue
		}
		gen := t.term.ImageGeneration(p.ImageID)
		snap.generations[p.ImageID] = gen
		if gen == 0 {
			continue
		}
		if p.Virtual {
			// Whether it shows is known once the cells are read, and pictures written over stay stored up to the limit.
			continue
		}
		if cached, ok := v.imageCache[p.ImageID]; ok && cached.generation == gen {
			continue
		}
		if img, ok := t.term.Image(p.ImageID); ok {
			if snap.rawImages == nil {
				snap.rawImages = make(map[uint32]vt.Image)
			}
			snap.rawImages[p.ImageID] = img
		}
	}
	return snap
}

// rawImage returns the image of a virtual placement whose cells show, unless it changed since its generation was read.
func (t *Terminal) rawImage(id uint32, gen uint64) (vt.Image, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.term == nil || t.term.ImageGeneration(id) != gen {
		return vt.Image{}, false
	}
	return t.term.Image(id)
}

// finishGraphics decodes newly captured images, expands virtual placements from
// the finalized render state, and rebuilds v.graphics outside Terminal.mu.
func (v *view) finishGraphics(snap graphicsSnapshot, rs *vt.RenderState) {
	// Drop pixel references from placements that disappeared, including the unused tail of the reused backing array.
	clear(v.graphics)
	v.graphics = v.graphics[:0]
	if len(snap.placements) == 0 {
		clear(v.imageCache)
		return
	}
	if v.imageCache == nil {
		v.imageCache = map[uint32]graphicImage{}
	}
	seen := map[uint32]bool{}
	source := func(id uint32) (core.ImageSource, bool) {
		gen := snap.generations[id]
		if gen == 0 {
			return core.ImageSource{}, false
		}
		seen[id] = true
		cached, ok := v.imageCache[id]
		if ok && cached.generation == gen {
			return cached.source, true
		}
		img, ok := snap.rawImages[id]
		if !ok {
			img, ok = v.t.rawImage(id, gen)
		}
		if !ok {
			return core.ImageSource{}, false
		}
		var raw *image.NRGBA
		if img.Format == vt.ImageRGBA {
			raw = &image.NRGBA{Pix: img.Pixels, Stride: 4 * img.Width, Rect: image.Rect(0, 0, img.Width, img.Height)}
		} else {
			raw = decoded(img)
		}
		pixels := image.NewRGBA(raw.Rect)
		draw.Draw(pixels, pixels.Rect, raw, image.Point{}, draw.Src)
		src := core.ImageSource{Pixels: pixels, Version: gen, Size: core.Size{Width: core.Points(img.Width), Height: core.Points(img.Height)}}
		v.imageCache[id] = graphicImage{gen, src}
		return src, true
	}
	var virtual []vt.Placement
	for _, p := range snap.placements {
		if p.Virtual {
			virtual = append(virtual, p)
			continue
		}
		src, ok := source(p.ImageID)
		if !ok {
			continue
		}
		xoff, yoff, w, h := placementGeometry(p, v.cellW, v.cellH, v.ratio, snap.cellW, snap.cellH)
		v.graphics = append(v.graphics, graphic{source: src, imageID: p.ImageID, placementID: p.ID, z: p.Z,
			sx: float32(p.SrcX), sy: float32(p.SrcY), sw: float32(p.SrcW), sh: float32(p.SrcH),
			x: v.padX + float32(p.Col)*v.cellW + xoff,
			y: v.padY + float32(p.Row)*v.cellH + yoff,
			w: w, h: h})
	}
	// Sort before choosing a virtual target without an explicit placement ID.
	slices.SortFunc(virtual, func(a, b vt.Placement) int { return cmpID(a.ID, b.ID) })
	if len(virtual) > 0 {
		v.appendVirtual(virtual, rs, source)
	}
	maps.DeleteFunc(v.imageCache, func(id uint32, _ graphicImage) bool {
		return !seen[id]
	})
	slices.SortStableFunc(v.graphics, func(a, b graphic) int {
		if a.z < b.z {
			return -1
		}
		if a.z > b.z {
			return 1
		}
		if n := cmpID(a.imageID, b.imageID); n != 0 {
			return n
		}
		return cmpID(a.placementID, b.placementID)
	})
}

// virtualArea is a rectangle of cells that show the same part of a virtual placement: cols by rows cells from x, y on, the first of which shows column col and row row of the placement.
type virtualArea struct {
	pl                         *vt.Placement
	x, y, col, row, cols, rows int
}

// appendVirtual adds what the placeholder cells show. Neighboring cells that show neighboring parts of an image are drawn as one, since cells end between two pixels, where two drawings would leave a seam.
func (v *view) appendVirtual(virtual []vt.Placement, rs *vt.RenderState, source func(id uint32) (core.ImageSource, bool)) {
	grid := func(pl *vt.Placement, size core.Size) (cols, rows int) {
		cols, rows = pl.ParamCols, pl.ParamRows
		if cols == 0 {
			cols = int(math.Ceil(float64(float32(size.Width) / (v.cellW * v.ratio))))
		}
		if rows == 0 {
			rows = int(math.Ceil(float64(float32(size.Height) / (v.cellH * v.ratio))))
		}
		return cols, rows
	}
	var areas []virtualArea
	// above is where the areas that reach down to the row before start.
	above, line := 0, 0
	row := func(y int, rs rowCells) {
		var prev placeholder
		previous := false
		line = len(areas)
		for x, c := range rs.RowCells() {
			if c.Codepoint != vt.ImagePlaceholder {
				previous = false
				continue
			}
			p := placeholderOf(rs.CellStyle(x), rs.CellGraphemes(x, nil))
			if previous && p.follows(prev) {
				if p.row < 0 {
					p.row = prev.row
				}
				if p.col < 0 {
					p.col = prev.col + 1
				}
				if p.high < 0 {
					p.high = prev.high
				}
			}
			p.row, p.col, p.high = max(p.row, 0), max(p.col, 0), max(p.high, 0)
			prev, previous = p, true
			id := p.low | uint32(p.high)<<24
			for i := range virtual {
				pl := &virtual[i]
				if pl.ImageID != id || p.placement != 0 && p.placement != pl.ID {
					continue
				}
				src, ok := source(id)
				if !ok {
					break
				}
				if cols, rows := grid(pl, src.Size); p.col >= cols || p.row >= rows {
					break
				}
				if n := len(areas) - 1; n >= line {
					if a := &areas[n]; a.pl == pl && a.x+a.cols == x && a.row == p.row && a.col+a.cols == p.col {
						a.cols++
						break
					}
				}
				areas = append(areas, virtualArea{pl: pl, x: x, y: y, col: p.col, row: p.row, cols: 1, rows: 1})
				break
			}
		}
		// Those of this row that go on what is above them become part of it. One that does moves to the end, so that the next row finds it there.
		reach := slices.Clone(areas[above:line])
		for i := line; i < len(areas); i++ {
			a := &areas[i]
			at := slices.IndexFunc(reach, func(r virtualArea) bool {
				return r.pl == a.pl && r.x == a.x && r.cols == a.cols && r.col == a.col && r.y+r.rows == a.y && r.row+r.rows == a.row
			})
			if at >= 0 {
				r := reach[at]
				r.rows++
				*a = r
				areas[above+at].rows = 0
			}
		}
		above = line
	}
	rs.Rows()
	y := 0
	for ; rs.NextRow(); y++ {
		row(y, rs)
	}
	if v.layer.hasNext {
		row(y, &v.layer.nextCells)
	}
	for _, a := range areas {
		if a.rows == 0 {
			continue
		}
		src, ok := source(a.pl.ImageID)
		if !ok {
			continue
		}
		cols, rows := grid(a.pl, src.Size)
		iw, ih := float32(src.Size.Width), float32(src.Size.Height)
		gw, gh := float32(cols)*v.cellW, float32(rows)*v.cellH
		scale := min(gw/iw, gh/ih)
		w, h := iw*scale, ih*scale
		if vt.IsPicture(a.pl.ImageID) {
			// Made to fill its cells, whose size in whole pixels the grid is only close to.
			w, h = gw, gh
		}
		x, y := v.padX+float32(a.x)*v.cellW, v.padY+float32(a.y)*v.cellH
		g := graphic{source: src, imageID: a.pl.ImageID, placementID: a.pl.ID, z: a.pl.Z, sw: iw, sh: ih,
			x: x - float32(a.col)*v.cellW + (gw-w)/2, y: y - float32(a.row)*v.cellH + (gh-h)/2, w: w, h: h}
		if g, ok := g.crop(x, y, float32(a.cols)*v.cellW, float32(a.rows)*v.cellH); ok {
			v.graphics = append(v.graphics, g)
		}
	}
}

// placementGeometry keeps natural image pixels and offsets physical, but maps explicit cell counts to the actual fractional canvas grid. The VT API reports integral cell pixels; scaling its whole rectangle would stretch natural images.
func placementGeometry(p vt.Placement, cw, ch, ratio float32, cellW, cellH int) (xoff, yoff, w, h float32) {
	xoff = float32(min(p.XOffset, max(cellW-1, 0))) / ratio
	yoff = float32(min(p.YOffset, max(cellH-1, 0))) / ratio
	w, h = float32(p.Width)/ratio, float32(p.Height)/ratio
	if p.ParamCols > 0 {
		w = max(float32(p.ParamCols)*cw-xoff, 0)
	}
	if p.ParamRows > 0 {
		h = max(float32(p.ParamRows)*ch-yoff, 0)
	}
	if p.ParamCols > 0 && p.ParamRows == 0 && p.SrcW > 0 {
		h = w * float32(p.SrcH) / float32(p.SrcW)
	}
	if p.ParamRows > 0 && p.ParamCols == 0 && p.SrcH > 0 {
		w = h * float32(p.SrcW) / float32(p.SrcH)
	}
	return
}

func cmpID(a, b uint32) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

type placeholder struct {
	low, placement uint32
	row, col, high int
}

func placeholderOf(s vt.Style, graphemes []rune) placeholder {
	p := placeholder{low: graphicID(s.FG), placement: graphicID(s.UnderlineColor), row: -1, col: -1, high: -1}
	indices := []*int{&p.row, &p.col, &p.high}
	if len(graphemes) > 0 && graphemes[0] == vt.ImagePlaceholder {
		graphemes = graphemes[1:]
	}
	for i, r := range graphemes {
		if i >= len(indices) {
			break
		}
		if at, ok := slices.BinarySearch(vt.ImageDiacritics[:], r); ok && (i != 2 || at < 256) {
			*indices[i] = at
		}
	}
	return p
}

func graphicID(c vt.Color) uint32 {
	switch c.Kind {
	case 1:
		return uint32(c.Index)
	case 2:
		return uint32(c.RGB.R)<<16 | uint32(c.RGB.G)<<8 | uint32(c.RGB.B)
	}
	return 0
}

func (p placeholder) follows(prev placeholder) bool {
	return p.low == prev.low && p.placement == prev.placement && (p.row < 0 || p.row == prev.row) && (p.col < 0 || p.col == prev.col+1) && (p.high < 0 || p.high == prev.high)
}
