package dev.oneo.nsgo;

import java.nio.ByteBuffer;
import java.util.Arrays;

/** What a widget.Symbol draws: its SVG as the app encoded it, else a character of its name's, apart from Android's classes so that a JVM test runs it. */
final class WidgetSymbol {
    /** driver.WidgetDrawingVersion: a drawing of another is an earlier or later app's, and not read. */
    static final byte VERSION = 1;
    private static final int HEADER = 9;

    final float width, height;
    /** The operations CanvasNode plays, a zero color standing for the symbol's. */
    final byte[] ops;

    private WidgetSymbol(float width, float height, byte[] ops) { this.width = width; this.height = height; this.ops = ops; }

    /** Reads a drawing of driver.EncodeWidgetSVG, or returns null for one of another version. */
    static WidgetSymbol read(byte[] data) {
        if (data == null || data.length < HEADER || data[0] != VERSION) return null;
        ByteBuffer b = ByteBuffer.wrap(data, 1, HEADER - 1);
        float width = b.getFloat(), height = b.getFloat();
        if (!(width > 0 && height > 0 && width < Float.MAX_VALUE && height < Float.MAX_VALUE)) return null;
        return new WidgetSymbol(width, height, Arrays.copyOfRange(data, HEADER, data.length));
    }

    /** The character of an SF Symbol's name without an SVG, or "" for one that has none; widget.symbolGlyphs lists the same names. */
    static String glyph(String name) {
        switch (name) {
            case "number": return "#"; case "plus": return "+"; case "minus": return "−";
            case "checkmark": return "✓"; case "xmark": return "×"; case "star": return "☆"; case "star.fill": return "★";
            case "heart": return "♡"; case "heart.fill": return "♥"; case "circle": return "○"; case "circle.fill": return "●";
            case "square": return "□"; case "square.fill": return "■"; case "chevron.left": return "‹"; case "chevron.right": return "›";
            case "arrow.left": return "←"; case "arrow.right": return "→"; case "arrow.up": return "↑"; case "arrow.down": return "↓";
            default: return "";
        }
    }
}
