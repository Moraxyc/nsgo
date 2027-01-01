//go:build darwin && !ios

package macos

import (
	"testing"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

func focusedSecureField(t *testing.T) (objc.ID, *surface, *view) {
	t.Helper()
	loadAppKit()
	window := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(sel("initWithContentRect:styleMask:backing:defer:"),
		apple.Rect(0, 0, 400, 200), uint(0), uint(2), false)
	window.Send(sel("setReleasedWhenClosed:"), false)
	host := objc.ID(apple.Class("NSView")).Send(selNew)
	window.Send(sel("contentView")).Send(selAddSubview, host)
	s := &surface{window: window, native: host, views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
	rootView := &view{surface: s, kind: driver.KindView, native: objc.ID(apple.Class("NSView")).Send(selNew)}
	s.views[0] = rootView
	host.Send(selAddSubview, rootView.native)
	v := s.create(driver.KindInput, 1)
	s.views[v.id] = v
	v.input.fs.Dispatch = func(driver.Event) {}
	rootView.native.Send(selAddSubview, v.native)
	v.native.Send(selSetFrame, apple.Rect(0, 0, 240, 36))
	v.configure(&driver.InputConfig{
		Masked:  true,
		Style:   driver.TextStyle{Font: driver.Font{Size: 14, Weight: 400}, Color: driver.RGB(0)},
		Content: driver.Bounds{Size: driver.Size{Width: 240, Height: 36}},
	})
	v.input.replaceText("secret")
	v.input.focus()
	editor := v.input.editor()
	if editor == 0 || window.Send(selFirstResponder) != editor {
		t.Fatalf("secure field did not start editing: editor=%#x firstResponder=%#x", editor, window.Send(selFirstResponder))
	}
	return window, s, v
}

func TestDestroyResignsFocusedSecureField(t *testing.T) {
	onMain(func() {
		window, s, v := focusedSecureField(t)
		editor := v.input.editor()
		s.destroy()
		if got := window.Send(selFirstResponder); got == editor {
			t.Fatalf("destroy left the secure field editor %#x as first responder", editor)
		}
	})
}

func TestEmbeddedDestroyResignsFocusedSecureField(t *testing.T) {
	onMain(func() {
		window, s, v := focusedSecureField(t)
		s.embedded = true
		editor := v.input.editor()
		s.destroy()
		if got := window.Send(selFirstResponder); got == editor {
			t.Fatalf("embedded destroy left the secure field editor %#x as first responder", editor)
		}
		if v.input.focused {
			t.Fatal("embedded destroy left the secure field focused")
		}
		window.Send(selRelease)
	})
}

func TestEmbeddedViewCloseResignsFocusedSecureField(t *testing.T) {
	onMain(func() {
		window, s, v := focusedSecureField(t)
		s.embedded = true
		editor := v.input.editor()
		(&View{s: s}).Close()
		if got := window.Send(selFirstResponder); got == editor {
			t.Fatalf("embedded view close left the secure field editor %#x as first responder", editor)
		}
		if v.input.focused {
			t.Fatal("embedded view close left the secure field focused")
		}
		window.Send(selRelease)
	})
}

func TestHidePanelResignsFocusedSecureField(t *testing.T) {
	onMain(func() {
		window, s, v := focusedSecureField(t)
		editor := v.input.editor()
		s.closed = true
		s.hidePanel(false)
		if got := window.Send(selFirstResponder); got == editor {
			t.Fatalf("hidePanel left the secure field editor %#x as first responder", editor)
		}
		window.Send(selRelease)
	})
}

func TestDeleteResignsFocusedSecureField(t *testing.T) {
	onMain(func() {
		window, s, v := focusedSecureField(t)
		parentNative := objc.ID(apple.Class("NSView")).Send(selNew)
		s.views[0].native.Send(selAddSubview, parentNative)
		v.native.Send(sel("removeFromSuperview"))
		parentNative.Send(selAddSubview, v.native)
		parent := &view{surface: s, id: 2, kind: driver.KindView, native: parentNative}
		parent.up = s.views[0]
		v.up = parent
		s.views = append(s.views, parent)
		editor := v.input.editor()
		s.apply(&driver.MountBatch{Items: []driver.MountItem{{Kind: driver.ItemDelete, ID: parent.id}}})
		if got := window.Send(selFirstResponder); got == editor {
			t.Fatalf("ItemDelete left the secure field editor %#x as first responder", editor)
		}
		if v.input.focused {
			t.Fatal("ItemDelete left the secure field focused")
		}
		window.Send(selRelease)
	})
}

func TestSetEditorResignsFocusedSecureField(t *testing.T) {
	onMain(func() {
		window, _, v := focusedSecureField(t)
		oldField, oldEditor := v.input.field, v.input.editor()
		v.setEditor(false, false)
		if got := window.Send(selFirstResponder); got == oldEditor || got == oldField {
			t.Fatalf("setEditor left the old secure field %#x or editor %#x as first responder", oldField, oldEditor)
		}
		if got := apple.GoString(v.input.field.Send(selStringValue)); got != "secret" {
			t.Fatalf("setEditor kept %q, want secret", got)
		}
		if v.input.focused {
			t.Fatal("setEditor left the old secure field focused")
		}
		window.Send(selRelease)
	})
}

// secureEventInput loads Carbon's Secure Event Input query and disable functions.
func secureEventInput(t *testing.T) (func() bool, func() int32) {
	t.Helper()
	lib, err := purego.Dlopen("/System/Library/Frameworks/Carbon.framework/Carbon", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		t.Skipf("Carbon is unavailable: %v", err)
	}
	var enabled func() bool
	var disable func() int32
	purego.RegisterLibFunc(&enabled, lib, "IsSecureEventInputEnabled")
	purego.RegisterLibFunc(&disable, lib, "DisableSecureEventInput")
	return enabled, disable
}

// TestEarlyMaskedFocusFirstAccentRefreshBalancesSecureEventInput checks that a masked field focused before its window becomes active, with the first accent refresh, leaves Secure Event Input off once the window closes.
func TestEarlyMaskedFocusFirstAccentRefreshBalancesSecureEventInput(t *testing.T) {
	enabled, disable := secureEventInput(t)
	if enabled() {
		t.Skip("Secure Event Input is already enabled")
	}
	var accentSupported bool
	onMain(func() {
		loadAppKit()
		app, setAccent := objc.ID(apple.Class("NSApplication")).Send(sel("sharedApplication")), sel("_setAccentColor:")
		accentSupported = objc.Send[bool](app, sel("respondsToSelector:"), setAccent)
	})
	if !accentSupported {
		t.Skip("AppKit does not accept an app accent")
	}
	for _, tc := range []struct {
		name      string
		autoFocus bool
	}{
		{"autofocus", true},
		{"explicit focus", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			onMain(func() {
				prevAccent := appAccent
				prevOwn, prevDir, prevID, prevCache := own, macDownloadDir, macDownloadID, macCacheDir
				appAccent = 0
				defer func() {
					appAccent = prevAccent
					own, macDownloadDir, macDownloadID, macCacheDir = prevOwn, prevDir, prevID, prevCache
				}()
				var ref core.Ref
				var win *core.Window
				owner := startOwn(core.AppRoot(func(cx *core.Scope) {
					cx.SetShutdownMode(core.ShutdownOnExplicit)
					cx.SetMainView(func(*core.Scope) core.Node { return core.View{} })
					win = cx.OpenWindow(core.WindowOptions{Title: "early focus", Width: 240, Height: 40, Hidden: true}, func(cx *core.Scope) core.Node {
						return core.Input{
							Ref:          &ref,
							Masked:       true,
							AutoFocus:    tc.autoFocus,
							DefaultValue: "secret",
							TestID:       "secret",
							Style:        core.Style{Width: core.Pt(240), Height: core.Pt(36)},
						}
					})
				}), Options{ID: "dev.nsgo.test.secureinput", Width: 240, Height: 40, Hidden: true})
				var inView *view
				var winSurface *surface
				defer func() {
					if winSurface != nil && !winSurface.closed {
						winSurface.destroy()
					}
					owner.destroy()
					own = nil
					if enabled() {
						disable()
					}
				}()
				find := func() bool {
					for s := range surfaces {
						if s.windowOwner != owner {
							continue
						}
						for _, v := range s.views {
							if v != nil && v.input != nil && v.viewProps().TestID == "secret" {
								inView, winSurface = v, s
								return true
							}
						}
					}
					return false
				}
				if !panelTestPump(find, 3*time.Second) {
					t.Fatal("masked input did not mount")
				}
				if !tc.autoFocus {
					win.Scope().Post(func() { ref.Focus() })
				}
				if !panelTestPump(func() bool { return inView.input.focused }, 3*time.Second) {
					t.Fatal("masked input did not take focus")
				}
				if objc.Send[bool](winSurface.window, sel("isKeyWindow")) {
					t.Fatal("window became key; early focus was not exercised")
				}
				if accent := inView.input.fs.Config.AccentColor; accent == 0 || appAccent != accent {
					t.Fatalf("first accent refresh did not run: config=%#x appAccent=%#x", accent, appAccent)
				}
				winSurface.destroy()
				if enabled() {
					t.Error("Secure Event Input remains enabled after the window closes")
				}
			})
		})
	}
}
