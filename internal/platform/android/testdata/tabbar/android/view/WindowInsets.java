package android.view;

import android.graphics.Insets;

public class WindowInsets {
    public static final class Type {
        public static int navigationBars() { return 1; }
    }

    private final int navBottom;

    public WindowInsets(int navBottom) {
        this.navBottom = navBottom;
    }

    public Insets getInsets(int typeMask) {
        return new Insets(0, 0, 0, navBottom);
    }

    public int getSystemWindowInsetBottom() { return navBottom; }
    public int getStableInsetBottom() { return navBottom; }
}
