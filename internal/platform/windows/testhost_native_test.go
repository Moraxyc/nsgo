//go:build windows && nsgotest

package windows

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// TestTestHostChoosesNativeMenus chooses a menu bar item and an item of a
// context menu tracking, as nsgo test -target does.
func TestTestHostChoosesNativeMenus(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	var root *core.Scope
	chose := make(chan string, 4)
	app := func(cx *core.Scope) core.Node {
		root = cx
		cx.SetApplicationMenu([]core.MenuItem{{Label: "File", Items: []core.MenuItem{
			{Label: "New", OnSelect: func() { chose <- "New" }}}}})
		return core.View{Style: core.Style{FlexGrow: 1}}
	}
	hwnd := startApp(t, "nsgo-menus", app, 300, 200)
	var ts *testSurface
	var newID uint32
	for deadline := time.Now().Add(5 * time.Second); newID == 0 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		onMain(t, hwnd, func(w *window) {
			ts = &testSurface{w: w}
			if len(w.chrome.entries) > 0 {
				newID = w.chrome.entries[len(w.chrome.entries)-1].id
			}
		})
	}
	if newID == 0 {
		t.Fatal("no menu bar")
	}
	if err := ts.ChooseMenu(newID); err != nil {
		t.Fatal(err)
	}
	if got := <-chose; got != "New" {
		t.Errorf("chose %q", got)
	}
	root.Post(func() {
		root.PopupMenu([]core.MenuItem{{Label: "Copy", OnSelect: func() { chose <- "Copy" }}}, core.Point{X: 20, Y: 20}, nil)
	})
	var copyID uint32
	for deadline := time.Now().Add(5 * time.Second); copyID == 0 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		onMain(t, hwnd, func(w *window) {
			if w.popupTracking && len(w.popupShown) > 0 {
				copyID = w.popupShown[0].ID
			}
		})
	}
	if copyID == 0 {
		t.Fatal("no context menu tracks")
	}
	if err := ts.ChoosePopup(copyID); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-chose:
		if got != "Copy" {
			t.Errorf("chose %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Error("the context menu's item was not chosen")
	}
}

