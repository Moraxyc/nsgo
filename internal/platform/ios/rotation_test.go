//go:build ios && nsgotest

package ios_test

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/ios"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestRotationPublishesSizeAndSafeAreaTogether observes every reactive update, including those during UIKit's transition, rather than only its final layout.
func TestRotationPublishesSizeAndSafeAreaTogether(t *testing.T) {
	type observation struct {
		size   core.Size
		safe   core.Edges
		orient core.Orientation
	}
	var mu sync.Mutex
	var observed []observation
	var scope *core.Scope
	var phone bool
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		phone = cx.Env().OS() == core.OSIOS && cx.Env().Idiom() == core.IdiomPhone
		cx.RequestOrientation(core.OrientationPortrait)
		cx.Effect(func() {
			value := observation{cx.Env().Window(), cx.Env().SafeArea(), cx.Env().InterfaceOrientation()}
			mu.Lock()
			observed = append(observed, value)
			mu.Unlock()
		})
		return core.View{TestID: "probe", Style: core.Style{FlexGrow: 1}}
	})
	app.WaitFor("id:probe", 5*time.Second)
	if !phone {
		t.Skip("rotation acceptance needs an iPhone surface")
	}
	latest := func() observation {
		mu.Lock()
		defer mu.Unlock()
		return observed[len(observed)-1]
	}
	rotate := func(mask core.Orientation, portrait bool) observation {
		t.Helper()
		app.Post(func() { scope.RequestOrientation(mask) })
		app.WaitUntil(5*time.Second, func() bool {
			got := latest()
			return got.size.Width > 0 && got.size.Height > 0 && (got.size.Height > got.size.Width) == portrait && got.orient == mask
		})
		// Let the native transition finish while the effect continues recording.
		until := time.Now().Add(500 * time.Millisecond)
		app.WaitUntil(time.Second, func() bool { return time.Now().After(until) })
		return latest()
	}
	portrait := rotate(core.OrientationPortrait, true)
	mu.Lock()
	observed = []observation{portrait}
	mu.Unlock()
	left := rotate(core.OrientationLandscapeLeft, false)
	rotate(core.OrientationPortrait, true)
	right := rotate(core.OrientationLandscapeRight, false)
	if portrait.orient != core.OrientationPortrait || left.orient != core.OrientationLandscapeLeft || right.orient != core.OrientationLandscapeRight {
		t.Fatalf("settled orientations = portrait:%v left:%v right:%v", portrait.orient, left.orient, right.orient)
	}
	if portrait.safe == left.safe || portrait.safe == right.safe {
		t.Skip("this surface has no orientation-dependent safe area")
	}
	for range 2 {
		rotate(core.OrientationPortrait, true)
		rotate(core.OrientationLandscapeLeft, false)
		rotate(core.OrientationPortrait, true)
		rotate(core.OrientationLandscapeRight, false)
	}
	rotate(core.OrientationPortrait, true)
	mu.Lock()
	defer mu.Unlock()
	allowed := []observation{portrait, left, right}
	for i, value := range observed {
		if !slices.Contains(allowed, value) {
			t.Errorf("effect %d saw mixed size/safe area: %+v; settled observations: %+v", i, value, allowed)
		}
	}
	t.Logf("%d effect observations across 12 rotations; portrait=%+v, left=%+v, right=%+v", len(observed), portrait, left, right)
}

// A rotation gives the window its new size and keyboard while the views are still where the old size put them, so a scroll measured then takes the field away from where the new layout shows it.
func TestRotatingKeepsFocusedFieldInView(t *testing.T) {
	var scope *core.Scope
	var phone bool
	var window core.Size
	var keyboard core.Points
	var mu sync.Mutex
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		phone = cx.Env().OS() == core.OSIOS && cx.Env().Idiom() == core.IdiomPhone
		cx.RequestOrientation(core.OrientationPortrait)
		cx.Effect(func() {
			size, height := cx.Env().Window(), cx.Env().KeyboardHeight()
			mu.Lock()
			window, keyboard = size, height
			mu.Unlock()
		})
		return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			core.View{StyleFunc: func() core.Style {
				if size := cx.Env().Window(); size.Height > size.Width {
					return core.Style{Height: core.Pt(300)}
				}
				return core.Style{Height: core.Pt(60)}
			}},
			core.Scroll{Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0)}, Children: []core.Node{
				core.View{Style: core.Style{Height: core.Pt(20)}},
				core.Input{TestID: "field", Style: core.Style{Height: core.Pt(40)}},
				core.View{Style: core.Style{Height: core.Pt(1200)}},
			}},
		}}
	})
	app.WaitFor("id:field", 5*time.Second)
	if !phone {
		t.Skip("rotation acceptance needs an iPhone surface")
	}
	latest := func() (core.Size, core.Points) {
		mu.Lock()
		defer mu.Unlock()
		return window, keyboard
	}
	check := func(when string, portrait bool, y core.Points) {
		t.Helper()
		app.WaitUntil(5*time.Second, func() bool {
			size, _ := latest()
			return size.Width > 0 && (size.Height > size.Width) == portrait
		})
		// The transition, the keyboard and the scroll above it end within a second.
		until := time.Now().Add(1500 * time.Millisecond)
		app.WaitUntil(2*time.Second, func() bool { return time.Now().After(until) })
		size, height := latest()
		if height == 0 {
			t.Log(when)
			noSoftwareKeyboard(t)
		}
		field, scroll, room, ok := ios.FocusedFieldForTest()
		if !ok {
			t.Fatalf("%s: no scroll view keeps the field clear of the keyboard", when)
		}
		top := size.Height - height
		t.Logf("%s: field %+v, scroll view %+v with %v of room, keyboard from %v", when, field, scroll, room, top)
		if field.Origin.Y != y {
			t.Errorf("%s: the field is at %v, want %v, where the layout puts it clear of the keyboard at %v", when, field.Origin.Y, y, top)
		}
		if want := scroll.Origin.Y + scroll.Size.Height - top; room != want {
			t.Errorf("%s: the keyboard takes %v of the scroll view, want %v", when, room, want)
		}
	}
	app.Press("id:field")
	check("in portrait", true, 320)
	app.Post(func() { scope.RequestOrientation(core.OrientationLandscapeLeft) })
	check("turned to landscape", false, 80)
	app.Post(func() { scope.RequestOrientation(core.OrientationPortrait) })
	check("turned back to portrait", true, 320)
}
