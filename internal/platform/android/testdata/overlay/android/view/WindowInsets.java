package android.view;

import android.graphics.Insets;

public final class WindowInsets {
    private final Insets insets;
    WindowInsets(Insets insets) { this.insets = insets; }
    public Insets getInsetsIgnoringVisibility(int types) { return insets; }

    public static final class Type {
        public static int systemBars() { return 1; }
        public static int displayCutout() { return 2; }
    }
}
