//go:build darwin && !ios

package macos

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

func pumpAppUntil(cond func() bool, limit time.Duration) bool {
	app := nsApp()
	mode := apple.NSString("kCFRunLoopDefaultMode")
	for deadline := time.Now().Add(limit); time.Now().Before(deadline); {
		if cond() {
			return true
		}
		until := objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.01)
		if e := app.Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), ^uint64(0), until, mode, true); e != 0 {
			app.Send(sel("sendEvent:"), e)
		}
	}
	return cond()
}

// TestOverlayPanelSharesParentKeyState checks that NsgoOverlayPanel overrides
// _sharesParentKeyState so its owner window keeps its key appearance while the
// panel has focus.
func TestOverlayPanelSharesParentKeyState(t *testing.T) {
	onMain(func() {
		loadAppKit()
		registerOverlayPanels()
		const borderless, nonactivating, buffered = 0, 1 << 7, 2
		panel := objc.ID(classOverlayPanel).Send(selAlloc).Send(
			sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(0, 0, 120, 80), uint(borderless|nonactivating), uint(buffered), false,
		)
		panel.Send(sel("setReleasedWhenClosed:"), false)
		defer panel.Send(selRelease)
		if !objc.Send[bool](panel, sel("_sharesParentKeyState")) {
			t.Fatal("NsgoOverlayPanel did not answer YES to _sharesParentKeyState")
		}
	})
}

// TestAutoFocusedInputInOverlayPanelGetsKeyboard checks that an already-editing
// field inside an overlay panel hands the keyboard to the panel without a
// spurious blur and places the caret at the end of its text.
func TestAutoFocusedInputInOverlayPanelGetsKeyboard(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		window := objc.ID(classWindow).Send(selAlloc).Send(
			sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(200, 400, 320, 200), uint(0), uint(2), false,
		)
		window.Send(sel("setReleasedWhenClosed:"), false)
		defer func() {
			window.Send(sel("close"))
			window.Send(selRelease)
		}()

		var (
			open      *core.Signal[bool]
			scope     *core.Scope
			findRef   core.Ref
			blurs     atomic.Int32
			focuses   atomic.Int32
			typedText atomic.Value
		)
		typedText.Store("")
		ev := NewView(func(cx *core.Scope) core.Node {
			scope = cx
			open = core.NewSignal(cx, true)
			var trigger core.Ref
			return core.View{Style: core.Style{Width: core.Pt(320), Height: core.Pt(200)}, Children: []core.Node{
				core.View{Ref: &trigger, TestID: "trigger", Role: core.RoleButton,
					OnPress: func(core.PressEvent) {},
					Style:   core.Style{Position: core.Absolute, Left: core.Pt(20), Top: core.Pt(150), Width: core.Pt(80), Height: core.Pt(24)}},
				core.Show{When: open.Get, Then: func(*core.Scope) core.Node {
					return core.Overlay{
						Anchor: &trigger, Placement: core.PlaceBottom, Align: core.AlignStart,
						Role: core.RoleDialog, TestID: "popover",
						Style: core.Style{Width: core.Pt(220), Height: core.Pt(140), Background: core.RGB(0xffffff)},
						Children: []core.Node{
							core.Input{
								Ref: &findRef, AutoFocus: true, TestID: "find", DefaultValue: "Find",
								Style:    core.Style{Width: core.Pt(180), Height: core.Pt(30)},
								OnFocus:  func() { focuses.Add(1) },
								OnBlur:   func() { blurs.Add(1) },
								OnChange: func(s string) { typedText.Store(s) },
							},
						},
					}
				}},
			}}
		}, Options{Width: 320, Height: 200})
		defer ev.Close()
		window.Send(sel("setContentView:"), objc.ID(ev.Handle()))
		window.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))

		find := func(id string) *view {
			for _, v := range ev.s.views {
				if v != nil && v.viewProps().TestID == id {
					return v
				}
			}
			return nil
		}
		if !pumpAppUntil(func() bool {
			return find("popover") != nil && overlayPanelOf(find("popover")) != nil && find("find") != nil && focuses.Load() >= 1
		}, 3*time.Second) {
			t.Fatalf("popover or auto-focused input did not mount/focus (focuses=%d)", focuses.Load())
		}
		pop := find("popover")
		field := find("find")
		p := overlayPanelOf(pop)
		if p == nil {
			t.Fatal("popover has no overlay panel")
		}
		if !field.input.stillEditing() {
			t.Fatal("auto-focused popover input has no active field editor")
		}
		// Simulate AppKit having attached the field editor in the panel while
		// the surface's focusWindow still points at the owner window.
		p.focused = false
		if got := ev.s.focusWindow(); got != window && !objc.Send[bool](p.panel, sel("isKeyWindow")) {
			t.Fatalf("unexpected focusWindow = %#x", got)
		}
		beforeBlurs := blurs.Load()
		field.input.focus()
		if !p.focused {
			t.Error("input.focus() did not hand keyboard focus to the overlay panel")
		}
		if got := ev.s.focusWindow(); got != p.panel {
			t.Errorf("surface.focusWindow() = %#x, want panel %#x", got, p.panel)
		}
		if blurs.Load() != beforeBlurs {
			t.Errorf("input.focus() caused spurious blur (%d -> %d)", beforeBlurs, blurs.Load())
		}
		if selRange, ok := field.input.selection(); !ok || selRange != (driver.TextRange{Start: 4, End: 4}) {
			t.Errorf("caret selection = %+v (ok=%v), want collapsed at end (4..4)", selRange, ok)
		}
		_ = scope
		_ = findRef
	})
}

