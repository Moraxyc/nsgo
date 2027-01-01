//go:build linux && !android

package linux

import (
	"os"
	"slices"
	"testing"
	"time"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
)

// TestMenuBarMnemonicsNativeKeys presses Alt with letters through XTest in a window with a menu bar, always shown or hidden until Alt: a menu's letter opens it, the bar's titles underline their letters while Alt is held and keep their underscores, and the app's bindings and other chords come first (#5953).
func TestMenuBarMnemonicsNativeKeys(t *testing.T) {
	if testing.Short() || os.Getenv("DISPLAY") == "" || os.Getenv("WAYLAND_DISPLAY") != "" {
		t.Skip("needs an X11 desktop with XTest")
	}
	for _, mode := range []struct {
		name string
		bar  core.MenuBarMode
	}{{"shown", core.MenuBarShown}, {"auto-hide", core.MenuBarAutoHide}} {
		t.Run(mode.name, func(t *testing.T) {
			hides := mode.bar == core.MenuBarAutoHide
			ran := make(chan string, 8)
			w := startTestWindow(t, func(cx *core.Scope) core.Node {
				cx.SetMenuBar(mode.bar)
				cx.OnKey("alt+b", func() { ran <- "binding" })
				var menu []core.MenuItem
				for _, label := range []string{"File", "Format", "_my_menu", "Build"} {
					menu = append(menu, core.MenuItem{Label: label, Items: []core.MenuItem{{Label: "Run", OnSelect: func() { ran <- label }}}})
				}
				cx.SetApplicationMenu(menu)
				return core.Text{Content: "Menu bar"}
			}, Options{Title: "nsgo-menu-mnemonics", Width: 360, Height: 200})
			wait := func(what string, ready func() bool) {
				t.Helper()
				waitFrameCondition(t, what, func() (ok bool) {
					w.onLoop(t, func() { ok = ready() })
					return
				})
			}
			wait("the window did not map", func() bool {
				return len(w.chrome.menu) != 0 && gtkWidgetGetMapped(w.surface) != 0 && (w.menuBar == 0) == hides
			})
			var display uintptr
			var available bool
			w.onLoop(t, func() {
				if available = w.canSendWebInput(); available {
					var xid uintptr
					display, xid, _ = w.x11Window()
					w.focusWebX11(gdkDisplayGetDefault(), display, xid)
				}
			})
			if !available {
				t.Skip("XTest is unavailable")
			}
			key := func(down bool, keys ...uint32) {
				t.Helper()
				w.onLoop(t, func() {
					for _, key := range keys {
						xWebInput.fakeKey(display, uint32(xWebInput.keysymToKeycode(display, uintptr(key))), boolInt(down), 0)
					}
					xWebInput.sync(display, 0)
				})
			}
			press := func(keys ...uint32) {
				t.Helper()
				key(true, keys...)
				slices.Reverse(keys)
				key(false, keys...)
			}
			expect := func(what, want string) {
				t.Helper()
				select {
				case got := <-ran:
					if got != want {
						t.Errorf("%s ran %q, want %q", what, got, want)
					}
				case <-time.After(5 * time.Second):
					t.Fatalf("%s did not run %q", what, want)
				}
			}
			for _, tc := range []struct {
				name string
				keys []uint32
				want string
			}{
				{"Alt+F", []uint32{gdkAltL, 'f'}, "File"}, // not Format, which has no letter of its own
				{"Alt+Shift+F", []uint32{gdkAltL, gdkShiftL, 'f'}, "File"},
				{"Alt+M", []uint32{gdkAltL, 'm'}, "_my_menu"},
			} {
				press(tc.keys...)
				wait(tc.name+" did not open a menu", w.barMenuOpen)
				press(0xff0d) // Return
				expect(tc.name, tc.want)
				wait(tc.name+"'s menu did not close, or its bar stayed", func() bool { return !w.barMenuOpen() && (w.menuBar == 0) == hides })
			}
			press(gdkAltL, 'b')
			expect("Alt+B", "binding")
			press(gdkAltL, 'j')
			press(0xffe3, gdkAltL, 'f') // Control_L
			press('x')
			time.Sleep(200 * time.Millisecond)
			w.onLoop(t, func() {
				if w.barMenuOpen() {
					t.Error("Alt+J or Ctrl+Alt+F opened a menu")
				}
				if (w.menuBar == 0) != hides {
					t.Error("Alt+J or Ctrl+Alt+F showed the bar")
				}
			})
			if hides {
				press(gdkAltL)
				wait("Alt did not show the bar", func() bool { return w.menuBar != 0 })
			}

			var mnemonicsVisible func(window uintptr) int32
			var mnemonic func(label uintptr) uint32
			purego.RegisterLibFunc(&mnemonicsVisible, gtkLib, "gtk_window_get_mnemonics_visible")
			var lower func(keyval uint32) uint32
			purego.RegisterLibFunc(&lower, gtkLib, "gdk_keyval_to_lower")
			purego.RegisterLibFunc(&mnemonic, gtkLib, "gtk_label_get_mnemonic_keyval")
			w.onLoop(t, func() {
				const none = 0xffffff // GDK_KEY_VoidSymbol
				var titles []string
				var letters []uint32
				for title := gtkWidgetGetFirstChild(w.menuBar); title != 0; title = gtkWidgetGetNextSibling(title) {
					label := gtkWidgetGetFirstChild(title)
					titles, letters = append(titles, shownLabels(label)...), append(letters, lower(mnemonic(label))%none) // GTK before 4.18 says 0 for none
				}
				if want := []string{"File", "Format", "_my_menu", "Build"}; !slices.Equal(titles, want) {
					t.Errorf("the bar shows %q, want %q", titles, want)
				}
				if want := []uint32{'f', 0, 'm', 'b'}; !slices.Equal(letters, want) {
					t.Errorf("the titles' letters are %#x, want %#x", letters, want)
				}
			})
			key(true, gdkAltL)
			wait("holding Alt did not underline the letters", func() bool { return mnemonicsVisible(w.win) != 0 })
			key(true, 'f')
			key(false, 'f')
			wait("Alt+F did not open a menu", w.barMenuOpen)
			key(false, gdkAltL)
			press(gdkEscape)
			wait("the letters stayed underlined after the menu closed", func() bool { return !w.barMenuOpen() && mnemonicsVisible(w.win) == 0 })
		})
	}
}

// TestAltChar reads the letter of a chord as GDK reports it.
func TestAltChar(t *testing.T) {
	w := startTestWindow(t, func(*core.Scope) core.Node { return core.View{} }, Options{Title: "nsgo-alt-char", Width: 100, Height: 100})
	const level3 = 1 << 7 // Mod5, AltGr's
	w.onLoop(t, func() {
		for _, tc := range []struct {
			keyval, state uint32
			want          rune
		}{
			{'f', gdkAlt, 'f'},
			{'F', gdkAlt | gdkShift, 'f'},
			{'É', gdkAlt, 'é'},
			{'f', 0, 0},
			{'f', level3, 0},
			{'f', gdkAlt | gdkControl, 0},
			{'f', gdkAlt | gdkSuper, 0},
			{gdkF10, gdkAlt, 0},
		} {
			if got := altChar(tc.keyval, tc.state); got != tc.want {
				t.Errorf("altChar(%#x, %#x) = %q, want %q", tc.keyval, tc.state, got, tc.want)
			}
		}
	})
}
