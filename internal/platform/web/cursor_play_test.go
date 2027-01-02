//go:build js && wasm

package web

import (
	"strings"
	"syscall/js"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/cursortest"
)

// cursorStage is a surface with a view whose custom cursor is cc, and a button in it with a cursor of its own.
type cursorStage struct {
	*surface
	view, button *view
}

func newCursorStage(t *testing.T, cc *driver.CustomCursor) *cursorStage {
	s, _ := canvasZoomSurface(t)
	st := &cursorStage{surface: s}
	s.EnableCustomCursors()
	s.env.Lifecycle = driver.LifecycleActive
	s.mount(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
		{Kind: driver.ItemCreate, ID: 8, View: driver.KindView},
		{Kind: driver.ItemCreate, ID: 9, View: driver.KindView},
		{Kind: driver.ItemInsert, ID: 8, Parent: 1},
		{Kind: driver.ItemInsert, ID: 9, Parent: 8},
	}})
	st.view, st.button = s.view(8), s.view(9)
	st.view.el.Set("matches", js.Global().Get("Function").New("return this.nsgoHovered === true"))
	t.Cleanup(s.closeCursor)
	st.style(st.button, func(vs *driver.ViewStyle) { vs.Cursor = driver.CursorPointer })
	st.style(st.view, func(vs *driver.ViewStyle) { vs.CursorImage = cc })
	return st
}

func (st *cursorStage) style(v *view, set func(*driver.ViewStyle)) {
	vs := driver.DefaultViewStyle
	set(&vs)
	v.style = &vs
	st.setFeel(v)
}

// move brings the pointer over el, or out of the page for undefined.
func (st *cursorStage) move(el js.Value) {
	event, init := js.Global().Get("PointerEvent"), map[string]any{"bubbles": true, "pointerType": "mouse"}
	st.hover(el.Truthy() && st.view.el.Call("contains", el).Bool())
	if !el.Truthy() {
		st.doc.Get("documentElement").Call("dispatchEvent", event.New("pointerleave", init))
		return
	}
	el.Call("dispatchEvent", event.New("pointerover", init))
}

// hover stands for the browser's :hover, which a dispatched event does not move.
func (st *cursorStage) hover(on bool) { st.view.el.Set("nsgoHovered", on) }

// inline is the cursor of the view's own style: a frame, or "".
func (st *cursorStage) inline() string {
	return st.view.el.Get("style").Call("getPropertyValue", "cursor").String()
}

// frames collects the frames shown for d, in order, until there are enough: a busy machine shows them late.
func (st *cursorStage) frames(d time.Duration, enough int) (shown []string) {
	for end := time.Now().Add(d); len(shown) < enough && time.Now().Before(end); time.Sleep(3 * time.Millisecond) {
		frame, _, _ := strings.Cut(st.inline(), `") `)
		if frame != "" && (len(shown) == 0 || shown[len(shown)-1] != frame) {
			shown = append(shown, frame)
		}
	}
	return shown
}

func distinct(frames []string) int {
	seen := map[string]bool{}
	for _, f := range frames {
		seen[f] = true
	}
	return len(seen)
}

func (st *cursorStage) stopped(t *testing.T, when string) {
	t.Helper()
	before := st.inline()
	if st.cursorPlay.frames.Playing() {
		t.Errorf("%s: the cursor still plays", when)
	}
	time.Sleep(80 * time.Millisecond)
	if st.inline() != before {
		t.Errorf("%s: the cursor still changes", when)
	}
}

func TestAnimatedCursorPlaysUnderThePointer(t *testing.T) {
	cc := &driver.CustomCursor{Image: driver.ImageSource{Data: cursortest.Animation(8, 8, 0, 3, 3, 3)}, Hotspot: driver.Point{X: 2, Y: 3}}
	st := newCursorStage(t, cc)
	if st.inline() != "" || st.cursorPlay.frames.Playing() {
		t.Fatal("the cursor plays before the pointer comes")
	}
	class := st.view.el.Get("className").String()
	st.move(st.view.el)
	if shown := st.frames(5*time.Second, 7); distinct(shown) != 3 || len(shown) < 6 {
		t.Fatalf("showed %d frames, %d of them distinct, want 3 over and over", len(shown), distinct(shown))
	}
	if got := st.view.el.Get("className").String(); got != class {
		t.Errorf("the view's class went from %q to %q as frames showed", class, got)
	}
	if v := st.inline(); !strings.Contains(v, ") 2 3") || !strings.HasSuffix(v, "default") {
		t.Errorf("a frame's cursor ends %q", v[max(0, len(v)-40):])
	}

	st.move(st.button.el)
	if st.inline() != "" {
		t.Error("the frame stays with the pointer over a view with a cursor of its own")
	}
	st.stopped(t, "over a view with a cursor of its own")

	st.move(st.view.el)
	st.style(st.button, func(*driver.ViewStyle) {})
	st.move(st.button.el)
	if shown := st.frames(5*time.Second, 3); distinct(shown) != 3 {
		t.Errorf("over a view inside with no cursor: %d frames, want 3", distinct(shown))
	}

	st.move(js.Undefined())
	if st.inline() != "" {
		t.Error("the frame stays as the pointer left the page")
	}
	st.stopped(t, "out of the page")
}

