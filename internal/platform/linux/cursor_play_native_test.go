//go:build linux && !android

package linux

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/cursortest"
	"github.com/nsgo-dev/nsgo/internal/platform/imagedecode"
)

// cursorWidget reads the cursors a widget shows.
type cursorWidget struct {
	get     func(uintptr) uintptr // the widget's GdkCursor
	texture func(uintptr) uintptr // a cursor's GdkTexture
	width   func(uintptr) int32
	pixels  func(texture uintptr, data unsafe.Pointer, stride uintptr)
}

func newCursorWidget() *cursorWidget {
	c := &cursorWidget{}
	purego.RegisterLibFunc(&c.get, gtkLib, "gtk_widget_get_cursor")
	purego.RegisterLibFunc(&c.texture, gtkLib, "gdk_cursor_get_texture")
	purego.RegisterLibFunc(&c.width, gtkLib, "gdk_texture_get_width")
	purego.RegisterLibFunc(&c.pixels, gtkLib, "gdk_texture_download")
	return c
}

// refs is how many references a GObject has.
func refs(object uintptr) uint32 {
	return *(*uint32)(unsafe.Add(cPointer(object), unsafe.Sizeof(uintptr(0))))
}

// TestAnimatedCursorPlaysInItsView moves the X server's pointer over a view with an animated cursor and reads what GTK shows: every frame by its delay while the pointer rests there and the app is active, none after, and no cursor left once the window closes.
func TestAnimatedCursorPlaysInItsView(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	const frames, size = 3, 16
	cc := &core.CustomCursor{Image: core.ImageSource{Data: cursortest.Animation(size, size, 0, 4, 4, 4)}, Hotspot: core.Point{X: 2, Y: 2}}
	renders := 0
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		renders++
		return core.View{Style: core.Style{Width: core.Pt(300), Height: core.Pt(200)}, Children: []core.Node{
			core.View{Style: core.Style{Width: core.Pt(300), Height: core.Pt(100), CursorImage: cc}},
		}}
	}, Options{Title: "nsgo-native-" + t.Name(), Width: 300, Height: 200})
	x := newXTest(t, w)
	active := func(want driver.Lifecycle) {
		t.Helper()
		waitFrameCondition(t, "the lifecycle", func() (ok bool) {
			w.onLoop(t, func() { ok = w.env.Lifecycle == want })
			return ok
		})
	}
	active(driver.LifecycleActive)
	var gtk *cursorWidget
	w.onLoop(t, func() { gtk = newCursorWidget() })

	// shown lists the colors shown for d, each once in a row, until there are enough, as a busy machine shows them late, and keeps a reference to every cursor.
	held := map[uintptr]bool{}
	shown := func(d time.Duration, enough int) (colors []int) {
		for end := time.Now().Add(d); len(colors) < enough && time.Now().Before(end); time.Sleep(4 * time.Millisecond) {
			w.onLoop(t, func() {
				cursor := gtk.get(w.surface)
				if cursor == 0 || gtk.texture(cursor) == 0 {
					return
				}
				if !held[cursor] {
					held[gObjectRef(cursor)] = true
				}
				var pix [size * size * 4]byte // BGRA
				if gtk.width(gtk.texture(cursor)) != size {
					t.Error("the texture is not the frame's size")
					return
				}
				gtk.pixels(gtk.texture(cursor), unsafe.Pointer(&pix[0]), size*4)
				at := slices.IndexFunc(cursortest.Colors, func(c color.RGBA) bool { return c == color.RGBA{R: pix[2], G: pix[1], B: pix[0], A: pix[3]} })
				if len(colors) == 0 || colors[len(colors)-1] != at {
					colors = append(colors, at)
				}
			})
		}
		return colors
	}
	plays := func(when string) {
		t.Helper()
		got := shown(5*time.Second, 2*frames+1)
		if len(got) < 2*frames {
			t.Fatalf("%s: showed frames %v, want all %d over and over", when, got, frames)
		}
		for i, c := range got[1:] {
			if c != (got[i]+1)%frames {
				t.Fatalf("%s: showed frames %v, want them in order", when, got)
			}
		}
	}
	still := func(when string) {
		t.Helper()
		w.onLoop(t, func() {
			if w.customCursors.Playing() {
				t.Errorf("%s: the cursor still plays", when)
			}
		})
		if got := shown(150*time.Millisecond, 2); len(got) > 1 {
			t.Errorf("%s: still showed frames %v", when, got)
		}
	}

	x.move(150, 50)
	before := renders
	plays("over the view")
	if renders != before {
		t.Errorf("the app rendered %d times as frames showed, want none", renders-before)
	}
	if len(held) != frames {
		t.Errorf("%d cursors made, want one for each of %d frames", len(held), frames)
	}
	x.move(150, 150)
	still("beside the view")
	x.move(150, 50)
	plays("back over the view")

	// The window loses the keyboard, and gets it back. Were the root to have it, a window under the pointer would count as active.
	x.setFocus(x.dpy, 0, 2, 0)
	x.settle()
	active(driver.LifecycleInactive)
	still("in the inactive app")
	w.onLoop(t, func() { x.setFocus(x.dpy, x.gdkX11SurfaceXID(gtkNativeGetSurface(w.win)), 2, 0) })
	x.settle()
	active(driver.LifecycleActive)
	plays("in the active app again")

	w.onLoop(t, func() { leaveCallback(0, w.handle) })
	still("out of the window")
	x.move(151, 50)
	plays("back in the window")

	if len(held) != frames {
		t.Errorf("%d cursors made, want the first %d shown again", len(held), frames)
	}
	w.onLoop(t, func() {
		w.closeCustomCursors()
		gtkWidgetSetCursor(w.surface, 0)
	})
	still("closed")
	w.onLoop(t, func() {
		for cursor := range held {
			// GDK may keep the cursor shown last until another shows.
			if n := refs(cursor); n > 2 {
				t.Errorf("a frame's cursor has %d references after the close", n-1)
			}
			gObjectUnref(cursor)
		}
	})
}