// TestTestHostCommitsCompositionBeforeBlur moves the focus from a field while an input method composes in it, by a click on another field, from the app and by disabling the field, and checks that the field reports the committed text, then the composition's end, then its blur; a click in the composing field itself and making it read-only commit without a blur. A machine without an input method skips it.
func TestTestHostCommitsCompositionBeforeBlur(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	for by, want := range map[string]string{"click": "focus,change,end,blur", "app": "focus,change,end,blur", "disable": "focus,change,end,blur", "same": "focus,change,end", "readonly": "focus,change,end"} {
		t.Run(by, func(t *testing.T) {
			title := "nsgo-ime-blur-" + by
			var root *core.Scope
			second := &core.Ref{}
			var disabled, readonly *core.Signal[bool]
			app := func(cx *core.Scope) core.Node {
				root = cx
				value, events := core.NewSignal(cx, ""), core.NewSignal(cx, "")
				disabled, readonly = core.NewSignal(cx, false), core.NewSignal(cx, false)
				add := func(event string) {
					events.Update(func(old string) string {
						if old == "" {
							return event
						}
						return old + "," + event
					})
				}
				cx.Effect(func() { cx.SetTitle(fmt.Sprintf("%s|%s|%s", title, value.Get(), events.Get())) })
				field := core.Style{Width: driver.Pt(300), Height: driver.Pt(30)}
				return core.View{Style: core.Style{Width: driver.Pt(320), Height: driver.Pt(120), Padding: driver.All(10), Gap: 10}, Children: []core.Node{
					core.Input{Value: value.Get, AutoFocus: true, Disabled: disabled.Get, ReadonlyFunc: readonly.Get, Style: field,
						OnChange: func(v string) { value.Set(v); add("change") },
						OnCompositionChange: func(c core.Composition) {
							if c.Composing {
								add("composition")
							} else {
								add("end")
							}
						},
						OnFocus: func() { add("focus") },
						OnBlur:  func() { add("blur") }},
					core.Input{Ref: second, Style: field},
				}}
			}
			hwnd := startApp(t, title, app, 320, 120)
			waitForTitle(t, hwnd, title+"||focus", 5*time.Second)
			var ts *testSurface
			onMain(t, hwnd, func(w *window) { ts = &testSurface{w: w} })
			if err := ts.Compose("ni"); err != nil {
				if errors.Is(err, testhost.ErrNoInputMethod) {
					if testhost.RequireInputMethod() {
						t.Fatalf("Compose failed with %s=1: %v", testhost.RequireInputMethodEnv, err)
					}
					t.Skip(err)
				}
				t.Fatal(err)
			}
			waitForTitle(t, hwnd, title+"||focus,composition", 5*time.Second)
			switch by {
			case "click":
				if err := ts.Press(driver.Point{X: 20, Y: 65}, 0, driver.Modifiers{}); err != nil {
					t.Fatal(err)
				}
			case "same":
				if err := ts.Press(driver.Point{X: 20, Y: 25}, 0, driver.Modifiers{}); err != nil {
					t.Fatal(err)
				}
			case "app":
				root.Post(second.Focus)
			case "disable":
				root.Post(func() { disabled.Set(true) })
			case "readonly":
				root.Post(func() { readonly.Set(true) })
			}
			order := func() (string, bool) {
				parts := strings.SplitN(windowText(hwnd), "|", 3)
				if len(parts) != 3 {
					return "", false
				}
				var events []string
				for ev := range strings.SplitSeq(parts[2], ",") {
					if ev != "composition" {
						events = append(events, ev)
					}
				}
				return strings.Join(events, ","), parts[1] != ""
			}
			deadline := time.Now().Add(5 * time.Second)
			for {
				if got, committed := order(); committed && got == want {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("window title = %q, want the committed text and %s", windowText(hwnd), want)
				}
				time.Sleep(20 * time.Millisecond)
			}
			// Nothing follows, such as a late blur.
			time.Sleep(200 * time.Millisecond)
			if got, _ := order(); got != want {
				t.Fatalf("events %s after %s", got, want)
			}
		})
	}
}

var immGetCandidateWindow = imm32.NewProc("ImmGetCandidateWindow")

