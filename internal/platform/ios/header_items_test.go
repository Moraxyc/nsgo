//go:build ios && !tvos && nsgotest

package ios_test

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/internal/platform/ios"
	"github.com/nsgo-dev/nsgo/ui"
)

// A filled button at the header's end has a bar button of its own out of the glass the plain ones share, which stay one row in one capsule, as the button turns plain and back, views come, go and change size, and the app turns right to left (#6155).
func TestFilledHeaderButtonStandsOutOfTheGlass(t *testing.T) {
	if ios.OnTVForTest() {
		t.Skip("tvOS navigation bars have no Liquid Glass capsules")
	}
	if !ios.HasLiquidGlassForTest() {
		t.Skip("the bar has glass on iOS 26 and later")
	}
	var scope *core.Scope
	var filled, late *core.Signal[bool]
	var text *core.Signal[string]
	var got []string
	press := func(id string) func() { return func() { got = append(got, id) } }
	icon := func(id string) core.Node {
		return ui.IconButton{Icon: lucide.Plus, Label: id, TestID: id, Size: 44, OnPress: press(id)}
	}
	na := startNav(t, func(cx *core.Scope, route string, p *base.NavPage) {
		if route != "Home" {
			return
		}
		ui.SetAdapt(cx, ui.Adapt{Touch: ui.TouchOn})
		scope, filled, late, text = cx, core.NewSignal(cx, true), core.NewSignal(cx, false), core.NewSignal(cx, "New")
		*p = ui.NavPage(cx, *p, ui.NavHeader{Title: "Home", Trailing: []core.Node{
			core.Show{When: late.Get, Then: func(*core.Scope) core.Node { return icon("late") }},
			icon("reload"), icon("add"),
			core.Dynamic(func(*core.Scope) core.Node {
				b := ui.Button{TextFunc: text.Get, TestID: "new", OnPress: press("new")}
				if !filled.Get() {
					b.Variant = ui.ButtonGhost
				}
				return b
			}),
		}})
	})
	// shows waits for bar buttons holding groups of views, from the header's start, the ones named clear out of the glass, then presses each view.
	shows := func(what string, rtl bool, clear string, groups ...[]string) []ios.HeaderItemState {
		t.Helper()
		var items []ios.HeaderItemState
		var why string
		ok := func() bool {
			var glass [](struct{ lo, hi float64 })
			state, capsules := ios.HeaderItems()
			items = state
			for _, g := range capsules {
				glass = append(glass, struct{ lo, hi float64 }{g.Origin.X, g.Origin.X + g.Size.Width})
			}
			if len(items) != len(groups) {
				why = "another number of bar buttons"
				return false
			}
			end := math.Inf(-1)
			for i, ids := range groups {
				if items[i].Clear != (ids[0] == clear) {
					why = ids[0] + " is on the wrong side of the glass"
					return false
				}
				start := math.NaN()
				for _, id := range ids {
					b := na.Find("id:" + id).Bounds()
					lo, hi := float64(b.Origin.X), float64(b.Origin.X+b.Size.Width)
					if rtl {
						// Mirrored, so that the header's end is always to the right.
						lo, hi = -hi, -lo
					}
					switch {
					case math.IsNaN(start) && lo < end+8:
						why = id + " touches the bar button before it"
						return false
					case !math.IsNaN(start) && math.Abs(lo-end) > 0.5:
						why = id + " is not beside the view before it"
						return false
					}
					if math.IsNaN(start) {
						start = lo
					}
					end = hi
				}
				if rtl {
					start, end = -end, -start
				}
				over := 0
				for _, g := range glass {
					if g.lo < end && g.hi > start {
						over++
						if g.lo > start+0.5 || g.hi < end-0.5 {
							why = ids[0] + " covers the end of a capsule"
							return false
						}
					}
				}
				if over != 1 {
					why = ids[0] + " is not in one place of the bar"
					return false
				}
				if rtl {
					end = -start
				}
			}
			return true
		}
		for deadline := time.Now().Add(4 * time.Second); !ok(); na.Settle() {
			if time.Now().After(deadline) {
				_, glass := ios.HeaderItems()
				t.Fatalf("%s: %s: bar buttons %+v, capsules %v", what, why, items, glass)
			}
		}
		var want []string
		got = nil
		for _, ids := range groups {
			for _, id := range ids {
				na.Press("id:" + id)
				want = append(want, id)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: presses reached %q, want %q", what, got, want)
		}
		return items
	}
	first := shows("filled", false, "new", []string{"reload", "add"}, []string{"new"})
	na.do(func() { filled.Set(false) })
	shows("plain", false, "", []string{"reload", "add", "new"})
	na.do(func() { filled.Set(true) })
	again := shows("filled again", false, "new", []string{"reload", "add"}, []string{"new"})
	if again[0].Item != first[0].Item || again[1].Item != first[1].Item {
		t.Errorf("the bar got other buttons for the same views: %+v, then %+v", first, again)
	}
	na.do(func() { late.Set(true); text.Set("New Worker") })
	wider := shows("a view more, a longer text", false, "new", []string{"late", "reload", "add"}, []string{"new"})
	if wider[1].Frame.Size.Width < again[1].Frame.Size.Width+20 {
		t.Errorf("the button's room went from %v to %v with its longer text", again[1].Frame, wider[1].Frame)
	}
	na.do(func() { late.Set(false) })
	shows("a view less", false, "new", []string{"reload", "add"}, []string{"new"})
	na.do(func() { na.nav.Push("Next") })
	na.rest(t, "Home", "Next")
	ios.NavBack()
	na.rest(t, "Home")
	shows("back on the screen", false, "new", []string{"reload", "add"}, []string{"new"})
	na.do(func() { scope.SetLocale("ar") })
	defer na.do(func() { scope.SetLocale("") })
	shows("right to left", true, "new", []string{"reload", "add"}, []string{"new"})
}
