//go:build ios && nsgotest

package ios_test

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// While a screen turns, UIKit posts keyboard frames of the old size, frames partway through the turn and empty ones. The app hears none: the height goes from the one the old size had to the one the new size has.
func TestTurningGoesStraightToTheNewKeyboardHeight(t *testing.T) {
	var scope *core.Scope
	var phone bool
	var mu sync.Mutex
	var heights []core.Points
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		phone = cx.Env().OS() == core.OSIOS && cx.Env().Idiom() == core.IdiomPhone
		cx.RequestOrientation(core.OrientationPortrait)
		cx.Effect(func() {
			height := cx.Env().KeyboardHeight()
			mu.Lock()
			defer mu.Unlock()
			heights = append(heights, height)
		})
		return core.View{Style: core.Style{FlexGrow: 1, Padding: core.All(60)}, Children: []core.Node{
			core.Input{TestID: "field", Style: core.Style{Height: core.Pt(40)}},
		}}
	})
	app.WaitFor("id:field", 5*time.Second)
	if !phone {
		t.Skip("rotation acceptance needs an iPhone surface")
	}
	// rest waits out the turn and the keyboard's own animation, and returns what was reported meanwhile, starting with the height before.
	rest := func(before core.Points) []core.Points {
		until := time.Now().Add(2 * time.Second)
		app.WaitUntil(5*time.Second, func() bool { return time.Now().After(until) })
		mu.Lock()
		defer mu.Unlock()
		out := slices.Compact(append([]core.Points{before}, heights...))
		heights = nil
		return out
	}
	app.Press("id:field")
	first := rest(0)
	height := first[len(first)-1]
	if height == 0 {
		noSoftwareKeyboard(t)
	}
	for _, to := range []core.Orientation{core.OrientationLandscapeLeft, core.OrientationPortrait, core.OrientationLandscapeRight, core.OrientationLandscapeLeft, core.OrientationPortrait} {
		app.Post(func() { scope.RequestOrientation(to) })
		got := rest(height)
		// The keyboard can come back without the bar above its keys, so only where a turn ends tells the new height.
		last := got[len(got)-1]
		if want := slices.Compact([]core.Points{height, last}); !slices.Equal(got, want) || last == 0 {
			t.Errorf("turning to %v reported the heights %v, want only the new one after %v", to, got, height)
		}
		height = last
	}
	// A keyboard that goes as the screen turns is gone after it.
	app.Post(func() { scope.RequestOrientation(core.OrientationLandscapeRight); scope.DismissKeyboard() })
	if got := rest(height); got[len(got)-1] != 0 {
		t.Errorf("dismissing the keyboard in a turn reported the heights %v, want 0 at last", got)
	}
}
