//go:build linux && !android

package linux

import (
	"fmt"
	"math"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

type imCursorCall struct {
	im    uintptr
	local gdkRectangle
	rootX float32
	rootY float32
	hasPt bool
}

// observeIMCursorLocations hooks GtkIMMulticontext's set_cursor_location vfunc
// so tests observe every cursor rectangle delivered to the input method (both
// GTK's own editor calls and NSGo's syncIMCursor calls) together with the
// root-mapped origin computed as IBus, Fcitx5 and GtkIMContextWayland do.
func observeIMCursorLocations(t *testing.T, w *window, targetEditor func() uintptr) *imCursorLog {
	t.Helper()
	var newContext func() uintptr
	purego.RegisterLibFunc(&newContext, gtkLib, "gtk_im_multicontext_new")

	log := &imCursorLog{}
	// GtkIMContextClass: GObjectClass's 17 words, 6 signals, and 6 vfuncs
	// (set_client_widget, get_preedit_string, filter_keypress, focus_in,
	// focus_out, reset) precede set_cursor_location.
	const slot = (17 + 6 + 6) * unsafe.Sizeof(uintptr(0))
	var method *uintptr
	var original uintptr
	hook := purego.NewCallback(func(im, areaPtr uintptr) uintptr {
		if areaPtr != 0 {
			area := *(*gdkRectangle)(cPointer(areaPtr))
			call := imCursorCall{im: im, local: area}
			if editor := targetEditor(); editor != 0 {
				if root := gtkWidgetGetRoot(editor); root != 0 {
					var pt graphenePoint
					if gtkWidgetComputePoint(editor, root, &graphenePoint{x: float32(area.x), y: float32(area.y)}, &pt) != 0 {
						call.rootX, call.rootY, call.hasPt = pt.x, pt.y, true
					}
				}
			}
			log.append(call)
		}
		if original != 0 {
			purego.SyscallN(original, im, areaPtr)
		}
		return 0
	})
	w.onLoop(t, func() {
		im := newContext()
		class := *(*uintptr)(cPointer(im))
		method = (*uintptr)(unsafe.Add(cPointer(class), slot))
		original, *method = *method, hook
		gObjectUnref(im)
	})
	t.Cleanup(func() { w.onLoop(t, func() { *method = original }) })
	return log
}

type imCursorLog struct {
	mu    sync.Mutex
	calls []imCursorCall
}

func (l *imCursorLog) append(c imCursorCall) {
	l.mu.Lock()
	l.calls = append(l.calls, c)
	l.mu.Unlock()
}

// effectiveFor returns the latest cursor location an IM module that ignores a
// repeated widget-local GdkRectangle (such as Fcitx5) would hold for im.
func (l *imCursorLog) effectiveFor(im uintptr) (last imCursorCall, count int, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var prevLocal gdkRectangle
	havePrev := false
	for _, c := range l.calls {
		if c.im != im || !c.hasPt {
			continue
		}
		if havePrev && c.local == prevLocal {
			continue
		}
		havePrev = true
		prevLocal = c.local
		last = c
		count++
	}
	return last, count, havePrev
}

func waitFocusedEditor(t *testing.T, w *window) (v *view, editor, im uintptr) {
	t.Helper()
	waitFrameCondition(t, "focused editor and IM context", func() bool {
		var ok bool
		w.onLoop(t, func() {
			for _, candidate := range w.entries {
				if candidate.kind != driver.KindInput || candidate.deleted {
					continue
				}
				w.focusEntry(candidate)
				ed := candidate.textView
				if ed == 0 {
					ed = gtkEditableGetDelegate(candidate.entry)
				}
				if ed == 0 || gtkWidgetGetMapped(ed) == 0 || gtkWidgetGetHeight(ed) <= 0 || w.focus != candidate {
					continue
				}
				ctx := inputMethodOf(ed)
				if ctx == 0 {
					continue
				}
				v, editor, im, ok = candidate, ed, ctx, true
				return
			}
		})
		return ok
	})
	return v, editor, im
}

// TestIMCursorLocationFollowsScrollAndLayout checks #5945: scrolling an
// ancestor Scroll view or moving the field via layout re-sends the caret's
// updated location to the GTK IM context with a distinct widget-local
// rectangle so IM modules that deduplicate local rects update too.
func TestIMCursorLocationFollowsScrollAndLayout(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	for _, multiline := range []bool{false, true} {
		t.Run(fmt.Sprintf("multiline=%t", multiline), func(t *testing.T) {
			title := fmt.Sprintf("nsgo-im-cursor-scroll-%t", multiline)
			var scope *core.Scope
			var scrollRef core.Ref
			var spacerH *core.Signal[core.Points]
			w := startTestWindow(t, func(cx *core.Scope) core.Node {
				scope = cx
				spacerH = core.NewSignal(cx, core.Points(60))
				cx.SetTitle(title)
				return core.Scroll{
					Ref:   &scrollRef,
					Style: core.Style{Width: core.Pt(300), Height: core.Pt(240)},
					Children: []core.Node{
						core.View{
							Style: core.Style{Width: core.Pt(300), Height: core.Pt(600), Direction: core.Column},
							Children: []core.Node{
								core.View{StyleFunc: func() core.Style { return core.Style{Height: core.Pt(spacerH.Get())} }},
								core.Input{
									Multiline:    multiline,
									DefaultValue: "hello",
									Style:        core.Style{Width: core.Pt(200), Height: core.Pt(30)},
								},
							},
						},
					},
				}
			}, Options{Title: title, Width: 320, Height: 260})
			waitForTitle(t, w, title)
			waitSurfaceMapped(t, w)

			var ed uintptr
			log := observeIMCursorLocations(t, w, func() uintptr { return ed })
			_, editor, im := waitFocusedEditor(t, w)
			w.onLoop(t, func() { ed = editor })

			// Trigger an initial sync so the baseline rect is recorded with ed set.
			w.onLoop(t, func() {
				w.resetIMCursor()
				w.scheduleIMCursor(true)
			})
			var base imCursorCall
			waitFrameCondition(t, "initial IM cursor location", func() bool {
				c, _, ok := log.effectiveFor(im)
				if ok && c.local.h > 0 {
					base = c
					return true
				}
				return false
			})

			// Simulate an active composition and scroll the ancestor Scroll by 40pt.
			w.onLoop(t, func() {
				gSignalEmitByName(editor, cstr("preedit-changed"), cstr("日"))
			})
			scope.Post(func() { scrollRef.ScrollTo(core.Point{Y: 40}, false) })

			var afterScroll1 imCursorCall
			waitFrameCondition(t, "IM cursor location shifted up by 40pt after scroll", func() bool {
				c, _, ok := log.effectiveFor(im)
				if ok && math.Abs(float64(c.rootY-(base.rootY-40))) <= 2 {
					afterScroll1 = c
					return true
				}
				return false
			})

			// Scroll by another 40pt without typing: consecutive scrolls must still
			// produce an accepted update even when local (x, y, h) did not change.
			scope.Post(func() { scrollRef.ScrollTo(core.Point{Y: 80}, false) })
			var afterScroll2 imCursorCall
			waitFrameCondition(t, "IM cursor location shifted up by 80pt after second scroll", func() bool {
				c, _, ok := log.effectiveFor(im)
				if ok && math.Abs(float64(c.rootY-(base.rootY-80))) <= 2 {
					afterScroll2 = c
					return true
				}
				return false
			})
			if afterScroll2.local == afterScroll1.local {
				t.Errorf("consecutive scroll updates sent identical widget-local rect %+v", afterScroll2.local)
			}

			// Move the field downward by 50pt via a layout change (spacer grows 60 -> 110).
			scope.Post(func() { spacerH.Set(110) })
			waitFrameCondition(t, "IM cursor location shifted down by 50pt after layout move", func() bool {
				c, _, ok := log.effectiveFor(im)
				return ok && math.Abs(float64(c.rootY-(afterScroll2.rootY+50))) <= 2
			})
		})
	}
}

// TestIMCursorLocationScalesHeightInTransformedView checks #5945: in a 2x
// scaled view (and in a 2x zoomed Scroll), the caret height passed to the GTK
// IM context matches the drawn caret height (2x local height, e.g. 60 instead
// of 30) and stays scaled after preedit updates where GTK itself calls
// set_cursor_location with the unscaled local height.
func TestIMCursorLocationScalesHeightInTransformedView(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a window")
	}
	for _, multiline := range []bool{false, true} {
		t.Run(fmt.Sprintf("scale2x/multiline=%t", multiline), func(t *testing.T) {
			title := fmt.Sprintf("nsgo-im-cursor-scale-%t", multiline)
			w := startTestWindow(t, func(cx *core.Scope) core.Node {
				cx.SetTitle(title)
				return core.View{
					Style: core.Style{Width: core.Pt(500), Height: core.Pt(300), Padding: core.All(60)},
					Children: []core.Node{
						core.View{
							Style: core.Style{
								Width:     core.Pt(200),
								Height:    core.Pt(30),
								Transform: core.Transform{Scale: 2},
							},
							Children: []core.Node{
								core.Input{
									Multiline:    multiline,
									DefaultValue: "hello",
									Style:        core.Style{Width: core.Pt(200), Height: core.Pt(30), FontSize: 16},
								},
							},
						},
					},
				}
			}, Options{Title: title, Width: 520, Height: 320})
			waitForTitle(t, w, title)
			waitSurfaceMapped(t, w)

			var ed uintptr
			log := observeIMCursorLocations(t, w, func() uintptr { return ed })
			v, editor, im := waitFocusedEditor(t, w)
			w.onLoop(t, func() { ed = editor })

			var localH float32
			w.onLoop(t, func() {
				_, _, h, ok := imEditorCaret(v, editor, im)
				if !ok {
					t.Error("imEditorCaret failed")
					return
				}
				localH = h
				w.resetIMCursor()
				w.scheduleIMCursor(true)
			})
			wantH := int32(math.Round(float64(localH * 2)))
			if wantH <= int32(math.Round(float64(localH))) {
				t.Fatalf("unexpected local caret height %v", localH)
			}

			waitFrameCondition(t, fmt.Sprintf("2x scaled IM caret height %d", wantH), func() bool {
				c, _, ok := log.effectiveFor(im)
				return ok && math.Abs(float64(c.local.h-wantH)) <= 2
			})

			// Emit a preedit-changed signal (which makes GTK call/queue
			// set_cursor_location with the unscaled height) and verify NSGo's
			// idle sync restores the 2x scaled height.
			w.onLoop(t, func() {
				gSignalEmitByName(editor, cstr("preedit-changed"), cstr("日"))
			})
			// Let GTK's idle (priority 124) and NSGo's idle (priority 200) both settle.
			time.Sleep(80 * time.Millisecond)
			waitFrameCondition(t, fmt.Sprintf("2x scaled IM caret height %d after preedit", wantH), func() bool {
				c, _, ok := log.effectiveFor(im)
				return ok && math.Abs(float64(c.local.h-wantH)) <= 2
			})
		})
	}

	t.Run("scrollZoom2x", func(t *testing.T) {
		const title = "nsgo-im-cursor-zoom"
		var scope *core.Scope
		var scrollRef core.Ref
		w := startTestWindow(t, func(cx *core.Scope) core.Node {
			scope = cx
			cx.SetTitle(title)
			return core.Scroll{
				Ref:          &scrollRef,
				MinZoomScale: 1,
				MaxZoomScale: 3,
				ZoomScale:    2,
				Style:        core.Style{Width: core.Pt(400), Height: core.Pt(300)},
				Children: []core.Node{
					core.View{
						Style: core.Style{Width: core.Pt(400), Height: core.Pt(600), Padding: core.All(40)},
						Children: []core.Node{
							core.Input{
								DefaultValue: "hello",
								Style:        core.Style{Width: core.Pt(160), Height: core.Pt(30), FontSize: 16},
							},
						},
					},
				},
			}
		}, Options{Title: title, Width: 420, Height: 320})
		waitForTitle(t, w, title)
		waitSurfaceMapped(t, w)

		var ed uintptr
		log := observeIMCursorLocations(t, w, func() uintptr { return ed })
		v, editor, im := waitFocusedEditor(t, w)
		w.onLoop(t, func() { ed = editor })

		var localH float32
		w.onLoop(t, func() {
			_, _, h, ok := imEditorCaret(v, editor, im)
			if !ok {
				t.Error("imEditorCaret failed")
				return
			}
			localH = h
			w.resetIMCursor()
			w.scheduleIMCursor(true)
		})
		wantH := int32(math.Round(float64(localH * 2)))
		var before imCursorCall
		waitFrameCondition(t, fmt.Sprintf("2x zoomed scroll IM caret height %d", wantH), func() bool {
			c, _, ok := log.effectiveFor(im)
			if ok && math.Abs(float64(c.local.h-wantH)) <= 2 {
				before = c
				return true
			}
			return false
		})

		// Scrolling a 2x-zoomed Scroll view updates rootY while keeping height 2x.
		scope.Post(func() { scrollRef.ScrollTo(core.Point{Y: 30}, false) })
		waitFrameCondition(t, "2x zoomed scroll IM cursor moved up by 30pt with 2x height", func() bool {
			c, _, ok := log.effectiveFor(im)
			return ok && math.Abs(float64(c.rootY-(before.rootY-30))) <= 2 && math.Abs(float64(c.local.h-wantH)) <= 2
		})
	})
}
