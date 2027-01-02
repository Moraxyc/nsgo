//go:build js && wasm && (nsgotest || nsgoautomation)

package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"syscall/js"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// A surface acting as the user does, with trusted browser input over the nsgoTest CDP binding, for the test host (testhost.go) and for nsgo dev's automation (automation.go), whose live surface is the running page's surface with no test's options: test is nil.

type testSurface struct {
	s    *surface
	test *testOpen
}

var (
	replyOnce sync.Once
	replyMu   sync.Mutex
	replies   = map[int]chan reply{}
	asked     int
)

type reply struct {
	Error string          `json:"error"`
	Data  json.RawMessage `json:"data"`
}

// ask has the tool do op and waits for its answer.
func (t *testSurface) ask(op map[string]any) (json.RawMessage, error) {
	if js.Global().Get("nsgoTest").Type() != js.TypeFunction {
		return nil, errors.New("the page has no nsgoTest binding")
	}
	replyOnce.Do(func() {
		js.Global().Set("nsgoTestReply", js.FuncOf(func(_ js.Value, args []js.Value) any {
			var r reply
			json.Unmarshal([]byte(args[1].String()), &r)
			replyMu.Lock()
			ch := replies[args[0].Int()]
			delete(replies, args[0].Int())
			replyMu.Unlock()
			if ch != nil {
				ch <- r
			}
			return nil
		}))
	})
	replyMu.Lock()
	asked++
	id := asked
	ch := make(chan reply, 1)
	replies[id] = ch
	replyMu.Unlock()
	op["id"] = id
	data, _ := json.Marshal(op)
	js.Global().Call("nsgoTest", string(data))
	select {
	case r := <-ch:
		if r.Error != "" {
			return nil, errors.New(r.Error)
		}
		return r.Data, nil
	case <-time.After(30 * time.Second):
		replyMu.Lock()
		delete(replies, id)
		replyMu.Unlock()
		return nil, fmt.Errorf("the tool did not answer %v", op["op"])
	}
}

// page is p, in the surface's points, in the page's CSS pixels.
func (t *testSurface) page(p driver.Point) map[string]any {
	r := t.s.host.Call("getBoundingClientRect")
	return map[string]any{"x": r.Get("left").Float() + float64(p.X), "y": r.Get("top").Float() + float64(p.Y)}
}

func with(m map[string]any, kv ...any) map[string]any {
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return m
}

func (t *testSurface) do(op map[string]any) error {
	_, err := t.ask(op)
	return err
}

func (t *testSurface) Press(at driver.Point, hold time.Duration, mods driver.Modifiers) error {
	return t.do(with(t.page(at), "op", "press", "hold", hold.Milliseconds(), "modifiers", mods))
}

func (t *testSurface) PressWhile(at driver.Point, hold time.Duration, mods driver.Modifiers, during func()) error {
	if err := t.Hover(at); err != nil {
		return err
	}
	if err := t.MouseDown(at, driver.MouseButtonLeft, mods); err != nil {
		return err
	}
	downAt := time.Now()
	if during != nil {
		t.Sync()
		during()
	}
	if hold > 0 {
		if rem := hold + 50*time.Millisecond - time.Since(downAt); rem > 0 {
			time.Sleep(rem)
		}
	}
	return t.MouseUp(at, driver.MouseButtonLeft, mods)
}

func (t *testSurface) RightClick(at driver.Point) error {
	return t.do(with(t.page(at), "op", "rightClick"))
}

// MouseDown implements testhost.MouseButtonSurface for all five mouse buttons.
func (t *testSurface) MouseDown(at driver.Point, button driver.MouseButton, mods driver.Modifiers) error {
	return t.do(with(t.page(at), "op", "mouseDown", "button", button.String(), "modifiers", mods))
}

// MouseUp implements testhost.MouseButtonSurface for all five mouse buttons.
func (t *testSurface) MouseUp(at driver.Point, button driver.MouseButton, mods driver.Modifiers) error {
	return t.do(with(t.page(at), "op", "mouseUp", "button", button.String(), "modifiers", mods))
}

// BlurWindow implements testhost.BlurWindowSurface by dispatching a blur event on window.
func (t *testSurface) BlurWindow() error {
	return t.do(map[string]any{"op": "blurWindow"})
}

func (t *testSurface) Drag(path []driver.Point) error { return t.HeldDrag(path, 0) }

// HeldDrag implements testhost.HeldDragSurface: the button rests for hold before the first move.
func (t *testSurface) HeldDrag(path []driver.Point, hold time.Duration) error {
	var pts []map[string]any
	for _, p := range path {
		pts = append(pts, t.page(p))
	}
	return t.do(map[string]any{"op": "drag", "path": pts, "hold": hold.Milliseconds()})
}

func (t *testSurface) Pinch(at driver.Point, scales []float32) error {
	return t.do(with(t.page(at), "op", "pinch", "scales", scales))
}