// TestScaledCursorTakesItsSizeInPoints asks a cursor of 3 pixels a point for its texture as GTK does on Wayland, at each display scale.
func TestScaledCursorTakesItsSizeInPoints(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	w := startTestWindow(t, func(*core.Scope) core.Node { return core.View{} }, Options{Title: "nsgo-native-" + t.Name(), Width: 100, Height: 100})
	w.onLoop(t, func() {
		gtk := newCursorWidget()
		img := imagedecode.FromPixels(image.NewRGBA(image.Rect(0, 0, 48, 24)), imagedecode.BGRA)
		cursor := scaledGdkCursor(img, driver.Point{X: 4, Y: 20}, 3, 0)
		if cursor == 0 {
			t.Error("no cursor")
			return
		}
		if gdkCursorNewFromCallback == nil {
			// Before GTK 4.16 the cursor has a pixel a point.
			if got := gtk.width(gtk.texture(cursor)); got != 16 {
				t.Errorf("the texture is %d pixels wide, want 16", got)
			}
			gObjectUnref(cursor)
			return
		}
		for _, c := range []struct {
			scale float64
			width int32
		}{{1, 16}, {2, 32}, {3, 48}, {1.25, 20}} {
			var width, height, hotX, hotY int32
			at := func(p *int32) uintptr { return uintptr(unsafe.Pointer(p)) }
			texture := scaledCursorTexture(cursor, 24, c.scale, at(&width), at(&height), at(&hotX), at(&hotY), nextScaledCursor)
			if texture == 0 || gtk.width(texture) != c.width {
				t.Errorf("at %g the texture is not %d pixels wide", c.scale, c.width)
				return
			}
			if got := [4]int32{width, height, hotX, hotY}; got != [4]int32{16, 8, 4, 7} {
				t.Errorf("at %g the size and hotspot are %v, want 16×8 and (4, 7)", c.scale, got)
			}
			gObjectUnref(texture)
		}
		gObjectUnref(cursor)
		if len(scaledCursors) != 0 {
			t.Errorf("%d images kept after their cursor", len(scaledCursors))
		}
	})
}

