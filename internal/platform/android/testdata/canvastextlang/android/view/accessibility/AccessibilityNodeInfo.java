package android.view.accessibility;

import android.graphics.Rect;
import android.os.Bundle;
import android.view.View;

public class AccessibilityNodeInfo {
    public static final int ACTION_CLICK = 16;
    public static final int ACTION_ACCESSIBILITY_FOCUS = 64;
    public static final int ACTION_CLEAR_ACCESSIBILITY_FOCUS = 128;
    public static final int ACTION_SCROLL_FORWARD = 4096;
    public static final int ACTION_SCROLL_BACKWARD = 8192;
    public static final int ACTION_DISMISS = 1048576;
    public static final int ACTION_LONG_CLICK = 32;
    public static final String ACTION_ARGUMENT_PROGRESS_VALUE = "android.view.accessibility.action.ARGUMENT_PROGRESS_VALUE";

    public static final class AccessibilityAction {
        public static final AccessibilityAction ACTION_CLICK = new AccessibilityAction(16);
        public static final AccessibilityAction ACTION_ACCESSIBILITY_FOCUS = new AccessibilityAction(64);
        public static final AccessibilityAction ACTION_CLEAR_ACCESSIBILITY_FOCUS = new AccessibilityAction(128);
        public static final AccessibilityAction ACTION_SCROLL_FORWARD = new AccessibilityAction(4096);
        public static final AccessibilityAction ACTION_SCROLL_BACKWARD = new AccessibilityAction(8192);
        public static final AccessibilityAction ACTION_DISMISS = new AccessibilityAction(1048576);
        public static final AccessibilityAction ACTION_CONTEXT_CLICK = new AccessibilityAction(16908348);
        public static final AccessibilityAction ACTION_SET_PROGRESS = new AccessibilityAction(16908349);

        private final int id;
        public AccessibilityAction(int id) { this.id = id; }
        public int getId() { return id; }
    }

    public static final class RangeInfo {
        public static final int RANGE_TYPE_FLOAT = 1;
        public static RangeInfo obtain(int type, float min, float max, float current) { return new RangeInfo(); }
    }

    public static final class Extras {
        public void putCharSequence(String key, CharSequence value) {}
    }

    private final Extras extras = new Extras();

    public static AccessibilityNodeInfo obtain(View source) { return new AccessibilityNodeInfo(); }
    public static AccessibilityNodeInfo obtain(View root, int virtualDescendantId) { return new AccessibilityNodeInfo(); }
    public Extras getExtras() { return extras; }
    public void addChild(View root, int virtualDescendantId) {}
    public void setParent(View parent) {}
    public void setPackageName(CharSequence packageName) {}
    public void setEnabled(boolean enabled) {}
    public void setVisibleToUser(boolean visibleToUser) {}
    public void setContentDescription(CharSequence contentDescription) {}
    public void setSelected(boolean selected) {}
    public void setViewIdResourceName(String viewIdResName) {}
    public void setHintText(CharSequence hintText) {}
    public void setClassName(CharSequence className) {}
    public void setHeading(boolean isHeading) {}
    public void setCheckable(boolean checkable) {}
    public void setChecked(boolean checked) {}
    public void setRangeInfo(RangeInfo rangeInfo) {}
    public void setStateDescription(CharSequence stateDescription) {}
    public void setLiveRegion(int mode) {}
    public void setAccessibilityFocused(boolean focused) {}
    public void setClickable(boolean clickable) {}
    public void addAction(AccessibilityAction action) {}
    public void setBoundsInParent(Rect bounds) {}
    public void setBoundsInScreen(Rect bounds) {}
}
