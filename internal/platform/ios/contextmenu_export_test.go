//go:build ios && nsgotest

package ios

import (
	"math"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// LinkSpanPointForTest returns the center point (in view coordinates) of the
// first span with a context menu inside the text view whose plain text contains needle.
func LinkSpanPointForTest(needle string) (x, y float64, ok bool) {
	onMainSync(func() {
		for _, v := range runner.views {
			if v == nil || v.kind != driver.KindText || !strings.Contains(v.plain, needle) {
				continue
			}
			for i := range v.spans {
				sp := &v.spans[i]
				if sp.Hidden || len(driver.SpanMenu(sp)) == 0 {
					continue
				}
				s, e := sp.ContentRange(v.plain)
				s = min(max(s, 0), len(v.plain))
				e = min(max(e, s), len(v.plain))
				rects := v.rangeRects(driver.UTF16Units(v.plain, s), driver.UTF16Units(v.plain, e))
				for _, r := range rects {
					if r.Size.Width > 0 && r.Size.Height > 0 {
						x = float64(r.Origin.X + r.Size.Width/2)
						y = float64(r.Origin.Y + r.Size.Height/2)
						ok = true
						return
					}
				}
			}
		}
	})
	return
}

// ContextMenuPreviewInfo describes the UITargetedPreview produced for the active link context menu.
type ContextMenuPreviewInfo struct {
	Found               bool
	UsesLiveTextView    bool
	Detached            bool
	TargetIsTextView    bool
	HasRenderedContent  bool
	OpaquePill          bool
	PaddingHasBleed     bool
	PillR, PillG, PillB uint8
	Width, Height       float64
	TextWidth           float64
	TextHeight          float64
}

// previewAlphaBitmap renders layer (w x h points) into a transparent RGBA bitmap
// at k pixels per point (premultipliedLast) so tests can inspect alpha, pill fill,
// text ink, and padding bleed directly.
func previewAlphaBitmap(layer objc.ID, w, h float64, k int) (pix []byte, pw, ph int) {
	cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_GLOBAL)
	if err != nil {
		return nil, 0, 0
	}
	var (
		colorSpace func() uintptr
		bitmap     func(data unsafe.Pointer, w, h, bits, row, space uintptr, info uint32) uintptr
		translate  func(ctx uintptr, x, y float64)
		scale      func(ctx uintptr, x, y float64)
	)
	purego.RegisterLibFunc(&colorSpace, cg, "CGColorSpaceCreateDeviceRGB")
	purego.RegisterLibFunc(&bitmap, cg, "CGBitmapContextCreate")
	purego.RegisterLibFunc(&translate, cg, "CGContextTranslateCTM")
	purego.RegisterLibFunc(&scale, cg, "CGContextScaleCTM")
	pw, ph = int(math.Ceil(w*float64(k))), int(math.Ceil(h*float64(k)))
	if pw <= 0 || ph <= 0 {
		return nil, 0, 0
	}
	pix = make([]byte, pw*ph*4)
	space := colorSpace()
	defer apple.Release(space)
	const premultipliedLast = 1
	ctx := bitmap(unsafe.Pointer(&pix[0]), uintptr(pw), uintptr(ph), 8, uintptr(pw*4), space, premultipliedLast)
	defer apple.Release(ctx)
	translate(ctx, 0, float64(ph))
	scale(ctx, float64(k), -float64(k))
	layer.Send(sel("renderInContext:"), ctx)
	return pix, pw, ph
}

