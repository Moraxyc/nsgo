package android.text;

/** A single line with ten points per UTF-16 code unit. */
public final class Layout {
    public static final int DIR_LEFT_TO_RIGHT = 1;
    public static final int DIR_RIGHT_TO_LEFT = -1;

    private final String text;
    private final int width, height;

    public Layout(String text, int width, int height) {
        this.text = text;
        this.width = width;
        this.height = height;
    }

    public CharSequence getText() { return text; }

    public int getWidth() { return width; }

    public int getHeight() { return height; }

    public int getLineCount() { return 1; }

    public int getLineStart(int line) { return 0; }

    public int getLineEnd(int line) { return text.length(); }

    public float getLineLeft(int line) { return 0; }

    public int getEllipsisCount(int line) { return 0; }

    public int getEllipsisStart(int line) { return 0; }

    public float getLineWidth(int line) { return width; }

    public int getLineForVertical(int y) { return 0; }

    public int getLineForOffset(int offset) { return 0; }

    public int getLineTop(int line) { return 0; }

    public int getLineBottom(int line) { return height; }

    public float getPrimaryHorizontal(int offset) { return rtl() ? width - offset * 10 : offset * 10; }

    /** A Hebrew text is right-to-left, its characters laid out from the right. */
    private boolean rtl() { return !text.isEmpty() && text.charAt(0) >= 0x590 && text.charAt(0) < 0x700; }

    public boolean isRtlCharAt(int offset) { return rtl(); }

    public int getParagraphDirection(int line) { return rtl() ? DIR_RIGHT_TO_LEFT : DIR_LEFT_TO_RIGHT; }

    public float getSecondaryHorizontal(int offset) { return getPrimaryHorizontal(offset); }

    public int getOffsetForHorizontal(int line, float x) {
        return Math.min(text.length(), Math.max(0, Math.round(x / 10)));
    }
}
