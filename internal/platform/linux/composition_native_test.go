//go:build linux && !android

package linux

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// ownIM has the window's inputs compose with GTK's own input method until the test ends: GtkIMContextSimple composes a code point after Ctrl+Shift+U on any system. GTK picks an installed module such as IBus's when nothing names one, even without its daemon. The test skips when GTK keeps another, as GTK_IM_MODULE wins over the setting.
func ownIM(w *window, x *xtest) {
	const own = "gtk-im-context-simple"
	var (
		newContext func() uintptr
		setClient  func(im, widget uintptr)
		preedit    func(im uintptr, text, attrs *uintptr, cursor *int32)
		contextID  func(im uintptr) uintptr
	)
	purego.RegisterLibFunc(&newContext, gtkLib, "gtk_im_multicontext_new")
	purego.RegisterLibFunc(&setClient, gtkLib, "gtk_im_context_set_client_widget")
	purego.RegisterLibFunc(&preedit, gtkLib, "gtk_im_context_get_preedit_string")
	purego.RegisterLibFunc(&contextID, gtkLib, "gtk_im_multicontext_get_context_id")
	x.t.Cleanup(func() {
		w.onLoop(x.t, func() { gtkSettingsResetProperty(gtkSettingsGetDefault(), cstr("gtk-im-module")) })
	})
	picked := ""
	w.onLoop(x.t, func() {
		gObjectSetStr(gtkSettingsGetDefault(), cstr("gtk-im-module"), cstr(own), 0)
		im := newContext()
		setClient(im, w.win)
		// A context picks its module once it is used.
		preedit(im, nil, nil, nil)
		picked = goString(contextID(im))
		setClient(im, 0)
		gObjectUnref(im)
	})
	if picked != own {
		x.t.Skipf("composes with GTK's own input method, but GTK picked %q (GTK_IM_MODULE=%q)", picked, os.Getenv("GTK_IM_MODULE"))
	}
}

// The input method keeps the keys while it composes: Escape cancels the preedit and reaches neither the app's binding nor the way back.
func TestEscapeWhileComposingGoesToTheInputMethod(t *testing.T) {
	runTextSteps(t, "nsgo-compose-escape", func(l *eventLog, cx *core.Scope) []core.Node {
		cx.OnKeyWith("escape", core.KeyOptions{When: core.KeyAlways}, func() { l.add("binding") })
		in := loggedInput(l, "a", core.Input{})
		in.OnSelectionChange = nil
		return []core.Node{in}
	},
		textStep{"choose GTK's own input method", ownIM, ""},
		textStep{"click", clicks(50, 15, 1), "a:focus"},
		textStep{"start a Unicode sequence", presses('u', xkControl, xkShift), `a:comp(true,"u")`},
		textStep{"Escape", presses(xkEsc), `a:comp(false,"")`},
		textStep{"Escape again", presses(xkEsc), "binding"},
	)
}

// needsIBus skips the test without a private IBus running the Cangjie table engine, which composes 日 for a and commits it with a space:
//
//	GTK_IM_MODULE=ibus NSGO_TEST_IBUS=table:cangjie5 dbus-run-session -- sh -c 'ibus-daemon --panel disable --config /usr/libexec/ibus-memconf --cache none & sleep 2; ibus engine table:cangjie5; …'
func needsIBus(t *testing.T) {
	if os.Getenv("NSGO_TEST_IBUS") != "table:cangjie5" {
		t.Skip("needs a private IBus and NSGO_TEST_IBUS=table:cangjie5")
	}
}

func composesCangjie(focus bool) func(*window, *xtest) {
	return func(_ *window, x *xtest) {
		if focus {
			x.click(50, 15, 1)
		}
		x.typeText("a")
		time.Sleep(300 * time.Millisecond)
	}
}

