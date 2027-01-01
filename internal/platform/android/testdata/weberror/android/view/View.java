package android.view;

import android.content.Context;
import android.content.res.Configuration;
import android.content.res.Resources;

public class View {
    public static final int SYSTEM_UI_FLAG_FULLSCREEN = 0x00000004;
    public static final int SYSTEM_UI_FLAG_HIDE_NAVIGATION = 0x00000002;
    public static final int SYSTEM_UI_FLAG_IMMERSIVE_STICKY = 0x00001000;

    public static final int VISIBLE = 0;
    public static final int INVISIBLE = 4;
    public static final int GONE = 8;

    public interface OnTouchListener {
        boolean onTouch(View v, MotionEvent event);
    }

    private final Context context;
    public boolean attachedToWindow = true;
    public View rootView;
    public boolean clickable;
    public int backgroundColor;
    public int systemUiVisibility;
    public WindowInsetsController windowInsetsController;
    public WindowInsets rootWindowInsets;
    public boolean focused;

    public View(Context context) {
        this.context = context;
    }

    public Context getContext() {
        return context;
    }

    ViewParent parent;
    private ViewGroup.LayoutParams params;

    public ViewParent getParent() {
        return parent;
    }

    public View getRootView() {
        if (rootView != null) return rootView;
        View cur = this;
        while (cur.parent instanceof View) cur = (View) cur.parent;
        return cur;
    }

    public boolean isAttachedToWindow() {
        return attachedToWindow;
    }

    public void setBackgroundColor(int color) {
        this.backgroundColor = color;
    }

    public void setClickable(boolean clickable) {
        this.clickable = clickable;
    }

    private int visibility;

    public int getVisibility() {
        return visibility;
    }

    public void setVisibility(int visibility) {
        this.visibility = visibility;
        visibilityChanged(this, visibility);
    }

    void visibilityChanged(View changed, int visibility) {
        onVisibilityChanged(changed, visibility);
    }

    protected void onVisibilityChanged(View changed, int visibility) {}

    public boolean dispatchKeyEvent(KeyEvent event) {
        return false;
    }

    public boolean hasFocus() {
        return focused;
    }

    public boolean requestFocus() {
        focused = true;
        return true;
    }

    public int getSystemUiVisibility() {
        return systemUiVisibility;
    }

    public void setSystemUiVisibility(int visibility) {
        this.systemUiVisibility = visibility;
    }

    public WindowInsetsController getWindowInsetsController() {
        return windowInsetsController;
    }

    public WindowInsets getRootWindowInsets() {
        return rootWindowInsets;
    }

    public ViewGroup.LayoutParams getLayoutParams() {
        return params;
    }

    public void setLayoutParams(ViewGroup.LayoutParams params) {
        this.params = params;
    }

    public Resources getResources() {
        return new Resources();
    }

    public void dispatchConfigurationChanged(Configuration newConfig) {}

    public void setVerticalScrollBarEnabled(boolean enabled) {}

    public void setHorizontalScrollBarEnabled(boolean enabled) {}

    public void setOnTouchListener(OnTouchListener l) {}

    public int getWidth() {
        return 0;
    }

    public int getHeight() {
        return 0;
    }
}
