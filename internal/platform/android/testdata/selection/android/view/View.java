package android.view;

import android.content.Context;
import android.graphics.Matrix;
import java.util.ArrayList;
import java.util.List;

public class View {
    public static final int VISIBLE = 0;
    private final Context context;
    private int x, y;
    private boolean attached = true;
    ViewGroup parent;

    protected View(Context context, int x, int y) {
        this.context = context;
        this.x = x;
        this.y = y;
    }

    public void setLocation(int x, int y) {
        this.x = x;
        this.y = y;
    }

    public void setAttached(boolean attached) {
        this.attached = attached;
    }

    public Context getContext() { return context; }

    public int getVisibility() { return VISIBLE; }

    public boolean isAttachedToWindow() { return attached; }

    public ViewGroup getParent() { return parent; }

    /** Whether the view and those around it show, for checks to turn off. */
    public boolean shown = true;

    public boolean isShown() { return shown && (parent == null || parent.isShown()); }

    public View getRootView() { return parent == null ? this : parent.getRootView(); }

    public final Matrix matrix = new Matrix();

    public Matrix getMatrix() { return matrix; }

    public int getScrollX() { return 0; }

    public int getScrollY() { return 0; }

    private final ViewTreeObserver observer = new ViewTreeObserver();

    public ViewTreeObserver getViewTreeObserver() { return observer; }

    /** What post keeps for checks to run. */
    public final List<Runnable> posted = new ArrayList<>();

    public boolean post(Runnable action) { return posted.add(action); }

    public boolean removeCallbacks(Runnable action) {
        posted.removeIf(p -> p == action);
        return true;
    }

    public int getLeft() { return x; }

    public int getRight() { return x; }

    public int getTop() { return y; }

    public int getBottom() { return y; }

    public void getLocationInWindow(int[] at) {
        at[0] = x;
        at[1] = y;
    }

    public void getLocationOnScreen(int[] at) { getLocationInWindow(at); }

    /** The layout set last, for checks. */
    public Object layout;

    public void setLayoutParams(Object params) { layout = params; }

    public void bringToFront() {}

    /** The touch listener set, for checks. */
    public OnTouchListener touchListener;

    public void setOnTouchListener(OnTouchListener listener) { touchListener = listener; }

    public interface OnTouchListener {
        boolean onTouch(View view, MotionEvent event);
    }
}