// IBus commits what it composes as GTK resets it, so the field enters it once as the focus leaves or the field turns disabled.
func TestIBusCommitsOnceAsTheFocusLeaves(t *testing.T) {
	needsIBus(t)
	for _, multiline := range []bool{false, true} {
		for name, leave := range map[string]func(x *xtest, scope *core.Scope, off *core.Signal[bool], other *core.Ref){
			"a click":   func(x *xtest, _ *core.Scope, _ *core.Signal[bool], _ *core.Ref) { x.click(50, 45, 1) },
			"Ref.Focus": func(_ *xtest, scope *core.Scope, _ *core.Signal[bool], other *core.Ref) { scope.Post(other.Focus) },
			"disabling": func(_ *xtest, scope *core.Scope, off *core.Signal[bool], _ *core.Ref) {
				scope.Post(func() { off.Set(true) })
			},
		} {
			t.Run(fmt.Sprintf("multiline=%t/%s", multiline, name), func(t *testing.T) {
				var off *core.Signal[bool]
				var scope *core.Scope
				var other core.Ref
				runTextSteps(t, "nsgo-ibus-once", func(l *eventLog, cx *core.Scope) []core.Node {
					scope, off = cx, core.NewSignal(cx, false)
					in := loggedInput(l, "a", core.Input{Multiline: multiline, Disabled: off.Get})
					in.OnSelectionChange, in.OnKeyPress, in.OnFocus = nil, nil, nil
					return []core.Node{in, core.Input{Ref: &other, Style: in.Style}}
				},
					textStep{"compose", composesCangjie(true), `a:comp(true,"日")`},
					textStep{"leaving by " + name, func(_ *window, x *xtest) {
						leave(x, scope, off, &other)
						time.Sleep(300 * time.Millisecond)
					}, `a:change("日") a:comp(false,"") a:blur`},
				)
			})
		}
	}
}

// IBus's caret and its one underlined clause come with what it composes, in an entry and in a text view.
func TestIBusReportsTheCaretAndClauses(t *testing.T) {
	needsIBus(t)
	for _, multiline := range []bool{false, true} {
		t.Run(fmt.Sprintf("multiline=%t", multiline), func(t *testing.T) {
			runTextSteps(t, "nsgo-ibus-detail", func(l *eventLog, _ *core.Scope) []core.Node {
				in := loggedInput(l, "a", core.Input{Multiline: multiline})
				in.OnSelectionChange, in.OnKeyPress, in.OnFocus = nil, nil, nil
				in.OnCompositionChange = func(c core.Composition) { l.add("%q %t %v %v", c.Text, c.HasSelection, c.Selection, c.Clauses) }
				return []core.Node{in}
			},
				textStep{"compose", composesCangjie(true), `"日" true {1 1} [{{0 1} 0 false 0 0 0}]`},
			)
		})
	}
}

// IBus clears its preedit before it commits: the commit is still reported before the composition's end, and joins a value the app set meanwhile.
func TestIBusReportsTheCommitBeforeTheEnd(t *testing.T) {
	needsIBus(t)
	var scope *core.Scope
	var val *core.Signal[string]
	commit := func(_ *window, x *xtest) { x.press(' '); time.Sleep(300 * time.Millisecond) }
	runTextSteps(t, "nsgo-ibus-commit", func(l *eventLog, cx *core.Scope) []core.Node {
		scope, val = cx, core.NewSignal(cx, "")
		in := loggedInput(l, "a", core.Input{Value: val.Get, OnChange: func(s string) { l.add("a:change(%q)", s); val.Set(s) }})
		in.OnSelectionChange, in.OnKeyPress, in.OnFocus = nil, nil, nil
		return []core.Node{in}
	},
		textStep{"compose", composesCangjie(true), `a:comp(true,"日")`},
		textStep{"commit", commit, `a:change("日") a:comp(false,"")`},
		textStep{"compose again", composesCangjie(false), `a:comp(true,"日")`},
		textStep{"the app sets a value, then commit", func(w *window, x *xtest) {
			scope.Post(func() { val.Set("SET") })
			time.Sleep(300 * time.Millisecond)
			commit(w, x)
		}, `a:change("SET日") a:comp(false,"")`},
	)
}

