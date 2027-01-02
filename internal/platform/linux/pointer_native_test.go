//go:build linux && !android

package linux

import (
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// heard gathers what an app's handlers heard, in order.
type heard struct {
	mu  sync.Mutex
	got []string
}

func (h *heard) add(s string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.got = append(h.got, s)
}

// expect waits for the handlers to have heard want and nothing else, then forgets it.
func (h *heard) expect(t *testing.T, what string, want ...string) {
	t.Helper()
	var got []string
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		h.mu.Lock()
		got = slices.Clone(h.got)
		h.mu.Unlock()
		if len(got) >= len(want) || time.Now().After(deadline) {
			break
		}
	}
	time.Sleep(150 * time.Millisecond) // for what should not come
	h.mu.Lock()
	got, h.got = h.got, nil
	h.mu.Unlock()
	if !slices.Equal(got, want) {
		t.Errorf("%s: heard %v, want %v", what, got, want)
	}
}

// xtestMouse drives the X server's pointer over a window, so its events take the whole path through GDK and GTK.
type xtestMouse struct {
	// aim returns a function that sends a move to x, y without waiting for GTK, and that may run on its thread.
	aim    func(x, y float64) func()
	move   func(x, y float64)
	button func(number uint32, down bool)
	// key presses a key, which needs no focus to hold a modifier over the pointer's events.
	key func(sym uint, down bool)
	// scale is how many device pixels a point has.
	scale float64
}

// drag presses the first button at x, y and moves the pointer right to toX.
func (m xtestMouse) drag(x, y, toX float64) {
	m.move(x, y)
	m.button(1, true)
	for x += 5; x <= toX; x += 5 {
		m.move(x, y)
	}
}

func (m xtestMouse) click(number uint32) {
	m.button(number, true)
	m.button(number, false)
}

// startPointerWindow opens app in a window of 400 by 300 points under an X server's pointer.
func startPointerWindow(t *testing.T, app func(cx *core.Scope) core.Node) (*window, xtestMouse) {
	t.Helper()
	return startPointerWindowSized(t, app, 400, 300)
}

func startPointerWindowSized(t *testing.T, app func(cx *core.Scope) core.Node, width, height driver.Points) (*window, xtestMouse) {
	t.Helper()
	if testing.Short() {
		t.Skip("opens a window")
	}
	w := startTestWindow(t, app, Options{Title: t.Name(), Width: width, Height: height})
	var x11 bool
	w.onLoop(t, func() { x11 = drawsOnX11() })
	if !x11 {
		t.Skip("XTest needs an X server")
	}
	lib, err := purego.Dlopen("libX11.so.6", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		t.Skip(err)
	}
	xtst, err := purego.Dlopen("libXtst.so.6", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		t.Skip(err)
	}
	var (
		open         func(*byte) uintptr
		closeDisplay func(uintptr) int32
		sync         func(uintptr, int32) int32
		translate    func(uintptr, uintptr, uintptr, int32, int32, *int32, *int32, *uintptr) int32
		motion       func(uintptr, int32, int32, int32, uintptr) int32
		button       func(uintptr, uint32, int32, uintptr) int32
		key          func(uintptr, uint32, int32, uintptr) int32
		keycode      func(uintptr, uint) uint8
	)
	purego.RegisterLibFunc(&open, lib, "XOpenDisplay")
	purego.RegisterLibFunc(&closeDisplay, lib, "XCloseDisplay")
	purego.RegisterLibFunc(&sync, lib, "XSync")
	purego.RegisterLibFunc(&translate, lib, "XTranslateCoordinates")
	purego.RegisterLibFunc(&motion, xtst, "XTestFakeMotionEvent")
	purego.RegisterLibFunc(&button, xtst, "XTestFakeButtonEvent")
	purego.RegisterLibFunc(&key, xtst, "XTestFakeKeyEvent")
	purego.RegisterLibFunc(&keycode, lib, "XKeysymToKeycode")
	display := open(nil)
	if display == 0 {
		t.Skip("cannot open the X display")
	}
	t.Cleanup(func() { closeDisplay(display) })
	pointerWait(t, "the window to show", func() bool {
		var shown bool
		w.onLoop(t, func() { shown = gtkWidgetGetMapped(w.surface) != 0 && gtkWidgetGetWidth(w.surface) >= int32(width) })
		return shown
	})
	time.Sleep(200 * time.Millisecond) // the first frame's input regions
	settle := func() { sync(display, 0); time.Sleep(20 * time.Millisecond) }
	aim := func(x, y float64) func() {
		var xid uintptr
		var sx, sy, scale float64
		w.onLoop(t, func() {
			native := gtkWidgetGetNative(w.surface)
			xid = gdkX11SurfaceGetXID(gtkNativeGetSurface(native))
			sx, sy = w.gdkPosition(driver.Point{X: driver.Points(x), Y: driver.Points(y)})
			scale = float64(max(gtkWidgetGetScaleFactor(w.surface), 1))
		})
		var rootX, rootY int32
		var child uintptr
		translate(display, xid, x11LevelRoot(display), int32(sx*scale), int32(sy*scale), &rootX, &rootY, &child)
		return func() { motion(display, -1, rootX, rootY, 0); sync(display, 0) }
	}
	var scale float64
	w.onLoop(t, func() { scale = float64(max(gtkWidgetGetScaleFactor(w.surface), 1)) })
	return w, xtestMouse{
		aim:    aim,
		move:   func(x, y float64) { aim(x, y)(); settle() },
		button: func(number uint32, down bool) { button(display, number, boolInt(down), 0); settle() },
		key:    func(sym uint, down bool) { key(display, uint32(keycode(display, sym)), boolInt(down), 0); settle() },
		scale:  scale,
	}
}

