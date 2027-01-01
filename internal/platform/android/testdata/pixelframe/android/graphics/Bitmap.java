package android.graphics;

import android.os.Build;

import java.nio.ByteBuffer;

/** Copies as Android's does, and on Android 9 refuses the buffers that end an app there. */
public class Bitmap {
    public enum Config { ARGB_8888 }

    public static final int DENSITY_NONE = 0;

    public final byte[] pixels;
    public byte[] source;
    private final int width, height;
    private final ColorSpace space;

    private Bitmap(int width, int height, ColorSpace space) {
        this.width = width;
        this.height = height;
        this.space = space;
        pixels = new byte[width * height * 4];
    }

    public static Bitmap createBitmap(int width, int height, Config config) {
        return new Bitmap(width, height, ColorSpace.get(ColorSpace.Named.SRGB));
    }

    public static Bitmap createBitmap(int width, int height, Config config, boolean alpha, ColorSpace space) {
        return new Bitmap(width, height, space);
    }

    public int getWidth() { return width; }
    public int getHeight() { return height; }
    public ColorSpace getColorSpace() { return space; }
    public void setDensity(int density) {}

    public void copyPixelsFromBuffer(ByteBuffer from) {
        check(from);
        source = from.array();
        from.get(pixels);
    }

    public void copyPixelsToBuffer(ByteBuffer to) {
        check(to);
        to.put(pixels);
    }

    private static void check(ByteBuffer buffer) {
        if (Build.VERSION.SDK_INT < 29 && buffer.arrayOffset() + buffer.position() != 0) {
            throw new AssertionError("Android 9 aborts on a buffer " + (buffer.arrayOffset() + buffer.position())
                    + " bytes into its array");
        }
    }
}
