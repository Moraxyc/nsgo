package android.graphics;

import java.nio.Buffer;

public final class Bitmap {
    public enum Config { ARGB_8888 }
    public static Bitmap createBitmap(int w, int h, Config c) { return new Bitmap(); }
    public int getWidth() { return 1; }
    public int getHeight() { return 1; }
    public Config getConfig() { return Config.ARGB_8888; }
    public Bitmap copy(Config c, boolean m) { return this; }
    public void copyPixelsFromBuffer(Buffer src) {}
    public void recycle() {}
}