// TestDenseCursorsShowInPointsOnWayland makes each kind of cursor as on Wayland, where GTK shows a texture a point for each pixel: an image of more than one pixel a point takes its size in points, with GTK's callback and, as before GTK 4.16, without, and one of a pixel a point stays a texture.
func TestDenseCursorsShowInPointsOnWayland(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	w := startTestWindow(t, func(*core.Scope) core.Node { return core.View{} }, Options{Title: "nsgo-native-" + t.Name(), Width: 100, Height: 100})
	pixels := func(side int) driver.ImageSource {
		return driver.ImageSource{Pixels: image.NewRGBA(image.Rect(0, 0, side, side))}
	}
	dir := t.TempDir()
	file := func(name string, side int) driver.ImageSource {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, cursortest.Animation(side, side, 0, 4), 0o600); err != nil {
			t.Fatal(err)
		}
		return driver.ImageSource{URI: path}
	}
	svg := driver.ImageSource{Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><rect width="16" height="16"/></svg>`)}
	hot := driver.Point{X: 3, Y: 20} // clamps to the last row
	for _, c := range []struct {
		name   string
		cursor driver.CustomCursor
		ratio  float32
		scaled bool
	}{
		{"1x", driver.CustomCursor{Image: pixels(16)}, 1, false},
		{"1x on a 2x display", driver.CustomCursor{Image: pixels(16)}, 2, false},
		{"2x", driver.CustomCursor{Image: pixels(16), Image2x: pixels(32)}, 2, true},
		{"2x alone on a 1x display", driver.CustomCursor{Image2x: pixels(32)}, 1, true},
		{"3x", driver.CustomCursor{Image2x: pixels(32), Image3x: pixels(48)}, 3, true},
		{"an @2x file", driver.CustomCursor{Image: file("a@2x.gif", 32)}, 1, true},
		{"an animated 2x", driver.CustomCursor{Image2x: driver.ImageSource{Data: cursortest.Animation(32, 32, 0, 4, 4)}}, 2, true},
		{"an SVG on a 2x display", driver.CustomCursor{Image: svg}, 2, true},
		{"a 2x SVG on a 1x display", driver.CustomCursor{Image2x: svg}, 1, false},
	} {
		c.cursor.Hotspot = hot
		for _, old := range []bool{false, true} {
			w.onLoop(t, func() {
				gtk := newCursorWidget()
				var hotX, hotY func(uintptr) int32
				purego.RegisterLibFunc(&hotX, gtkLib, "gdk_cursor_get_hotspot_x")
				purego.RegisterLibFunc(&hotY, gtkLib, "gdk_cursor_get_hotspot_y")
				cursorDisplayServer = func() string { return "wayland" }
				defer func() { cursorDisplayServer = displayServer }()
				bindScaledCursor()
				if old {
					callback := gdkCursorNewFromCallback
					gdkCursorNewFromCallback = nil
					defer func() { gdkCursorNewFromCallback = callback }()
				}
				ratio := w.env.PixelRatio
				w.env.PixelRatio = c.ratio
				defer func() { w.env.PixelRatio = ratio }()
				cursor, _ := w.customGdkCursor(&c.cursor, driver.CursorAuto)
				defer func() { w.closeCustomCursors() }()
				if cursor == 0 {
					t.Errorf("%s: no cursor", c.name)
					return
				}
				texture := gtk.texture(cursor)
				if c.scaled && gdkCursorNewFromCallback != nil {
					s := scaledCursors[nextScaledCursor]
					if texture != 0 || s == nil {
						t.Errorf("%s: GTK shows a texture, a point for each pixel", c.name)
					} else if got := [4]int{s.w, s.h, s.hotX, s.hotY}; got != [4]int{16, 16, 3, 15} {
						t.Errorf("%s: the size and hotspot are %v, want 16×16 and (3, 15)", c.name, got)
					}
					return
				}
				if texture == 0 || gtk.width(texture) != 16 || hotX(cursor) != 3 || hotY(cursor) != 15 {
					t.Errorf("%s, GTK before 4.16 %v: the cursor is no texture 16 wide with the hotspot (3, 15)", c.name, old)
				}
			})
		}
	}
}

// TestCursorsScaleToDisplayOnX11 verifies that outside Wayland, custom cursors
// (bitmaps, animations, and SVGs) are resampled to their size in points times
// the display scale with matching hotspots, and that changing scale uses a new cache key.
func TestCursorsScaleToDisplayOnX11(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	w := startTestWindow(t, func(*core.Scope) core.Node { return core.View{} }, Options{Title: "nsgo-native-" + t.Name(), Width: 100, Height: 100})
	pixels := func(side int) driver.ImageSource {
		return driver.ImageSource{Pixels: image.NewRGBA(image.Rect(0, 0, side, side))}
	}
	svg := driver.ImageSource{Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><rect width="16" height="16"/></svg>`)}
	hot := driver.Point{X: 8, Y: 8}
	for _, tc := range []struct {
		name     string
		cursor   driver.CustomCursor
		ratio    float32
		wantSide int32
		wantHot  int32
	}{
		{"1x at 1", driver.CustomCursor{Image: pixels(16), Hotspot: hot}, 1, 16, 8},
		{"1x alone at 2", driver.CustomCursor{Image: pixels(16), Hotspot: hot}, 2, 32, 16},
		{"2x alone at 1", driver.CustomCursor{Image2x: pixels(32), Hotspot: hot}, 1, 16, 8},
		{"animated 2x at 1", driver.CustomCursor{Image2x: driver.ImageSource{Data: cursortest.Animation(32, 32, 0, 4, 4)}, Hotspot: hot}, 1, 16, 8},
		{"svg 1x at 2", driver.CustomCursor{Image: svg, Hotspot: hot}, 2, 32, 16},
	} {
		w.onLoop(t, func() {
			gtk := newCursorWidget()
			var hotX, hotY func(uintptr) int32
			purego.RegisterLibFunc(&hotX, gtkLib, "gdk_cursor_get_hotspot_x")
			purego.RegisterLibFunc(&hotY, gtkLib, "gdk_cursor_get_hotspot_y")
			cursorDisplayServer = func() string { return "x11" }
			defer func() { cursorDisplayServer = displayServer }()
			ratio := w.env.PixelRatio
			w.env.PixelRatio = tc.ratio
			defer func() { w.env.PixelRatio = ratio }()
			cursor, _ := w.customGdkCursor(&tc.cursor, driver.CursorAuto)
			defer func() { w.closeCustomCursors() }()
			if cursor == 0 {
				t.Errorf("%s: no cursor", tc.name)
				return
			}
			tex := gtk.texture(cursor)
			if tex == 0 || gtk.width(tex) != tc.wantSide || hotX(cursor) != tc.wantHot || hotY(cursor) != tc.wantHot {
				t.Errorf("%s: width=%d hot=(%d,%d), want %d and (%d,%d)", tc.name, gtk.width(tex), hotX(cursor), hotY(cursor), tc.wantSide, tc.wantHot, tc.wantHot)
			}
		})
	}
}
