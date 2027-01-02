package android.view;

import android.content.Context;
import android.os.Looper;
import java.util.ArrayList;

/** A window's root view: it hears its window show a turn after WindowManager takes it, and commits a frame a turn after it is invalidated while it shows. */
public class View {
    public static final int VISIBLE = 0, GONE = 8, IMPORTANT_FOR_ACCESSIBILITY_NO_HIDE_DESCENDANTS = 4;
    public WindowManager.LayoutParams params;
    public int accessibility;
    private final Context context;
    private final ViewTreeObserver observer = new ViewTreeObserver();
    private boolean attached, committed;
    private int visibility = VISIBLE, windowVisibility = GONE;

    public View(Context context) { this.context = context; }

    public Context getContext() { return context; }
    public ViewTreeObserver getViewTreeObserver() { return observer; }
    public Object getParent() { return null; }
    public Display getDisplay() { return attached ? new Display() : null; }
    public int getWidth() { return attached && params != null ? params.width : 0; }
    public int getHeight() { return attached && params != null ? params.height : 0; }
    public boolean isAttachedToWindow() { return attached; }
    public int getWindowVisibility() { return windowVisibility; }
    public boolean requestFocus() { return true; }
    public void setImportantForAccessibility(int mode) { accessibility = mode; }
    public boolean post(Runnable r) { return Looper.main.post(r); }
    public boolean postDelayed(Runnable r, long ms) { return Looper.main.postDelayed(r, ms); }
    protected void onWindowVisibilityChanged(int visibility) {}

    /** Whether a frame of this window is on screen. */
    public boolean committed() { return committed; }

    public void setVisibility(int visibility) {
        Looper.checkMain();
        this.visibility = visibility;
        if (attached) Looper.main.post(() -> { if (attached) showWindow(this.visibility); });
    }

    public void attach() {
        attached = true;
        showWindow(visibility);
    }

    public void detach() {
        attached = false;
        showWindow(GONE);
    }

    /** The window shows or hides, by the app or the system. */
    public void showWindow(int visibility) {
        if (windowVisibility == visibility) return;
        windowVisibility = visibility;
        if (visibility != VISIBLE) committed = false;
        onWindowVisibilityChanged(visibility);
    }

    public void invalidate() {
        Looper.checkMain();
        Looper.main.post(() -> {
            if (!attached || windowVisibility != VISIBLE) return;
            committed = true;
            ArrayList<Runnable> callbacks = new ArrayList<>(observer.commits);
            observer.commits.clear();
            for (Runnable r : callbacks) r.run();
        });
    }
}
