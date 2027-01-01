//go:build darwin && !ios

package macos

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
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
	cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		t.Fatal(err)
	}
	purego.RegisterLibFunc(&cgEvent, cg, "CGEventCreateKeyboardEvent")
	purego.RegisterLibFunc(&setFlags, cg, "CGEventSetFlags")

	const title = "nsgo-context-menu-key"
	var log []string // only the app's goroutine writes it, and the main one reads it between Syncs
	add := func(format string, args ...any) { log = append(log, fmt.Sprintf(format, args...)) }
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
		press := func(code uint16, flags uint, repeats int) {
			main(func() {
				for i := range repeats + 1 {
					for _, down := range []bool{true, false} {
						if !down && i < repeats {
							continue
						}
						e := cgEvent(0, code, down)
						setFlags(e, uint64(flags))
						if i > 0 && down {
							var setInt func(event objc.ID, field uint32, v int64)
							purego.RegisterLibFunc(&setInt, cg, "CGEventSetIntegerValueField")
							setInt(e, 8, 1) // kCGKeyboardEventAutorepeat
						}
						nsApp().Send(sel("postEvent:atStart:"), objc.ID(apple.Class("NSEvent")).Send(sel("eventWithCGEvent:"), e), false)
						apple.Release(uintptr(e))
					}
				}
			})
		}
		focus := func(r *core.Ref) func() {
			return func() {
				var before objc.ID
				main(func() { before = live.firstResponder() })
				scope.Post(r.Focus)
				until("the focus moving", func() bool { return live.firstResponder() != before })
			}
		}
		// showMenu asks a view, or a node of the canvas, for its menu as VoiceOver does, and notes in refused one that does not offer it.
		var refused string
		showMenu := func(id string, refused *string) func() {
			return func() {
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
			}
		}
		menuKey := func() { press(36, flagControl, 0) }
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
			if err := until("activation", func() bool {
				activateApp()
				live.window.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))
				return objc.Send[bool](nsApp(), sel("isActive")) && objc.Send[bool](live.window, sel("isKeyWindow"))
			}); err != nil {
				return errNoSession{err}
			}
			for _, s := range []struct {
				name string
				do   func()
				want string
			}{
				{"focus a plain view", focus(&plain), ""},
				{"Control+Return", menuKey, "outer 1,29 key true"},
				{"Control+Return held", func() { press(36, flagControl, 3) }, "outer 1,29 key true"},
				{"Return alone", func() { press(36, 0, 0) }, ""},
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
				{"Escape", func() { press(53, 0, 0) }, "own focus"},
				{"Control+Return again", menuKey, "own blur"},
				{"Return on the first item", func() { press(36, 0, 0) }, "one own focus"},
				{"focus the plain view again", focus(&plain), "own blur"},
				{"AXShowMenu on an unfocused text", showMenu("text", &refused), "outer 1,179 key true"},
				{"AXShowMenu on a button", showMenu("button", &refused), "outer 1,59 key true"},
				{"AXShowMenu on a canvas's node", showMenu("bar", &refused), "outer 41,199 key true"},
				{"bind Control+Return", func() { scope.Post(func() { bound.Set(true) }) }, ""},
				{"Control+Return bound", menuKey, "binding"},
			} {
				main(func() { log = nil })
				s.do()
				var got string
				until(s.name, func() bool { live.engine.Sync(); got = strings.Join(log, " "); return got == s.want })
				time.Sleep(200 * time.Millisecond) // for anything beyond it
				main(func() { live.engine.Sync(); got = strings.Join(log, " ") })
				if refused != "" {
					return fmt.Errorf("%s offers no menu", refused)
				}
				if got != s.want {
					return fmt.Errorf("%s: heard %q, want %q", s.name, got, s.want)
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