// ActiveLinkContextMenuPreviewForTest inspects the UITargetedPreview built for the
// currently open text-span context menu.
func ActiveLinkContextMenuPreviewForTest() (info ContextMenuPreviewInfo) {
	onMainSync(func() {
		if runner == nil || runner.shownContextMenu == nil {
			return
		}
		cfg := runner.shownContextMenu.config
		st, ok := contextMenuConfigs[cfg]
		if !ok || st.view == nil || st.view.native == 0 {
			return
		}
		apple.WithPool(func() {
			preview := contextMenuTargetedPreview(cfg)
			if preview == 0 {
				return
			}
			info.Found = true
			pv := preview.Send(selView)
			info.UsesLiveTextView = pv == st.view.native
			info.Detached = pv != 0 && pv.Send(selSuperview) == 0
			target := preview.Send(sel("target"))
			info.TargetIsTextView = target != 0 && target.Send(sel("container")) == st.view.native
			if pv != 0 {
				b := objc.Send[apple.CGRect](pv, selBounds)
				info.Width = float64(b.Size.Width)
				info.Height = float64(b.Size.Height)
				rawRects := st.view.rangeRects(st.start, st.end)
				rects := make([]contextMenuPreviewRect, len(rawRects))
				for i, r := range rawRects {
					rects[i] = contextMenuPreviewRect{X: r.Origin.X, Y: r.Origin.Y, W: r.Size.Width, H: r.Size.Height}
				}
				_, localRects, clipRects, _, _, layoutOK := linkPreviewLayout(rects)
				if b.Size.Width > 0 && b.Size.Height > 0 && layoutOK {
					const k = 2
					pix, pw, ph := previewAlphaBitmap(pv.Send(selLayer), float64(b.Size.Width), float64(b.Size.Height), k)
					if len(pix) > 0 {
						pixelAt := func(x, y float64) (r, g, b, a uint8, ok bool) {
							px := int(math.Round(x * float64(k)))
							py := int(math.Round(y * float64(k)))
							if px < 0 || py < 0 || px >= pw || py >= ph {
								return 0, 0, 0, 0, false
							}
							off := (py*pw + px) * 4
							return pix[off], pix[off+1], pix[off+2], pix[off+3], true
						}
						// Sample the left padding midpoint of the first pill rect: it is inside the
						// rounded pill and strictly outside the unpadded span clip rect.
						first := localRects[0]
						padSampleX := first.X + linkPreviewPadX/2
						padSampleY := first.Y + first.H/2
						if pr, pg, pb, pa, ok := pixelAt(padSampleX, padSampleY); ok {
							info.PillR, info.PillG, info.PillB = pr, pg, pb
							info.OpaquePill = pa >= 250
						}
						// Verify every line's left and right horizontal padding strips stay opaque
						// and match the pill fill without neighbor character bleed.
						colorDiff := func(r, g, b uint8) int {
							dr := int(r) - int(info.PillR)
							dg := int(g) - int(info.PillG)
							db := int(b) - int(info.PillB)
							if dr < 0 {
								dr = -dr
							}
							if dg < 0 {
								dg = -dg
							}
							if db < 0 {
								db = -db
							}
							return max(dr, dg, db)
						}
						for i, lr := range localRects {
							cr := clipRects[i]
							// Check horizontal padding strips strictly outside clipRect (inset by 1pt from outer edge/clip edge to avoid corner AA).
							y0 := max(lr.Y+linkPreviewCornerRadius, cr.Y+1)
							y1 := min(lr.Y+lr.H-linkPreviewCornerRadius, cr.Y+cr.H-1)
							if y1 < y0 {
								y0 = lr.Y + lr.H/2
								y1 = y0
							}
							for y := y0; y <= y1; y += 1.0 {
								for _, x := range []float64{lr.X + 2, cr.X - 1.5, cr.X + cr.W + 1.5, lr.X + lr.W - 2} {
									if x <= lr.X+1 || x >= lr.X+lr.W-1 {
										continue
									}
									r, g, b, a, ok := pixelAt(x, y)
									if !ok {
										continue
									}
									if a < 250 {
										info.OpaquePill = false
									}
									if colorDiff(r, g, b) > 12 {
										info.PaddingHasBleed = true
									}
								}
							}
							// Check that actual link ink (pixels differing from the pill fill) drew inside clipRect.
							x0 := max(0, int(math.Floor(cr.X*float64(k))))
							x1 := min(pw, int(math.Ceil((cr.X+cr.W)*float64(k))))
							cy0 := max(0, int(math.Floor(cr.Y*float64(k))))
							cy1 := min(ph, int(math.Ceil((cr.Y+cr.H)*float64(k))))
							for py := cy0; py < cy1 && !info.HasRenderedContent; py++ {
								for px := x0; px < x1; px++ {
									off := (py*pw + px) * 4
									if pix[off+3] >= 250 && colorDiff(pix[off], pix[off+1], pix[off+2]) > 25 {
										info.HasRenderedContent = true
										break
									}
								}
							}
						}
					}
				}
			}
			tb := objc.Send[apple.CGRect](st.view.native, selBounds)
			info.TextWidth = float64(tb.Size.Width)
			info.TextHeight = float64(tb.Size.Height)
		})
	})
	return
}

// ViewContextMenuPreviewForTest reports whether the open context menu of a view lifts that view itself, and whether it is cut to rounded corners: its corner left out, and the middle of its top edge kept.
func ViewContextMenuPreviewForTest() (live, rounded bool) {
	onMainSync(func() {
		if runner == nil || runner.shownContextMenu == nil {
			return
		}
		cfg := runner.shownContextMenu.config
		st, ok := contextMenuConfigs[cfg]
		if !ok || st.view == nil || st.view.native == 0 {
			return
		}
		apple.WithPool(func() {
			preview := contextMenuTargetedPreview(cfg)
			if preview == 0 {
				return
			}
			live = preview.Send(selView) == st.view.native
			path := preview.Send(sel("parameters")).Send(sel("visiblePath"))
			if path == 0 {
				return
			}
			contains := func(x, y float64) bool {
				return objc.Send[bool](path, sel("containsPoint:"), apple.CGPoint{X: x, Y: y})
			}
			width := float64(objc.Send[apple.CGRect](st.view.native, selBounds).Size.Width)
			rounded = !contains(1, 1) && !contains(width-1, 1) && contains(width/2, 1)
		})
	})
	return
}
