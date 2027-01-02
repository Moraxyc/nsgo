//go:build darwin && !ios

package macos

import (
	"slices"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/cursortest"
)

// TestAnimatedCursorPlaysInItsView rests the pointer on a view with an animated cursor and reads the one AppKit has: every frame by its delay while the pointer rests there and the app is active, none after, and no frame kept once the cache closes.
func TestAnimatedCursorPlaysInItsView(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		active, lookup := true, windowNumberAtPoint
		wasActive := appIsActive
		appIsActive = func() bool { return active }
		defer func() { appIsActive, windowNumberAtPoint = wasActive, lookup }()

		eng := engine.Start(actionEngine{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{})
		defer eng.Close()
		window := objc.ID(classWindow).Send(selAlloc).Send(
			sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(100, 100, 300, 200), uint(0), uint(2), false,
		)
		window.Send(sel("setReleasedWhenClosed:"), false)
		s := newSurface(Options{Width: 300, Height: 200}, false)
		s.engine = eng
		s.views = make([]*view, 3)
		s.animator = driver.NewAnimator(func(driver.Event) {})
		s.window = window
		window.Send(sel("setContentView:"), s.native)
		defer func() {
			s.close()
			delete(views, s.native)
			s.native.Send(selRelease)
			window.Send(sel("close"))
			window.Send(selRelease)
		}()
		s.EnableCustomCursors()
		defer appCursors.Close()

		const frames = 3
		style := driver.DefaultViewStyle
		style.CursorImage = &driver.CustomCursor{Image: driver.ImageSource{Data: cursortest.Animation(16, 16, 0, 4, 4, 4)}, Hotspot: driver.Point{X: 2, Y: 2}}
		box := s.create(driver.KindView, 1)
		s.views[1] = box
		box.native.Send(selSetFrame, apple.Rect(0, 0, 120, 200))
		box.style = &style
		s.native.Send(selAddSubview, box.native)
		defer s.delete(box, false)
		window.Send(sel("orderFrontRegardless"))
		if !objc.Send[bool](window, sel("isVisible")) {
			t.Skip("window did not become visible in this session")
		}
		front := objc.Send[int](window, sel("windowNumber"))
		windowNumberAtPoint = func(apple.CGPoint, int) int { return front }
		move := func(x, y float64) {
			s.setTestPointer(objc.Send[apple.CGPoint](s.native, sel("convertPoint:toView:"), apple.CGPoint{X: x, Y: y}, objc.ID(0)))
			s.pickHere()
		}

		// shown lists the cursors AppKit has for d, each once in a row, until there are enough: a busy machine shows them late.
		shown := func(d time.Duration, enough int) (cursors []objc.ID) {
			for end := time.Now().Add(d); len(cursors) < enough && time.Now().Before(end); {
				if c := currentCursor(); len(cursors) == 0 || cursors[len(cursors)-1] != c {
					cursors = append(cursors, c)
				}
				objc.ID(apple.Class("NSRunLoop")).Send(sel("mainRunLoop")).Send(sel("runUntilDate:"),
					objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.004))
			}
			return cursors
		}
		var made []objc.ID
		plays := func(when string) {
			t.Helper()
			got := shown(5*time.Second, 2*frames+1)
			if len(got) < 2*frames {
				t.Fatalf("%s: showed cursors %#x, want %d over and over", when, got, frames)
			}
			if made == nil {
				made = slices.Clone(got[:frames])
				for _, c := range made {
					c.Send(sel("retain"))
				}
			}
			at := slices.Index(made, got[0])
			for i, c := range got {
				if at < 0 || c != made[(at+i)%frames] {
					t.Fatalf("%s: showed cursors %#x, want %#x in order", when, got, made)
				}
			}
		}
		still := func(when string) {
			t.Helper()
			if got := shown(150*time.Millisecond, 2); len(got) > 1 {
				t.Errorf("%s: still showed cursors %#x", when, got)
			}
			if appCursors.Playing() {
				t.Errorf("%s: the cursor still plays", when)
			}
		}

		move(60, 100)
		plays("over the view")
		move(200, 100)
		still("beside the view")
		move(60, 100)
		plays("back over the view")

		active = false
		s.followCursorPlay()
		still("in the inactive app")
		active = true
		s.followCursorPlay()
		plays("in the active app again")

		lockedPointer.owner = s
		s.followCursorPlay()
		still("under a pointer lock")
		lockedPointer.owner = nil
		s.followCursorPlay()
		plays("after the pointer lock")

		// AppKit reports neither of these to the surface: the next frame finds out.
		front += 9999
		shown(100*time.Millisecond, 9)
		still("under another app's window")
		front -= 9999
		move(60, 100)
		plays("back in the window")
		nsCursor(driver.CursorNwseResize).Send(selSetCursor)
		shown(100*time.Millisecond, 9)
		still("as the system shows another cursor")
		if currentCursor() != nsCursor(driver.CursorNwseResize) {
			t.Error("a frame replaced the system's cursor")
		}

		move(60, 100)
		plays("back from the system's cursor")
		appCursors.Close()
		nsCursor(driver.CursorDefault).Send(selSetCursor)
		still("closed")
		inner := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		shown(20*time.Millisecond, 9)
		inner.Send(sel("drain"))
		if s.customNSCursor(style.CursorImage) == 0 {
			t.Error("the cursor is not made again after the close")
		}
		for _, c := range made {
			c.Send(selRelease)
		}
	})
}

