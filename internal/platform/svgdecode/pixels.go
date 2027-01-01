package svgdecode

import (
	"bytes"
	"image"
	"math"
)

// CopyPixels returns a tight premultiplied RGBA copy of p's pixels and its
// dimensions.
func CopyPixels(p *image.RGBA) (pix []byte, w, h int) {
	w, h = p.Rect.Dx(), p.Rect.Dy()
	pix = make([]byte, w*h*4)
	if p.Stride == 4*w && p.Rect.Min == (image.Point{}) {
		copy(pix, p.Pix)
	} else {
		for y := range h {
			at := p.PixOffset(p.Rect.Min.X, p.Rect.Min.Y+y)
			copy(pix[y*w*4:(y+1)*w*4], p.Pix[at:at+w*4])
		}
	}
	return pix, w, h
}

// SwapRB turns RGBA pixels into BGRA ones, or back.
func SwapRB(pix []byte) {
	for i := 0; i+3 < len(pix); i += 4 {
		pix[i], pix[i+2] = pix[i+2], pix[i]
	}
}

// FitPremultiplied fits a premultiplied 4-byte-per-pixel image (RGBA or BGRA)
// into a dstW×dstH buffer, centered with its aspect ratio preserved. Area
// averaging is used when downscaling and bilinear interpolation when upscaling.
func FitPremultiplied(pix []byte, srcW, srcH, dstW, dstH int) []byte {
	if srcW <= 0 || srcH <= 0 || dstW <= 0 || dstH <= 0 || len(pix) < srcW*srcH*4 {
		return nil
	}
	if srcW == dstW && srcH == dstH {
		return bytes.Clone(pix[:srcW*srcH*4])
	}
	scale := min(float64(dstW)/float64(srcW), float64(dstH)/float64(srcH))
	fitW := max(1, int(math.Round(float64(srcW)*scale)))
	fitH := max(1, int(math.Round(float64(srcH)*scale)))
	fitW = min(fitW, dstW)
	fitH = min(fitH, dstH)
	ox := (dstW - fitW) / 2
	oy := (dstH - fitH) / 2

	out := make([]byte, dstW*dstH*4)
	downscale := fitW < srcW || fitH < srcH
	if downscale {
		type xWeight struct {
			off int
			wx  float64
		}
		type xSpan struct {
			start, end int
		}
		spans := make([]xSpan, fitW)
		weights := make([]xWeight, 0, fitW*(srcW/fitW+3))
		for x := range fitW {
			sx0 := float64(x) * float64(srcW) / float64(fitW)
			sx1 := float64(x+1) * float64(srcW) / float64(fitW)
			ix0 := int(math.Floor(sx0))
			ix1 := min(srcW, int(math.Ceil(sx1)))
			start := len(weights)
			for sx := ix0; sx < ix1; sx++ {
				wx := min(float64(sx+1), sx1) - max(float64(sx), sx0)
				if wx <= 0 {
					continue
				}
				weights = append(weights, xWeight{off: sx * 4, wx: wx})
			}
			spans[x] = xSpan{start: start, end: len(weights)}
		}
		srcStride := srcW * 4
		type yRow struct {
			row int
			wy  float64
		}
		var yRowsBuf [16]yRow
		for y := range fitH {
			dy := oy + y
			sy0 := float64(y) * float64(srcH) / float64(fitH)
			sy1 := float64(y+1) * float64(srcH) / float64(fitH)
			iy0 := int(math.Floor(sy0))
			iy1 := min(srcH, int(math.Ceil(sy1)))
			yRows := yRowsBuf[:0]
			for sy := iy0; sy < iy1; sy++ {
				wy := min(float64(sy+1), sy1) - max(float64(sy), sy0)
				if wy <= 0 {
					continue
				}
				yRows = append(yRows, yRow{row: sy * srcStride, wy: wy})
			}
			dstRow := (dy*dstW + ox) * 4
			for x := range fitW {
				xw := weights[spans[x].start:spans[x].end]
				var c0, c1, c2, c3, area float64
				for _, yr := range yRows {
					row := yr.row
					wy := yr.wy
					for _, e := range xw {
						// The float64 conversions here and below round each product before the add, so arm64 fuses none into a multiply-add and the pixels match amd64's (#6079).
						w := float64(e.wx * wy)
						px := pix[row+e.off : row+e.off+4 : row+e.off+4]
						c0 += float64(float64(px[0]) * w)
						c1 += float64(float64(px[1]) * w)
						c2 += float64(float64(px[2]) * w)
						c3 += float64(float64(px[3]) * w)
						area += w
					}
				}
				if area > 0 {
					di := dstRow + x*4
					out[di] = clampByte(c0 / area)
					out[di+1] = clampByte(c1 / area)
					out[di+2] = clampByte(c2 / area)
					out[di+3] = clampByte(c3 / area)
				}
			}
		}
		return out
	}

	type xLerp struct {
		x0, x1 int
		fx     float64
		invFx  float64
	}
	xLerps := make([]xLerp, fitW)
	for x := range fitW {
		sx := (float64(x)+0.5)*float64(srcW)/float64(fitW) - 0.5
		x0 := max(0, min(srcW-1, int(math.Floor(sx))))
		x1 := max(0, min(srcW-1, x0+1))
		fx := clampUnit(sx - float64(x0))
		xLerps[x] = xLerp{x0: x0 * 4, x1: x1 * 4, fx: fx, invFx: 1 - fx}
	}
	srcStride := srcW * 4
	for y := range fitH {
		dy := oy + y
		sy := (float64(y)+0.5)*float64(srcH)/float64(fitH) - 0.5
		y0 := max(0, min(srcH-1, int(math.Floor(sy))))
		y1 := max(0, min(srcH-1, y0+1))
		fy := clampUnit(sy - float64(y0))
		invFy := 1 - fy
		row0 := y0 * srcStride
		row1 := y1 * srcStride
		dstRow := (dy*dstW + ox) * 4
		for x, xl := range xLerps {
			p00 := pix[row0+xl.x0 : row0+xl.x0+4 : row0+xl.x0+4]
			p10 := pix[row0+xl.x1 : row0+xl.x1+4 : row0+xl.x1+4]
			p01 := pix[row1+xl.x0 : row1+xl.x0+4 : row1+xl.x0+4]
			p11 := pix[row1+xl.x1 : row1+xl.x1+4 : row1+xl.x1+4]
			w00 := xl.invFx * invFy
			w10 := xl.fx * invFy
			w01 := xl.invFx * fy
			w11 := xl.fx * fy
			di := dstRow + x*4
			d := out[di : di+4 : di+4]
			d[0] = clampByte(float64(float64(p00[0])*w00) + float64(float64(p10[0])*w10) + float64(float64(p01[0])*w01) + float64(float64(p11[0])*w11))
			d[1] = clampByte(float64(float64(p00[1])*w00) + float64(float64(p10[1])*w10) + float64(float64(p01[1])*w01) + float64(float64(p11[1])*w11))
			d[2] = clampByte(float64(float64(p00[2])*w00) + float64(float64(p10[2])*w10) + float64(float64(p01[2])*w01) + float64(float64(p11[2])*w11))
			d[3] = clampByte(float64(float64(p00[3])*w00) + float64(float64(p10[3])*w10) + float64(float64(p01[3])*w01) + float64(float64(p11[3])*w11))
		}
	}
	return out
}

func clampUnit(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func clampByte(v float64) byte {
	n := int(math.Round(v))
	if n <= 0 {
		return 0
	}
	if n >= 255 {
		return 255
	}
	return byte(n)
}
