package android.graphics.drawable;

public class DrawableWrapper extends Drawable {
    private Drawable drawable;

    public DrawableWrapper(Drawable drawable) { this.drawable = drawable; }
    public void setDrawable(Drawable drawable) { this.drawable = drawable; }
    public Drawable getDrawable() { return drawable; }
    @Override
    public int getIntrinsicWidth() { return drawable == null ? -1 : drawable.getIntrinsicWidth(); }
}