// TestPopoverControlsFollowTriggerInTabOrder verifies Tab and Shift+Tab move
// from a trigger into its popover's controls (both beyond-window overlay panel
// and in-window overlay) and then to the control after the trigger.
func TestPopoverControlsFollowTriggerInTabOrder(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		window := objc.ID(classWindow).Send(selAlloc).Send(
			sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(200, 400, 320, 200), uint(0), uint(2), false,
		)
		window.Send(sel("setReleasedWhenClosed:"), false)
		defer func() {
			window.Send(sel("close"))
			window.Send(selRelease)
		}()

		ev := NewView(func(cx *core.Scope) core.Node {
			var trigger core.Ref
			return core.View{Style: core.Style{Width: core.Pt(320), Height: core.Pt(200)}, Children: []core.Node{
				core.View{Ref: &trigger, TestID: "trigger", Role: core.RoleButton,
					OnPress: func(core.PressEvent) {},
					Style:   core.Style{Position: core.Absolute, Left: core.Pt(20), Top: core.Pt(150), Width: core.Pt(80), Height: core.Pt(24)}},
				core.Overlay{
					Anchor: &trigger, Placement: core.PlaceBottom, Align: core.AlignStart,
					Role: core.RoleDialog, TestID: "popover",
					Style: core.Style{Width: core.Pt(200), Height: core.Pt(140), Background: core.RGB(0xffffff)},
					Children: []core.Node{
						core.View{TestID: "one", Role: core.RoleButton, OnPress: func(core.PressEvent) {},
							Style: core.Style{Width: core.Pt(160), Height: core.Pt(24)}},
						core.Input{TestID: "two", DefaultValue: "hi",
							Style: core.Style{Width: core.Pt(160), Height: core.Pt(28)}},
					},
				},
				core.View{TestID: "after", Role: core.RoleButton, OnPress: func(core.PressEvent) {},
					Style: core.Style{Position: core.Absolute, Left: core.Pt(120), Top: core.Pt(150), Width: core.Pt(80), Height: core.Pt(24)}},
			}}
		}, Options{Width: 320, Height: 200})
		defer ev.Close()
		window.Send(sel("setContentView:"), objc.ID(ev.Handle()))
		window.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))

		find := func(id string) *view {
			for _, v := range ev.s.views {
				if v != nil && v.viewProps().TestID == id {
					return v
				}
			}
			return nil
		}
		if !pumpAppUntil(func() bool {
			return find("popover") != nil && overlayPanelOf(find("popover")) != nil &&
				find("trigger") != nil && find("one") != nil && find("two") != nil && find("after") != nil
		}, 3*time.Second) {
			t.Fatal("popover panel or stops did not mount")
		}

		trigger, one, two, after := find("trigger"), find("one"), find("two"), find("after")
		focusedID := func() string {
			fr := ev.s.firstResponder()
			if objc.Send[bool](fr, sel("isKindOfClass:"), apple.Class("NSTextView")) &&
				objc.Send[bool](fr, sel("isFieldEditor")) {
				fr = fr.Send(sel("delegate"))
			}
			if v := views[fr]; v != nil {
				return v.viewProps().TestID
			}
			return ""
		}

		trigger.focus()
		if got := focusedID(); got != "trigger" {
			t.Fatalf("initial focus = %q, want trigger", got)
		}
		for _, want := range []string{"one", "two", "after", "trigger"} {
			if !ev.s.tab(ev.s.firstResponder(), false) {
				t.Fatalf("Tab failed before reaching %q", want)
			}
			if got := focusedID(); got != want {
				t.Fatalf("Tab landed on %q, want %q", got, want)
			}
		}
		for _, want := range []string{"after", "two", "one", "trigger"} {
			if !ev.s.tab(ev.s.firstResponder(), true) {
				t.Fatalf("Shift+Tab failed before reaching %q", want)
			}
			if got := focusedID(); got != want {
				t.Fatalf("Shift+Tab landed on %q, want %q", got, want)
			}
		}
		_ = one
		_ = two
		_ = after
	})
}

