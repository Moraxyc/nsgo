package dev.oneo.nsgo;

import android.os.Build;
import android.view.View;
import android.view.ViewGroup;
import android.view.ViewTreeObserver;
import android.widget.Magnifier;

/**
 * The system's text magnifier over the caret a finger moves: a selection
 * area's (Selection.java), or a custom text control's (ITEM_TEXT_LOUPE).
 *
 * The magnifier belongs to the window's root view and copies the window's
 * pixels, as Magnifier adds its point to a view's origin without the view's
 * transforms: points come mapped through them, so it magnifies the text
 * where it is drawn, on a texture of the GPU's too. Like TextView's it goes
 * along the caret's line with the finger, and copies again after each frame.
 */
final class TextMagnifier {
    private final View host;
    private View owner;
    private Magnifier magnifier;
    /** Whether the window lost the finger's gesture, so nothing shows before the next one. */
    private boolean suspended;
    private ViewTreeObserver observer;
    private boolean updating;
    private final ViewTreeObserver.OnDrawListener drawn = this::redrawn;
    private final Runnable update = () -> {
        updating = false;
        if (magnifier != null) magnifier.update();
    };

    TextMagnifier(View host) {
        this.host = host;
    }

    /**
     * Shows the magnifier for v, or moves it, with the finger at x, y and the
     * caret drawn from topX, topY to bottomX, bottomY, all in the host's
     * pixels; a caret of no height magnifies what is under the finger.
     */
    void show(View v, float x, float y, float topX, float topY, float bottomX, float bottomY) {
        if (suspended || !shows(v)) {
            hide(v);
            return;
        }
        if (owner != v) hide(null);
        View root = host.getRootView();
        if (magnifier == null) {
            owner = v;
            magnifier = Build.VERSION.SDK_INT >= 29 ? new Magnifier.Builder(root).build() : new Magnifier(root);
            observer = host.getViewTreeObserver();
            observer.addOnDrawListener(drawn);
        }
        float[] at = center(x, y, topX, topY, bottomX, bottomY);
        toRoot(at, root);
        magnifier.show(at[0], at[1]);
    }

    /** Dismisses v's magnifier, or any with null. */
    void hide(View v) {
        if (magnifier == null || v != null && v != owner) return;
        magnifier.dismiss();
        magnifier = null;
        owner = null;
        if (observer.isAlive()) observer.removeOnDrawListener(drawn);
        else host.getViewTreeObserver().removeOnDrawListener(drawn);
        observer = null;
        host.removeCallbacks(update);
        updating = false;
    }

    /** Dismisses the magnifier of a view that was removed or hidden. */
    void prune() {
        if (magnifier != null && !shows(owner)) hide(null);
    }

    /** Dismisses the magnifier as the window leaves the front, until resume. */
    void suspend() {
        hide(null);
        suspended = true;
    }

    /** Lets a new touch, or the window coming back to the front, show it again. */
    void resume() {
        suspended = false;
    }

    private static boolean shows(View v) {
        return v.isAttachedToWindow() && v.isShown();
    }

    /** Copies the frame just drawn once it is on its way to the window, as the highlight moves after the caret. */
    private void redrawn() {
        if (updating) return;
        updating = true;
        host.post(update);
    }

    /**
     * What to magnify: the caret's middle, moved along its line towards the
     * finger by at most half the caret's height, so it glides between
     * characters and stays by the text past a line's end.
     */
    static float[] center(float x, float y, float topX, float topY, float bottomX, float bottomY) {
        float downX = bottomX - topX, downY = bottomY - topY;
        float height = (float) Math.hypot(downX, downY);
        if (!(height > 0)) return new float[] {x, y};
        float midX = (topX + bottomX) / 2, midY = (topY + bottomY) / 2;
        // The line's direction is across the caret, which is turned as the text is.
        float alongX = downY / height, alongY = -downX / height;
        float by = (x - midX) * alongX + (y - midY) * alongY;
        by = Math.max(-height / 2, Math.min(by, height / 2));
        return new float[] {midX + by * alongX, midY + by * alongY};
    }

    /** Maps p from the host to the root, through transforms a hosting app gave the views between. */
    private void toRoot(float[] p, View root) {
        for (View v = host; v != root && v.getParent() instanceof ViewGroup; v = (View) v.getParent()) {
            ViewGroup parent = (ViewGroup) v.getParent();
            v.getMatrix().mapPoints(p);
            p[0] += v.getLeft() - parent.getScrollX();
            p[1] += v.getTop() - parent.getScrollY();
        }
    }
}
