package android.view;

import android.FakeSystem;
import android.graphics.Rect;

public final class WindowMetrics {
    public Rect getBounds() { return FakeSystem.bounds; }
    public WindowInsets getWindowInsets() { return new WindowInsets(FakeSystem.insets); }
}