// TestReparentingInputKeepsPadAndEndsCompositionOnDetach verifies that moving
// focused single-line, multiline and composing inputs to another visible parent
// in the same window preserves focus and composition, while detaching them
// commits marked text, emits OnChange/OnCompositionChange(false)/OnBlur, and
// keeps their pads unhidden.
func TestReparentingInputKeepsPadAndEndsCompositionOnDetach(t *testing.T) {
	onMain(func() {
		loadAppKit()
		window := objc.ID(classWindow).Send(selAlloc).Send(
			sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(0, 0, 400, 260), uint(0), uint(2), false,
		)
		window.Send(sel("setReleasedWhenClosed:"), false)
		defer func() {
			window.Send(sel("close"))
			window.Send(selRelease)
		}()

		s := newSurface(Options{Width: 400, Height: 260}, false)
		s.window = window
		window.Send(sel("setContentView:"), s.native)
		defer func() {
			s.close()
			delete(views, s.native)
			s.native.Send(selRelease)
		}()

		var events []driver.Event
		style := driver.DefaultViewStyle
		box := driver.Bounds{Size: driver.Size{Width: 300, Height: 40}}
		s.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
			{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
			{Kind: driver.ItemFrame, ID: 1, Frame: driver.Bounds{Size: driver.Size{Width: 400, Height: 260}}},
			{Kind: driver.ItemViewStyle, ID: 1, ViewStyle: &style},
			{Kind: driver.ItemCreate, ID: 2, View: driver.KindView}, // slotA
			{Kind: driver.ItemInsert, ID: 2, Parent: 1},
			{Kind: driver.ItemFrame, ID: 2, Frame: driver.Bounds{Size: driver.Size{Width: 320, Height: 100}}},
			{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &style},
			{Kind: driver.ItemCreate, ID: 3, View: driver.KindView}, // slotB
			{Kind: driver.ItemInsert, ID: 3, Parent: 1},
			{Kind: driver.ItemFrame, ID: 3, Frame: driver.Bounds{Origin: driver.Point{Y: 110}, Size: driver.Size{Width: 320, Height: 100}}},
			{Kind: driver.ItemViewStyle, ID: 3, ViewStyle: &style},
			{Kind: driver.ItemCreate, ID: 4, View: driver.KindInput}, // single-line
			{Kind: driver.ItemInsert, ID: 4, Parent: 2},
			{Kind: driver.ItemFrame, ID: 4, Frame: box},
			{Kind: driver.ItemViewStyle, ID: 4, ViewStyle: &style},
			{Kind: driver.ItemInput, ID: 4, Payload: &driver.InputConfig{Content: box}},
			{Kind: driver.ItemCreate, ID: 5, View: driver.KindInput}, // multiline
			{Kind: driver.ItemInsert, ID: 5, Parent: 2},
			{Kind: driver.ItemFrame, ID: 5, Frame: driver.Bounds{Origin: driver.Point{Y: 44}, Size: box.Size}},
			{Kind: driver.ItemViewStyle, ID: 5, ViewStyle: &style},
			{Kind: driver.ItemInput, ID: 5, Payload: &driver.InputConfig{Multiline: true, Content: box}},
		}})
		single, area := s.views[4], s.views[5]
		single.input.fs.Events = 1<<driver.EventFocus | 1<<driver.EventBlur | 1<<driver.EventChangeText
		single.input.fs.Dispatch = func(ev driver.Event) { events = append(events, ev) }
		area.input.fs.Events = 1<<driver.EventFocus | 1<<driver.EventBlur | 1<<driver.EventChangeText | 1<<driver.EventCompositionChange
		area.input.fs.Dispatch = func(ev driver.Event) { events = append(events, ev) }

		// 1. Focused single-line input keeps its field editor on same-window reparent.
		single.input.focus()
		if !single.input.stillEditing() || !single.input.focused {
			t.Fatal("single-line input failed to focus")
		}
		events = nil
		s.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
			{Kind: driver.ItemInsert, ID: 4, Parent: 3},
		}})
		if !single.input.stillEditing() || !single.input.focused {
			t.Fatal("same-window reparent dropped single-line field editor")
		}

		// 2. Composing multiline input keeps focus & marked text on same-window reparent.
		area.input.focus()
		if window.Send(selFirstResponder) != area.input.field {
			t.Fatal("multiline input failed to become first responder")
		}
		mark := sel("setMarkedText:selectedRange:replacementRange:")
		area.input.field.Send(mark, apple.NSString("かな"), apple.NSRange{Location: 2}, apple.NSRange{Location: nsNotFound})
		if !objc.Send[bool](area.input.field, selHasMarkedText) {
			t.Fatal("multiline input did not start IME composition")
		}
		events = nil
		s.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
			{Kind: driver.ItemInsert, ID: 5, Parent: 3},
		}})
		if !objc.Send[bool](area.input.field, selHasMarkedText) {
			t.Fatal("same-window reparent dropped active IME composition")
		}
		if window.Send(selFirstResponder) != area.input.field {
			t.Fatal("same-window reparent dropped multiline first responder")
		}
		if objc.Send[bool](area.input.host, selIsHidden) {
			t.Fatal("in-tree pad was hidden during same-window reparent")
		}

		// 3. Detaching via ItemRemove commits marked text, ends composition,
		// blurs, and keeps the in-tree pad unhidden.
		events = nil
		s.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
			{Kind: driver.ItemRemove, ID: 5},
		}})
		if objc.Send[bool](area.input.field, selHasMarkedText) {
			t.Fatal("marked text was not committed before ItemRemove")
		}
		if objc.Send[bool](area.input.host, selIsHidden) {
			t.Fatal("in-tree pad must stay unhidden after leaving its parent")
		}
		var sawCompEnd bool
		for _, ev := range events {
			if ev.Kind == driver.EventCompositionChange && ev.Finished {
				sawCompEnd = true
			}
		}
		if !sawCompEnd {
			t.Errorf("detaching composing input did not emit composition end: %+v", events)
		}
		if area.input.focused {
			t.Errorf("detaching composing input left focused=true: %+v", events)
		}
	})
}

// TestFirstRectForCharacterRangeGuardsRangeAndActualRange verifies that
// firstRectForCharacterRange:actualRange: writes actualRange on fallback and
// never falls back for out-of-range queries.
func TestFirstRectForCharacterRangeGuardsRangeAndActualRange(t *testing.T) {
	onMain(func() {
		loadAppKit()
		window := objc.ID(classWindow).Send(selAlloc).Send(
			sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(100, 100, 300, 120), uint(0), uint(2), false,
		)
		window.Send(sel("setReleasedWhenClosed:"), false)
		defer func() {
			window.Send(sel("close"))
			window.Send(selRelease)
		}()
		s := &surface{window: window, views: make([]*view, 2), animator: driver.NewAnimator(func(driver.Event) {})}
		v := s.create(driver.KindInput, 1)
		s.views[1] = v
		defer s.delete(v, false)
		window.Send(sel("contentView")).Send(selAddSubview, v.native)
		v.native.Send(selSetFrame, apple.Rect(0, 0, 260, 60))
		v.configure(&driver.InputConfig{
			Multiline: true,
			Content:   driver.Bounds{Size: driver.Size{Width: 260, Height: 60}},
		})
		v.input.replaceText("hello")
		v.native.Send(sel("layoutSubtreeIfNeeded"))
		editor := v.input.field
		textLen := objc.Send[uint](editor.Send(selString), selLength)

		// Out-of-range query (len+1) must NOT fall back to the visible rect.
		out := objc.Send[apple.CGRect](editor, selFirstRectForRange, apple.NSRange{Location: textLen + 1, Length: 0}, unsafe.Pointer(nil))
		if out.Size.Height != 0 {
			t.Errorf("out-of-range IME query returned non-zero height %+v", out)
		}

		// Point-wide sink in-range query falls back and writes actualRange.
		v.native.Send(selSetFrame, apple.Rect(0, 0, 1, 20))
		v.configure(&driver.InputConfig{
			Multiline: true,
			HideCaret: true,
			Content:   driver.Bounds{Size: driver.Size{Width: 1, Height: 20}},
		})
		v.native.Send(sel("layoutSubtreeIfNeeded"))
		query := apple.NSRange{Location: textLen, Length: 0}
		actual := apple.NSRange{Location: nsNotFound, Length: nsNotFound}
		got := objc.Send[apple.CGRect](editor, selFirstRectForRange, query, unsafe.Pointer(&actual))
		if got.Size.Height <= 0 {
			t.Fatalf("point-wide in-range fallback rect = %+v, want height > 0", got)
		}
		if actual != query {
			t.Errorf("fallback actualRange = %+v, want %+v", actual, query)
		}
	})
}

