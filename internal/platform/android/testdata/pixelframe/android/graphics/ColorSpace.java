package android.graphics;

public class ColorSpace {
    public enum Named { SRGB, DISPLAY_P3, LINEAR_EXTENDED_SRGB }

    private static final ColorSpace[] SPACES = {new ColorSpace(), new ColorSpace(), new ColorSpace()};

    public static ColorSpace get(Named name) { return SPACES[name.ordinal()]; }
}
