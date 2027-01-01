//go:build ios && nsgotest

package ios_test

import (
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/ios"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestResizeRelayoutsTheNativeWindow exercises a native UIWindow viewport. It does not request a Split View, Slide Over or Stage Manager arrangement.
func TestResizeRelayoutsTheNativeWindow(t *testing.T) {
	var mu sync.Mutex
	var size core.Size
	var safe core.Edges
	var presses atomic.Int32
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.Effect(func() {
			mu.Lock()
			defer mu.Unlock()
			size, safe = cx.Env().Window(), cx.Env().SafeArea()
		})
		return core.View{TestID: "root", Style: core.Style{FlexGrow: 1, Background: core.RGB(0x225588)}, Children: []core.Node{
			core.View{TestID: "corner", Style: core.Style{Position: core.Absolute, Right: core.Pt(16), Top: core.Pt(80), Width: core.Pt(40), Height: core.Pt(40), Background: core.RGB(0xee3311)},
				OnPress: func(core.PressEvent) { presses.Add(1) }},
		}}
	})
	app.WaitFor("id:corner", 5*time.Second)
	original, _ := ios.WindowGeometryForTest()
	defer app.Resize(original.Width, original.Height)
	// Every size fits an iPhone SE (2nd generation) screen, 375×667 points: a simulated touch beyond the screen never reaches the window, so a wider window could not be pressed at its corner.
	for i, want := range []core.Size{{Width: 320, Height: 600}, {Width: 360, Height: 300}, {Width: 375, Height: 640}} {
		app.Resize(want.Width, want.Height)
		if got := app.Find("id:root").Frame.Size; got != want {
			t.Fatalf("resize to %+v laid out root at %+v", want, got)
		}
		nativeSize, nativeSafe := ios.WindowGeometryForTest()
		mu.Lock()
		gotSize, gotSafe := size, safe
		mu.Unlock()
		if nativeSize != want || gotSize != want || gotSafe != nativeSafe {
			t.Fatalf("resize to %+v: native=%+v safe=%+v, environment=%+v safe=%+v", want, nativeSize, nativeSafe, gotSize, gotSafe)
		}
		img := app.Capture()
		scale := float64(img.Bounds().Dx()) / float64(want.Width)
		if scale <= 0 || float64(img.Bounds().Dy()) != float64(want.Height)*scale {
			t.Fatalf("resize to %+v captured %v", want, img.Bounds().Size())
		}
		// The corner must move in the native hierarchy, rather than a stale frame stretching to fill the resized window.
		r, g, b, _ := img.At(img.Bounds().Min.X+int(float64(want.Width-36)*scale), img.Bounds().Min.Y+int(100*scale)).RGBA()
		if r>>8 < 200 || g>>8 > 90 || b>>8 > 70 {
			t.Fatalf("resize to %+v: corner pixel = %d,%d,%d", want, r>>8, g>>8, b>>8)
		}
		app.Press("id:corner")
		app.WaitUntil(5*time.Second, func() bool { return presses.Load() == int32(i+1) })
	}
}

// keyboardHeights starts a page with a field and returns a check of the keyboard height it hears.
func keyboardHeights(t *testing.T) (app *nsgotest.App, height func() core.Points, check func(what string, want core.Points)) {
	t.Helper()
	var bits atomic.Uint32
	height = func() core.Points { return core.Points(math.Float32frombits(bits.Load())) }
	app = nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.Effect(func() { bits.Store(math.Float32bits(float32(cx.Env().KeyboardHeight()))) })
		return core.View{TestID: "root", Style: core.Style{FlexGrow: 1, Padding: core.Edges{Top: 80}}, Children: []core.Node{
			core.Input{TestID: "field", Style: core.Style{Height: core.Pt(40)}},
		}}
	})
	app.WaitFor("id:field", 5*time.Second)
	return app, height, func(what string, want core.Points) {
		t.Helper()
		var got core.Points
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			app.Settle()
			if got = height(); math.Abs(float64(got-want)) <= 1 {
				return
			}
		}
		t.Fatalf("%s: keyboard inset = %v, want %v", what, got, want)
	}
}

// UIKit posts no frame for a keyboard as the window changes around it, and its layout guide keeps the keyboard's height in a window shorter than that: the inset follows each layout, to no more than the window. Only a real keyboard moves the guide.
func TestKeyboardInsetFollowsViewportWithoutAnotherNotification(t *testing.T) {
	app, height, check := keyboardHeights(t)
	original, _ := ios.WindowGeometryForTest()
	defer app.Resize(original.Width, original.Height)
	app.Press("id:field")
	for end := time.Now().Add(5 * time.Second); height() == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			noSoftwareKeyboard(t)
		}
	}
	// Past the keyboard's own animation, which holds its height.
	time.Sleep(time.Second)
	app.Settle()
	open := height()
	app.Resize(original.Width, open-60)
	check("a window shorter than the keyboard", open-60)
	app.Resize(original.Width, open-100)
	check("a shorter one still", open-100)
	app.Resize(original.Width, original.Height)
	check("the window at its size again", open)
}

// A frame beside the surface covers none of it, and one larger than the surface no more than all of it.
func TestKeyboardInsetStaysWithinTheSurface(t *testing.T) {
	app, _, check := keyboardHeights(t)
	original, _ := ios.WindowGeometryForTest()
	defer app.Resize(original.Width, original.Height)
	defer ios.NotifyKeyboardFrameForTest(core.Bounds{})
	app.Resize(360, 700)
	for _, step := range []struct {
		what  string
		frame core.Bounds
		inset core.Points
	}{
		{"a docked frame", core.Bounds{Origin: core.Point{Y: 500}, Size: core.Size{Width: 360, Height: 200}}, 200},
		// Within the narrowest screen, 375 points: one past the edge is the next turn's, which the height waits for.
		{"a frame beside the surface", core.Bounds{Origin: core.Point{X: 362, Y: 500}, Size: core.Size{Width: 12, Height: 200}}, 0},
		{"a frame larger than the surface", core.Bounds{Origin: core.Point{Y: -100}, Size: core.Size{Width: 360, Height: 900}}, 700},
		{"no frame", core.Bounds{}, 0},
	} {
		ios.NotifyKeyboardFrameForTest(step.frame)
		check(step.what, step.inset)
	}
}
