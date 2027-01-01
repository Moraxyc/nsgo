//go:build linux && !android

package linux

import "math"

// Input method cursor tracking. GTK's GtkText and GtkTextView notify their
// GtkIMContext on edits, selection changes and their own allocations, not when
// an ancestor Scroll view scrolls or a parent layout or transform moves them.
// Moreover, GTK 4's IM modules (IBus, Fcitx5 and GtkIMContextWayland) map only
// the rectangle's origin through gtk_widget_compute_point and keep its width
// and height unscaled. Re-sending the transformed caret rectangle on an idle
// after layout and editor updates keeps candidate windows beside a scrolled or
// scaled caret without calling into IM modules during GTK's snapshot pass.

// resetIMCursor forgets the last IM cursor rectangle sent for this window.
func (w *window) resetIMCursor() {
	w.imCursor.reset()
	w.imCursorForce = false
}

// scheduleIMCursor queues a coalesced idle sync of the focused input's IM
// cursor location. Passing force re-sends scaled rectangles even when the
// surface position is unchanged, overriding GTK's own unscaled updates on
// focus-in, preedit and caret moves.
func (w *window) scheduleIMCursor(force bool) {
	if w.focus == nil || w.focus.deleted || w.focus.entry == 0 || w.closing.Load() {
		return
	}
	if gtkIMContextSetCursorLocation == nil || gtkWidgetGetRoot == nil || gtkWidgetComputePoint == nil {
		return
	}
	if force {
		w.imCursorForce = true
	}
	if w.imCursorQueued {
		return
	}
	w.imCursorQueued = true
	if !w.post(w.flushIMCursor) {
		w.imCursorQueued = false
		w.imCursorForce = false
	}
}

func (w *window) flushIMCursor() {
	w.imCursorQueued = false
	force := w.imCursorForce
	w.imCursorForce = false
	if w.closing.Load() {
		return
	}
	w.syncIMCursor(force)
}

// syncIMCursor computes the focused input's caret rectangle in root/surface
// coordinates and pushes the scaled rectangle to its GtkIMContext when its
// surface position changed or a forced update needs to override GTK's unscaled
// height.
func (w *window) syncIMCursor(force bool) {
	v := w.focus
	if v == nil || v.deleted || v.entry == 0 || w.resting[v] != nil {
		return
	}
	in := v.inputConfig()
	if in.Readonly || in.Disabled {
		return
	}
	if gtkIMContextSetCursorLocation == nil || gtkWidgetGetRoot == nil || gtkWidgetComputePoint == nil {
		return
	}
	editor := v.textView
	if editor == 0 {
		editor = gtkEditableGetDelegate(v.entry)
	}
	if editor == 0 {
		return
	}
	if gtkWidgetGetMapped != nil && gtkWidgetGetMapped(editor) == 0 {
		return
	}
	if gtkWidgetGetHeight != nil && gtkWidgetGetHeight(editor) <= 0 {
		return
	}
	root := gtkWidgetGetRoot(editor)
	if root == 0 {
		return
	}
	im := inputMethodOf(editor)
	if im == 0 {
		return
	}
	lx, ly, lh, ok := imEditorCaret(v, editor, im)
	if !ok || lh <= 0 {
		return
	}
	ax := float32(math.Round(float64(lx)))
	ay := float32(math.Round(float64(ly)))
	var top, bot graphenePoint
	if gtkWidgetComputePoint(editor, root, &graphenePoint{x: ax, y: ay}, &top) == 0 ||
		gtkWidgetComputePoint(editor, root, &graphenePoint{x: ax, y: ay + lh}, &bot) == 0 {
		return
	}
	var nx, ny float64
	if gtkWidgetGetNative != nil && gtkNativeGetSurfaceTransform != nil {
		if native := gtkWidgetGetNative(editor); native != 0 {
			gtkNativeGetSurfaceTransform(native, &nx, &ny)
		}
	}
	local, surface, scaled := planIMCursorRect(lx, ly, lh, top.x, top.y, bot.x, bot.y, nx, ny, func(rx, ry float32) (float32, float32, bool) {
		var out graphenePoint
		if gtkWidgetComputePoint(root, editor, &graphenePoint{x: rx, y: ry}, &out) == 0 {
			return 0, 0, false
		}
		return out.x, out.y, true
	})
	send, ok := w.imCursor.next(editor, im, local, surface, scaled, force)
	if !ok {
		return
	}
	rect := gdkRectangle{x: send.x, y: send.y, w: send.w, h: send.h}
	gtkIMContextSetCursorLocation(im, &rect)
}

// imEditorCaret returns v's caret origin and height in editor's local
// coordinates, matching GTK's GtkText and GtkTextView IM cursor placement
// including any active preedit cursor offset.
func imEditorCaret(v *view, editor, im uintptr) (x, y, h float32, ok bool) {
	if v.textView != 0 {
		if gtkTextViewGetCursorLocations == nil || gtkTextViewBufferToWindowCoords == nil {
			return 0, 0, 0, false
		}
		var strong, weak gdkRectangle
		gtkTextViewGetCursorLocations(v.textView, 0, &strong, &weak)
		if strong.h <= 0 {
			return 0, 0, 0, false
		}
		var wx, wy int32
		gtkTextViewBufferToWindowCoords(v.textView, 1, strong.x, strong.y, &wx, &wy) // GTK_TEXT_WINDOW_WIDGET
		return float32(wx), float32(wy), float32(strong.h), true
	}
	if gtkTextComputeCursorExtents == nil || gtkEditableGetPosition == nil {
		return 0, 0, 0, false
	}
	pos := int(gtkEditableGetPosition(v.entry))
	if v.preedit.Active() && gtkIMContextGetPreeditString != nil {
		var str, attrs uintptr
		var cursor int32
		gtkIMContextGetPreeditString(im, &str, &attrs, &cursor)
		if str != 0 {
			if goString(str) != "" && cursor > 0 {
				pos += int(cursor)
			}
			gFree(str)
		}
		if attrs != 0 {
			pangoAttrListUnref(attrs)
		}
	}
	pos = max(pos, 0)
	var strong, weak grapheneRect
	gtkTextComputeCursorExtents(editor, uintptr(pos), &strong, &weak)
	x = strong.x
	if gtkWidgetGetWidth != nil {
		if tw := float32(gtkWidgetGetWidth(editor)); tw > 0 {
			x = min(max(x, 0), tw)
		}
	}
	if gtkWidgetGetHeight != nil {
		if th := float32(gtkWidgetGetHeight(editor)); th > 0 {
			return x, 0, th, true
		}
	}
	if strong.h <= 0 {
		return 0, 0, 0, false
	}
	return x, strong.y, strong.h, true
}