// TestEditMenuUndoRedoAndFocusedButtonCopy verifies that Edit menu Undo/Redo
// reach a focused view's mod+z / mod+shift+z bindings while leaving a focused
// text field's NSUndoManager intact, and that Copy/Services work while a
// focused button is first responder with an active text selection.
func TestEditMenuUndoRedoAndFocusedButtonCopy(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))

		h := newSelectionHarness(t, "Kappa lambda mu")
		defer h.cleanup()

		// Add a focusable button view inside the surface.
		btnNative := objc.ID(classView).Send(selNew)
		btnNative.Send(selSetFrame, apple.Rect(20, 80, 100, 30))
		h.area.native.Send(selAddSubview, btnNative)
		btn := &view{
			surface: h.surface,
			id:      3,
			kind:    driver.KindView,
			native:  btnNative,
			content: btnNative,
			up:      h.area,
			events:  1 << driver.EventPress,
			style:   &driver.DefaultViewStyle,
			props:   &driver.ViewProps{Role: driver.RoleButton, TestID: "quote"},
		}
		views[btnNative] = btn
		h.surface.views = append(h.surface.views, btn)

		// Wire key bindings (mod+z, mod+shift+z) directly on the surface.
		h.surface.keys = []driver.KeyBinding{
			{ID: 101, Key: "mod+z"},
			{ID: 102, Key: "mod+shift+z"},
		}

		// 1. Active text selection survives focusing the Quote button, and
		// Copy / validateMenuItem: / Services work with the button as first responder.
		h.selectAll()
		btn.focus()
		if got := h.window.Send(selFirstResponder); got != btn.native {
			t.Fatalf("button did not become first responder: got %#x, want %#x", got, btn.native)
		}
		if h.surface.selecting == nil || h.surface.selecting.model.IsEmpty() {
			t.Fatal("focusing the Quote button cleared the active text selection")
		}
		copyItem := objc.ID(apple.Class("NSMenuItem")).Send(selAlloc).Send(
			sel("initWithTitle:action:keyEquivalent:"), apple.NSString("Copy"), sel("copy:"), apple.NSString(""))
		defer copyItem.Send(selRelease)
		if !objc.Send[bool](btn.native, sel("validateMenuItem:"), copyItem) {
			t.Error("Copy disabled while focused button is first responder with active selection")
		}
		if req := btn.native.Send(sel("validRequestorForSendType:returnType:"), apple.NSString(pasteboardText), objc.ID(0)); req != h.surface.native {
			t.Errorf("validRequestor from focused button = %#x, want surface %#x", req, h.surface.native)
		}

		// 2. Undo and Redo validate as enabled via the surface's key bindings
		// when the button is first responder, and fall through to NSUndoManager
		// when a text view is focused.
		undoItem := objc.ID(apple.Class("NSMenuItem")).Send(selAlloc).Send(
			sel("initWithTitle:action:keyEquivalent:"), apple.NSString("Undo"), sel("undo:"), apple.NSString("z"))
		defer undoItem.Send(selRelease)
		redoItem := objc.ID(apple.Class("NSMenuItem")).Send(selAlloc).Send(
			sel("initWithTitle:action:keyEquivalent:"), apple.NSString("Redo"), sel("redo:"), apple.NSString("Z"))
		defer redoItem.Send(selRelease)

		// Verify live Undo and Redo dispatch through a real core.Engine when
		// the focused view has mod+z / mod+shift+z bindings.
		var undos, redos atomic.Int32
		ev := NewView(func(cx *core.Scope) core.Node {
			cx.OnKey("mod+z", func() { undos.Add(1) })
			cx.OnKey("mod+shift+z", func() { redos.Add(1) })
			return core.View{Style: core.Style{Width: core.Pt(200), Height: core.Pt(120)}, Children: []core.Node{
				core.View{TestID: "canvas", Focusable: func() bool { return true },
					Style: core.Style{Width: core.Pt(120), Height: core.Pt(40)}},
			}}
		}, Options{Width: 200, Height: 120})
		defer ev.Close()
		h.window.Send(sel("setContentView:"), objc.ID(ev.Handle()))
		if !pumpAppUntil(func() bool {
			for _, v := range ev.s.views {
				if v != nil && v.viewProps().TestID == "canvas" && len(ev.s.keys) >= 2 {
					return true
				}
			}
			return false
		}, 3*time.Second) {
			t.Fatal("canvas and key bindings did not mount")
		}
		var canvas *view
		for _, v := range ev.s.views {
			if v != nil && v.viewProps().TestID == "canvas" {
				canvas = v
				break
			}
		}
		canvas.focus()
		if !objc.Send[bool](canvas.native, sel("validateMenuItem:"), undoItem) {
			t.Error("Undo disabled on focused view with mod+z binding")
		}
		if !objc.Send[bool](canvas.native, sel("validateMenuItem:"), redoItem) {
			t.Error("Redo disabled on focused view with mod+shift+z binding")
		}
		canvas.native.Send(sel("undo:"), objc.ID(0))
		canvas.native.Send(sel("redo:"), objc.ID(0))
		if !pumpAppUntil(func() bool { return undos.Load() == 1 && redos.Load() == 1 }, 2*time.Second) {
			t.Fatalf("after Edit Undo/Redo: undos=%d redos=%d, want 1 and 1", undos.Load(), redos.Load())
		}
		// Add a real NSTextView with undo support and verify it takes Undo via NSUndoManager.
		tv := objc.ID(apple.Class("NSTextView")).Send(selAlloc).Send(sel("initWithFrame:"), apple.Rect(0, 0, 100, 30))
		defer tv.Send(selRelease)
		tv.Send(sel("setAllowsUndo:"), true)
		canvas.native.Send(selAddSubview, tv)
		h.window.Send(selMakeFirstResponer, tv)
		tv.Send(sel("insertText:replacementRange:"), apple.NSString("typed"), apple.NSRange{Location: nsNotFound})
		if !objc.Send[bool](canvas.native, sel("validateMenuItem:"), undoItem) {
			t.Error("Undo disabled while NSTextView has undoable typing")
		}
		if !objc.Send[bool](tv, sel("tryToPerform:with:"), sel("undo:"), objc.ID(0)) {
			t.Error("tryToPerform: undo: on NSTextView returned false")
		}
		if got := apple.GoString(tv.Send(selString)); got != "" {
			t.Errorf("NSTextView text after menu undo = %q, want empty", got)
		}
	})
}