// The app sets the selection while IBus composes, alone and with a value: the composition goes on to its commit, which drops both, and a cancelled one leaves them.
func TestIBusComposesOnAsTheAppSelects(t *testing.T) {
	needsIBus(t)
	for _, multiline := range []bool{false, true} {
		t.Run(fmt.Sprintf("multiline=%t", multiline), func(t *testing.T) {
			var scope *core.Scope
			var val *core.Signal[string]
			ref := new(core.Ref)
			selects := func(value string) func(*window, *xtest) {
				return func(*window, *xtest) {
					scope.Post(func() {
						if value != "" {
							val.Set(value)
						}
						ref.SetSelection(1, 1)
					})
					time.Sleep(300 * time.Millisecond)
				}
			}
			key := func(sym uint) func(*window, *xtest) {
				return func(_ *window, x *xtest) { x.press(sym); time.Sleep(300 * time.Millisecond) }
			}
			runTextSteps(t, "nsgo-ibus-select", func(l *eventLog, cx *core.Scope) []core.Node {
				scope, val = cx, core.NewSignal(cx, "xy")
				in := loggedInput(l, "a", core.Input{Ref: ref, Multiline: multiline, Value: val.Get, OnChange: func(s string) { l.add("a:change(%q)", s); val.Set(s) }})
				in.OnSelectionChange, in.OnKeyPress, in.OnFocus = nil, nil, nil
				return []core.Node{in}
			},
				textStep{"focus at the end", func(*window, *xtest) {
					scope.Post(func() { ref.Focus(); ref.SetSelection(2, 2) })
					time.Sleep(300 * time.Millisecond)
				}, ""},
				textStep{"compose", composesCangjie(false), `a:comp(true,"日")`},
				textStep{"the app selects", selects(""), ""},
				textStep{"compose on", key('b'), `a:comp(true,"明")`},
				textStep{"commit", key(' '), `a:change("xy明") a:comp(false,"")`},
				textStep{"compose again", composesCangjie(false), `a:comp(true,"日")`},
				textStep{"the app sets a value and selects", selects("abc"), ""},
				textStep{"cancel", key(xkEsc), `a:comp(false,"")`},
				textStep{"type at the app's caret", func(w *window, x *xtest) { composesCangjie(false)(w, x); key(' ')(w, x) }, `a:comp(true,"日") a:change("a日bc") a:comp(false,"")`},
			)
		})
	}
}

// A shortcut of the app runs before the keys of a text selection, as on macOS and Windows: Ctrl+C with nothing selected is the app's.
func TestShortcutsComeBeforeTheSelectionsKeys(t *testing.T) {
	runTextSteps(t, "nsgo-selection-keys", func(l *eventLog, cx *core.Scope) []core.Node {
		cx.OnKey("mod+c", func() { l.add("binding") })
		return []core.Node{core.View{Selectable: true, OnTextSelection: func(s core.TextSelection) { l.add("area(%q)", s.Text) },
			Children: []core.Node{core.Text{Content: "hello world", Style: core.Style{FontSize: 16, Height: driver.Pt(30)}}}}}
	},
		textStep{"click the text", clicks(20, 15, 1), "-"},
		textStep{"Ctrl+C", presses('c', xkControl), "binding"},
		textStep{"Ctrl+A", presses('a', xkControl), `area("hello world")`},
		textStep{"Escape", presses(xkEsc), `area("")`},
	)
}