func (t *testSurface) Scroll(at driver.Point, delta driver.Point) error {
	return t.do(with(t.page(at), "op", "scroll", "dx", delta.X, "dy", delta.Y))
}

// Wheel dispatches a discrete line-unit browser WheelEvent (DOM_DELTA_LINE) at at.
func (t *testSurface) Wheel(at, delta driver.Point, mods driver.Modifiers) error {
	if delta.X == 0 && delta.Y == 0 {
		return nil
	}
	r := t.s.host.Call("getBoundingClientRect")
	x := r.Get("left").Float() + float64(at.X)
	y := r.Get("top").Float() + float64(at.Y)
	target := js.Global().Get("document").Call("elementFromPoint", x, y)
	if !target.Truthy() {
		target = t.s.host
	}
	ev := js.Global().Get("WheelEvent").New("wheel", map[string]any{
		"bubbles":    true,
		"cancelable": true,
		"clientX":    x,
		"clientY":    y,
		"deltaX":     float64(testhost.WheelSteps(delta.X, wheelNotch)),
		"deltaY":     float64(testhost.WheelSteps(delta.Y, wheelNotch)),
		"deltaMode":  1, // WheelEvent.DOM_DELTA_LINE
		"ctrlKey":    mods.Control,
		"shiftKey":   mods.Shift,
		"altKey":     mods.Alt,
		"metaKey":    mods.Platform,
	})
	target.Call("dispatchEvent", ev)
	return nil
}

func (t *testSurface) Hover(at driver.Point) error {
	return t.do(with(t.page(at), "op", "hover"))
}

// Type types text with the browser's key events. While the focused field composes, the text is what the input method commits, as a browser sends no typed character then.
func (t *testSurface) Type(text string) error {
	if v := t.s.fieldOf(t.s.doc.Get("activeElement")); v != nil && v.input.fs.Composing() {
		return t.Commit(text)
	}
	return t.do(map[string]any{"op": "type", "text": text})
}

func (t *testSurface) Key(key string) error { return t.do(map[string]any{"op": "key", "key": key}) }

// KeyDown implements testhost.KeyHoldSurface with the browser's key events: the tool holds the key, and a modifier's bit in the keys after it, until KeyUp.
func (t *testSurface) KeyDown(key string) error {
	return t.do(map[string]any{"op": "keyDown", "key": key})
}

// KeyUp implements testhost.KeyHoldSurface.
func (t *testSurface) KeyUp(key string) error { return t.do(map[string]any{"op": "keyUp", "key": key}) }

// KeyCodeDown implements testhost.KeyCodeSurface: the browser's key event goes down with the physical position code as its KeyboardEvent.code, named as the browser's keyboard layout map names the key there, or else by name, the US layout's key there, and stays held.
func (t *testSurface) KeyCodeDown(code, name string) error {
	return t.do(map[string]any{"op": "keyCodeDown", "key": layoutKeyName(code, name), "position": code})
}

// KeyCodeUp implements testhost.KeyCodeSurface: the position code, which KeyCodeDown held, comes up.
func (t *testSurface) KeyCodeUp(code, name string) error {
	return t.do(map[string]any{"op": "keyCodeUp", "key": layoutKeyName(code, name), "position": code})
}

// layoutKeyName names the key at a physical position as the browser's keyboard layout map does, which holds the keys that type, or else as name does.
func layoutKeyName(code, name string) string {
	if keyboard := js.Global().Get("navigator").Get("keyboard"); keyboard.Truthy() && keyboard.Get("getLayoutMap").Type() == js.TypeFunction {
		if layout, err := await(keyboard.Call("getLayoutMap")); err == nil && layout.Truthy() {
			if key := layout.Call("get", code); key.Type() == js.TypeString && key.String() != "" && key.String() != " " {
				return strings.ToLower(key.String())
			}
		}
	}
	return name
}

// Compose and Commit go through the browser's input method path.
func (t *testSurface) Compose(text string) error {
	return t.do(map[string]any{"op": "compose", "text": text})
}

func (t *testSurface) Commit(text string) error {
	return t.do(map[string]any{"op": "commit", "text": text})
}

// Back is Escape, which the page takes as the back key.
func (t *testSurface) Back() error { return t.Key("escape") }

func (t *testSurface) Answer(id uint32, index int) error {
	for _, a := range t.s.alerts {
		if a.id != id {
			continue
		}
		if index < 0 {
			return t.Key("escape")
		}
		for at, i := range a.order {
			if i == index && at < len(a.buttons) {
				r := a.buttons[at].Call("getBoundingClientRect")
				x, y := r.Get("left").Float()+r.Get("width").Float()/2, r.Get("top").Float()+r.Get("height").Float()/2
				return t.do(map[string]any{"op": "press", "x": x, "y": y, "hold": 0})
			}
		}
		return fmt.Errorf("the alert has no button %d", index)
	}
	return fmt.Errorf("no alert %d shows", id)
}

