//go:build (android || nsgoandroidhost) && (nsgotest || nsgoautomation)

package android

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// testSurface acts on the Android runtime's primary view through TestAgent.java over the pipe, for the test host (testhost.go) and for nsgo dev -automation's live surface (automation.go), where test is nil.
type testSurface struct {
	s    *surface
	test *testOpen

	mu        sync.Mutex
	next      uint32
	replies   map[uint32]chan agentReply
	closed    chan struct{}
	signature string
}

type agentReply struct{ err, data string }

// newTestSurface wires s's msgTestReply handler to a new testSurface.
func newTestSurface(s *surface, test *testOpen) *testSurface {
	t := &testSurface{
		s:       s,
		test:    test,
		replies: map[uint32]chan agentReply{},
		closed:  make(chan struct{}),
	}
	s.testReply = t.reply
	return t
}

// close unblocks any in-flight ask once the pipe to the runtime has closed.
func (t *testSurface) close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	select {
	case <-t.closed:
	default:
		close(t.closed)
	}
}

// reply takes the agent's answer, on the pipe's reader.
func (t *testSurface) reply(r *reader) {
	id, err, data := r.u32(), r.str(), r.str()
	t.mu.Lock()
	ch := t.replies[id]
	delete(t.replies, id)
	t.mu.Unlock()
	if ch != nil {
		ch <- agentReply{err, data}
	}
}

// ask has the agent take op and returns its data.
func (t *testSurface) ask(op map[string]any) (string, error) {
	t.mu.Lock()
	select {
	case <-t.closed:
		t.mu.Unlock()
		return "", errors.New("the runtime closed")
	default:
	}
	t.next++
	id := t.next
	ch := make(chan agentReply, 1)
	t.replies[id] = ch
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		delete(t.replies, id)
		t.mu.Unlock()
	}()
	data, _ := json.Marshal(op)
	t.s.send(msgTest, func(w *writer) {
		w.u32(id)
		w.str(string(data))
	})
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	select {
	case r := <-ch:
		if r.err != "" {
			return "", errors.New(r.err)
		}
		return r.data, nil
	case <-t.closed:
		return "", errors.New("the runtime closed")
	case <-timer.C:
		return "", fmt.Errorf("the test agent did not answer %v", op["op"])
	}
}

func (t *testSurface) do(op map[string]any) error {
	_, err := t.ask(op)
	return err
}

func (t *testSurface) Press(at driver.Point, hold time.Duration, mods driver.Modifiers) error {
	return t.do(map[string]any{"op": "press", "x": at.X, "y": at.Y, "hold": hold.Milliseconds(), "modifiers": mods})
}

func (t *testSurface) RightClick(driver.Point) error {
	return errors.New("a phone has no secondary click: use LongPress")
}

func (t *testSurface) Drag(path []driver.Point) error {
	return t.do(map[string]any{"op": "drag", "path": path})
}

// HeldDrag implements testhost.HeldDragSurface: the finger rests for hold before the first move.
func (t *testSurface) HeldDrag(path []driver.Point, hold time.Duration) error {
	return t.do(map[string]any{"op": "drag", "path": path, "hold": hold.Milliseconds()})
}

func (t *testSurface) Swipe(path []driver.Point, step driver.Points) error {
	op := map[string]any{"op": "swipe", "path": path}
	if step > 0 {
		op["step"] = step
	}
	return t.do(op)
}

// Finger implements testhost.FingerSurface with one MotionEvent of all the fingers down.
func (t *testSurface) Finger(phase driver.GesturePhase, index int, fingers []testhost.Finger, after time.Duration) error {
	const down, up, move, cancel, pointerDown, pointerUp = 0, 1, 2, 3, 5, 6 // MotionEvent's actions
	op := map[string]any{"op": "motion", "pointers": fingers, "after": after.Milliseconds()}
	switch phase {
	case driver.GestureBegan:
		op["action"], op["index"] = pointerDown, index
		if len(fingers) == 1 {
			op["action"] = down
			delete(op, "after") // a touch begins now
		}
	case driver.GestureChanged:
		op["action"] = move
	case driver.GestureEnded:
		op["action"], op["index"] = pointerUp, index
		if len(fingers) == 1 {
			op["action"] = up
		}
	default:
		op["action"] = cancel
	}
	return t.do(op)
}

