//go:build windows

package windows

import (
	"runtime"
	"slices"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/cursortest"
)

var getGuiResources = user32.NewProc("GetGuiResources")

// cursorWidth is the width of a cursor's image in pixels, and its hotspot.
func cursorWidth(t *testing.T, cursor uintptr) (width int, hot point) {
	t.Helper()
	var info iconInfo
	if ok, _, err := getIconInfo.Call(cursor, uintptr(unsafe.Pointer(&info))); ok == 0 {
		t.Errorf("GetIconInfo: %v", err)
		return 0, point{}
	}
	defer deleteObject.Call(info.Mask)
	defer deleteObject.Call(info.Color)
	var bm gdiBitmap
	getObjectW.Call(info.Color, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm)))
	return int(bm.Width), point{int32(info.HotX), int32(info.HotY)}
}

// TestCustomCursorTakesTheClosestDensity makes the cursor of the image for each display scale, and keeps no handle once the cache closes.
func TestCustomCursorTakesTheClosestDensity(t *testing.T) {
	cc := &driver.CustomCursor{
		Image:   driver.ImageSource{Data: cursortest.Animation(16, 16, 0, 4, 4)},
		Image2x: driver.ImageSource{Data: cursortest.Animation(32, 32, 0, 4, 4)},
		Image3x: driver.ImageSource{Data: cursortest.Animation(48, 48, 0, 4, 4)},
		Hotspot: driver.Point{X: 3, Y: 20}, // clamps to the last row
	}
	two := *cc
	two.Image3x = driver.ImageSource{}
	process := ^uintptr(0) // GetCurrentProcess
	handles := func() (gdi, user uintptr) {
		gdi, _, _ = getGuiResources.Call(process, 0)
		user, _, _ = getGuiResources.Call(process, 1)
		return gdi, user
	}
	round := func() {
		for _, c := range []struct {
			cc    *driver.CustomCursor
			scale float64
			width int
			hot   point
		}{
			{cc, 1, 16, point{3, 15}}, {cc, 1.25, 20, point{4, 19}}, {cc, 1.5, 24, point{5, 23}}, {cc, 2, 32, point{6, 31}},
			{cc, 2.5, 40, point{8, 39}}, {cc, 3, 48, point{9, 47}}, {&two, 3, 48, point{9, 47}},
		} {
			w := testWindow()
			w.scale = c.scale
			cursor := w.customHCURSOR(c.cc)
			if width, hot := cursorWidth(t, cursor); width != c.width || hot != c.hot {
				t.Errorf("at %g: %d pixels wide with the hotspot %v, want %d and %v", c.scale, width, hot, c.width, c.hot)
			}
			w.closeCustomCursors()
			if nativeTrayIconAlive(cursor) {
				t.Errorf("at %g: the cursor outlives its window", c.scale)
			}
		}
	}
	round()
	gdi, user := handles()
	for range 20 {
		round()
	}
	// Other tests' windows may still be letting go of theirs, never the other way.
	if g, u := handles(); g > gdi+10 || u > user+10 {
		t.Errorf("from %d GDI and %d user handles to %d and %d over 140 cursors", gdi, user, g, u)
	}
}

// TestAnimatedCursorSetsEachFrame plays a cursor on a thread without a window, whose own cursor each frame sets in turn, until what should stop it does.
func TestAnimatedCursorSetsEachFrame(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const frames = 3
	cc := &driver.CustomCursor{Image: driver.ImageSource{Data: cursortest.Animation(16, 16, 0, 4, 4, 4)}}
	w := testWindow()
	w.env.Lifecycle = driver.LifecycleActive
	arrow, _, _ := loadCursorW.Call(0, idcArrow)
	defer setCursor.Call(arrow)
	show := func() {
		w.shownCustomCursor = w.customHCURSOR(cc)
		setCursor.Call(w.shownCustomCursor)
	}
	shown := func(d time.Duration, enough int) (cursors []uintptr) {
		for end := time.Now().Add(d); len(cursors) < enough && time.Now().Before(end); time.Sleep(4 * time.Millisecond) {
			w.runTasks()
			if c, _, _ := getCursor.Call(); len(cursors) == 0 || cursors[len(cursors)-1] != c {
				cursors = append(cursors, c)
			}
		}
		return cursors
	}
	show()
	got := shown(5*time.Second, 2*frames+1)
	if len(got) < 2*frames {
		t.Fatalf("showed cursors %#x, want %d over and over", got, frames)
	}
	for i, c := range got {
		if c != got[i%frames] || i > 0 && c == got[i-1] {
			t.Fatalf("showed cursors %#x, want the first %d in order", got, frames)
		}
	}
	for name, stop := range map[string]func(){
		"leaving":              w.mouseLeft,
		"an inactive app":      func() { w.env.Lifecycle = driver.LifecycleInactive; w.followCursorPlay() },
		"a pointer lock":       func() { lockedPointer.owner = w; w.followCursorPlay() },
		"another shown cursor": func() { setCursor.Call(arrow); shown(100*time.Millisecond, 2) },
	} {
		stop()
		if w.customCursors.Playing() || len(shown(150*time.Millisecond, 2)) != 1 {
			t.Errorf("%s does not stop the cursor", name)
		}
		lockedPointer.owner, w.env.Lifecycle = nil, driver.LifecycleActive
		show()
		if again := shown(5*time.Second, frames); len(again) < frames || !slices.Contains(got[:frames], again[0]) {
			t.Errorf("after %s the cursor shows %#x, want the %d made before", name, again, frames)
		}
	}
	w.closeCustomCursors()
	if c, _, _ := getCursor.Call(); c != arrow {
		t.Errorf("the close leaves cursor %#x, want the arrow", c)
	}
	for i, c := range got[:frames] {
		if nativeTrayIconAlive(c) {
			t.Errorf("the cursor of frame %d outlives the close", i)
		}
	}
}

