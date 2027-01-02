package android.text.style;

public class SuggestionSpan extends CharacterStyle {
    public static final int FLAG_AUTO_CORRECTION = 4;
    private final int flags;
    public SuggestionSpan(int flags) { this.flags = flags; }
    public int getFlags() { return flags; }
    /** As the theme's textAppearanceAutoCorrectionSuggestion has it, transparent without a flag that draws. */
    public int getUnderlineColor() { return (flags & FLAG_AUTO_CORRECTION) != 0 ? 0xff33b5e5 : 0; }
}