func TestAnimatedCursorStops(t *testing.T) {
	cc := &driver.CustomCursor{Image: driver.ImageSource{Data: cursortest.Animation(8, 8, 0, 3, 3, 3)}}
	for name, c := range map[string]struct {
		stop func(*cursorStage)
		// resume plays it again, if anything does.
		resume func(*cursorStage)
	}{
		"deactivation": {func(st *cursorStage) {
			env := st.env
			env.Lifecycle = driver.LifecycleInactive
			st.applyEnvChange(env)
		}, func(st *cursorStage) {
			env := st.env
			env.Lifecycle = driver.LifecycleActive
			st.applyEnvChange(env)
		}},
		"a pointer lock": {func(st *cursorStage) {
			st.pointerLock.active = &webLockRequest{element: st.view.el}
			st.followCursor(nil)
		}, func(st *cursorStage) {
			st.pointerLock.active = nil
			st.followCursor(nil)
		}},
		"another style": {func(st *cursorStage) {
			st.style(st.view, func(vs *driver.ViewStyle) { vs.Cursor = driver.CursorHelp })
		}, func(st *cursorStage) {
			st.style(st.view, func(vs *driver.ViewStyle) { vs.CursorImage = cc })
		}},
		"a removed view":     {func(st *cursorStage) { st.view.el.Call("remove"); time.Sleep(60 * time.Millisecond) }, nil},
		"an unheard leaving": {func(st *cursorStage) { st.hover(false); time.Sleep(60 * time.Millisecond) }, nil},
		"closing":            {(*cursorStage).closeCursor, nil},
	} {
		t.Run(strings.ReplaceAll(name, " ", "-"), func(t *testing.T) {
			st := newCursorStage(t, cc)
			st.move(st.view.el)
			if distinct(st.frames(5*time.Second, 3)) != 3 {
				t.Fatal("the cursor does not play")
			}
			c.stop(st)
			st.stopped(t, name)
			if c.resume == nil {
				return
			}
			c.resume(st)
			if distinct(st.frames(5*time.Second, 3)) != 3 {
				t.Error("the cursor does not play again")
			}
		})
	}
}

// TestAnimatedCursorDensity shows the frames of the image closest to the display's scale.
func TestAnimatedCursorDensity(t *testing.T) {
	cc := &driver.CustomCursor{
		Image:   driver.ImageSource{Data: cursortest.Animation(8, 8, 0, 3, 3)},
		Image2x: driver.ImageSource{Data: cursortest.Animation(16, 16, 0, 3, 3)},
		Image3x: driver.ImageSource{Data: cursortest.Animation(24, 24, 0, 3, 3)},
	}
	st := newCursorStage(t, cc)
	st.move(st.view.el)
	for _, c := range []struct {
		ratio float32
		want  string
	}{{1, ""}, {2, "2x"}, {3, "3x"}, {2.25, "2x"}} {
		env := st.env
		env.PixelRatio = c.ratio
		st.applyEnvChange(env)
		time.Sleep(50 * time.Millisecond)
		// Chrome writes the resolution as it was given, others as dppx.
		got := strings.ReplaceAll(st.inline(), "dppx", "x")
		if c.want == "" && strings.Contains(got, "image-set") || c.want != "" && !strings.Contains(got, " "+c.want+")") {
			t.Errorf("at %gx the frames' value is %.60s…%s, want density %q", c.ratio, got, got[max(0, len(got)-30):], c.want)
		}
	}
}

// TestStillCursorHasNoFrames leaves a still cursor to its class, whatever its source, and reads one behind a URL once.
func TestStillCursorHasNoFrames(t *testing.T) {
	still := cursortest.Animation(8, 8, 0, 3)
	animated := js.Global().Get("URL").Call("createObjectURL", js.Global().Get("Blob").New([]any{bytesToJS(cursortest.Animation(8, 8, 0, 3, 3, 3))})).String()
	gone := "blob:nsgo-missing"
	for name, c := range map[string]struct {
		src  driver.ImageSource
		want int
	}{
		"a still image":     {driver.ImageSource{Data: still}, 0},
		"an animated URL":   {driver.ImageSource{URI: animated}, 3},
		"an unreadable URL": {driver.ImageSource{URI: gone}, 0},
	} {
		t.Run(strings.ReplaceAll(name, " ", "-"), func(t *testing.T) {
			st := newCursorStage(t, &driver.CustomCursor{Image: c.src})
			st.move(st.view.el)
			wait := 250 * time.Millisecond
			if c.want > 0 {
				wait = 5 * time.Second
			}
			if got := distinct(st.frames(wait, max(c.want, 1))); got != c.want {
				t.Errorf("showed %d frames, want %d", got, c.want)
			}
			if playing := st.cursorPlay.frames.Playing(); playing != (c.want > 0) {
				t.Errorf("playing = %v", playing)
			}
		})
	}
}

func bytesToJS(b []byte) js.Value {
	a := js.Global().Get("Uint8Array").New(len(b))
	js.CopyBytesToJS(a, b)
	return a
}