// IBus composes on a Latin layout, and on a Russian one leaves the keys alone: each text is entered once, a composition presses no shortcut, and the shortcuts match the letter the layout types and its position. Needs a display of the test's own with setxkbmap us,ru.
func TestIBusBesideALayoutWithoutLatinLetters(t *testing.T) {
	needsIBus(t)
	x11, err := purego.Dlopen("libX11.so.6", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		t.Skip("needs libX11")
	}
	var lock func(dpy uintptr, device, group uint32) int32
	purego.RegisterLibFunc(&lock, x11, "XkbLockGroup")
	var lookup func(dpy uintptr, keycode uint8, group, level int32) uint
	purego.RegisterLibFunc(&lookup, x11, "XkbKeycodeToKeysym")
	layout := func(group uint32) func(*window, *xtest) {
		return func(_ *window, x *xtest) {
			if sym := lookup(x.dpy, x.keycode(x.dpy, 'a'), 1, 0); sym != 0x6c6 {
				t.Skipf("the second layout types keysym %#x at A, want Cyrillic ef: setxkbmap us,ru", sym)
			}
			x.t.Cleanup(func() { lock(x.dpy, 0x100, 0); x.sync(x.dpy, 0) })
			lock(x.dpy, 0x100, group)
			x.settle()
			time.Sleep(200 * time.Millisecond)
		}
	}
	slowly := func(do func(*window, *xtest)) func(*window, *xtest) {
		return func(w *window, x *xtest) { do(w, x); time.Sleep(300 * time.Millisecond) }
	}
	runTextSteps(t, "nsgo-ibus-layout", func(l *eventLog, cx *core.Scope) []core.Node {
		for _, key := range []string{"mod+c", "mod+ф"} {
			cx.OnKeyWith(key, core.KeyOptions{When: core.KeyAlways}, func() { l.add("%s", key) })
		}
		in := loggedInput(l, "a", core.Input{})
		in.OnSelectionChange, in.OnFocus, in.OnKeyPress = nil, nil, nil
		return []core.Node{in}
	},
		textStep{"compose", composesCangjie(true), `a:comp(true,"日")`},
		textStep{"Ctrl+C while composing", slowly(presses('c', xkControl)), ""},
		textStep{"commit", slowly(presses(' ')), `a:change("日") a:comp(false,"")`},
		textStep{"the Russian layout", layout(1), ""},
		textStep{"type ф", slowly(presses('a')), `a:change("日ф")`},
		textStep{"Ctrl+С at C", slowly(presses('c', xkControl)), "mod+c"},
		textStep{"Ctrl+Ф", slowly(presses('a', xkControl)), "mod+ф"},
		textStep{"the US layout", layout(0), ""},
		textStep{"compose again", composesCangjie(false), `a:comp(true,"日")`},
		textStep{"commit again", slowly(presses(' ')), `a:change("日ф日") a:comp(false,"")`},
		textStep{"Ctrl+C", slowly(presses('c', xkControl)), "mod+c"},
	)
}

// A Value or Selection set right after a key press — between the key and IBus's
// first preedit in asynchronous mode (IBUS_ENABLE_SYNC_MODE=0) — must not reset
// the input method and drop the first letter (#7169).
func TestIBusValueAndSelectionBeforePreedit(t *testing.T) {
	needsIBus(t)
	for _, multiline := range []bool{false, true} {
		for _, mode := range []string{"value", "selection"} {
			t.Run(fmt.Sprintf("multiline=%t/%s", multiline, mode), func(t *testing.T) {
				var scope *core.Scope
				var val *core.Signal[string]
				ref := new(core.Ref)
				key := func(x *xtest, sym uint) {
					code := uint32(x.keycode(x.dpy, sym))
					x.key(x.dpy, code, 1, 0)
					x.key(x.dpy, code, 0, 0)
					x.sync(x.dpy, 0)
				}
				want := `a:comp(true,"日") a:comp(true,"明") a:change("X明") a:comp(false,"")`
				if mode == "selection" {
					want = `a:comp(true,"日") a:comp(true,"明") a:change("ab明") a:comp(false,"")`
				}
				runTextSteps(t, "nsgo-ibus-gap", func(l *eventLog, cx *core.Scope) []core.Node {
					scope, val = cx, core.NewSignal(cx, "ab")
					in := loggedInput(l, "a", core.Input{
						Ref:       ref,
						Multiline: multiline,
						Value:     val.Get,
						OnChange: func(s string) {
							l.add("a:change(%q)", s)
							val.Set(s)
						},
					})
					in.OnSelectionChange, in.OnKeyPress, in.OnFocus = nil, nil, nil
					return []core.Node{in}
				},
					textStep{"focus at the end", func(*window, *xtest) {
						scope.Post(func() { ref.Focus(); ref.SetSelection(2, 2) })
						time.Sleep(300 * time.Millisecond)
					}, ""},
					textStep{"press a, update in the preedit gap, then b and space", func(_ *window, x *xtest) {
						key(x, 'a')
						time.Sleep(2 * time.Millisecond)
						scope.Post(func() {
							if mode == "value" {
								val.Set("X")
							} else {
								ref.SetSelection(1, 1)
							}
						})
						time.Sleep(300 * time.Millisecond)
						key(x, 'b')
						time.Sleep(300 * time.Millisecond)
						key(x, ' ')
						time.Sleep(300 * time.Millisecond)
					}, want},
				)
			})
		}
	}
}
