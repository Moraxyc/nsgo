//go:build darwin && !ios

package macos

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// TestOverlayPanelFocusReportedToAccessibility checks that moving keyboard
// focus inside a popover, menu or submenu overlay panel makes the panel key
// (sharing its owner's key appearance), reports each focused control as
// AppKit's accessibilityFocusedUIElement with isAccessibilityFocused=true
// (rather than leaving focus on the owner window or trigger), preserves owner
// held keys across the key handoff, and restores key status and accessibility
// focus when the popup closes or blurs (#7846).
func TestOverlayPanelFocusReportedToAccessibility(t *testing.T) {
	// Activating the app and querying native accessibility mutates process-wide
	// AppKit state, so run in an isolated subprocess.
	if os.Getenv("NSGO_TEST_OVERLAY_ACCESS_PROCESS") != t.Name() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), "NSGO_TEST_OVERLAY_ACCESS_PROCESS="+t.Name(), "HOME="+t.TempDir())
		if out, err := cmd.CombinedOutput(); err != nil || !bytes.Contains(out, []byte("\n--- PASS: "+t.Name())) {
			t.Fatalf("overlay accessibility focus test failed (%v):\n%s", err, out)
		}
		return
	}
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))

		app := nsApp()
		app.Send(sel("setActivationPolicy:"), policyRegular)
		app.Send(sel("finishLaunching"))
		app.Send(sel("activateIgnoringOtherApps:"), true)

		window := objc.ID(classWindow).Send(selAlloc).Send(
			sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(200, 320, 420, 260), uint(styleTitled|styleClosable|styleResizable), uint(2), false,
		)
		window.Send(sel("setReleasedWhenClosed:"), false)
		window.Send(sel("setAutorecalculatesKeyViewLoop:"), true)
		defer func() {
			window.Send(sel("close"))
			window.Send(selRelease)
		}()

		ev := NewView(func(cx *core.Scope) core.Node {
			button := func(id, label string) core.Node {
				return core.View{
					TestID: id, Role: core.RoleButton, Label: label,
					OnPress: func(core.PressEvent) {},
					Style:   core.Style{Width: core.Pt(120), Height: core.Pt(26)},
					Children: []core.Node{
						core.Text{Content: label},
					},
				}
			}
			menuItem := func(id, label string) core.Node {
				return base.MenuItem{
					TestID: id, Label: label,
					Style:    core.Style{Width: core.Pt(140), Height: core.Pt(26)},
					Children: []core.Node{core.Text{Content: label}},
				}
			}
			return core.VStack(core.Style{Width: core.Pct(100), Height: core.Pct(100), Padding: core.All(24), Gap: 12},
				base.Popover{
					TestID:     "pop-trigger",
					Label:      "Open",
					Style:      core.Style{Width: core.Pt(100), Height: core.Pt(28)},
					PopupStyle: core.Style{Width: core.Pt(160), Padding: core.All(8), Gap: 4, Background: core.RGB(0xffffff)},
					Trigger:    core.Text{Content: "Open"},
					Children: []core.Node{
						button("pop-one", "One"),
						button("pop-two", "Two"),
						button("pop-three", "Three"),
					},
				},
				base.Menu{
					TestID:     "menu-trigger",
					Label:      "Menu",
					Style:      core.Style{Width: core.Pt(100), Height: core.Pt(28)},
					PopupStyle: core.Style{Width: core.Pt(160), Padding: core.All(4), Gap: 2, Background: core.RGB(0xffffff)},
					Trigger:    core.Text{Content: "Menu"},
					Children: []core.Node{
						menuItem("menu-alpha", "Alpha"),
						menuItem("menu-beta", "Beta"),
						base.Submenu{
							TestID:     "menu-more",
							Label:      "More",
							Style:      core.Style{Width: core.Pt(140), Height: core.Pt(26)},
							PopupStyle: core.Style{Width: core.Pt(140), Padding: core.All(4), Gap: 2, Background: core.RGB(0xffffff)},
							Trigger:    core.Text{Content: "More"},
							Children: []core.Node{
								menuItem("sub-one", "Sub One"),
								menuItem("sub-two", "Sub Two"),
							},
						},
					},
				},
			)
		}, Options{Width: 420, Height: 260})
		defer ev.Close()
		window.Send(sel("setContentView:"), objc.ID(ev.Handle()))
		window.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))
		activeKey := pumpAppUntil(func() bool {
			return objc.Send[bool](app, sel("isActive")) && objc.Send[bool](window, sel("isKeyWindow"))
		}, 2*time.Second)

		find := func(id string) *view {
			for _, v := range ev.s.views {
				if v != nil && v.viewProps().TestID == id {
					return v
				}
			}
			return nil
		}
		if !pumpAppUntil(func() bool {
			return ev.s.overlayAreaSent && find("pop-trigger") != nil && find("menu-trigger") != nil
		}, 3*time.Second) {
			t.Fatal("triggers or overlay area did not become ready")
		}

		sendKey := func(code uint16, chars string) {
			w := ev.s.focusWindow()
			if w == 0 {
				w = window
			}
			wn := objc.Send[int](w, sel("windowNumber"))
			down := apple.KeyEvent(evKeyDown, 0, uptime(), wn, chars, chars, false, code)
			up := apple.KeyEvent(evKeyUp, 0, uptime(), wn, chars, chars, false, code)
			if e := ev.s.filter(down); e != 0 {
				if r := ev.s.firstResponder(); r != 0 {
					r.Send(sel("keyDown:"), e)
				}
			}
			if e := ev.s.filter(up); e != 0 {
				if r := ev.s.firstResponder(); r != 0 {
					r.Send(sel("keyUp:"), e)
				}
			}
			pumpAppUntil(func() bool { return false }, 80*time.Millisecond)
		}

		checkAXFocus := func(step string, want *view, wantPanel *overlayPanel) {
			t.Helper()
			if wantPanel != nil {
				if !wantPanel.focused {
					t.Fatalf("%s: overlayPanel.focused = false, want true", step)
				}
				if activeKey && !objc.Send[bool](wantPanel.panel, sel("isKeyWindow")) {
					t.Fatalf("%s: overlayPanel.isKeyWindow = false, want true", step)
				}
				if got := wantPanel.panel.Send(sel("accessibilityFocusedUIElement")); got != want.native {
					t.Fatalf("%s: panel.accessibilityFocusedUIElement = %#x, want %#x (%s)", step, got, want.native, want.viewProps().TestID)
				}
			} else if activeKey && !objc.Send[bool](window, sel("isKeyWindow")) {
				t.Fatalf("%s: owner window.isKeyWindow = false, want true", step)
			}
			if got := window.Send(sel("accessibilityFocusedUIElement")); got != want.native {
				t.Fatalf("%s: window.accessibilityFocusedUIElement = %#x, want %#x (%s)", step, got, want.native, want.viewProps().TestID)
			}
			if activeKey {
				if got := app.Send(sel("accessibilityFocusedUIElement")); got != want.native {
					t.Fatalf("%s: NSApp.accessibilityFocusedUIElement = %#x, want %#x (%s)", step, got, want.native, want.viewProps().TestID)
				}
				if !objc.Send[bool](want.native, sel("isAccessibilityFocused")) {
					t.Fatalf("%s: %s.isAccessibilityFocused = false, want true", step, want.viewProps().TestID)
				}
			}
		}

		// 1. Popover: focus trigger, open with Space, Tab through One -> Two -> Three, blur, close with Escape.
		popTrigger := find("pop-trigger")
		popTrigger.focus()
		checkAXFocus("popover trigger", popTrigger, nil)

		sendKey(49, " ")
		if !pumpAppUntil(func() bool {
			return len(overlayPanels) == 1 && find("pop-one") != nil && find("pop-two") != nil && find("pop-three") != nil
		}, 3*time.Second) {
			t.Fatal("popover overlay panel did not open")
		}
		popPanel := overlayPanels[0]

		// Record a held key on the surface to verify handing key status to the
		// overlay panel does not trigger owner resign-key key release.
		if ev.s.keysHeld == nil {
			ev.s.keysHeld = map[uint16]heldKey{}
		}
		ev.s.keysHeld[0] = heldKey{id: popTrigger.id, name: "a"}
		defer delete(ev.s.keysHeld, 0)

		for _, id := range []string{"pop-one", "pop-two", "pop-three"} {
			sendKey(48, "\t")
			checkAXFocus("popover Tab -> "+id, find(id), popPanel)
		}
		if _, ok := ev.s.keysHeld[0]; !ok {
			t.Error("handing key window to popover overlay panel spuriously released held keys on owner resign-key")
		}

		// Blurring a focused control in the popover panel must clear panel focus and restore owner key status.
		find("pop-three").blur()
		if popPanel.focused {
			t.Error("blur() inside popover left overlayPanel.focused = true")
		}
		if activeKey && !objc.Send[bool](window, sel("isKeyWindow")) {
			t.Error("blur() inside popover did not restore owner window key status")
		}

		// Re-focus a popover control and close with Escape: focus returns to trigger.
		find("pop-one").focus()
		checkAXFocus("popover refocus One", find("pop-one"), popPanel)
		sendKey(53, "\x1b")
		if !pumpAppUntil(func() bool { return len(overlayPanels) == 0 }, 3*time.Second) {
			t.Fatal("popover overlay panel did not close on Escape")
		}
		checkAXFocus("popover closed", popTrigger, nil)

		// 2. Menu & submenu: Space opens (Alpha), Down -> Beta -> More, Right -> Sub One -> Down -> Sub Two, Left -> More, Escape -> Menu.
		menuTrigger := find("menu-trigger")
		menuTrigger.focus()
		checkAXFocus("menu trigger", menuTrigger, nil)

		sendKey(49, " ")
		if !pumpAppUntil(func() bool {
			return len(overlayPanels) == 1 && find("menu-alpha") != nil && find("menu-beta") != nil && find("menu-more") != nil &&
				overlayPanels[0].focused
		}, 3*time.Second) {
			t.Fatal("menu overlay panel did not open and focus first item")
		}
		menuPanel := overlayPanels[0]
		checkAXFocus("menu opened -> Alpha", find("menu-alpha"), menuPanel)

		for _, id := range []string{"menu-beta", "menu-more"} {
			sendKey(125, "")
			checkAXFocus("menu Down -> "+id, find(id), menuPanel)
		}

		// Open submenu with Right arrow -> focus moves to Sub One in the second overlay panel.
		sendKey(124, "")
		if !pumpAppUntil(func() bool {
			return len(overlayPanels) == 2 && find("sub-one") != nil && find("sub-two") != nil && overlayPanels[1].focused
		}, 3*time.Second) {
			t.Fatal("submenu overlay panel did not open and focus Sub One")
		}
		subPanel := overlayPanels[1]
		checkAXFocus("submenu opened -> Sub One", find("sub-one"), subPanel)

		sendKey(125, "")
		checkAXFocus("submenu Down -> Sub Two", find("sub-two"), subPanel)

		// Left arrow closes submenu and returns focus to More in the parent menu panel.
		sendKey(123, "")
		if !pumpAppUntil(func() bool { return len(overlayPanels) == 1 }, 3*time.Second) {
			t.Fatal("submenu overlay panel did not close on Left")
		}
		checkAXFocus("submenu closed -> More", find("menu-more"), menuPanel)

		// Escape closes menu and returns focus to Menu trigger in the owner window.
		sendKey(53, "\x1b")
		if !pumpAppUntil(func() bool { return len(overlayPanels) == 0 }, 3*time.Second) {
			t.Fatal("menu overlay panel did not close on Escape")
		}
		checkAXFocus("menu closed", menuTrigger, nil)
	})
}