// TestAnimatedCursorPlaysInItsView moves the system's pointer over a view with an animated cursor and reads the cursor its window shows: every frame by its delay while the pointer rests there and the app is active, none after, and no frame's handle left once the window closes them.
func TestAnimatedCursorPlaysInItsView(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const frames = 3
	cc := &core.CustomCursor{Image: core.ImageSource{Data: cursortest.Animation(16, 16, 0, 4, 4, 4)}, Hotspot: core.Point{X: 2, Y: 2}}
	renders := 0
	hwnd := startApp(t, "nsgo-cursor-play", func(*core.Scope) core.Node {
		renders++
		return core.View{Style: core.Style{Width: core.Pt(300), Height: core.Pt(200)}, Children: []core.Node{
			core.View{Style: core.Style{Width: core.Pt(300), Height: core.Pt(100), CursorImage: cc}},
		}}
	}, 300, 200)
	var before point
	getCursorPos.Call(uintptr(unsafe.Pointer(&before)))
	t.Cleanup(func() { setCursorPos.Call(uintptr(before.X), uintptr(before.Y)) })
	// What updateEnvironment does as the app's activation changes.
	setLife := func(l driver.Lifecycle) {
		onMain(t, hwnd, func(w *window) {
			w.env.Lifecycle = l
			w.followCursorPlay()
		})
	}
	var scale float64
	onMain(t, hwnd, func(w *window) {
		scale = w.scale
		setWindowPos.Call(hwnd, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
	})
	takeForeground(hwnd)
	setLife(driver.LifecycleActive)
	move := func(x, y float64) {
		t.Helper()
		at := point{int32(x * scale), int32(y * scale)}
		onMain(t, hwnd, func(*window) { clientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&at))) })
		setCursorPos.Call(uintptr(at.X), uintptr(at.Y))
		time.Sleep(50 * time.Millisecond)
		if y > 0 && windowAtScreenPoint(at) != hwnd {
			t.Skip("the window does not get the pointer here")
		}
	}

	// shown lists the cursors the window's thread shows for d, each once in a row, until there are enough: a busy machine shows them late.
	shown := func(d time.Duration, enough int) (cursors []uintptr) {
		for end := time.Now().Add(d); len(cursors) < enough && time.Now().Before(end); time.Sleep(4 * time.Millisecond) {
			onMain(t, hwnd, func(*window) {
				if c, _, _ := getCursor.Call(); len(cursors) == 0 || cursors[len(cursors)-1] != c {
					cursors = append(cursors, c)
				}
			})
		}
		return cursors
	}
	var made []uintptr
	plays := func(when string) {
		t.Helper()
		got := shown(5*time.Second, 2*frames+1)
		if len(got) < 2*frames {
			t.Fatalf("%s: showed cursors %#x, want %d over and over", when, got, frames)
		}
		if made == nil {
			made = slices.Clone(got[:frames])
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
		onMain(t, hwnd, func(w *window) {
			if w.customCursors.Playing() {
				t.Errorf("%s: the cursor still plays", when)
			}
		})
		if got := shown(150*time.Millisecond, 2); len(got) > 1 {
			t.Errorf("%s: still showed cursors %#x", when, got)
		}
	}

	move(150, 150)
	move(150, 50)
	rendered := renders
	plays("over the view")
	if renders != rendered {
		t.Errorf("the app rendered %d times as frames showed, want none", renders-rendered)
	}
	move(150, 150)
	still("beside the view")
	move(150, 50)
	plays("back over the view")
	setLife(driver.LifecycleInactive)
	still("in the inactive app")
	setLife(driver.LifecycleActive)
	plays("in the active app again")
	move(150, -300)
	still("out of the window")
	move(150, 50)
	plays("back in the window")
	onMain(t, hwnd, func(w *window) {
		lockedPointer.owner = w
		w.followCursorPlay()
	})
	still("under a pointer lock")
	onMain(t, hwnd, func(w *window) {
		lockedPointer.owner = nil
		w.followCursorPlay()
	})
	plays("after the pointer lock")

	onMain(t, hwnd, func(w *window) {
		w.closeCustomCursors()
		for i, c := range made {
			if nativeTrayIconAlive(c) {
				t.Errorf("the cursor of frame %d outlives the close", i)
			}
		}
	})
}
