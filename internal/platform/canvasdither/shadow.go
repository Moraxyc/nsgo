package canvasdither

import (
	"encoding/binary"
	"image"
	"math"
	"sync"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

const shadowLevel = 65535 * 255

var shadowRise = func() (rise [Side][Side]uint32) {
	for y := range rise {
		for x := range rise[y] {
			rise[y][x] = uint32(pattern[y][x] * shadowLevel)
		}
	}
	return rise
}()

const maxPooledShadowPixels = 4 << 20

type blurScratch struct {
	buf  []uint16
	tmp  []uint16
	sums []uint32
}

var blurScratchPool = sync.Pool{
	New: func() any { return new(blurScratch) },
}

func getBlurScratch(wh, w int, needTmp bool) *blurScratch {
	sc := blurScratchPool.Get().(*blurScratch)
	if cap(sc.buf) < wh {
		sc.buf = make([]uint16, wh)
	} else {
		sc.buf = sc.buf[:wh]
		clear(sc.buf)
	}
	if needTmp {
		if cap(sc.tmp) < wh {
			sc.tmp = make([]uint16, wh)
		} else {
			sc.tmp = sc.tmp[:wh]
		}
		if cap(sc.sums) < w {
			sc.sums = make([]uint32, w)
		} else {
			sc.sums = sc.sums[:w]
		}
	}
	return sc
}

func putBlurScratch(sc *blurScratch) {
	if cap(sc.buf) > maxPooledShadowPixels {
		sc.buf = nil
	}
	if cap(sc.tmp) > maxPooledShadowPixels {
		sc.tmp = nil
	}
	if cap(sc.sums) > 64<<10 {
		sc.sums = nil
	}
	blurScratchPool.Put(sc)
}

// radius is the reach of one of the three box blurs that make a Gaussian of
// deviation sigma: boxes of width sqrt(12σ²/3 + 1).
func radius(sigma float64) int {
	if !(sigma >= 0.5) {
		return 0
	}
	return max(int(math.Round((math.Sqrt(4*sigma*sigma+1)-1)/2)), 1)
}

// Reach is how far from a mask its blur by sigma pixels goes: a shadow over
// some pixels needs the mask this far around them.
func Reach(sigma float64) int { return 3 * radius(sigma) }

// maxSigma keeps a box's sums within 32 bits, and their division exact.
const maxSigma = 2000

// Shadow returns the shadow in c of mask, blurred by sigma pixels, within
// clip: the pixels it covers, as rows of premultiplied BGRA without padding,
// and where they are. mask has nothing outside its bounds. The pixels do not
// depend on clip.
func Shadow(mask *image.Alpha, sigma float64, c driver.Color, clip image.Rectangle) ([]byte, image.Rectangle) {
	r := radius(min(sigma, maxSigma))
	ink := inked(mask)
	at := ink.Inset(-3 * r).Intersect(clip)
	if ink.Empty() || at.Empty() {
		return nil, image.Rectangle{}
	}
	// The blur at at depends on the mask 3r around it.
	area := at.Inset(-3 * r).Intersect(ink.Inset(-3 * r))
	w, h := area.Dx(), area.Dy()
	sc := getBlurScratch(w*h, w, r > 0)
	defer putBlurScratch(sc)
	buf := sc.buf
	in := ink.Intersect(area)
	for y := in.Min.Y; y < in.Max.Y; y++ {
		row := mask.Pix[mask.PixOffset(in.Min.X, y):][:in.Dx()]
		out := buf[(y-area.Min.Y)*w+in.Min.X-area.Min.X:][:len(row)]
		i := 0
		for ; i+3 < len(row); i += 4 {
			r4 := row[i : i+4 : i+4]
			o4 := out[i : i+4 : i+4]
			o4[0] = uint16(r4[0]) * 257
			o4[1] = uint16(r4[1]) * 257
			o4[2] = uint16(r4[2]) * 257
			o4[3] = uint16(r4[3]) * 257
		}
		for ; i < len(row); i++ {
			out[i] = uint16(row[i]) * 257
		}
	}

	// A channel's value is the coverage, of 65535, times the color and its
	// alpha, of 255 each: one level is 65535 × 255 of these, and all fit
	// 32 bits with the pattern's rise.
	red, green, blue, alpha := literal(c)
	red, green, blue, alpha = red*alpha, green*alpha, blue*alpha, 255*alpha
	atW, atH := at.Dx(), at.Dy()
	minX, minY := at.Min.X, at.Min.Y
	dxOff, dyOff := minX-area.Min.X, minY-area.Min.Y
	pix := make([]byte, 4*atW*atH)

	if r > 0 {
		blurAndDither(buf, sc.tmp, sc.sums, w, h, r, pix, atW, atH, dxOff, dyOff, minX, minY, red, green, blue, alpha)
		return pix, at
	}

	ditherShadowRows(buf, w, pix, atW, atH, dxOff, dyOff, minX, minY, red, green, blue, alpha)
	return pix, at
}

func rotatedShadowRise(y, minX int) (r0, r1, r2, r3, r4, r5, r6, r7 uint32) {
	rises := &shadowRise[y&(Side-1)]
	o := minX & (Side - 1)
	return rises[o], rises[(o+1)&7], rises[(o+2)&7], rises[(o+3)&7],
		rises[(o+4)&7], rises[(o+5)&7], rises[(o+6)&7], rises[(o+7)&7]
}

func ditherShadowRows(buf []uint16, w int, pix []byte, atW, atH, dxOff, dyOff, minX, minY int, red, green, blue, alpha uint32) {
	switch {
	case red == 0 && green == 0 && blue == 0:
		split(atH, atW*atH, func(from, to int) {
			for y := from; y < to; y++ {
				row := buf[(y+dyOff)*w+dxOff:][:atW]
				out := pix[4*atW*y:][:4*atW]
				r0, r1, r2, r3, r4, r5, r6, r7 := rotatedShadowRise(y+minY, minX)
				x := 0
				for ; x+7 < atW; x += 8 {
					s := row[x : x+8 : x+8]
					o := out[4*x : 4*x+32 : 4*x+32]
					if s[0] != 0 {
						o[3] = byte((uint32(s[0])*alpha + r0) / shadowLevel)
					}
					if s[1] != 0 {
						o[7] = byte((uint32(s[1])*alpha + r1) / shadowLevel)
					}
					if s[2] != 0 {
						o[11] = byte((uint32(s[2])*alpha + r2) / shadowLevel)
					}
					if s[3] != 0 {
						o[15] = byte((uint32(s[3])*alpha + r3) / shadowLevel)
					}
					if s[4] != 0 {
						o[19] = byte((uint32(s[4])*alpha + r4) / shadowLevel)
					}
					if s[5] != 0 {
						o[23] = byte((uint32(s[5])*alpha + r5) / shadowLevel)
					}
					if s[6] != 0 {
						o[27] = byte((uint32(s[6])*alpha + r6) / shadowLevel)
					}
					if s[7] != 0 {
						o[31] = byte((uint32(s[7])*alpha + r7) / shadowLevel)
					}
				}
				rises := &shadowRise[(y+minY)&(Side-1)]
				for ; x < atW; x++ {
					if v := row[x]; v != 0 {
						out[4*x+3] = byte((uint32(v)*alpha + rises[(x+minX)&(Side-1)]) / shadowLevel)
					}
				}
			}
		})
	case red == green && green == blue:
		split(atH, atW*atH, func(from, to int) {
			for y := from; y < to; y++ {
				row := buf[(y+dyOff)*w+dxOff:][:atW]
				out := pix[4*atW*y:][:4*atW]
				rises := &shadowRise[(y+minY)&(Side-1)]
				for x, v := range row {
					if v == 0 {
						continue
					}
					vu, up := uint32(v), rises[(x+minX)&(Side-1)]
					g := byte((vu*blue + up) / shadowLevel)
					o := out[4*x : 4*x+4 : 4*x+4]
					o[0], o[1], o[2] = g, g, g
					o[3] = byte((vu*alpha + up) / shadowLevel)
				}
			}
		})
	default:
		split(atH, atW*atH, func(from, to int) {
			for y := from; y < to; y++ {
				row := buf[(y+dyOff)*w+dxOff:][:atW]
				out := pix[4*atW*y:][:4*atW]
				rises := &shadowRise[(y+minY)&(Side-1)]
				for x, v := range row {
					if v == 0 {
						continue
					}
					vu, up := uint32(v), rises[(x+minX)&(Side-1)]
					o := out[4*x : 4*x+4 : 4*x+4]
					o[0] = byte((vu*blue + up) / shadowLevel)
					o[1] = byte((vu*green + up) / shadowLevel)
					o[2] = byte((vu*red + up) / shadowLevel)
					o[3] = byte((vu*alpha + up) / shadowLevel)
				}
			}
		})
	}
}

// inked returns the bounds of what mask covers at all.
func inked(mask *image.Alpha) image.Rectangle {
	b := mask.Rect
	out := image.Rectangle{Min: b.Max, Max: b.Min}
	dx := b.Dx()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		row := mask.Pix[mask.PixOffset(b.Min.X, y):][:dx]
		x0 := 0
		for x0+8 <= dx && binary.LittleEndian.Uint64(row[x0:]) == 0 {
			x0 += 8
		}
		for x0 < dx && row[x0] == 0 {
			x0++
		}
		if x0 == dx {
			continue
		}
		x1 := dx
		for x1 >= 8 && binary.LittleEndian.Uint64(row[x1-8:]) == 0 {
			x1 -= 8
		}
		for row[x1-1] == 0 {
			x1--
		}
		out.Min.X, out.Max.X = min(out.Min.X, b.Min.X+x0), max(out.Max.X, b.Min.X+x1)
		out.Min.Y, out.Max.Y = min(out.Min.Y, y), y+1
	}
	return out
}

