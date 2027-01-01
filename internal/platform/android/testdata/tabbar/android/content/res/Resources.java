package android.content.res;

import android.graphics.drawable.Drawable;
import android.util.DisplayMetrics;

public class Resources {
    public static class NotFoundException extends RuntimeException {}

    private static final Resources SYSTEM = new Resources(1.0f, 1.0f);

    private final DisplayMetrics metrics = new DisplayMetrics();
    private final Configuration config = new Configuration();

    public Resources(float density, float fontScale) {
        update(density, fontScale);
    }

    public void update(float density, float fontScale) {
        config.fontScale = fontScale;
        metrics.density = density;
        metrics.scaledDensity = density * fontScale;
    }

    public static Resources getSystem() {
        return SYSTEM;
    }

    public DisplayMetrics getDisplayMetrics() {
        return metrics;
    }

    public Configuration getConfiguration() {
        return config;
    }

    public int getIdentifier(String name, String defType, String defPackage) {
        return 0;
    }

    public Drawable getDrawable(int id, Object theme) {
        return null;
    }
}
