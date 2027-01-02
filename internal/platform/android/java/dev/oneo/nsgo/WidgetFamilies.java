package dev.oneo.nsgo;

/** Picks the family a placed widget draws, apart from Android's classes so that a JVM test runs it. */
final class WidgetFamilies {
    private WidgetFamilies() {}

    /** The home screen's families, smallest first, each as large as the one before it or more. */
    private static final String[] ORDER = {"small", "medium", "large", "extra_large"};

    /**
     * The family of a widget width by height dp of the kind's allowed families, comma-separated: from width and height together, as iOS's are shaped, a narrow widget small however tall, a wide one medium, wide and tall large and twice as wide extra large; and of those the kind does not declare, the largest it does that is smaller, else its smallest.
     */
    static String family(String allowed, int width, int height) {
        int fit = width >= 500 && height >= 240 ? 3 : width >= 240 && height >= 240 ? 2 : width >= 240 ? 1 : 0;
        String[] families = allowed.split(",");
        int smallest = -1;
        for (int i = fit; i >= 0; i--) if (declares(families, ORDER[i])) return ORDER[i];
        for (int i = fit + 1; i < ORDER.length && smallest < 0; i++) if (declares(families, ORDER[i])) smallest = i;
        if (smallest >= 0) return ORDER[smallest];
        return families.length == 0 || families[0].isEmpty() ? "small" : families[0];
    }

    /** Picks the image file for the appearance: darkImage in dark mode when set, else image. */
    static String imageName(String image, String darkImage, boolean dark) {
        if (dark && darkImage != null && !darkImage.isEmpty()) return darkImage;
        return image == null ? "" : image;
    }

    private static boolean declares(String[] families, String family) {
        for (String f : families) if (f.equals(family)) return true;
        return false;
    }
}
