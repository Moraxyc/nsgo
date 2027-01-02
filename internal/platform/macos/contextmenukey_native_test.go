//go:build darwin && !ios

package macos

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/objcblock"
)

// TestContextMenuKey posts Control+Return, as the window server gives it, to views and fields with the focus: AppKit asks the first responder for its context menu, the nearest view around it that listens hears it once per press, and only when nothing else took the key (#5752). Run owns AppKit's process lifetime, so the test gets a process of its own.
func TestContextMenuKey(t *testing.T) {
	if os.Getenv("NSGO_TEST_CONTEXT_MENU_KEY_PROCESS") != t.Name() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), "NSGO_TEST_CONTEXT_MENU_KEY_PROCESS="+t.Name(), "HOME="+t.TempDir())
		out, err := cmd.CombinedOutput()
		if strings.Contains(string(out), "--- SKIP") {
			t.Skipf("%s", out)
		}
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	loadAppKit()
	if !objc.Send[bool](objc.ID(apple.Class("NSView")), sel("instancesRespondToSelector:"), selShowContextMenu) {
		t.Skip("AppKit asks for context menus by key from macOS 15")
	}
	var cgEvent func(source uintptr, code uint16, down bool) objc.ID
	var setFlags func(event objc.ID, flags uint64)
	var setInt func(event objc.ID, field uint32, v int64)
	cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		t.Fatal(err)
	}
	purego.RegisterLibFunc(&cgEvent, cg, "CGEventCreateKeyboardEvent")
	purego.RegisterLibFunc(&setFlags, cg, "CGEventSetFlags")
	purego.RegisterLibFunc(&setInt, cg, "CGEventSetIntegerValueField")

	const title = "nsgo-context-menu-key"
	var logMu sync.Mutex
	var log []string
	add := func(format string, args ...any) {
		logMu.Lock()
		log = append(log, fmt.Sprintf(format, args...))
		logMu.Unlock()
	}
	clearLog := func() {
		logMu.Lock()
		log = nil
		logMu.Unlock()
	}
	joinedLog := func() string {
		logMu.Lock()
		defer logMu.Unlock()
		return strings.Join(log, " ")
	}
	var plain, button, hears, field, lines, own core.Ref
	var scope *core.Scope
	var bound *core.Signal[bool]
	app := func(cx *core.Scope) core.Node {
		scope = cx
		bound = core.NewSignal(cx, false)
		row := core.Style{Width: core.Pt(120), Height: core.Pt(30)}
		focusable := func() bool { return true }
		menu := func(name string) func(core.ContextMenuEvent) {
			return func(e core.ContextMenuEvent) { add("%s key %v ctrl %v", name, e.Keyboard, e.Modifiers.Control) }
		}
		return core.View{Children: []core.Node{
			core.Dynamic(func(cx *core.Scope) core.Node {
				if bound.Get() {
					cx.OnKey("ctrl+enter", func() { add("binding") })
				}
				return nil
			}),
			core.View{OnContextMenu: func(e core.ContextMenuEvent) {
				add("outer %v,%v key %v", e.PagePosition.X, e.PagePosition.Y, e.Keyboard)
			}, Children: []core.Node{
				core.View{Ref: &plain, Focusable: focusable, Style: row},
				core.View{Ref: &button, TestID: "button", OnPress: func(core.PressEvent) { add("press") }, Style: row},
				core.View{Ref: &hears, Focusable: focusable, Style: row, OnKeyDown: func(e core.KeyEvent) bool {
					if e.Key == "enter" {
						add("view")
						return true
					}
					return false
				}},
				core.Input{Ref: &field, DefaultValue: "one", Style: row, OnContextMenu: menu("field"), OnSubmit: func(string) { add("submit") }},
				core.Input{Ref: &lines, DefaultValue: "two", Multiline: true, Style: row, OnContextMenu: menu("lines"), OnChange: func(s string) { add("input %q", s) }},
				core.Text{TestID: "text", Content: "Title", Style: row},
				core.Canvas{Style: row, Draw: func(d *core.Drawing, _ core.Size) {
					d.Node(core.CanvasNode{ID: "bar", TestID: "bar", Role: core.RoleImage, Label: "Bar", Bounds: core.Bounds{Origin: core.Point{X: 40, Y: 10}, Size: core.Size{Width: 20, Height: 10}}})
				}},
			}},
			base.ContextMenu{
				Trigger: core.View{Ref: &own, Focusable: focusable, Style: row,
					OnFocus: func() { add("own focus") }, OnBlur: func() { add("own blur") }},
				Children: []core.Node{base.MenuItem{Children: []core.Node{core.Text{Content: "One"}}, OnSelect: func() { add("one") }}},
			},
		}}
	}
	done := make(chan error, 1)
	go func() {
		var live *surface
		main := func(fn func()) {
			barrier := make(chan struct{})
			apple.OnMain(func() { defer close(barrier); fn() })
			<-barrier
		}
		until := func(what string, ok func() bool) error {
			for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
				var is bool
				main(func() { is = ok() })
				if is {
					return nil
				}
			}
			return fmt.Errorf("%s did not happen within 5s", what)
		}
		isKey := func() bool {
			return objc.Send[bool](nsApp(), sel("isActive")) && live.owns(nsApp().Send(sel("keyWindow")))
		}
		activate := func() error {
			return until("activation", func() bool {
				if isKey() {
					return true
				}
				activateApp()
				live.window.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))
				return isKey()
			})
		}
		windowState := func() string {
			var state string
			main(func() {
				app := nsApp()
				keyWin := app.Send(sel("keyWindow"))
				fr := live.firstResponder()
				frClass := "<nil>"
				if fr != 0 {
					frClass = apple.GoString(fr.Send(sel("className")))
				}
				state = fmt.Sprintf("active=%v isKey=%v appKey==win:%v firstResponder=%s",
					objc.Send[bool](app, sel("isActive")),
					objc.Send[bool](live.window, sel("isKeyWindow")),
					keyWin == live.window, frClass)
			})
			return state
		}
		// A CGEvent-backed NSEvent carries no windowNumber, so AppKit drops it
		// when another process in the same desktop session steals activation
		// before NSApplication dequeues the keyDown (#7709). Track our posted
		// keyDown and a trailing ApplicationDefined marker through a local
		// monitor so press can re-activate and retry only when AppKit actually
		// saw the window inactive at delivery time.
		const markerSubtype = int16(0x4e53)
		var (
			pending      bool
			pendingCode  uint16
			sawFirstDown bool
			firstDownKey bool
			markerSeq    int
			markerWait   chan struct{}
		)
		installMonitor := func() func() {
			const (
				typeKeyDown    = 10
				typeAppDefined = 15
				maskKeyDown    = 1 << typeKeyDown
				maskAppDefined = 1 << typeAppDefined
			)
			var mon objc.ID
			main(func() {
				h := objcblock.New(func(_ objc.Block, event objc.ID) objc.ID {
					switch objc.Send[uint](event, sel("type")) {
					case typeKeyDown:
						if pending && !sawFirstDown &&
							objc.Send[uint16](event, sel("keyCode")) == pendingCode &&
							!objc.Send[bool](event, sel("isARepeat")) {
							sawFirstDown = true
							firstDownKey = isKey()
						}
					case typeAppDefined:
						if markerWait != nil &&
							objc.Send[int16](event, sel("subtype")) == markerSubtype &&
							objc.Send[int](event, sel("data1")) == markerSeq {
							close(markerWait)
							markerWait = nil
							return 0
						}
					}
					return event
				})
				nsEvent := objc.ID(apple.Class("NSEvent"))
				mon = nsEvent.Send(sel("addLocalMonitorForEventsMatchingMask:handler:"), uint64(maskKeyDown|maskAppDefined), h).Send(sel("retain"))
				h.Release()
			})
			return func() {
				main(func() {
					if mon != 0 {
						objc.ID(apple.Class("NSEvent")).Send(sel("removeMonitor:"), mon)
						mon.Send(selRelease)
						mon = 0
					}
				})
			}
		}
		press := func(code uint16, flags uint, repeats int) error {
			const typeAppDefined = 15
			deadline := time.Now().Add(10 * time.Second)
			for {
				if err := activate(); err != nil {
					return err
				}
				var (
					posted  bool
					markerC chan struct{}
				)
				main(func() {
					if !isKey() {
						return
					}
					pending = true
					pendingCode = code
					sawFirstDown = false
					firstDownKey = false
					markerSeq++
					markerC = make(chan struct{})
					markerWait = markerC
					for i := range repeats + 1 {
						for _, down := range []bool{true, false} {
							if !down && i < repeats {
								continue
							}
							e := cgEvent(0, code, down)
							setFlags(e, uint64(flags))
							if i > 0 && down {
								setInt(e, 8, 1) // kCGKeyboardEventAutorepeat
							}
							nsApp().Send(sel("postEvent:atStart:"), objc.ID(apple.Class("NSEvent")).Send(sel("eventWithCGEvent:"), e), false)
							apple.Release(uintptr(e))
						}
					}
					marker := objc.ID(apple.Class("NSEvent")).Send(
						sel("otherEventWithType:location:modifierFlags:timestamp:windowNumber:context:subtype:data1:data2:"),
						uint(typeAppDefined), apple.CGPoint{}, uint(0), float64(0),
						objc.Send[int](live.window, sel("windowNumber")), objc.ID(0),
						markerSubtype, markerSeq, 0)
					nsApp().Send(sel("postEvent:atStart:"), marker, false)
					posted = true
				})
				if !posted {
					if time.Now().After(deadline) {
						return fmt.Errorf("window lost key status before posting key %d (%s)", code, windowState())
					}
					time.Sleep(20 * time.Millisecond)
					continue
				}
				select {
				case <-markerC:
				case <-time.After(5 * time.Second):
					main(func() {
						pending = false
						markerWait = nil
					})
					return fmt.Errorf("AppKit did not drain key %d within 5s (%s)", code, windowState())
				}
				var dropped bool
				main(func() {
					pending = false
					live.engine.Sync()
					dropped = sawFirstDown && !firstDownKey && joinedLog() == ""
				})
				if !dropped {
					return nil
				}
				if time.Now().After(deadline) {
					return fmt.Errorf("window lost key status while delivering key %d (%s)", code, windowState())
				}
				time.Sleep(20 * time.Millisecond)
			}
		}
		focus := func(r *core.Ref) func() error {
			return func() error {
				var before objc.ID
				main(func() { before = live.firstResponder() })
				scope.Post(r.Focus)
				return until("the focus moving", func() bool { return live.firstResponder() != before })
			}
		}
		// showMenu asks a view, or a node of the canvas, for its menu as VoiceOver does, and notes in refused one that does not offer it.
		var refused string
		showMenu := func(id string, refused *string) func() error {
			return func() error {
				main(func() {
					var e objc.ID
					for _, v := range live.views {
						if v == nil {
							continue
						}
						if v.viewProps().TestID == id {
							e = v.native
						}
						for _, n := range v.axNodes {
							if axNodes[n].node.TestID == id {
								e = n
							}
						}
					}
					if e == 0 || !objc.Send[bool](e, sel("isAccessibilitySelectorAllowed:"), selAccessibilityShowMenu) || !objc.Send[bool](e, selAccessibilityShowMenu) {
						*refused = id
					}
				})
				return nil
			}
		}
		menuKey := func() error { return press(36, flagControl, 0) }
		check := func() error {
			if err := until("the window", func() bool {
				for s := range surfaces {
					if s.window != 0 && apple.GoString(s.window.Send(sel("title"))) == title {
						live = s
					}
				}
				return live != nil
			}); err != nil {
				return err
			}
			if err := activate(); err != nil {
				return errNoSession{err}
			}
			removeMonitor := installMonitor()
			defer removeMonitor()
			for _, s := range []struct {
				name string
				do   func() error
				want string
			}{
				{"focus a plain view", focus(&plain), ""},
				{"Control+Return", menuKey, "outer 1,29 key true"},
				{"Control+Return held", func() error { return press(36, flagControl, 3) }, "outer 1,29 key true"},
				{"Return alone", func() error { return press(36, 0, 0) }, ""},
				{"focus a button", focus(&button), ""},
				{"Control+Return on it", menuKey, "press"},
				{"focus a view that takes Return", focus(&hears), ""},
				{"Control+Return there", menuKey, "view"},
				{"focus a field", focus(&field), ""},
				{"Control+Return in it", menuKey, "field key true ctrl true"},
				{"focus a multiline field", focus(&lines), ""},
				{"Control+Return in that", menuKey, "lines key true ctrl true"},
				{"focus a view with a drawn menu", focus(&own), "own focus"},
				{"Control+Return opens it", menuKey, "own blur"},
				{"Escape", func() error { return press(53, 0, 0) }, "own focus"},
				{"Control+Return again", menuKey, "own blur"},
				{"Return on the first item", func() error { return press(36, 0, 0) }, "one own focus"},
				{"focus the plain view again", focus(&plain), "own blur"},
				{"AXShowMenu on an unfocused text", showMenu("text", &refused), "outer 1,179 key true"},
				{"AXShowMenu on a button", showMenu("button", &refused), "outer 1,59 key true"},
				{"AXShowMenu on a canvas's node", showMenu("bar", &refused), "outer 41,199 key true"},
				{"bind Control+Return", func() error { scope.Post(func() { bound.Set(true) }); return nil }, ""},
				{"Control+Return bound", menuKey, "binding"},
			} {
				clearLog()
				if err := s.do(); err != nil {
					return fmt.Errorf("%s: %w", s.name, err)
				}
				var got string
				until(s.name, func() bool { live.engine.Sync(); got = joinedLog(); return got == s.want })
				time.Sleep(200 * time.Millisecond) // for anything beyond it
				main(func() { live.engine.Sync(); got = joinedLog() })
				if refused != "" {
					return fmt.Errorf("%s offers no menu", refused)
				}
				if got != s.want {
					return fmt.Errorf("%s: heard %q, want %q (%s)", s.name, got, s.want, windowState())
				}
			}
			return nil
		}
		done <- check()
		main(finish)
	}()
	onMain(func() {
		Run(core.AppRoot(func(cx *core.Scope) { cx.SetMainView(app) }), Options{Title: title, Width: 300, Height: 300})
	})
	if err := <-done; err != nil {
		if _, ok := err.(errNoSession); ok {
			t.Skip(err)
		}
		t.Fatal(err)
	}
}

// errNoSession is a test's window that could not take the keyboard, as in a session with no active desktop.
type errNoSession struct{ error }