// TestAnimatedCursorSetsEachFrame plays a cursor without a window, each frame in turn by its delay, and keeps none after the cache closes.
func TestAnimatedCursorSetsEachFrame(t *testing.T) {
	onMain(func() {
		loadAppKit()
		defer appCursors.Close()
		const frames = 3
		type frame struct {
			cursor objc.ID
			at     time.Time
		}
		var shown []frame
		step := appCursors.Step
		defer func() { appCursors.Step = step }()
		appCursors.Step = func(c, _ objc.ID) bool {
			c.Send(selSetCursor)
			shown = append(shown, frame{currentCursor(), time.Now()})
			return true
		}
		wait := func(d time.Duration) {
			for end := time.Now().Add(d); time.Now().Before(end); {
				objc.ID(apple.Class("NSRunLoop")).Send(sel("mainRunLoop")).Send(sel("runUntilDate:"),
					objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.004))
			}
		}
		s := &surface{env: driver.Environment{PixelRatio: 2}}
		first := s.customNSCursor(&driver.CustomCursor{Image2x: driver.ImageSource{Data: cursortest.Animation(32, 32, 0, 4, 8, 4)}})
		begun := time.Now()
		first.Send(selSetCursor)
		for end := time.Now().Add(5 * time.Second); len(shown) < 2*frames && time.Now().Before(end); {
			wait(20 * time.Millisecond)
		}
		if len(shown) < 2*frames || shown[2].cursor != first {
			t.Fatalf("showed %d frames, want %d over and over", len(shown), frames)
		}
		for i, f := range shown {
			if f.cursor != shown[i%frames].cursor || i > 0 && f.cursor == shown[i-1].cursor {
				t.Fatalf("showed cursors %v, want the same %d in order", shown, frames)
			}
			// 40, 120 and 160 ms into each play of 160 ms.
			due := time.Duration(i/frames)*160*time.Millisecond + []time.Duration{40, 120, 160}[i%frames]*time.Millisecond
			if early := due - f.at.Sub(begun); early > 5*time.Millisecond {
				t.Errorf("frame %d showed %v early", i+1, early)
			}
		}
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		s.customNSCursor(nil) // the pointer leaves
		n := len(shown)
		wait(100 * time.Millisecond)
		if len(shown) != n || appCursors.Playing() {
			t.Error("the cursor still plays as the pointer left")
		}
		freed, free := 0, appCursors.Free
		appCursors.Free = func(c objc.ID) { freed++; free(c) }
		appCursors.Close()
		appCursors.Free = free
		pool.Send(sel("drain"))
		if freed != frames {
			t.Errorf("the close frees %d cursors, want %d", freed, frames)
		}
	})
}

// TestCustomCursorHas3xImages gives one NSImage an image for each density, and an animated cursor the frames of the density closest to the display's.
func TestCustomCursorHas3xImages(t *testing.T) {
	onMain(func() {
		loadAppKit()
		defer appCursors.Close()
		widths := func(cursor objc.ID) (pixels []int, points apple.CGSize) {
			if cursor == 0 {
				t.Fatal("no cursor")
			}
			image := cursor.Send(sel("image"))
			reps := image.Send(sel("representations"))
			for i := range objc.Send[uint](reps, sel("count")) {
				pixels = append(pixels, objc.Send[int](reps.Send(sel("objectAtIndex:"), i), sel("pixelsWide")))
			}
			return pixels, objc.Send[apple.CGSize](image, sel("size"))
		}
		cc := &driver.CustomCursor{
			Image:   driver.ImageSource{Data: cursortest.Animation(16, 16, 0, 4)},
			Image2x: driver.ImageSource{Data: cursortest.Animation(32, 32, 0, 4)},
			Image3x: driver.ImageSource{Data: cursortest.Animation(48, 48, 0, 4)},
		}
		s := &surface{env: driver.Environment{PixelRatio: 2}}
		if pixels, size := widths(s.customNSCursor(cc)); !slices.Equal(pixels, []int{16, 32, 48}) || size != (apple.CGSize{Width: 16, Height: 16}) {
			t.Errorf("a still cursor has images %v at %v, want 16, 32 and 48 pixels at 16×16", pixels, size)
		}
		if pixels, size := widths(s.customNSCursor(&driver.CustomCursor{Image3x: cc.Image3x})); !slices.Equal(pixels, []int{48}) || size != (apple.CGSize{Width: 16, Height: 16}) {
			t.Errorf("Image3x alone has images %v at %v, want 48 pixels at 16×16", pixels, size)
		}
		cc.Image.Data, cc.Image2x.Data, cc.Image3x.Data = cursortest.Animation(16, 16, 0, 4, 4), cursortest.Animation(32, 32, 0, 4, 4), cursortest.Animation(48, 48, 0, 4, 4)
		for ratio, want := range map[float32]int{1: 16, 2: 32, 3: 48} {
			s.env.PixelRatio = ratio
			if pixels, size := widths(s.customNSCursor(cc)); !slices.Equal(pixels, []int{want}) || size != (apple.CGSize{Width: 16, Height: 16}) {
				t.Errorf("at %g a frame has images %v at %v, want %d pixels at 16×16", ratio, pixels, size, want)
			}
		}
	})
}
