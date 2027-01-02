//go:build ios && !tvos && nsgotest

package ios_test

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/ios"
)

// The middle of a header view is the middle of the glass the bar draws around it, whichever height it has and gets, and a press anywhere on it reaches it (#6133).
func TestHeaderViewsStandInTheMiddleOfTheirGlass(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("tvOS navigation bars have no Liquid Glass capsules or orientation changes")
	}
	if !ios.HasLiquidGlassForTest() {
		t.Skip("the bar has glass on iOS 26 and later")
	}
	var scope *core.Scope
	var size *core.Signal[core.Size]
	now := core.Size{Width: 44, Height: 44}
	var got []string
	na := startNav(t, func(cx *core.Scope, _ string, p *base.NavPage) {
		scope, size = cx, core.NewSignal(cx, now)
		cx.RequestOrientation(core.OrientationPortrait)
		button := func(id string) core.Node {
			return core.View{TestID: id, Label: id, Role: core.RoleButton, OnPress: func(core.PressEvent) { got = append(got, id) },
				StyleFunc: func() core.Style {
					return core.Style{Width: core.Pt(size.Get().Width), Height: core.Pt(size.Get().Height), Background: core.RGB(0x3366cc)}
				}}
		}
		p.HeaderLeft, p.HeaderRight = button("left"), button("right")
	})
	centred := func(what string) {
		t.Helper()
		var left, right ios.HeaderPlace
		ok := func(p ios.HeaderPlace) bool {
			middle := p.View.Origin.Y + p.View.Size.Height/2
			glass := p.Glass.Origin.Y + p.Glass.Size.Height/2
			return p.Glass.Size.Height > 0 && math.Abs(p.View.Size.Height-float64(now.Height)) < 0.5 && math.Abs(middle-glass) <= 0.5
		}
		for deadline := time.Now().Add(3 * time.Second); ; na.Settle() {
			if left, right = ios.HeaderPlaces(); ok(left) && ok(right) {
				t.Logf("%s: left %v in %v, right %v in %v", what, left.View, left.Glass, right.View, right.Glass)
				return
			}
			if time.Now().After(deadline) {
				t.Errorf("%s: the header views are not in the middle of their glass:\nleft %+v\nright %+v", what, left, right)
				return
			}
		}
	}
	pressed := func(what string) {
		t.Helper()
		got = nil
		edge := core.Points(2)
		if ios.CutsHeaderViews() {
			edge += max(0, (now.Height-36)/2)
		}
		for _, id := range []string{"left", "right"} {
			for _, y := range []core.Points{edge, now.Height / 2, now.Height - edge} {
				na.PressAt("id:"+id, core.Point{X: now.Width / 2, Y: y})
			}
		}
		if want := []string{"left", "left", "left", "right", "right", "right"}; !slices.Equal(got, want) {
			t.Errorf("%s: presses reached %q, want %q", what, got, want)
		}
	}
	centred("portrait")
	pressed("portrait")
	for _, s := range []core.Size{{Width: 44, Height: 36}, {Width: 90, Height: 30}, {Width: 90, Height: 44}} {
		now = s
		na.do(func() { size.Set(s) })
		centred("resized")
		pressed("resized")
	}
	na.do(func() { scope.RequestOrientation(core.OrientationLandscapeLeft) })
	na.wait(t, "the bar turns to landscape", func(n ios.NavState) bool { return n.Frame.Size.Width > 500 })
	centred("landscape")
	pressed("landscape")
	na.do(func() { scope.RequestOrientation(core.OrientationPortrait) })
	na.wait(t, "the bar turns back", func(n ios.NavState) bool { return n.Frame.Size.Width < 500 })
	centred("portrait again")
}
