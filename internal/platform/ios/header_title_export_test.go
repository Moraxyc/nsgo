//go:build ios && nsgotest

package ios

import (
	"unsafe"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// TitleScrolls reports whether the large title scrolls with the page here.
func TitleScrolls() bool { return hasGlass() && !onTV() }

// DrawnTitle is a title of the shown screen's header as UIKit draws it: its top in the window, and its label's height, the larger for a large title.
type DrawnTitle struct{ Y, Height float64 }

// DrawnTitles are the labels saying text that show in the stack's bar and in the scroll view of its screen's large title.
func DrawnTitles(text string) (out []DrawnTitle) {
	onMainSync(func() {
		for _, st := range runner.navs {
			var walk func(n objc.ID)
			walk = func(n objc.ID) {
				if objc.Send[bool](n, sel("isHidden")) || objc.Send[float64](n, sel("alpha")) < 0.01 {
					return
				}
				if objc.Send[bool](n, selIsKindOf, apple.Class("UILabel")) && apple.GoString(n.Send(sel("text"))) == text {
					r := objc.Send[apple.CGRect](n, sel("convertRect:toView:"), objc.Send[apple.CGRect](n, selBounds), objc.ID(0))
					out = append(out, DrawnTitle{r.Origin.Y, r.Size.Height})
				}
				subs := n.Send(sel("subviews"))
				for i := range objc.Send[uint](subs, sel("count")) {
					walk(subs.Send(sel("objectAtIndex:"), i))
				}
			}
			walk(st.bar)
			if v := st.shown; v != nil && v.bar.follower != 0 {
				walk(v.bar.follower)
			}
		}
	})
	return out
}

// shownScroll is the vertical scroll view under the shown screen's header.
func shownScroll() *view {
	for _, st := range runner.navs {
		for _, v := range views {
			if v.sc != nil && st.shown != nil && v.sc.config.HeaderInset > 0 && v.screenAround() == st.shown {
				return v
			}
		}
	}
	return nil
}

// ScrollPageBy puts the page under the shown screen's header where a finger would have it, y down from its start.
func ScrollPageBy(y float64) {
	onMainSync(func() {
		v := shownScroll()
		v.native.Send(sel("setContentOffset:"), apple.CGPoint{Y: y - float64(v.sc.config.Behavior.ContentInset.Top)})
	})
}

// EndPageDrag is where the page rests after a drag that UIKit would let glide to y down from its start.
func EndPageDrag(y float64) (at float64) {
	onMainSync(func() {
		v := shownScroll()
		top := float64(v.sc.config.Behavior.ContentInset.Top)
		target := apple.CGPoint{Y: y - top}
		scrollWillEndDrag(v.native, 0, v.native, apple.CGPoint{}, unsafe.Pointer(&target))
		at = target.Y + top
	})
	return at
}
