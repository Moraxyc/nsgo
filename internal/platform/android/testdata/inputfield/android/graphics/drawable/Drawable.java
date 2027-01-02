package android.graphics.drawable;

import android.graphics.Rect;

public class Drawable {
    public int tint;

    private final Rect bounds = new Rect();

    public int getIntrinsicWidth() { return -1; }
    public boolean getPadding(Rect padding) { padding.set(0, 0, 0, 0); return false; }
    public Rect copyBounds() {
        Rect copy = new Rect();
        copy.set(bounds.left, bounds.top, bounds.right, bounds.bottom);
        return copy;
    }
    public void setBounds(int left, int top, int right, int bottom) { bounds.set(left, top, right, bottom); }
    /** Only the theme's drawables, tinted 0, are made again. */
    public class ConstantState {
        public Drawable newDrawable(android.content.res.Resources resources) { return new Drawable(); }
    }

    public ConstantState getConstantState() { return new ConstantState(); }
    public Drawable mutate() { return this; }
    public void setTint(int tint) { this.tint = tint; }
}