// TestWindowsCJKIMEComposition exercises Japanese, Chinese (Simplified), and
// Korean IME preedit, candidate/composition window anchoring, cancellation,
// external controlled value updates during composition, and commit (#3823).
// When NSGO_REQUIRE_IME=1 is set, missing or inactive IME profiles fail rather
// than silently skipping.
func TestWindowsCJKIMEComposition(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	profiles := []struct {
		name    string
		langID  uint16
		preedit string
		commit  string
	}{
		{name: "ja-JP", langID: langIDJapanese, preedit: "にほんご", commit: "日本語"},
		{name: "zh-CN", langID: langIDChineseSimplified, preedit: "nihao", commit: "你好世界"},
		{name: "ko-KR", langID: langIDKorean, preedit: "한글", commit: "한글입력"},
	}

	requireIME := testhost.RequireInputMethod()
	for _, p := range profiles {
		t.Run(p.name, func(t *testing.T) {
			title := "nsgo-cjk-ime-" + p.name
			var root *core.Scope
			var value *core.Signal[string]
			var compEvents *core.Signal[string]
			app := func(cx *core.Scope) core.Node {
				root = cx
				value = core.NewSignal(cx, "")
				compEvents = core.NewSignal(cx, "")
				add := func(ev string) {
					compEvents.Update(func(old string) string {
						if old == "" {
							return ev
						}
						return old + "," + ev
					})
				}
				cx.Effect(func() { cx.SetTitle(fmt.Sprintf("%s|%s|%s", title, value.Get(), compEvents.Get())) })
				return core.View{
					Style: core.Style{Width: driver.Pt(360), Height: driver.Pt(100), Padding: driver.All(12)},
					Children: []core.Node{
						core.Input{
							Value:     value.Get,
							AutoFocus: true,
							Style:     core.Style{Width: driver.Pt(320), Height: driver.Pt(36)},
							OnChange:  func(v string) { value.Set(v) },
							OnCompositionChange: func(c core.Composition) {
								if c.Composing {
									add("comp:" + c.Text)
								} else {
									add("end")
								}
							},
							OnFocus: func() { add("focus") },
						},
					},
				}
			}
			hwnd := startApp(t, title, app, 360, 100)
			waitForTitle(t, hwnd, title+"||focus", 5*time.Second)

			var ts *testSurface
			var layouts []uintptr
			var origHKL, activeHKL uintptr
			onMain(t, hwnd, func(w *window) {
				ts = &testSurface{w: w}
				layouts = installedKeyboardLayouts()
				origHKL, _, _ = activeKeyboardLayout.Call(0)
				cands := selectCandidateIMELayouts(layouts, 0, p.langID, func(hkl uintptr) bool {
					r, _, _ := immIsIME.Call(hkl)
					return r != 0
				})
				if len(cands) > 0 {
					activeHKL = cands[0]
					activateKeyboardLayout.Call(activeHKL, 0)
				}
			})
			defer onMain(t, hwnd, func(w *window) {
				if origHKL != 0 {
					activateKeyboardLayout.Call(origHKL, 0)
				}
			})

			if activeHKL == 0 {
				msg := fmt.Sprintf("%s IME layout (LANGID %#04x) not installed; available HKLs=%#x", p.name, p.langID, layouts)
				if requireIME {
					t.Fatalf("%s (%s=1 disallows skipping)", msg, testhost.RequireInputMethodEnv)
				}
				t.Skip(msg)
			}

			// 1. Preedit + candidate/composition window positioning.
			if err := ts.Compose(p.preedit); err != nil {
				if errors.Is(err, testhost.ErrNoInputMethod) {
					msg := fmt.Sprintf("%s IME (HKL %#x) failed to compose: %v", p.name, activeHKL, err)
					if requireIME {
						t.Fatalf("%s (%s=1 disallows skipping)", msg, testhost.RequireInputMethodEnv)
					}
					t.Skip(msg)
				}
				t.Fatal(err)
			}

			waitFor := func(desc string, pred func(val, events string) bool) {
				deadline := time.Now().Add(5 * time.Second)
				for {
					parts := strings.SplitN(windowText(hwnd), "|", 3)
					if len(parts) == 3 && pred(parts[1], parts[2]) {
						return
					}
					if time.Now().After(deadline) {
						t.Fatalf("%s: timed out waiting for %s; title=%q", p.name, desc, windowText(hwnd))
					}
					time.Sleep(20 * time.Millisecond)
				}
			}

			waitFor("preedit composition", func(_, events string) bool {
				return strings.Contains(events, "comp:")
			})

			var compForm compositionForm
			var candForm candidateForm
			var gotComp, gotCand bool
			onMain(t, hwnd, func(w *window) {
				w.withContext(func(himc uintptr) {
					if r, _, _ := immGetCompositionWindow.Call(himc, uintptr(unsafe.Pointer(&compForm))); r != 0 {
						gotComp = true
					}
					if r, _, _ := immGetCandidateWindow.Call(himc, 0, uintptr(unsafe.Pointer(&candForm))); r != 0 {
						gotCand = true
					}
				})
			})
			if !gotComp || compForm.pos.X <= 0 || compForm.pos.Y <= 0 {
				t.Fatalf("%s: composition window not anchored inside input: ok=%v pos=%+v", p.name, gotComp, compForm.pos)
			}
			if !gotCand || candForm.pos.Y < compForm.pos.Y {
				t.Fatalf("%s: candidate window not anchored below caret: ok=%v comp=%+v cand=%+v", p.name, gotCand, compForm.pos, candForm.pos)
			}

			// 2. External controlled value update mid-composition is held until composition ends.
			root.Post(func() { value.Set("held-value") })
			ts.Sync()
			time.Sleep(50 * time.Millisecond)
			var stillComposing bool
			onMain(t, hwnd, func(w *window) {
				if in := w.focusedField(); in != nil {
					if in.re != nil {
						// A caret-only update must not commit the inline text.
						w.ime(wmImeComposition, 0, gcsCursorPos)
					}
					stillComposing = in.isComposing()
				}
			})
			if !stillComposing {
				t.Fatalf("%s: external Value update clobbered active composition", p.name)
			}

			// 3. Cancellation ends composition and reconciles held value.
			if err := ts.Compose(""); err != nil {
				t.Fatal(err)
			}
			waitFor("composition end after cancel", func(val, events string) bool {
				return val == "held-value" && strings.HasSuffix(events, ",end")
			})
			onMain(t, hwnd, func(w *window) {
				if in := w.focusedField(); in == nil || in.model.text != "held-value" {
					t.Errorf("%s: cancelled composition did not restore the held value", p.name)
				}
			})

			// 4. Commit delivers committed CJK text and ends composition cleanly.
			root.Post(func() { value.Set("") })
			ts.Sync()
			if err := ts.Commit(p.commit); err != nil {
				t.Fatal(err)
			}
			waitFor("committed CJK text", func(val, events string) bool {
				return strings.Contains(val, p.commit) && strings.HasSuffix(events, ",end")
			})
			t.Logf("Windows IME coverage (%s): HKL=%#x preedit+candidate(%+v/%+v)+externalValue+cancel+commit passed", p.name, activeHKL, compForm.pos, candForm.pos)
		})
	}
}