// TestScrollViewWithInputsLayerVsLiveBoundsAndKeyboardSink checks that a scroll
// view with inputs moves by its layer transform at rest and with an idle
// caretless keyboard sink, commits live bounds while a regular input is edited
// or a sink is composing, and commits scroll ancestors before IME queries.
func TestScrollViewWithInputsLayerVsLiveBoundsAndKeyboardSink(t *testing.T) {
	onMain(func() {
		loadAppKit()
		const width, height = 300, 260
		window := objc.ID(classWindow).Send(selAlloc).Send(
			sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(40, 40, width, height), uint(0), uint(2), false,
		)
		window.Send(sel("setReleasedWhenClosed:"), false)
		s := newSurface(Options{Width: width, Height: height}, false)
		s.window = window
		window.Send(sel("setContentView:"), s.native)
		defer func() {
			s.close()
			window.Send(sel("close"))
			window.Send(selRelease)
			delete(views, s.native)
			s.native.Send(selRelease)
		}()

		style := driver.DefaultViewStyle
		config := driver.ScrollConfig{ZoomScale: 1}
		box := driver.Bounds{Origin: driver.Point{X: 20, Y: 20}, Size: driver.Size{Width: 240, Height: 40}}
		sinkBox := driver.Bounds{Origin: driver.Point{X: 20, Y: 80}, Size: driver.Size{Width: 240, Height: 40}}
		s.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
			{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
			{Kind: driver.ItemFrame, ID: 1, Frame: driver.Bounds{Size: driver.Size{Width: width, Height: height}}},
			{Kind: driver.ItemViewStyle, ID: 1, ViewStyle: &style},
			{Kind: driver.ItemCreate, ID: 2, View: driver.KindScroll},
			{Kind: driver.ItemInsert, ID: 2, Parent: 1},
			{Kind: driver.ItemFrame, ID: 2, Frame: driver.Bounds{Size: driver.Size{Width: width, Height: height}}},
			{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &style},
			{Kind: driver.ItemScrollConfig, ID: 2, Payload: &config},
			{Kind: driver.ItemCreate, ID: 3, View: driver.KindInput}, // regular field
			{Kind: driver.ItemInsert, ID: 3, Parent: 2},
			{Kind: driver.ItemFrame, ID: 3, Frame: box},
			{Kind: driver.ItemViewStyle, ID: 3, ViewStyle: &style},
			{Kind: driver.ItemInput, ID: 3, Payload: &driver.InputConfig{Content: driver.Bounds{Size: box.Size}}},
			{Kind: driver.ItemCreate, ID: 4, View: driver.KindInput}, // caretless multiline keyboard sink
			{Kind: driver.ItemInsert, ID: 4, Parent: 2},
			{Kind: driver.ItemFrame, ID: 4, Frame: sinkBox},
			{Kind: driver.ItemViewStyle, ID: 4, ViewStyle: &style},
			{Kind: driver.ItemInput, ID: 4, Payload: &driver.InputConfig{Multiline: true, HideCaret: true, Content: driver.Bounds{Size: sinkBox.Size}}},
			{Kind: driver.ItemScrollContent, ID: 2, Size: driver.Size{Width: width, Height: 1200}},
		}})

		sc, field, sink := s.views[2], s.views[3], s.views[4]
		field.input.fs.Dispatch = func(driver.Event) {}
		sink.input.fs.Dispatch = func(driver.Event) {}

		// 1. Idle inputs: scrolling moves the layer transform, not bounds.
		sc.moveTo(50)
		if sc.sc.shift == (driver.Point{}) {
			t.Fatal("scrolling with idle inputs committed bounds instead of moving the layer")
		}
		sc.commit()

		// 2. Focused regular input: scrolling moves bounds live.
		field.input.focus()
		if !field.input.stillEditing() {
			t.Fatal("regular field did not focus")
		}
		sc.moveTo(70)
		if sc.sc.shift != (driver.Point{}) {
			t.Fatalf("scrolling with an edited regular input moved layer shift %v instead of live bounds", sc.sc.shift)
		}

		// 3. Focused idle keyboard sink: rides the layer transform.
		sink.input.focus()
		if window.Send(selFirstResponder) != sink.input.field {
			t.Fatal("keyboard sink did not focus")
		}
		sc.moveTo(110)
		if sc.sc.shift == (driver.Point{}) {
			t.Fatal("scrolling with a focused idle keyboard sink committed bounds instead of moving the layer")
		}

		// IME geometry query commits scroll ancestors first.
		_ = objc.Send[apple.CGRect](sink.input.field, selFirstRectForRange, apple.NSRange{Location: 0}, unsafe.Pointer(nil))
		if sc.sc.shift != (driver.Point{}) {
			t.Fatalf("firstRectForCharacterRange left uncommitted scroll shift %v", sc.sc.shift)
		}

		// Starting composition commits ancestors and keeps live bounds while composing.
		sc.moveTo(130)
		if sc.sc.shift == (driver.Point{}) {
			t.Fatal("idle sink did not return to layer scrolling")
		}
		mark := sel("setMarkedText:selectedRange:replacementRange:")
		sink.input.field.Send(mark, apple.NSString("pin"), apple.NSRange{Location: 3}, apple.NSRange{Location: nsNotFound})
		if sc.sc.shift != (driver.Point{}) {
			t.Fatalf("setMarkedText left uncommitted scroll shift %v", sc.sc.shift)
		}
		sc.moveTo(145)
		if sc.sc.shift != (driver.Point{}) {
			t.Fatalf("scrolling while keyboard sink composes moved layer shift %v instead of live bounds", sc.sc.shift)
		}

		// After committing text, the sink returns to the layer scroll path.
		sink.input.field.Send(sel("insertText:replacementRange:"), apple.NSString("拼"), apple.NSRange{Location: nsNotFound})
		sc.moveTo(165)
		if sc.sc.shift == (driver.Point{}) {
			t.Fatal("after composition ended, keyboard sink did not return to layer scrolling")
		}
	})
}

