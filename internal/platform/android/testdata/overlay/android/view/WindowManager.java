package android.view;

import android.FakeSystem;

public interface WindowManager {
    class BadTokenException extends RuntimeException {
        public BadTokenException(String message) { super(message); }
    }

    class LayoutParams {
        public static final int TYPE_APPLICATION_OVERLAY = 2038, FLAG_NOT_FOCUSABLE = 0x8, FLAG_NOT_TOUCHABLE = 0x10, FLAG_NOT_TOUCH_MODAL = 0x20, FLAG_LAYOUT_IN_SCREEN = 0x100,
                LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES = 1, SOFT_INPUT_ADJUST_RESIZE = 16;
        public final int type;
        public int flags, gravity, x, y, width, height, layoutInDisplayCutoutMode;
        public float alpha = 1, preferredRefreshRate;
        public LayoutParams(int type, int flags, int format) {
            this.type = type;
            this.flags = flags;
        }
        public void setTitle(CharSequence title) {}
    }

    void addView(View view, LayoutParams params);
    void updateViewLayout(View view, LayoutParams params);
    void removeView(View view);
    default Display getDefaultDisplay() { return new Display(); }
    default WindowMetrics getCurrentWindowMetrics() {
        FakeSystem.need(30);
        return new WindowMetrics();
    }
}
