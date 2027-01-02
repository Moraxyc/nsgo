package dev.oneo.nsgo;

/** Names the fonts of a widget's texts, apart from Android's classes so that a JVM test runs it. */
final class WidgetFont {
    private WidgetFont() {}

    /** The system's font family of a design; a system without a rounded one draws its sans-serif. */
    static String family(String design) {
        switch (design) {
            case "rounded": return "sans-serif-rounded";
            case "serif": return "serif";
            case "monospaced": return "monospace";
            default: return "sans-serif";
        }
    }

    /**
     * The layout of a native timer in a font, which the tool writes for each design, weight and italics (cmd/nsgo/apk's widgetTimers): RemoteViews can set a text's size and color but not its typeface. A weight between two takes the nearer.
     */
    static String timerLayout(String design, int weight, boolean italic) {
        int step = Math.max(1, Math.min(9, Math.round(weight / 100f))) * 100;
        String name = "nsgo_widget_timer";
        if ("rounded".equals(design) || "serif".equals(design) || "monospaced".equals(design)) name += "_" + design;
        if (step != 400) name += "_" + step;
        return italic ? name + "_italic" : name;
    }
}