// TestAccessibilityRequestsFromBackgroundThreadRunOnMain exercises in-process
// off-main-thread NSAccessibility queries and hitTest: while the main thread
// mutates view labels and frames, verifying thread safety and identical values.
func TestAccessibilityRequestsFromBackgroundThreadRunOnMain(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))

		window := objc.ID(classWindow).Send(selAlloc).Send(
			sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(40, 40, 320, 200), uint(0), uint(2), false,
		)
		window.Send(sel("setReleasedWhenClosed:"), false)
		defer func() {
			window.Send(sel("close"))
			window.Send(selRelease)
		}()

		s := newSurface(Options{Width: 320, Height: 200}, false)
		s.window = window
		window.Send(sel("setContentView:"), s.native)
		defer func() {
			s.close()
			delete(views, s.native)
			s.native.Send(selRelease)
		}()

		style := driver.DefaultViewStyle
		s.apply(&driver.MountBatch{Root: 1, Items: []driver.MountItem{
			{Kind: driver.ItemCreate, ID: 1, View: driver.KindView},
			{Kind: driver.ItemFrame, ID: 1, Frame: driver.Bounds{Size: driver.Size{Width: 320, Height: 200}}},
			{Kind: driver.ItemViewStyle, ID: 1, ViewStyle: &style},
			{Kind: driver.ItemCreate, ID: 2, View: driver.KindView},
			{Kind: driver.ItemInsert, ID: 2, Parent: 1},
			{Kind: driver.ItemFrame, ID: 2, Frame: driver.Bounds{Origin: driver.Point{X: 10, Y: 10}, Size: driver.Size{Width: 80, Height: 30}}},
			{Kind: driver.ItemViewStyle, ID: 2, ViewStyle: &style},
			{Kind: driver.ItemViewProps, ID: 2, ViewProps: &driver.ViewProps{Role: driver.RoleButton, Label: "Close"}},
		}})
		closeView := s.views[2]
		closeNative := closeView.native.Send(sel("retain"))
		defer closeNative.Send(selRelease)
		surfaceNative := s.native.Send(sel("retain"))
		defer surfaceNative.Send(selRelease)

		var stop atomic.Bool
		var done atomic.Bool
		var reads atomic.Int64
		var mismatch atomic.Value
		var wg sync.WaitGroup
		wg.Go(func() {
			defer done.Store(true)
			apple.WithPool(func() {
				if apple.IsMainThread() {
					mismatch.Store("reader ran on main thread")
					return
				}
				for !stop.Load() {
					apple.WithPool(func() {
						label := apple.GoString(closeNative.Send(sel("accessibilityLabel")))
						if label != "Close" {
							mismatch.Store("accessibilityLabel=" + label)
							stop.Store(true)
							return
						}
						_ = surfaceNative.Send(sel("accessibilityChildren"))
						_ = closeNative.Send(sel("accessibilityAttributeNames"))
						_ = closeNative.Send(sel("accessibilityAttributeValue:"), apple.NSString(axAttrInvalid))
						_ = surfaceNative.Send(selHitTest, apple.CGPoint{X: 20, Y: 20})
						reads.Add(1)
					})
				}
			})
		})

		// Pump the main run loop while mutating frames so OnMainSync requests
		// interleave with main-thread view updates without deadlocking.
		app := nsApp()
		mode := apple.NSString("kCFRunLoopDefaultMode")
		for i := 0; i < 40 && !stop.Load(); i++ {
			closeView.native.Send(selSetFrame, apple.Rect(10, 10, float64(80+i%20), 30))
			until := objc.ID(apple.Class("NSDate")).Send(sel("dateWithTimeIntervalSinceNow:"), 0.005)
			if e := app.Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), ^uint64(0), until, mode, true); e != 0 {
				app.Send(sel("sendEvent:"), e)
			}
		}
		stop.Store(true)
		if !pumpAppUntil(func() bool { return done.Load() }, 3*time.Second) {
			t.Fatal("background accessibility reader hung (possible main-thread deadlock)")
		}
		wg.Wait()
		if v := mismatch.Load(); v != nil {
			t.Fatalf("off-main accessibility mismatch: %v", v)
		}
		if reads.Load() == 0 {
			t.Fatal("background accessibility reader completed 0 reads")
		}
	})
}

