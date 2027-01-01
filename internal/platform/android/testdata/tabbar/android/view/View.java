package android.view;

import android.content.Context;
import android.content.res.Configuration;
import android.content.res.Resources;
import android.graphics.drawable.Drawable;
import android.view.accessibility.AccessibilityNodeInfo;

public class View {
    public static final int VISIBLE = 0;
    public static final int INVISIBLE = 4;
    public static final int GONE = 8;
    public static final int IMPORTANT_FOR_ACCESSIBILITY_NO = 2;

    public interface OnClickListener {
        void onClick(View v);
    }

    public static class AccessibilityDelegate {
        public void onInitializeAccessibilityNodeInfo(View host, AccessibilityNodeInfo info) {}
    }

    public static class MeasureSpec {
        public static final int UNSPECIFIED = 0;
        public static final int EXACTLY = 1 << 30;
        public static final int AT_MOST = 2 << 30;
        private static final int MODE_MASK = 0x3 << 30;
        public static int makeMeasureSpec(int size, int mode) { return (size & ~MODE_MASK) | (mode & MODE_MASK); }
        public static int getSize(int spec) { return spec & ~MODE_MASK; }
        public static int getMode(int spec) { return spec & MODE_MASK; }
    }

    private final Context context;
    ViewGroup parent;
    ViewGroup.LayoutParams layoutParams;
    private int visibility = VISIBLE;
    private int paddingLeft, paddingTop, paddingRight, paddingBottom;
    protected int measuredWidth, measuredHeight;
    private int lastWidthSpec = Integer.MIN_VALUE, lastHeightSpec = Integer.MIN_VALUE;
    private boolean forceLayout = true;
    private int layoutRequests;
    private Drawable background;
    private int backgroundColor;
    private boolean selected;
    private Object tag;
    private CharSequence contentDescription;
    private boolean attached;
    private View rootView;
    private WindowInsets rootInsets;
    private final ViewTreeObserver observer = new ViewTreeObserver();
    private int locX, locY, height;

    public View(Context context) {
        this.context = context;
        this.rootView = this;
    }

    public Context getContext() { return context; }
    public Resources getResources() { return context.getResources(); }
    public ViewGroup getParent() { return parent; }
    public ViewGroup.LayoutParams getLayoutParams() { return layoutParams; }
    public void setLayoutParams(ViewGroup.LayoutParams p) { this.layoutParams = p; requestLayout(); }
    public void setTag(Object tag) { this.tag = tag; }
    public Object getTag() { return tag; }
    public void setContentDescription(CharSequence desc) { this.contentDescription = desc; }
    public CharSequence getContentDescription() { return contentDescription; }
    public void setAccessibilityDelegate(AccessibilityDelegate d) {}
    public void setClickable(boolean c) {}
    public void setOnClickListener(OnClickListener l) {}
    public void setSelected(boolean s) { selected = s; }
    public boolean isSelected() { return selected; }
    public void setImportantForAccessibility(int mode) {}
    public void sendAccessibilityEvent(int eventType) {}
    public void onInitializeAccessibilityNodeInfo(AccessibilityNodeInfo info) {}
    public void setBackground(Drawable d) { background = d; }
    public Drawable getBackground() { return background; }
    public void setBackgroundColor(int c) { backgroundColor = c; }
    public int getBackgroundColor() { return backgroundColor; }
    public void setVisibility(int v) {
        if (visibility != v) {
            visibility = v;
            requestLayout();
        }
    }
    public int getVisibility() { return visibility; }
    public void setPadding(int l, int t, int r, int b) {
        paddingLeft = l; paddingTop = t; paddingRight = r; paddingBottom = b;
    }
    public int getPaddingLeft() { return paddingLeft; }
    public int getPaddingTop() { return paddingTop; }
    public int getPaddingRight() { return paddingRight; }
    public int getPaddingBottom() { return paddingBottom; }
    public void requestLayout() {
        forceLayout = true;
        layoutRequests++;
    }
    public int getLayoutRequests() { return layoutRequests; }
    public void forceLayout() { forceLayout = true; }

    public final void measure(int widthSpec, int heightSpec) {
        if (forceLayout || widthSpec != lastWidthSpec || heightSpec != lastHeightSpec) {
            onMeasure(widthSpec, heightSpec);
            lastWidthSpec = widthSpec;
            lastHeightSpec = heightSpec;
            forceLayout = false;
        }
    }

    protected void onMeasure(int widthSpec, int heightSpec) {
        measuredWidth = MeasureSpec.getSize(widthSpec);
        measuredHeight = MeasureSpec.getSize(heightSpec);
    }

    public int getMeasuredWidth() { return measuredWidth; }
    public int getMeasuredHeight() { return measuredHeight; }

    public void dispatchConfigurationChanged(Configuration newConfig) {
        onConfigurationChanged(newConfig);
    }

    protected void onConfigurationChanged(Configuration newConfig) {}

    public boolean isAttachedToWindow() { return attached; }
    public void attachForTest(View root, WindowInsets insets, int y, int h) {
        this.rootView = root;
        this.rootInsets = insets;
        this.locY = y;
        this.height = h;
        if (!attached) {
            attached = true;
            onAttachedToWindow();
        }
    }
    public void setGeometryForTest(int y, int h) {
        this.locY = y;
        this.height = h;
    }
    public void setRootInsetsForTest(WindowInsets insets) {
        this.rootInsets = insets;
    }
    protected void onAttachedToWindow() {}
    protected void onDetachedFromWindow() {}
    public ViewTreeObserver getViewTreeObserver() { return observer; }
    public View getRootView() { return rootView; }
    public WindowInsets getRootWindowInsets() { return rootInsets; }
    public int getHeight() { return height; }
    public void getLocationInWindow(int[] out) {
        out[0] = locX;
        out[1] = locY;
    }
}