func blurHorizontalPass(buf, tmp []uint16, w, yStart, yEnd, r int, mul uint64, half uint32) {
	rows := yEnd - yStart
	if rows <= 0 {
		return
	}
	split(rows, w*rows, func(from, to int) {
		y0, y1 := yStart+from, yStart+to
		if 2*r < w {
			midEnd := w - r
			for y := y0; y < y1; y++ {
				in, out := buf[y*w:][:w], tmp[y*w:][:w]
				sum := half
				for _, v := range in[:r] {
					sum += uint32(v)
				}
				for x := range r {
					sum += uint32(in[x+r])
					out[x] = uint16(uint64(sum) * mul >> 40)
				}
				outMid := out[r:midEnd]
				inEnter := in[2*r : w][:len(outMid)]
				inLeave := in[:w-2*r][:len(outMid)]
				i := 0
				for ; i+3 < len(outMid); i += 4 {
					e := inEnter[i : i+4 : i+4]
					l := inLeave[i : i+4 : i+4]
					o := outMid[i : i+4 : i+4]
					sum += uint32(e[0])
					o[0] = uint16(uint64(sum) * mul >> 40)
					sum -= uint32(l[0])
					sum += uint32(e[1])
					o[1] = uint16(uint64(sum) * mul >> 40)
					sum -= uint32(l[1])
					sum += uint32(e[2])
					o[2] = uint16(uint64(sum) * mul >> 40)
					sum -= uint32(l[2])
					sum += uint32(e[3])
					o[3] = uint16(uint64(sum) * mul >> 40)
					sum -= uint32(l[3])
				}
				for ; i < len(outMid); i++ {
					sum += uint32(inEnter[i])
					outMid[i] = uint16(uint64(sum) * mul >> 40)
					sum -= uint32(inLeave[i])
				}
				for x := midEnd; x < w; x++ {
					out[x] = uint16(uint64(sum) * mul >> 40)
					sum -= uint32(in[x-r])
				}
			}
			return
		}
		for y := y0; y < y1; y++ {
			in, out := buf[y*w:][:w], tmp[y*w:][:w]
			sum := half
			for _, v := range in[:min(r, w)] {
				sum += uint32(v)
			}
			for x := range out {
				if x+r < w {
					sum += uint32(in[x+r])
				}
				out[x] = uint16(uint64(sum) * mul >> 40)
				if x >= r {
					sum -= uint32(in[x-r])
				}
			}
		}
	})
}