// ChooseEditAction implements testhost.EditMenuSurface on the floating ActionMode's menu.
func (t *testSurface) ChooseEditAction(action driver.EditAction, clip driver.PasteEvent) error {
	names := map[driver.EditAction]string{driver.EditCut: "cut", driver.EditCopy: "copy", driver.EditPaste: "paste", driver.EditSelectAll: "selectAll"}
	op := map[string]any{"op": "edit-menu-choose", "item": names[action]}
	if action == driver.EditPaste {
		if len(clip.Files) > 0 || len(clip.URIs) > 0 {
			return errors.New("the test puts only text on the system's clipboard")
		}
		op["clip"] = clip.Text
		if clip.HTML != "" {
			op["html"] = clip.HTML
		}
	}
	return t.do(op)
}

func (t *testSurface) Pinch(at driver.Point, scales []float32) error {
	return t.do(map[string]any{"op": "pinch", "x": at.X, "y": at.Y, "scales": scales})
}

func (t *testSurface) Scroll(at driver.Point, delta driver.Point) error {
	path := testhost.TouchScroll(at, delta)
	if path == nil {
		return nil
	}
	return t.do(map[string]any{"op": "scroll", "x": at.X, "y": at.Y, "dx": at.X - path[1].X, "dy": at.Y - path[1].Y})
}

// Wheel implements testhost.Surface: Android test hosts have no mouse wheel.
func (t *testSurface) Wheel(driver.Point, driver.Point, driver.Modifiers) error {
	return testhost.ErrNoMouse
}

func (t *testSurface) Hover(driver.Point) error { return nil }

func (t *testSurface) Type(text string) error {
	return t.do(map[string]any{"op": "type", "text": text})
}

func (t *testSurface) Key(key string) error {
	mods, name := driver.SplitKeyStroke(strings.ToLower(key))
	parts := append(mods, name)
	// The checked-in Android runtime still reads "key" until it is rebuilt.
	return t.do(map[string]any{"op": "key", "key": key, "parts": parts})
}

// KeyDown and KeyUp hold and release one key through the agent's test keyboard, as the hardware keyboard's own events, and wait until Java has run what each one caused.
func (t *testSurface) KeyDown(key string) error {
	return t.do(map[string]any{"op": "key-down", "key": key})
}

func (t *testSurface) KeyUp(key string) error {
	return t.do(map[string]any{"op": "key-up", "key": key})
}

// positionKeyCodes are the Android key codes of positions whose US key names another position's: the right-hand modifiers, and the keypad's digits and point, which Num Lock types.
var positionKeyCodes = map[string]int{
	"ShiftRight": 60, "ControlRight": 114, "AltRight": 58, "MetaRight": 118, "NumpadDecimal": 158,
	"Numpad0": 144, "Numpad1": 145, "Numpad2": 146, "Numpad3": 147, "Numpad4": 148,
	"Numpad5": 149, "Numpad6": 150, "Numpad7": 151, "Numpad8": 152, "Numpad9": 153,
}

// KeyCodeDown implements testhost.KeyCodeSurface: the physical position code goes down and stays held as a hardware keyboard's key, with the position's Linux scan code and the key code of name, the US layout's key there.
func (t *testSurface) KeyCodeDown(code, name string) error {
	return t.keyCode("key-code-down", code, name)
}

// KeyCodeUp implements testhost.KeyCodeSurface: the position code, which KeyCodeDown held, comes up.
func (t *testSurface) KeyCodeUp(code, name string) error { return t.keyCode("key-code-up", code, name) }

func (t *testSurface) keyCode(op, code, name string) error {
	pc, ok := driver.KeyPositionCodes(code)
	if !ok || pc.XKB < 8 {
		return fmt.Errorf("a keyboard has no %s key", code)
	}
	return t.do(map[string]any{"op": op, "key": name, "scan": int(pc.XKB) - 8, "keycode": positionKeyCodes[code]})
}

// BlurWindow moves the activity to the back, so the window loses focus and releases the held keys.
func (t *testSurface) BlurWindow() error { return t.do(map[string]any{"op": "blur-window"}) }

func (t *testSurface) SelectRange(selection driver.TextRange) (driver.TextRange, error) {
	data, err := t.ask(map[string]any{"op": "select-range", "start": selection.Start, "end": selection.End})
	if err != nil {
		return driver.TextRange{}, err
	}
	var actual driver.TextRange
	if err := json.Unmarshal([]byte(data), &actual); err != nil {
		return driver.TextRange{}, fmt.Errorf("native selection: %w", err)
	}
	return actual, nil
}

