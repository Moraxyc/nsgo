//go:build ios && nsgotest

package ios

import (
	"strings"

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
	Found              bool
	UsesLiveTextView   bool
	Detached           bool
	TargetIsTextView   bool
	HasRenderedContent bool
	Width, Height      float64
	TextWidth          float64
	TextHeight         float64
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
				if b.Size.Width > 0 && b.Size.Height > 0 {
					pix, pw, ph := inkBitmap(pv.Send(selLayer), float64(b.Size.Width), float64(b.Size.Height))
					for i := 0; i < pw*ph*4; i += 4 {
						if pix[i] < 245 || pix[i+1] < 245 || pix[i+2] < 245 {
							info.HasRenderedContent = true
							break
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
