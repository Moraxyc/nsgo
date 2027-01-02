package dev.oneo.nsgo;

import android.content.Context;
import android.view.View;
import android.widget.FrameLayout;

/** Checks that a scroll view reports the offset that a new leading inset gives it, which the platform sees no scroll in. */
public final class ScrollInsetCheck {
    private static float x, y;
    private static int reports;

    private static final Scrolling.Host HOST = new Scrolling.Host() {
        @Override public void scrollEvent(int kind, float x, float y, float zoom) {}
        @Override public void scrolled(float atX, float atY, float zoom) {
            x = atX;
            y = atY;
            reports++;
        }
        @Override public boolean dismissKeyboard() { return false; }
        @Override public boolean onInput(float rawX, float rawY) { return false; }
        @Override public boolean handlesTap(float rawX, float rawY) { return false; }
    };

    public static void main(String[] args) {
        Context ctx = new Context();
        for (int kind = 0; kind < 3; kind++) {
            boolean horizontal = kind == 1;
            View content = new View(ctx);
            FrameLayout frame = new FrameLayout(ctx);
            FrameLayout view = kind == 0 ? new Scrolling.VScroll(ctx, HOST, 2f, content, frame)
                    : horizontal ? new Scrolling.HScroll(ctx, HOST, 2f, content, frame) : new Scrolling.ZoomScroll(ctx, HOST, 2f, content);
            view.setSize(400, 800);
            view.addView(content);
            Scrolling.Scroller scroll = (Scrolling.Scroller) view;
            reports = 0;
            scroll.configure(inset(horizontal, kind == 2, 88));
            expect(view, horizontal, -88, 1);
            // The same again, and one that changes nothing of the inset, is no news.
            scroll.configure(inset(horizontal, kind == 2, 88));
            expect(view, horizontal, -88, 1);
            scroll.configure(inset(horizontal, kind == 2, 40));
            expect(view, horizontal, -40, 2);
        }
    }

    private static void expect(View view, boolean horizontal, float want, int times) {
        float got = horizontal ? x : y, other = horizontal ? y : x;
        if (got != want || other != 0 || reports != times) {
            throw new AssertionError(view.getClass().getSimpleName() + " reported " + x + ", " + y + " as report " + reports + ", want " + want + " as report " + times);
        }
    }

    private static Scrolling.Config inset(boolean horizontal, boolean zooms, float by) {
        Scrolling.Config c = new Scrolling.Config();
        c.horizontal = horizontal;
        if (zooms) {
            c.minZoom = 1;
            c.maxZoom = 4;
            c.zoom = 1;
        }
        if (horizontal) c.insetLeft = by;
        else c.insetTop = by;
        return c;
    }
}
