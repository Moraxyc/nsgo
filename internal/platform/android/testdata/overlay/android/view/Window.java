package android.view;

import android.graphics.drawable.Drawable;

public class Window {
    private final WindowManager.LayoutParams attributes = new WindowManager.LayoutParams(0, 0, 0);
    public WindowManager.LayoutParams getAttributes() { return attributes; }
    public void setAttributes(WindowManager.LayoutParams attributes) {}
    public void setSoftInputMode(int mode) {}
    public void setStatusBarColor(int color) {}
    public void setNavigationBarColor(int color) {}
    public void setDecorFitsSystemWindows(boolean fits) { android.FakeSystem.need(30); }
    public void setBackgroundDrawable(Drawable background) {}
}
