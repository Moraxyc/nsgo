package android.graphics.drawable;

public class GradientDrawable extends Drawable {
    private float cornerRadius;
    private int color;

    public void setCornerRadius(float r) { cornerRadius = r; }
    public float getCornerRadius() { return cornerRadius; }
    public void setColor(int c) { color = c; }
    public int getColor() { return color; }
}