// AnswerInput implements testhost.AlertInputSurface: it puts text in the field of alert id, as typing would, then answers it.
func (t *testSurface) AnswerInput(id uint32, index int, text string) error {
	for _, a := range t.s.alerts {
		if a.id != id {
			continue
		}
		if !a.input.Truthy() {
			return fmt.Errorf("alert %d shows no text field", id)
		}
		a.input.Set("value", text)
		a.input.Call("dispatchEvent", js.Global().Get("Event").New("input", map[string]any{"bubbles": true}))
		return t.Answer(id, index)
	}
	return fmt.Errorf("no alert %d shows", id)
}

func (t *testSurface) Screenshot() ([]byte, error) {
	data, err := t.ask(map[string]any{"op": "screenshot"})
	if err != nil {
		return nil, err
	}
	var b64 string
	if err := json.Unmarshal(data, &b64); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(b64)
}

func (t *testSurface) PointerDelta(dx, dy float64) { t.s.pointerMotion(dx, dy) }

func (t *testSurface) Sync() { t.s.surfaceEngine().Sync() }

func (t *testSurface) WaitApplied(ctx context.Context) error {
	eng := t.s.surfaceEngine()
	return eng.WaitApplied(ctx, eng.SurfaceID())
}

func (t *testSurface) WaitPresented(ctx context.Context) error {
	eng := t.s.surfaceEngine()
	return eng.WaitPresented(ctx, eng.SurfaceID())
}

// Animating counts the page's own finite animations too: transitions and a screen sliding in.
func (t *testSurface) Animating() bool {
	if t.s.animator.Ending() || len(t.s.transitions) > 0 || t.s.svgImages.hasPending() {
		return true
	}
	running := js.Global().Get("document").Call("getAnimations")
	for i := range running.Length() {
		a := running.Index(i)
		if a.Get("playState").String() != "running" {
			continue
		}
		if effect := a.Get("effect"); effect.Truthy() {
			if n := effect.Call("getComputedTiming").Get("iterations"); n.Type() == js.TypeNumber && !math.IsInf(n.Float(), 0) {
				return true
			}
		}
	}
	return false
}

func (t *testSurface) Resize(size driver.Size) error {
	if err := t.do(map[string]any{"op": "viewport", "width": size.Width, "height": size.Height}); err != nil {
		return err
	}
	t.waitFrame()
	return nil
}

// waitFrame waits until the page has drawn a frame, a second at most. The browser reports a new size to the surface's ResizeObserver as it draws one, after that frame's requestAnimationFrame callbacks, so the callback of the frame after it runs once the engine has the size. A busy machine can take longer to get there than an app must be quiet to count as settled.
func (t *testSurface) waitFrame() {
	drawn := make(chan struct{})
	left := 2
	var frame js.Func
	frame = js.FuncOf(func(js.Value, []js.Value) any {
		if left--; left > 0 {
			js.Global().Call("requestAnimationFrame", frame)
			return nil
		}
		frame.Release()
		close(drawn)
		return nil
	})
	js.Global().Call("requestAnimationFrame", frame)
	select {
	case <-drawn:
	case <-time.After(time.Second):
	}
}

func (t *testSurface) SetEnvironment(pin testhost.EnvironmentPin) error {
	if t.test == nil {
		return errors.New("SetEnvironment is only for tests")
	}
	t.test.pin.Set(pin)
	t.s.engine.Repin()
	return nil
}

// ChooseMenu implements testhost.Surface: no native menu bar shows here.
func (t *testSurface) ChooseMenu(uint32) error { return testhost.ErrNoMenu }

// ChooseDockMenu implements testhost.Surface: the web has no app icon menu.
func (t *testSurface) ChooseDockMenu(uint32) error { return testhost.ErrNoMenu }

// ChoosePopup implements testhost.Surface: it presses the menu's rows down to item id, or Escape for 0.
func (t *testSurface) ChoosePopup(id uint32) error {
	p := t.s.popup
	switch {
	case p == nil && id == 0:
		return nil
	case p == nil:
		return testhost.ErrNoMenu
	case id == 0:
		return t.Key("escape")
	}
	path := popupPath(p.entries, id)
	if path == nil {
		return fmt.Errorf("the context menu has no enabled item %d", id)
	}
	for depth, i := range path {
		if t.s.popup != p || depth >= len(p.panels) {
			return fmt.Errorf("the context menu closed before item %d was chosen", id)
		}
		r := p.panels[depth].rows[i].el.Call("getBoundingClientRect")
		x, y := r.Get("left").Float()+r.Get("width").Float()/2, r.Get("top").Float()+r.Get("height").Float()/2
		if err := t.do(map[string]any{"op": "press", "x": x, "y": y, "hold": 0}); err != nil {
			return err
		}
	}
	return nil
}