// TestTestHostPreciseScroll verifies that testSurface.Scroll delivers exact point distances and touchpad phases to OnWheel as well as exact point distances to both vertical and horizontal native scroll views.
func TestTestHostPreciseScroll(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	var mu sync.Mutex
	var wheelEvents []core.WheelEvent
	var vOffset, hOffset core.Point
	app := func(*core.Scope) core.Node {
		return core.View{
			Style: core.Style{Width: driver.Pt(300), Height: driver.Pt(340), Gap: 10},
			Children: []core.Node{
				core.View{
					Style: core.Style{Width: driver.Pt(280), Height: driver.Pt(100)},
					OnWheel: func(e core.WheelEvent) bool {
						mu.Lock()
						wheelEvents = append(wheelEvents, e)
						mu.Unlock()
						return true
					},
				},
				core.Scroll{
					Style: core.Style{Width: driver.Pt(280), Height: driver.Pt(100)},
					OnScroll: func(e core.ScrollEvent) {
						mu.Lock()
						vOffset = e.Offset
						mu.Unlock()
					},
					Children: []core.Node{core.View{Style: core.Style{Height: driver.Pt(1000)}}},
				},
				core.Scroll{
					Horizontal: true,
					Style:      core.Style{Width: driver.Pt(280), Height: driver.Pt(100)},
					OnScroll: func(e core.ScrollEvent) {
						mu.Lock()
						hOffset = e.Offset
						mu.Unlock()
					},
					Children: []core.Node{core.View{Style: core.Style{Width: driver.Pt(1000), Height: driver.Pt(100)}}},
				},
			},
		}
	}
	hwnd := startApp(t, "nsgo-precise-scroll", app, 300, 340)
	var ts *testSurface
	onMain(t, hwnd, func(w *window) { ts = &testSurface{w: w} })
	ts.Sync()

	// TouchpadScroll passes negated content deltas as the offset delta.
	if err := ts.Scroll(driver.Point{X: 100, Y: 50}, driver.Point{X: -40, Y: -60}); err != nil {
		t.Fatal(err)
	}
	ts.Sync()

	mu.Lock()
	gotWheel := append([]core.WheelEvent(nil), wheelEvents...)
	mu.Unlock()
	if len(gotWheel) < 3 {
		t.Fatalf("got %d wheel events, want GestureBegan, GestureChanged..., GestureEnded: %+v", len(gotWheel), gotWheel)
	}
	if gotWheel[0].Phase != core.GestureBegan || !gotWheel[0].Touchpad || gotWheel[0].Delta != (core.Point{}) {
		t.Fatalf("first wheel event = %+v, want GestureBegan Touchpad:true zero delta", gotWheel[0])
	}
	last := gotWheel[len(gotWheel)-1]
	if last.Phase != core.GestureEnded || !last.Touchpad || last.Delta != (core.Point{}) {
		t.Fatalf("last wheel event = %+v, want GestureEnded Touchpad:true zero delta", last)
	}
	var moved core.Point
	for i, ev := range gotWheel[1 : len(gotWheel)-1] {
		if ev.Phase != core.GestureChanged || !ev.Touchpad {
			t.Fatalf("middle wheel event[%d] = %+v, want GestureChanged Touchpad:true", i, ev)
		}
		moved.X += ev.Delta.X
		moved.Y += ev.Delta.Y
	}
	if math.Abs(float64(moved.X-40)) > 0.5 || math.Abs(float64(moved.Y-60)) > 0.5 {
		t.Fatalf("OnWheel moved %v, want {40 60}", moved)
	}

	if err := ts.Scroll(driver.Point{X: 100, Y: 160}, driver.Point{Y: 80}); err != nil {
		t.Fatal(err)
	}
	ts.Sync()
	mu.Lock()
	gotV := vOffset
	mu.Unlock()
	if math.Abs(float64(gotV.Y-80)) > 0.5 {
		t.Fatalf("vertical scroll offset = %v, want Y 80", gotV)
	}

	if err := ts.Scroll(driver.Point{X: 100, Y: 270}, driver.Point{X: 75}); err != nil {
		t.Fatal(err)
	}
	ts.Sync()
	mu.Lock()
	gotH := hOffset
	mu.Unlock()
	if math.Abs(float64(gotH.X-75)) > 0.5 {
		t.Fatalf("horizontal scroll offset = %v, want X 75", gotH)
	}
}

