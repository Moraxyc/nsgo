package linux

import "math"

// imCursorRect is an integer cursor rectangle in widget or surface
// coordinates, matching GdkRectangle's fields.
type imCursorRect struct {
	x, y, w, h int32
}

// imCursorTracker remembers the last cursor rectangle sent to a focused
// editor's GtkIMContext so unchanged idle frames do not spam the input method,
// while ancestor scrolls, layout moves and view transforms always push a
// rectangle the IM module will accept.
type imCursorTracker struct {
	editor    uintptr
	im        uintptr
	valid     bool
	surface   imCursorRect // caret bounding box in surface coordinates
	sentLocal imCursorRect // exact GdkRectangle last passed to gtk_im_context_set_cursor_location
}

func (t *imCursorTracker) reset() {
	*t = imCursorTracker{}
}

// planIMCursorRect computes the widget-local rectangle to hand to
// gtk_im_context_set_cursor_location and the corresponding surface-space
// bounding box from a caret's local origin (lx, ly), local height lh,
// root-mapped endpoints (topX, topY) and (botX, botY), and the native surface
// transform (nx, ny).
//
// GTK 4 input method modules (IBus, Fcitx5 and GtkIMContextWayland) transform
// only area.x and area.y through gtk_widget_compute_point while keeping
// area.width and area.height as given, so passing the drawn width and height
// keeps the candidate window below a scaled caret rather than over the text.
// When a flip or rotation moves the bounding box's top-left away from top,
// unmapOrigin maps (minX, minY) back to editor coordinates.
func planIMCursorRect(
	lx, ly, lh float32,
	topX, topY, botX, botY float32,
	nx, ny float64,
	unmapOrigin func(rootX, rootY float32) (ex, ey float32, ok bool),
) (local, surface imCursorRect, scaled bool) {
	ax := int32(math.Round(float64(lx)))
	ay := int32(math.Round(float64(ly)))
	minX, maxX := min(topX, botX), max(topX, botX)
	minY, maxY := min(topY, botY), max(topY, botY)
	drawnW := int32(math.Round(float64(maxX - minX)))
	drawnH := max(int32(math.Round(float64(maxY-minY))), 1)
	reordered := topX != minX || topY != minY
	if reordered && unmapOrigin != nil {
		if ex, ey, ok := unmapOrigin(minX, minY); ok {
			ax = int32(math.Round(float64(ex)))
			ay = int32(math.Round(float64(ey)))
		}
	}
	sx := int32(math.Round(float64(minX) + nx))
	sy := int32(math.Round(float64(minY) + ny))
	local = imCursorRect{x: ax, y: ay, w: drawnW, h: drawnH}
	surface = imCursorRect{x: sx, y: sy, w: drawnW, h: drawnH}
	scaled = drawnH != max(int32(math.Round(float64(lh))), 1) || drawnW != 0 || reordered
	return local, surface, scaled
}

// next decides whether to send a cursor rectangle to im and returns the
// widget-local rectangle to pass to gtk_im_context_set_cursor_location.
//
// GTK's GtkText and GtkTextView always pass width=0. Sending at least width=1
// and bumping by 1 whenever send matches sentLocal ensures IM modules that
// ignore a repeated widget-local rectangle (such as Fcitx5 and
// GtkIMContextWayland) still process updates after an ancestor scroll or
// layout shift, and never collide with GTK's own width=0 call.
func (t *imCursorTracker) next(editor, im uintptr, local, surface imCursorRect, scaled, force bool) (send imCursorRect, ok bool) {
	if editor == 0 || im == 0 || local.h <= 0 {
		return imCursorRect{}, false
	}
	sameTarget := t.valid && t.editor == editor && t.im == im
	if sameTarget && t.surface == surface && !(force && scaled) {
		return imCursorRect{}, false
	}
	send = local
	if send.w <= 0 {
		send.w = 1
	}
	if sameTarget && send == t.sentLocal {
		send.w++
	}
	t.editor = editor
	t.im = im
	t.valid = true
	t.surface = surface
	t.sentLocal = send
	return send, true
}