// Compose and Commit go through the focused field's InputConnection, as an input method's composition does.
func (t *testSurface) Compose(text string) error {
	return t.do(map[string]any{"op": "compose", "text": text})
}

func (t *testSurface) Commit(text string) error {
	return t.do(map[string]any{"op": "commit", "text": text})
}

func (t *testSurface) Back() error { return t.do(map[string]any{"op": "back"}) }

func (t *testSurface) SelectTab(id driver.NodeID, index int) error {
	return t.do(map[string]any{"op": "select-tab", "id": id, "index": index})
}

// PlacedViews implements testhost.PlacedViewsSurface: the header views, where the screen's toolbar put them.
func (t *testSurface) PlacedViews(ids []driver.NodeID) (map[driver.NodeID]driver.Point, error) {
	data, err := t.ask(map[string]any{"op": "placed-views", "ids": ids})
	if err != nil {
		return nil, err
	}
	var places map[driver.NodeID]driver.Point
	if err := json.Unmarshal([]byte(data), &places); err != nil {
		return nil, fmt.Errorf("placed views: %w", err)
	}
	return places, nil
}

// EndWebProcess ends the renderer process of the web view id through WebViewRenderProcess.terminate (API 29+), as the system does to reclaim memory.
func (t *testSurface) EndWebProcess(id driver.NodeID) error {
	return t.do(map[string]any{"op": "end-web-process", "id": id})
}

func (t *testSurface) Answer(id uint32, index int) error {
	return t.do(map[string]any{"op": "answer", "id": id, "index": index})
}

// AnswerInput implements testhost.AlertInputSurface: it puts text in the alert's field, as typing would, then answers it.
func (t *testSurface) AnswerInput(id uint32, index int, text string) error {
	return t.do(map[string]any{"op": "answer", "id": id, "index": index, "text": text})
}

func (t *testSurface) Screenshot() ([]byte, error) {
	data, err := t.ask(map[string]any{"op": "screenshot"})
	if err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(data)
}

func (t *testSurface) Sync() {
	if eng := t.s.surfaceEngine(); eng != nil {
		eng.Sync()
	}
}

func (t *testSurface) WaitApplied(ctx context.Context) error {
	eng := t.s.surfaceEngine()
	return eng.WaitApplied(ctx, 0)
}

func (t *testSurface) WaitPresented(ctx context.Context) error {
	eng := t.s.surfaceEngine()
	return eng.WaitPresented(ctx, 0)
}

// Animating compares where every view is, how far it scrolled and how opaque it is with the last look: anything that moved animates.
func (t *testSurface) Animating() bool {
	sig, err := t.ask(map[string]any{"op": "signature"})
	if err != nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	moved := sig != t.signature
	t.signature = sig
	return moved
}

// Resize does nothing: a phone's screen is the size it is.
func (t *testSurface) Resize(driver.Size) error { return nil }

func (t *testSurface) SetEnvironment(pin testhost.EnvironmentPin) error {
	if t.test == nil {
		return errors.New("a running app's window follows the system's settings")
	}
	t.test.pin.Set(pin)
	t.s.engine.Repin()
	return nil
}

// ChooseMenu implements testhost.Surface: no native menu bar shows here.
func (t *testSurface) ChooseMenu(uint32) error { return testhost.ErrNoMenu }

// OpenLinks delivers the URLs supplied by the test to the app's engine.
func (t *testSurface) OpenLinks(links []string) {
	t.s.engine.Dispatch(driver.Event{Kind: driver.EventOpenLinks, Data: links})
}

func (t *testSurface) ReceiveShare(items []driver.SharedItem) {
	t.s.engine.Dispatch(driver.Event{Kind: driver.EventShared, Data: items})
}

// ChooseDockMenu implements testhost.Surface: Android has no app icon menu.
func (t *testSurface) ChooseDockMenu(uint32) error { return testhost.ErrNoMenu }

// ChoosePopup implements testhost.Surface: Android shows its popup menu (ItemPopupMenu) in a window of its own, whose items this surface cannot choose.
func (t *testSurface) ChoosePopup(uint32) error { return testhost.ErrNoMenu }