func blurVerticalPass(tmp, buf []uint16, sums []uint32, w, h, r int, mul uint64, half uint32) {
	// Align vertical column strips to 32 uint16s (64 bytes) to avoid cache-line false sharing.
	colStrips := (w + 31) / 32
	split(colStrips, w*h, func(sFrom, sTo int) {
		from := sFrom * 32
		to := min(sTo*32, w)
		if from >= to {
			return
		}
		colSums := sums[from:to]
		nCol := len(colSums)
		for x := range colSums {
			colSums[x] = half
		}
		for y := range min(r, h) {
			src := tmp[y*w+from : y*w+to][:nCol]
			for x, v := range src {
				colSums[x] += uint32(v)
			}
		}
		if 2*r < h {
			midEnd := h - r
			for y := range r {
				out := buf[y*w+from : y*w+to][:nCol]
				enter := tmp[(y+r)*w+from : (y+r)*w+to][:nCol]
				x := 0
				for ; x+3 < nCol; x += 4 {
					cs := colSums[x : x+4 : x+4]
					en := enter[x : x+4 : x+4]
					o := out[x : x+4 : x+4]
					s0 := cs[0] + uint32(en[0])
					s1 := cs[1] + uint32(en[1])
					s2 := cs[2] + uint32(en[2])
					s3 := cs[3] + uint32(en[3])
					o[0] = uint16(uint64(s0) * mul >> 40)
					o[1] = uint16(uint64(s1) * mul >> 40)
					o[2] = uint16(uint64(s2) * mul >> 40)
					o[3] = uint16(uint64(s3) * mul >> 40)
					cs[0], cs[1], cs[2], cs[3] = s0, s1, s2, s3
				}
				for ; x < nCol; x++ {
					sum := colSums[x] + uint32(enter[x])
					out[x] = uint16(uint64(sum) * mul >> 40)
					colSums[x] = sum
				}
			}
			for y := r; y < midEnd; y++ {
				out := buf[y*w+from : y*w+to][:nCol]
				enter := tmp[(y+r)*w+from : (y+r)*w+to][:nCol]
				leave := tmp[(y-r)*w+from : (y-r)*w+to][:nCol]
				x := 0
				for ; x+3 < nCol; x += 4 {
					cs := colSums[x : x+4 : x+4]
					en := enter[x : x+4 : x+4]
					lv := leave[x : x+4 : x+4]
					o := out[x : x+4 : x+4]
					s0 := cs[0] + uint32(en[0])
					s1 := cs[1] + uint32(en[1])
					s2 := cs[2] + uint32(en[2])
					s3 := cs[3] + uint32(en[3])
					o[0] = uint16(uint64(s0) * mul >> 40)
					o[1] = uint16(uint64(s1) * mul >> 40)
					o[2] = uint16(uint64(s2) * mul >> 40)
					o[3] = uint16(uint64(s3) * mul >> 40)
					cs[0] = s0 - uint32(lv[0])
					cs[1] = s1 - uint32(lv[1])
					cs[2] = s2 - uint32(lv[2])
					cs[3] = s3 - uint32(lv[3])
				}
				for ; x < nCol; x++ {
					sum := colSums[x] + uint32(enter[x])
					out[x] = uint16(uint64(sum) * mul >> 40)
					colSums[x] = sum - uint32(leave[x])
				}
			}
			for y := midEnd; y < h; y++ {
				out := buf[y*w+from : y*w+to][:nCol]
				leave := tmp[(y-r)*w+from : (y-r)*w+to][:nCol]
				x := 0
				for ; x+3 < nCol; x += 4 {
					cs := colSums[x : x+4 : x+4]
					lv := leave[x : x+4 : x+4]
					o := out[x : x+4 : x+4]
					s0, s1, s2, s3 := cs[0], cs[1], cs[2], cs[3]
					o[0] = uint16(uint64(s0) * mul >> 40)
					o[1] = uint16(uint64(s1) * mul >> 40)
					o[2] = uint16(uint64(s2) * mul >> 40)
					o[3] = uint16(uint64(s3) * mul >> 40)
					cs[0] = s0 - uint32(lv[0])
					cs[1] = s1 - uint32(lv[1])
					cs[2] = s2 - uint32(lv[2])
					cs[3] = s3 - uint32(lv[3])
				}
				for ; x < nCol; x++ {
					sum := colSums[x]
					out[x] = uint16(uint64(sum) * mul >> 40)
					colSums[x] = sum - uint32(leave[x])
				}
			}
			return
		}
		for y := range h {
			out := buf[y*w+from : y*w+to][:nCol]
			hasEnter := y+r < h
			hasLeave := y-r >= 0
			switch {
			case hasEnter && hasLeave:
				enter := tmp[(y+r)*w+from : (y+r)*w+to][:nCol]
				leave := tmp[(y-r)*w+from : (y-r)*w+to][:nCol]
				for x, sum := range colSums {
					sum += uint32(enter[x])
					out[x] = uint16(uint64(sum) * mul >> 40)
					colSums[x] = sum - uint32(leave[x])
				}
			case hasEnter:
				enter := tmp[(y+r)*w+from : (y+r)*w+to][:nCol]
				for x, sum := range colSums {
					sum += uint32(enter[x])
					out[x] = uint16(uint64(sum) * mul >> 40)
					colSums[x] = sum
				}
			case hasLeave:
				leave := tmp[(y-r)*w+from : (y-r)*w+to][:nCol]
				for x, sum := range colSums {
					out[x] = uint16(uint64(sum) * mul >> 40)
					colSums[x] = sum - uint32(leave[x])
				}
			default:
				for x, sum := range colSums {
					out[x] = uint16(uint64(sum) * mul >> 40)
				}
			}
		}
	})
}