// TestTestHostKeyPositionsHoldTheirOwnSide holds Shift by its right-hand position and by name, with keys pressed between, and checks that GetKeyState reads each side of Shift down only while a key holding that side does: the right-hand position never holds the left-hand Shift, and Shift's name never the right-hand one. It then activates the French (AZERTY) layout on the window's thread, where the key at QWERTY's W position goes down as the layout's Z (#1242).
func TestTestHostKeyPositionsHoldTheirOwnSide(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	hwnd := startApp(t, "nsgo-key-positions", func(*core.Scope) core.Node { return core.View{Style: core.Style{FlexGrow: 1}} }, 200, 100)
	var ts *testSurface
	onMain(t, hwnd, func(w *window) { ts = &testSurface{w: w} })
	step := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	shifts := func(when string, left, right bool) {
		t.Helper()
		var l, r, either bool
		onMain(t, hwnd, func(*window) { l, r, either = keyDown(vkLShift), keyDown(vkRShift), keyDown(vkShift) })
		if l != left || r != right || either != (left || right) {
			t.Errorf("%s: GetKeyState reads the left, right and either Shift %v, %v, %v, want %v, %v, %v", when, l, r, either, left, right, left || right)
		}
	}
	step(ts.KeyCodeDown("ShiftRight", "shift"))
	shifts("ShiftRight held", false, true)
	step(ts.Key("a"))
	shifts("a pressed with ShiftRight held", false, true)
	step(ts.KeyCodeUp("ShiftRight", "shift"))
	shifts("ShiftRight up", false, false)
	step(ts.KeyDown("shift"))
	step(ts.KeyCodeDown("ShiftRight", "shift"))
	shifts("shift and ShiftRight held", true, true)
	step(ts.KeyUp("shift"))
	shifts("shift up, ShiftRight held", false, true)
	step(ts.Key("a"))
	shifts("a pressed with ShiftRight held", false, true)
	step(ts.KeyCodeUp("ShiftRight", "shift"))
	shifts("both up", false, false)

	n, _, _ := getKeyboardLayoutList.Call(0, 0)
	enabled := make([]uintptr, n)
	if n > 0 {
		n, _, _ = getKeyboardLayoutList.Call(n, uintptr(unsafe.Pointer(&enabled[0])))
		enabled = enabled[:n]
	}
	klid, err := syscall.UTF16PtrFromString("0000040C")
	if err != nil {
		t.Fatal(err)
	}
	const klfNoTellShell = 0x80
	french, _, _ := loadKeyboardLayoutW.Call(uintptr(unsafe.Pointer(klid)), klfNoTellShell)
	if french == 0 {
		t.Skip("Windows cannot load the French keyboard layout")
	}
	if !slices.Contains(enabled, french) {
		t.Cleanup(func() { unloadKeyboardLayout.Call(french) })
	}
	var previous uintptr
	onMain(t, hwnd, func(*window) { previous, _, _ = activateKeyboardLayout.Call(french, 0) })
	t.Cleanup(func() {
		onMain(t, hwnd, func(*window) { activateKeyboardLayout.Call(previous, 0) })
	})
	step(ts.KeyCodeDown("KeyW", "w"))
	var z, w bool
	onMain(t, hwnd, func(*window) { z, w = keyDown('Z'), keyDown('W') })
	step(ts.KeyCodeUp("KeyW", "w"))
	if !z || w {
		t.Errorf("on AZERTY, KeyW holds Z %v and W %v, want Z alone", z, w)
	}
}

