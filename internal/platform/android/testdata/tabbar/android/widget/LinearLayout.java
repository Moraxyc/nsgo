package android.widget;

import android.content.Context;
import android.view.ViewGroup;

public class LinearLayout extends ViewGroup {
    public static final int HORIZONTAL = 0;
    public static final int VERTICAL = 1;

    public static class LayoutParams extends ViewGroup.MarginLayoutParams {
        public float weight;

        public LayoutParams(int w, int h) { super(w, h); }
        public LayoutParams(int w, int h, float weight) {
            super(w, h);
            this.weight = weight;
        }
    }

    private int orientation;
    private int gravity;

    public LinearLayout(Context context) { super(context); }
    public void setOrientation(int orientation) { this.orientation = orientation; }
    public int getOrientation() { return orientation; }
    public void setGravity(int gravity) { this.gravity = gravity; }
    public int getGravity() { return gravity; }
}
