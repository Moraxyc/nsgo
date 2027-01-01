package android.graphics;

public final class Color {
    public static int alpha(int c) { return (c >>> 24) & 0xff; }
    public static int red(int c) { return (c >>> 16) & 0xff; }
    public static int green(int c) { return (c >>> 8) & 0xff; }
    public static int blue(int c) { return c & 0xff; }
}