// TestTestHostClosesTheAppAsTheTestEnds opens an app with a panel through the test host and runs the test's cleanups: the app's windows are destroyed and its thread ends, so no window of a finished test keeps painting with the graphics devices from its thread while the next test's app paints from another (a heap corruption on CI).
func TestTestHostClosesTheAppAsTheTestEnds(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	var cleanups []func()
	var mu sync.Mutex
	o := testhost.Options{
		Size:        driver.Size{Width: 300, Height: 200},
		Windows:     true,
		Environment: testhost.EnvironmentPin{Full: &driver.Environment{}},
		Cleanup: func(f func()) {
			mu.Lock()
			cleanups = append(cleanups, f)
			mu.Unlock()
		},
	}
	s, err := host{}.Open(core.AppRoot(func(cx *core.Scope) {
		cx.SetMainView(func(*core.Scope) core.Node { return core.View{Style: core.Style{FlexGrow: 1}} })
		cx.OpenPanel(core.PanelOptions{Width: 160, Height: 100}, func(*core.Scope) core.Node {
			return core.View{Style: core.Style{FlexGrow: 1}}
		}).Show()
	}), o)
	if err != nil {
		t.Fatal(err)
	}
	ts := s.(*testSurface)
	var hwnds []uintptr
	for deadline := time.Now().Add(5 * time.Second); len(hwnds) < 3 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		hwnds = nil
		ts.onMain(func() {
			for hwnd, w := range windows {
				if w == ts.w || w.appWindow() == ts.w {
					hwnds = append(hwnds, hwnd)
				}
			}
		})
	}
	if len(hwnds) < 3 {
		t.Fatalf("the app opened %d windows, want its own, the main window and the panel", len(hwnds))
	}
	mu.Lock()
	run := slices.Clone(cleanups)
	mu.Unlock()
	for _, r := range slices.Backward(run) {
		r()
	}
	select {
	case <-ts.w.closed:
	default:
		t.Fatal("the app's own window is still open after the test's cleanups")
	}
	for _, hwnd := range hwnds {
		if r, _, _ := isWindow.Call(hwnd); r != 0 {
			t.Errorf("window %#x is still open after the test's cleanups", hwnd)
		}
	}
}

// TestTestHostRunsTwoAppsOnOneThread opens two apps at once through the test host, as a desktop test may, and has each draw frame after frame from a goroutine of its own. The backend's windows, its graphics devices (one single-threaded Direct2D factory and the device context every frame draws with) and what is made on them are package state one thread owns: when each app ran on a thread of its own, the two drew with them at once and corrupted the heap, crashing in ID2D1DeviceContext::EndDraw. The test host now runs every app on one thread, so their frames take turns.
func TestTestHostRunsTwoAppsOnOneThread(t *testing.T) {
	if testing.Short() {
		t.Skip("opens windows")
	}
	open := func(label string) *testSurface {
		t.Helper()
		s, err := host{}.Open(func(*core.Scope) core.Node {
			return core.View{Style: core.Style{FlexGrow: 1}, Children: []core.Node{core.Text{Content: label}}}
		}, testhost.Options{
			Size:        driver.Size{Width: 240, Height: 160},
			Environment: testhost.EnvironmentPin{Full: &driver.Environment{}},
			Cleanup:     t.Cleanup,
		})
		if err != nil {
			t.Fatal(err)
		}
		return s.(*testSurface)
	}
	apps := []*testSurface{open("first"), open("second")}
	var threads []uintptr
	for _, s := range apps {
		s.onMain(func() {
			id, _, _ := getWindowThreadProcessID.Call(s.w.hwnd, 0)
			threads = append(threads, id)
		})
	}
	if threads[0] == 0 || threads[0] != threads[1] {
		t.Fatalf("the apps' windows run on threads %v, want one thread for both", threads)
	}
	frames := make([]int, len(apps))
	deadline := time.Now().Add(2 * time.Second)
	var wg sync.WaitGroup
	for i, s := range apps {
		wg.Go(func() {
			for time.Now().Before(deadline) {
				s.onMain(func() {
					s.w.damage.whole = true
					s.w.frame()
				})
				frames[i]++
			}
		})
	}
	wg.Wait()
	for i, n := range frames {
		if n < 10 {
			t.Errorf("app %d drew %d frames in 2s", i, n)
		}
	}
}