// blurAndDither runs the three-pass box blur and fuses the final vertical pass
// directly into premultiplied BGRA dithered pixels, avoiding a full-buffer write
// and read of buf as well as an extra parallel dispatch barrier.
func blurAndDither(buf, tmp []uint16, sums []uint32, w, h, r int, pix []byte, atW, atH, dxOff, dyOff, minX, minY int, red, green, blue, alpha uint32) {
	// A sum times mul, shifted down, is the sum over the box's width
	// rounded down, exactly for the widths maxSigma allows.
	const shift = 40
	n := 2*r + 1
	mul, half := uint64(1<<shift/n+1), uint32(n/2)
	for range 2 {
		blurHorizontalPass(buf, tmp, w, 0, h, r, mul, half)
		blurVerticalPass(tmp, buf, sums, w, h, r, mul, half)
	}
	// Pass 3 horizontal only needs rows within r of [dyOff, dyOff+atH).
	blurHorizontalPass(buf, tmp, w, max(0, dyOff-r), min(h, dyOff+atH+r), r, mul, half)

	// Pass 3 vertical fused with BGRA dithering over [dxOff, dxOff+atW) x [dyOff, dyOff+atH).
	// 16 columns == 64 bytes of BGRA pix per row, aligning worker writes to 64-byte
	// cache lines, keeping (axFrom + minX)&7 == minX&7, and balancing load across cores.
	colStrips := (atW + 15) / 16
	isBlack := red == 0 && green == 0 && blue == 0
	isGray := !isBlack && red == green && green == blue
	initStart := max(0, dyOff-r)
	initEnd := min(h, dyOff+r)
	split(colStrips, atW*atH, func(sFrom, sTo int) {
		axFrom := sFrom * 16
		axTo := min(sTo*16, atW)
		if axFrom >= axTo {
			return
		}
		srcFrom := dxOff + axFrom
		srcTo := dxOff + axTo
		colSums := sums[srcFrom:srcTo]
		nCol := len(colSums)
		for x := range colSums {
			colSums[x] = half
		}
		for y := initStart; y < initEnd; y++ {
			src := tmp[y*w+srcFrom : y*w+srcTo][:nCol]
			for x, v := range src {
				colSums[x] += uint32(v)
			}
		}
		for ay := range atH {
			y := dyOff + ay
			hasEnter := y+r < h
			hasLeave := y-r >= 0
			out := pix[4*atW*ay+4*axFrom : 4*atW*ay+4*axTo]
			rises := &shadowRise[(ay+minY)&(Side-1)]
			switch {
			case isBlack && hasEnter && hasLeave:
				enter := tmp[(y+r)*w+srcFrom : (y+r)*w+srcTo][:nCol]
				leave := tmp[(y-r)*w+srcFrom : (y-r)*w+srcTo][:nCol]
				x := 0
				for ; x+3 < nCol; x += 4 {
					cs := colSums[x : x+4 : x+4]
					en := enter[x : x+4 : x+4]
					lv := leave[x : x+4 : x+4]
					o := out[4*x : 4*x+16 : 4*x+16]
					ro := (x + minX) & (Side - 1)
					s0 := cs[0] + uint32(en[0])
					s1 := cs[1] + uint32(en[1])
					s2 := cs[2] + uint32(en[2])
					s3 := cs[3] + uint32(en[3])
					if v := uint32(uint16(uint64(s0) * mul >> shift)); v != 0 {
						o[3] = byte((v*alpha + rises[ro]) / shadowLevel)
					}
					if v := uint32(uint16(uint64(s1) * mul >> shift)); v != 0 {
						o[7] = byte((v*alpha + rises[(ro+1)&7]) / shadowLevel)
					}
					if v := uint32(uint16(uint64(s2) * mul >> shift)); v != 0 {
						o[11] = byte((v*alpha + rises[(ro+2)&7]) / shadowLevel)
					}
					if v := uint32(uint16(uint64(s3) * mul >> shift)); v != 0 {
						o[15] = byte((v*alpha + rises[(ro+3)&7]) / shadowLevel)
					}
					cs[0] = s0 - uint32(lv[0])
					cs[1] = s1 - uint32(lv[1])
					cs[2] = s2 - uint32(lv[2])
					cs[3] = s3 - uint32(lv[3])
				}
				for ; x < nCol; x++ {
					sum := colSums[x] + uint32(enter[x])
					if v := uint32(uint16(uint64(sum) * mul >> shift)); v != 0 {
						out[4*x+3] = byte((v*alpha + rises[(x+minX)&(Side-1)]) / shadowLevel)
					}
					colSums[x] = sum - uint32(leave[x])
				}
			case isBlack && hasEnter:
				enter := tmp[(y+r)*w+srcFrom : (y+r)*w+srcTo][:nCol]
				for x, sum := range colSums {
					sum += uint32(enter[x])
					if v := uint32(uint16(uint64(sum) * mul >> shift)); v != 0 {
						out[4*x+3] = byte((v*alpha + rises[(x+minX)&(Side-1)]) / shadowLevel)
					}
					colSums[x] = sum
				}
			case isBlack && hasLeave:
				leave := tmp[(y-r)*w+srcFrom : (y-r)*w+srcTo][:nCol]
				for x, sum := range colSums {
					if v := uint32(uint16(uint64(sum) * mul >> shift)); v != 0 {
						out[4*x+3] = byte((v*alpha + rises[(x+minX)&(Side-1)]) / shadowLevel)
					}
					colSums[x] = sum - uint32(leave[x])
				}
			case isBlack:
				for x, sum := range colSums {
					if v := uint32(uint16(uint64(sum) * mul >> shift)); v != 0 {
						out[4*x+3] = byte((v*alpha + rises[(x+minX)&(Side-1)]) / shadowLevel)
					}
				}
			case isGray:
				var enter, leave []uint16
				if hasEnter {
					enter = tmp[(y+r)*w+srcFrom : (y+r)*w+srcTo][:nCol]
				}
				if hasLeave {
					leave = tmp[(y-r)*w+srcFrom : (y-r)*w+srcTo][:nCol]
				}
				for x, sum := range colSums {
					if hasEnter {
						sum += uint32(enter[x])
					}
					if v := uint32(uint16(uint64(sum) * mul >> shift)); v != 0 {
						up := rises[(x+minX)&(Side-1)]
						g := byte((v*blue + up) / shadowLevel)
						o := out[4*x : 4*x+4 : 4*x+4]
						o[0], o[1], o[2] = g, g, g
						o[3] = byte((v*alpha + up) / shadowLevel)
					}
					if hasLeave {
						sum -= uint32(leave[x])
					}
					colSums[x] = sum
				}
			default:
				var enter, leave []uint16
				if hasEnter {
					enter = tmp[(y+r)*w+srcFrom : (y+r)*w+srcTo][:nCol]
				}
				if hasLeave {
					leave = tmp[(y-r)*w+srcFrom : (y-r)*w+srcTo][:nCol]
				}
				for x, sum := range colSums {
					if hasEnter {
						sum += uint32(enter[x])
					}
					if v := uint32(uint16(uint64(sum) * mul >> shift)); v != 0 {
						up := rises[(x+minX)&(Side-1)]
						o := out[4*x : 4*x+4 : 4*x+4]
						o[0] = byte((v*blue + up) / shadowLevel)
						o[1] = byte((v*green + up) / shadowLevel)
						o[2] = byte((v*red + up) / shadowLevel)
						o[3] = byte((v*alpha + up) / shadowLevel)
					}
					if hasLeave {
						sum -= uint32(leave[x])
					}
					colSums[x] = sum
				}
			}
		}
	})
}