// TestModalSingleStopTrapsTab reproduces #7847: Tab and Shift+Tab must stay
// inside a modal with one (or zero) Tab stops rather than escaping to a text
// field behind the modal.
func TestModalSingleStopTrapsTab(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		window := objc.ID(classWindow).Send(selAlloc).Send(
			sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(200, 400, 480, 360), uint(0), uint(2), false,
		)
		window.Send(sel("setReleasedWhenClosed:"), false)
		defer func() {
			window.Send(sel("close"))
			window.Send(selRelease)
		}()

		var (
			mode *core.Signal[string]
			post func(func())
		)
		ev := NewView(func(cx *core.Scope) core.Node {
			mode = core.NewSignal(cx, "closed")
			post = cx.Post
			btn := func(id string) core.Node {
				return core.View{TestID: id, Role: core.RoleButton, OnPress: func(core.PressEvent) {},
					Style: core.Style{Width: core.Pt(120), Height: core.Pt(32)}}
			}
			return core.View{Style: core.Style{Width: core.Pt(480), Height: core.Pt(360)}, Children: []core.Node{
				core.Input{TestID: "behind-field", DefaultValue: "behind", Style: core.Style{Width: core.Pt(200), Height: core.Pt(30)}},
				core.Input{TestID: "behind-secure", Masked: true, DefaultValue: "secret", Style: core.Style{Width: core.Pt(200), Height: core.Pt(30)}},
				core.Input{TestID: "behind-multi", Multiline: true, DefaultValue: "multi", Style: core.Style{Width: core.Pt(200), Height: core.Pt(50)}},
				core.SystemSwitch{TestID: "behind-switch", Checked: func() bool { return false }},
				btn("behind-btn"),
				core.Show{When: func() bool { return mode.Get() == "one-button" }, Then: func(*core.Scope) core.Node {
					return core.Modal{Children: []core.Node{btn("done")}}
				}},
				core.Show{When: func() bool { return mode.Get() == "one-field" }, Then: func(*core.Scope) core.Node {
					return core.Modal{Children: []core.Node{
						core.Input{TestID: "modal-field", DefaultValue: "inside", Style: core.Style{Width: core.Pt(200), Height: core.Pt(30)}},
					}}
				}},
				core.Show{When: func() bool { return mode.Get() == "one-multi" }, Then: func(*core.Scope) core.Node {
					return core.Modal{Children: []core.Node{
						core.Input{TestID: "modal-multi", Multiline: true, DefaultValue: "inside", Style: core.Style{Width: core.Pt(200), Height: core.Pt(50)}},
					}}
				}},
				core.Show{When: func() bool { return mode.Get() == "no-stops" }, Then: func(*core.Scope) core.Node {
					return core.Modal{Children: []core.Node{
						core.View{TestID: "modal-plain", Style: core.Style{Width: core.Pt(200), Height: core.Pt(40)}},
					}}
				}},
				core.Show{When: func() bool { return mode.Get() == "no-autofocus" }, Then: func(*core.Scope) core.Node {
					return core.Modal{NoAutoFocus: true, Children: []core.Node{btn("done-manual")}}
				}},
				core.Show{When: func() bool { return mode.Get() == "two-buttons" || mode.Get() == "dropped-second" }, Then: func(*core.Scope) core.Node {
					return core.Modal{Children: []core.Node{
						btn("keep"),
						core.Show{When: func() bool { return mode.Get() == "two-buttons" }, Then: func(*core.Scope) core.Node {
							return btn("drop")
						}},
					}}
				}},
			}}
		}, Options{Width: 480, Height: 360})
		defer ev.Close()
		window.Send(sel("setContentView:"), objc.ID(ev.Handle()))
		window.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))

		find := func(id string) *view {
			for _, v := range ev.s.views {
				if v != nil && v.viewProps().TestID == id {
					return v
				}
			}
			return nil
		}
		focusedID := func() string {
			fr := ev.s.firstResponder()
			if objc.Send[bool](fr, sel("isKindOfClass:"), apple.Class("NSTextView")) &&
				objc.Send[bool](fr, sel("isFieldEditor")) {
				fr = fr.Send(sel("delegate"))
			}
			if v := views[fr]; v != nil {
				return v.viewProps().TestID
			}
			return ""
		}
		tabKey := func(back bool) objc.ID {
			flags, chars := uint(0), "\t"
			if back {
				flags, chars = flagShift, "\x19"
			}
			return apple.KeyEvent(evKeyDown, flags, uptime(), objc.Send[int](window, sel("windowNumber")), chars, chars, false, 48)
		}
		setMode := func(m, waitID string) {
			t.Helper()
			post(func() { mode.Set(m) })
			if !pumpAppUntil(func() bool {
				if waitID == "" {
					return ev.s.newestModal() == nil
				}
				return ev.s.newestModal() != nil && find(waitID) != nil
			}, 3*time.Second) {
				t.Fatalf("mode %q did not settle (waitID=%q)", m, waitID)
			}
		}

		if !pumpAppUntil(func() bool {
			return find("behind-field") != nil && find("behind-secure") != nil && find("behind-multi") != nil &&
				find("behind-switch") != nil && find("behind-switch").componentView != 0 && find("behind-btn") != nil
		}, 3*time.Second) {
			t.Fatal("initial views did not mount")
		}

		// 1. Single-button modal: test opening with nothing, behind field, or behind button focused.
		for _, prior := range []string{"", "behind-field", "behind-btn"} {
			if prior == "" {
				window.Send(selMakeFirstResponer, objc.ID(0))
			} else {
				find(prior).focus()
				if got := focusedID(); got != prior {
					t.Fatalf("prior focus = %q, want %q", got, prior)
				}
			}
			setMode("one-button", "done")
			if !pumpAppUntil(func() bool { return focusedID() == "done" }, 2*time.Second) {
				t.Fatalf("prior=%q: modal did not focus done (got %q)", prior, focusedID())
			}
			for _, behindID := range []string{"behind-field", "behind-secure", "behind-multi"} {
				f := find(behindID).input.field
				if objc.Send[bool](f, sel("canBecomeKeyView")) {
					t.Errorf("prior=%q: %s canBecomeKeyView=true while covered by modal", prior, behindID)
				}
				if objc.Send[bool](f, sel("acceptsFirstResponder")) {
					t.Errorf("prior=%q: %s acceptsFirstResponder=true while covered by modal", prior, behindID)
				}
			}
			sw := find("behind-switch").componentView
			if objc.Send[bool](sw, sel("canBecomeKeyView")) || objc.Send[bool](sw, sel("acceptsFirstResponder")) {
				t.Errorf("prior=%q: behind-switch remained focusable while covered by modal", prior)
			}
			doneView := find("done")
			for _, back := range []bool{false, true} {
				doneView.native.Send(sel("keyDown:"), tabKey(back))
				if got := focusedID(); got != "done" {
					t.Fatalf("prior=%q back=%v: Tab on single-button modal moved focus to %q, want done", prior, back, got)
				}
			}
			// Direct AppKit key-view selection must also never reach behind inputs.
			window.Send(sel("selectNextKeyView:"), doneView.native)
			if got := focusedID(); got != "done" {
				t.Fatalf("prior=%q: selectNextKeyView moved focus to %q, want done", prior, got)
			}
			window.Send(sel("selectPreviousKeyView:"), doneView.native)
			if got := focusedID(); got != "done" {
				t.Fatalf("prior=%q: selectPreviousKeyView moved focus to %q, want done", prior, got)
			}
			setMode("closed", "")
			for _, behindID := range []string{"behind-field", "behind-secure", "behind-multi"} {
				f := find(behindID).input.field
				if !objc.Send[bool](f, sel("canBecomeKeyView")) {
					t.Errorf("prior=%q: %s canBecomeKeyView=false after modal closed", prior, behindID)
				}
				if !objc.Send[bool](f, sel("acceptsFirstResponder")) {
					t.Errorf("prior=%q: %s acceptsFirstResponder=false after modal closed", prior, behindID)
				}
			}
			if prior != "" {
				if !pumpAppUntil(func() bool { return focusedID() == prior }, 2*time.Second) {
					t.Errorf("closing modal did not restore focus to %q (got %q)", prior, focusedID())
				}
			}
		}

		// 2. Single-input modal (single-line): Tab and Shift+Tab must stay on modal-field.
		setMode("one-field", "modal-field")
		if !pumpAppUntil(func() bool { return focusedID() == "modal-field" }, 2*time.Second) {
			t.Fatalf("single-field modal did not focus modal-field (got %q)", focusedID())
		}
		modalField := find("modal-field")
		for _, back := range []bool{false, true} {
			editor := modalField.input.editor()
			if editor == 0 {
				t.Fatalf("back=%v: modal-field lost its field editor", back)
			}
			editor.Send(sel("keyDown:"), tabKey(back))
			if got := focusedID(); got != "modal-field" {
				t.Fatalf("back=%v: Tab in single-field modal moved focus to %q, want modal-field", back, got)
			}
		}
		setMode("closed", "")

		// 3. Single-input modal (multiline): Tab and Shift+Tab must stay on modal-multi.
		setMode("one-multi", "modal-multi")
		if !pumpAppUntil(func() bool { return focusedID() == "modal-multi" }, 2*time.Second) {
			t.Fatalf("multiline-field modal did not focus modal-multi (got %q)", focusedID())
		}
		modalMulti := find("modal-multi")
		for _, back := range []bool{false, true} {
			modalMulti.input.field.Send(sel("keyDown:"), tabKey(back))
			if got := focusedID(); got != "modal-multi" {
				t.Fatalf("back=%v: Tab in single-multiline modal moved focus to %q, want modal-multi", back, got)
			}
		}
		setMode("closed", "")

		// 4. Zero-stop modal: Tab from surface must not focus any view behind the modal.
		setMode("no-stops", "modal-plain")
		window.Send(selMakeFirstResponer, objc.ID(0))
		for _, back := range []bool{false, true} {
			ev.s.tabFromSurface(back)
			if got := focusedID(); got != "" {
				t.Fatalf("back=%v: Tab in zero-stop modal focused %q, want none", back, got)
			}
		}
		setMode("closed", "")

		// 5. NoAutoFocus 1-stop modal: Tab from window/surface enters the modal's stop, not behind fields.
		setMode("no-autofocus", "done-manual")
		for _, back := range []bool{false, true} {
			window.Send(selMakeFirstResponer, objc.ID(0))
			ev.s.tabFromSurface(back)
			if got := focusedID(); got != "done-manual" {
				t.Fatalf("back=%v: tabFromSurface on NoAutoFocus modal focused %q, want done-manual", back, got)
			}
		}
		window.Send(selMakeFirstResponer, objc.ID(0))
		window.Send(sel("recalculateKeyViewLoop"))
		window.Send(sel("selectKeyViewFollowingView:"), ev.s.rootView().native)
		if got := focusedID(); got != "done-manual" {
			t.Fatalf("selectKeyViewFollowingView on NoAutoFocus modal focused %q, want done-manual", got)
		}
		setMode("closed", "")

		// 6. Two-stop modal cycles cleanly, and removing the focused second stop leaves
		// focusStart able to Tab onto the single remaining stop without escaping.
		setMode("two-buttons", "drop")
		find("keep").focus()
		find("keep").native.Send(sel("keyDown:"), tabKey(false))
		if got := focusedID(); got != "drop" {
			t.Fatalf("two-button modal Tab = %q, want drop", got)
		}
		find("drop").native.Send(sel("keyDown:"), tabKey(false))
		if got := focusedID(); got != "keep" {
			t.Fatalf("two-button modal wrap Tab = %q, want keep", got)
		}
		find("drop").focus()
		post(func() { mode.Set("dropped-second") })
		if !pumpAppUntil(func() bool { return find("drop") == nil && ev.s.focusStart != 0 }, 3*time.Second) {
			t.Fatal("removing second modal button did not leave focusStart")
		}
		if ev.s.filter(tabKey(false)) != 0 {
			ev.s.tabFromSurface(false)
		}
		if got := focusedID(); got != "keep" {
			t.Fatalf("Tab from focusStart on sole remaining modal stop = %q, want keep", got)
		}
		setMode("closed", "")
	})
}
