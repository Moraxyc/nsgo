package android.net;

/** A URI by its text. */
public final class Uri {
    private final String text;

    public Uri(String text) { this.text = text; }

    public String getScheme() { return text.substring(0, text.indexOf(':')); }

    @Override public boolean equals(Object o) { return o instanceof Uri && ((Uri) o).text.equals(text); }

    @Override public int hashCode() { return text.hashCode(); }

    @Override public String toString() { return text; }
}