// TestAlertFieldComposes has the system's input method compose in an alert's field: Return and a press on a button first commit what it composes, which is in the answer.
func TestAlertFieldComposes(t *testing.T) {
	const title = "nsgo-alert-ime"
	hwnd := startAlertField(t, title, core.AlertInput{Value: "去"})
	var ts *testSurface
	var before uintptr
	onMain(t, hwnd, func(w *window) {
		ts = &testSurface{w: w}
		before, _, _ = activeKeyboardLayout.Call(0)
	})
	defer onMain(t, hwnd, func(w *window) { activateKeyboardLayout.Call(before, 0) })
	compose := func(text string) {
		t.Helper()
		if err := ts.Compose(text); errors.Is(err, testhost.ErrNoInputMethod) && !testhost.RequireInputMethod() {
			t.Skip(err)
		} else if err != nil {
			t.Fatal(err)
		}
		waitForAlert(t, hwnd, "the field composes nothing", func(w *window) bool { return w.alertField().isComposing() })
	}
	compose("旅行")
	onMain(t, hwnd, func(w *window) {
		w.alertKey(vkReturn, false, false, false)
		if w.alert == nil {
			t.Fatal("the Return that commits a composition answered the alert")
		}
	})
	waitForAlertText(t, hwnd, "去旅行")
	compose("吧")
	onMain(t, hwnd, func(w *window) { w.chooseAlert(2) })
	waitForTitle(t, hwnd, title+"|2 去旅行吧", 5*time.Second)
}

// TestTestHostHoldsAButtonAsAnotherProgramComesForward sends a test window what Windows does as another program comes to the front between a button's press and release, as one tested beside it may: the button comes up once, with its aux click (#7751).
func TestTestHostHoldsAButtonAsAnotherProgramComesForward(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	var log heard
	test := &testOpen{ready: make(chan *window, 1), options: testhost.Options{Environment: testhost.EnvironmentPin{Full: &driver.Environment{}}}}
	hwnd := startAppWith(t, func(*core.Scope) core.Node {
		return core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)},
			OnMouseUp:  func(core.MouseButtonEvent) { log.add("up") },
			OnAuxClick: func(core.AuxClickEvent) { log.add("aux") }}
	}, Options{Title: "nsgo-held-button", Width: 320, Height: 240, test: test})
	windows[hwnd].engine.Sync()
	ts := &testSurface{w: windows[hwnd], test: test}
	at := driver.Point{X: 60, Y: 50}
	if err := ts.MouseDown(at, driver.MouseButtonForward, driver.Modifiers{}); err != nil {
		t.Fatal(err)
	}
	onMain(t, hwnd, func(*window) {
		sendMessage.Call(hwnd, wmCaptureChanged, 0, 0)
		sendMessage.Call(hwnd, wmKillFocus, 0, 0)
	})
	if err := ts.MouseUp(at, driver.MouseButtonForward, driver.Modifiers{}); err != nil {
		t.Fatal(err)
	}
	ts.Sync()
	if got, want := log.take(), []string{"up", "aux"}; !slices.Equal(got, want) {
		t.Errorf("heard %v, want %v", got, want)
	}
}