func page(children ...core.Node) core.Node {
	return core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100), Background: core.RGB(0xffffff)}, Children: children}
}

func TestOnlyTheFirstButtonPresses(t *testing.T) {
	var log heard
	_, m := startPointerWindow(t, func(*core.Scope) core.Node {
		return page(core.View{Style: abs(50, 50, 100, 60, core.RGB(0x3366cc)), OnPress: func(core.PressEvent) { log.add("press") }})
	})
	m.move(100, 80)
	for _, number := range []uint32{2, 3, 8, 9} {
		m.click(number)
	}
	log.expect(t, "the middle, right, back and forward buttons")
	m.click(1)
	log.expect(t, "the first button", "press")
}

func TestAFileDragEndsWithTheButtonUp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(path, []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	var log heard
	_, m := startPointerWindow(t, func(*core.Scope) core.Node {
		return page(core.View{Style: abs(50, 50, 100, 60, core.RGB(0x3366cc)),
			OnMouseDown: func(core.MouseButtonEvent) { log.add("down") }, OnMouseUp: func(core.MouseButtonEvent) { log.add("up") },
			Desktop: core.DesktopViewProps{DragFiles: func() []string { return []string{path} },
				OnDragFilesEnd: func(core.DragOperation) { log.add("drag ended") }}})
	})
	m.drag(100, 80, 220)
	m.button(1, false)
	log.expect(t, "files dragged out", "down", "up", "drag ended")
}

func TestHitSlopReachesOverAField(t *testing.T) {
	var log heard
	_, m := startPointerWindow(t, func(*core.Scope) core.Node {
		return page(
			core.Input{Style: abs(50, 50, 200, 40, core.RGB(0xeeeeee)), OnFocus: func() { log.add("focus") }},
			core.View{Style: abs(220, 60, 20, 20, core.RGB(0xcc0000)), HitSlop: core.Edges{Left: 12, Right: 12, Top: 12, Bottom: 12},
				OnMouseDown: func(core.MouseButtonEvent) { log.add("down") }, OnMouseUp: func(core.MouseButtonEvent) { log.add("up") },
				OnPress: func(core.PressEvent) { log.add("clear") }})
	})
	m.move(212, 70)
	m.click(1)
	log.expect(t, "a press in the slop over the field", "down", "up", "clear")
	m.move(230, 70)
	m.click(1)
	log.expect(t, "a press on the button", "down", "up", "clear")
	m.move(100, 70)
	m.click(1)
	log.expect(t, "a press on the field", "focus")
}

func TestHoverFollowsAScrollUnderAStillPointer(t *testing.T) {
	var log heard
	_, m := startPointerWindow(t, func(*core.Scope) core.Node {
		rows := make([]core.Node, 40)
		for i := range rows {
			name := string(rune('a' + i))
			rows[i] = core.View{Style: core.Style{Height: core.Pt(50), FlexShrink: core.NoShrink},
				OnMouseEnter: func(core.MouseEvent) { log.add("+" + name) }, OnMouseLeave: func(core.MouseEvent) { log.add("-" + name) }}
		}
		return core.Scroll{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}, Children: rows}
	})
	m.move(100, 25)
	log.expect(t, "the pointer over the first row", "+a")
	m.click(5) // a wheel's notch down
	pointerWait(t, "the hover to follow the scroll", func() bool {
		log.mu.Lock()
		defer log.mu.Unlock()
		return len(log.got) >= 2
	})
	log.mu.Lock()
	defer log.mu.Unlock()
	if log.got[0] != "-a" || log.got[1] == "+a" {
		t.Errorf("a wheel turned under a still pointer: heard %v", log.got)
	}
}

// TestClosedPopoverUnderThePointerIsDropped takes a closed popover off its parent between the pointer's arrival over it and its leaving, as an app short of processor time may, and lays the window out again: GTK 4.14 crashed on the surface of the popover, which was gone.
func TestClosedPopoverUnderThePointerIsDropped(t *testing.T) {
	w, m := startPointerWindow(t, func(*core.Scope) core.Node { return page() })
	var containsPointer func(controller uintptr) int32
	purego.RegisterLibFunc(&containsPointer, gtkLib, "gtk_event_controller_motion_contains_pointer")
	var popover, pointer uintptr
	w.onLoop(t, func() {
		menu := gMenuNew()
		gMenuAppend(menu, cstr("Copy"), cstr("popup.copy"))
		popover, pointer = gtkPopoverMenuNewFromModel(menu), gtkEventControllerMotionNew()
		gObjectUnref(menu)
		gtkWidgetAddController(popover, pointer)
		gtkWidgetSetParent(popover, w.surface)
		gtkPopoverSetPointingTo(popover, &gdkRectangle{200, 290, 1, 1})
		gtkPopoverPopup(popover)
	})
	pointerWait(t, "the popover", func() bool {
		var shown bool
		w.onLoop(t, func() { shown = gtkWidgetGetMapped(popover) != 0 })
		return shown
	})
	time.Sleep(200 * time.Millisecond) // the X server's window
	move := m.aim(200, 320)
	var over bool
	w.onLoop(t, func() {
		move() // GTK reads it only after the popover has closed
		gtkPopoverPopdown(popover)
		for deadline := time.Now().Add(2 * time.Second); !over && time.Now().Before(deadline); over = containsPointer(pointer) != 0 {
			gMainContextIteration(0, 0)
		}
		dropPopover(popover)
		gtkWidgetQueueAllocate(w.win)
	})
	if !over {
		t.Fatal("the pointer never arrived over the closed popover")
	}
	time.Sleep(100 * time.Millisecond) // the layout
	w.onLoop(t, func() {})
}
