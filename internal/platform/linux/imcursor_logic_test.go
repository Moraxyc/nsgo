package linux

import "testing"

func TestPlanIMCursorRectScaleAndScroll(t *testing.T) {
	// Normal 1x view shifted by scroll/layout to root (60, 120), surface transform (4, 6).
	local, surface, scaled := planIMCursorRect(10, 0, 30, 60, 120, 60, 150, 4, 6, nil)
	if scaled {
		t.Fatalf("1x view marked scaled")
	}
	if want := (imCursorRect{x: 10, y: 0, w: 0, h: 30}); local != want {
		t.Fatalf("1x local = %+v, want %+v", local, want)
	}
	if want := (imCursorRect{x: 64, y: 126, w: 0, h: 30}); surface != want {
		t.Fatalf("1x surface = %+v, want %+v", surface, want)
	}

	// 2x scaled view: local height 30 maps to drawn height 60.
	local, surface, scaled = planIMCursorRect(10, 0, 30, 120, 240, 120, 300, 0, 0, nil)
	if !scaled {
		t.Fatalf("2x view not marked scaled")
	}
	if want := (imCursorRect{x: 10, y: 0, w: 0, h: 60}); local != want {
		t.Fatalf("2x local = %+v, want %+v", local, want)
	}
	if want := (imCursorRect{x: 120, y: 240, w: 0, h: 60}); surface != want {
		t.Fatalf("2x surface = %+v, want %+v", surface, want)
	}

	// 0.5x scaled view: local height 30 maps to drawn height 15.
	local, surface, scaled = planIMCursorRect(10, 0, 30, 55, 100, 55, 115, 0, 0, nil)
	if !scaled {
		t.Fatalf("0.5x view not marked scaled")
	}
	if local.h != 15 || surface.h != 15 {
		t.Fatalf("0.5x height = local %d surface %d, want 15", local.h, surface.h)
	}

	// Vertically flipped view: top maps below bottom, so origin unmaps from (minX, minY).
	local, surface, scaled = planIMCursorRect(10, 0, 30, 100, 150, 100, 120, 0, 0, func(rx, ry float32) (float32, float32, bool) {
		if rx != 100 || ry != 120 {
			t.Fatalf("unmapOrigin got (%v, %v), want (100, 120)", rx, ry)
		}
		return 10, 30, true
	})
	if !scaled {
		t.Fatalf("flipped view not marked scaled")
	}
	if want := (imCursorRect{x: 10, y: 30, w: 0, h: 30}); local != want {
		t.Fatalf("flipped local = %+v, want %+v", local, want)
	}
	if want := (imCursorRect{x: 100, y: 120, w: 0, h: 30}); surface != want {
		t.Fatalf("flipped surface = %+v, want %+v", surface, want)
	}
}

func TestIMCursorTrackerScrollAndScale(t *testing.T) {
	var tr imCursorTracker
	const editor, im uintptr = 0x100, 0x200

	// Initial focus sends width=1 so it never matches GTK's width=0.
	got, ok := tr.next(editor, im, imCursorRect{10, 0, 0, 30}, imCursorRect{60, 120, 0, 30}, false, true)
	if !ok || got != (imCursorRect{10, 0, 1, 30}) {
		t.Fatalf("initial = (%+v, %v), want ({10 0 1 30}, true)", got, ok)
	}

	// Idle repaint with identical surface position is suppressed.
	if _, ok := tr.next(editor, im, imCursorRect{10, 0, 0, 30}, imCursorRect{60, 120, 0, 30}, false, false); ok {
		t.Fatal("unchanged idle frame should not re-send")
	}

	// Ancestor scroll moves surface Y by -40 while widget-local (x, y, h) stays identical:
	// width toggles 1 -> 2 so modules caching widget-local GdkRectangle do not ignore it.
	got1, ok := tr.next(editor, im, imCursorRect{10, 0, 0, 30}, imCursorRect{60, 80, 0, 30}, false, false)
	if !ok || got1 == got || got1.w == 0 || got1.x != 10 || got1.y != 0 || got1.h != 30 {
		t.Fatalf("scroll 1 = (%+v, %v), want distinct non-zero width with (10, 0, _, 30)", got1, ok)
	}

	// Second ancestor scroll moves surface Y by another -40: toggles 2 -> 1.
	got2, ok := tr.next(editor, im, imCursorRect{10, 0, 0, 30}, imCursorRect{60, 40, 0, 30}, false, false)
	if !ok || got2 == got1 || got2.w == 0 || got2.x != 10 || got2.y != 0 || got2.h != 30 {
		t.Fatalf("scroll 2 = (%+v, %v), want distinct non-zero width with (10, 0, _, 30)", got2, ok)
	}

	// In a 2x scaled view, a forced update after GTK's own unscaled set_cursor_location
	// re-sends even when the surface position did not change.
	gotScaled, ok := tr.next(editor, im, imCursorRect{10, 0, 0, 60}, imCursorRect{120, 80, 0, 60}, true, true)
	if !ok || gotScaled.h != 60 || gotScaled.w == 0 {
		t.Fatalf("scaled initial = (%+v, %v), want height 60", gotScaled, ok)
	}
	gotScaled2, ok := tr.next(editor, im, imCursorRect{10, 0, 0, 60}, imCursorRect{120, 80, 0, 60}, true, true)
	if !ok || gotScaled2.h != 60 || gotScaled2 == gotScaled || gotScaled2.w == 0 {
		t.Fatalf("scaled forced = (%+v, %v), want re-send with distinct rect and height 60", gotScaled2, ok)
	}

	// Resetting on blur makes the next focus send again.
	tr.reset()
	if _, ok := tr.next(editor, im, imCursorRect{10, 0, 0, 60}, imCursorRect{120, 80, 0, 60}, true, false); !ok {
		t.Fatal("expected send after reset")
	}
}
