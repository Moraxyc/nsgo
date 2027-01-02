//go:build darwin && !ios

package macos

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// TestPopupMenuEditsItsOwnWindow opens a context menu over a field while another window, whose field is focused too, is key: Cut and Copy follow the selection of the menu's own window and Cut leaves the key window's text alone, with an OnSelect and without, while the menu bar's items keep to the key window (#6950). So do Close, Minimize, Zoom and Toggle Full Screen by what the menu's own window allows (#6994). The menu does not show: trackMenu validates and chooses its items in its place. Run owns AppKit's process lifetime, so the test gets a process of its own.
func TestPopupMenuEditsItsOwnWindow(t *testing.T) {
	if os.Getenv("NSGO_TEST_POPUP_ROLE_PROCESS") != t.Name() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), "NSGO_TEST_POPUP_ROLE_PROCESS="+t.Name(), "HOME="+t.TempDir())
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	const title, otherTitle = "nsgo-popup-key", "nsgo-popup-other"
	window := func(text string) func(*core.Scope) core.Node {
		return func(cx *core.Scope) core.Node {
			var field core.Ref
			cx.OnKeyWith("mod+f", core.KeyOptions{When: core.KeyAlways}, field.Focus)
			return core.View{Style: core.Style{Width: core.Pt(200), Height: core.Pt(100)}, Children: []core.Node{
				core.Input{Ref: &field, DefaultValue: text, Style: core.Style{Height: core.Pt(30)}},
			}}
		}
	}
	main := func(fn func()) {
		done := make(chan struct{})
		apple.OnMain(func() {
			defer close(done)
			fn()
		})
		<-done
	}
	// waitFor polls ready on the main thread.
	waitFor := func(what string, ready func() bool) error {
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			var ok bool
			if main(func() { ok = ready() }); ok {
				return nil
			}
		}
		return fmt.Errorf("want %s", what)
	}
	editor := func(s *surface) objc.ID { return s.window.Send(sel("firstResponder")) }
	setText := func(s *surface, text string, selected apple.NSRange) {
		editor(s).Send(sel("setString:"), apple.NSString(text))
		editor(s).Send(sel("setSelectedRange:"), selected)
	}
	text := func(s *surface) string { return apple.GoString(editor(s).Send(sel("string"))) }
	enabled := func(menu objc.ID, i int) bool {
		menu.Send(sel("update"))
		return objc.Send[bool](menu.Send(selItemAtIndex, i), sel("isEnabled"))
	}

	// choose sends an item's action as AppKit does.
	choose := func(menu objc.ID, i int) bool {
		it := menu.Send(selItemAtIndex, i)
		return objc.Send[bool](nsApp(), sel("sendAction:to:from:"), objc.Send[objc.SEL](it, sel("action")), it.Send(sel("target")), it)
	}

	check := func(id uint32) error {
		var key, other *surface
		if err := waitFor("both windows", func() bool {
			for s := range surfaces {
				if s.window == 0 || s.closed {
					continue
				}
				switch apple.GoString(s.window.Send(sel("title"))) {
				case title:
					key = s
				case otherTitle:
					other = s
				}
			}
			return key != nil && other != nil
		}); err != nil {
			return err
		}
		if err := waitFor("a focused field in both windows", func() bool {
			for _, s := range []*surface{key, other} {
				if objc.Send[bool](editor(s), sel("isKindOfClass:"), apple.Class("NSText")) {
					continue
				}
				for _, b := range s.keys {
					s.engine.Dispatch(driver.Event{Kind: driver.EventKey, Count: b.ID})
				}
				return false
			}
			return true
		}); err != nil {
			return err
		}
		all, none := apple.NSRange{Length: 3}, apple.NSRange{}
		edit := []driver.MenuEntry{{Role: driver.MenuCut, ID: id}, {Role: driver.MenuCopy, ID: id * 2}}
		var err error
		checked := make(chan struct{})
		main(func() {
			appKeyWindow = func() objc.ID { return key.window }
			key.window.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))
			key.ensureMenuTarget()
			trackMenu = func(menu objc.ID, _ apple.CGPoint, _ objc.ID) {
				defer close(checked)
				bar := key.submenu("", []driver.MenuEntry{{Role: driver.MenuCut, ID: 71}})
				defer bar.Send(selRelease)
				more := menu.Send(selItemAtIndex, 2).Send(sel("submenu"))
				for _, inOther := range []bool{true, false} {
					setText(key, "hello", none)
					setText(other, "world", all)
					if !inOther {
						setText(key, "hello", all)
						setText(other, "world", none)
					}
					for name, got := range map[string]bool{"Cut": enabled(menu, 0), "Copy": enabled(menu, 1), "a submenu's Cut": enabled(more, 0)} {
						if got != inOther {
							err = fmt.Errorf("%s enabled = %v with a selection in the menu's window %v and in the key window %v", name, got, inOther, !inOther)
							return
						}
					}
					if got := enabled(bar, 0); got == inOther {
						err = fmt.Errorf("the menu bar's Cut enabled = %v with a selection in the key window %v", got, !inOther)
						return
					}
				}
				for name, m := range map[string]objc.ID{"Cut": menu, "a submenu's Cut": more} {
					setText(key, "hello", all)
					setText(other, "world", all)
					sent := choose(m, 0)
					if k, o := text(key), text(other); k != "hello" || o != "ld" {
						err = fmt.Errorf("%s (sent %v) left %q in the key window and %q in the menu's, want %q and %q", name, sent, k, o, "hello", "ld")
						return
					}
				}
				const allowed = 1<<1 | 1<<2 | 1<<3 // closable, miniaturizable, resizable
				window := menu.Send(selItemAtIndex, 3).Send(sel("submenu"))
				for _, inOther := range []bool{true, false} {
					without := key.window
					if !inOther {
						without = other.window
					}
					style := objc.Send[uint](without, selStyleMask)
					without.Send(sel("setStyleMask:"), style&^allowed)
					for i, name := range []string{"Close", "Minimize", "Zoom"} {
						if got := enabled(window, i); got != inOther {
							err = fmt.Errorf("%s enabled = %v, allowed by the menu's window %v and by the key window %v", name, got, inOther, !inOther)
						}
					}
					without.Send(sel("setStyleMask:"), style)
				}
				if err != nil {
					return
				}
				appKeyWindow = func() objc.ID { return 0 }
				if !enabled(window, 3) {
					err = fmt.Errorf("Toggle Full Screen is disabled while no window is key")
					return
				}
				appKeyWindow = func() objc.ID { return key.window }
				setText(other, "world", all)
				choose(bar, 0)
				if k, o := text(key), text(other); k != "lo" || o != "world" {
					err = fmt.Errorf("the menu bar's Cut left %q in the key window and %q in the other, want %q and %q", k, o, "lo", "world")
				}
			}
			other.popupMenu(append(edit, driver.MenuEntry{Label: "More", Items: edit}, driver.MenuEntry{Label: "Window", Items: []driver.MenuEntry{
				{Role: driver.MenuClose}, {Role: driver.MenuMinimize}, {Role: driver.MenuZoom}, {Role: driver.MenuToggleFullScreen},
			}}), driver.Point{}, driver.Bounds{}, 1)
		})
		select {
		case <-checked:
		case <-time.After(5 * time.Second):
			return fmt.Errorf("the menu did not open")
		}
		main(func() {}) // showPopup has returned
		return err
	}
	done := make(chan error, 1)
	go func() {
		err := check(7)
		if err == nil {
			if err = check(0); err != nil {
				err = fmt.Errorf("with no OnSelect: %w", err)
			}
		} else {
			err = fmt.Errorf("with an OnSelect: %w", err)
		}
		done <- err
		apple.OnMain(finish)
	}()
	onMain(func() {
		Run(core.AppRoot(func(cx *core.Scope) {
			cx.SetMainView(window("hello"))
			cx.OpenWindow(core.WindowOptions{Title: otherTitle, Width: 200, Height: 100}, window("world"))
		}), Options{Title: title, Width: 200, Height: 100})
	})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
