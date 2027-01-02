package android.net;

public final class Uri {
    private final String raw;

    private Uri(String raw) {
        this.raw = raw;
    }

    public static Uri parse(String s) {
        return new Uri(s);
    }

    public static Uri fromParts(String scheme, String ssp, String fragment) {
        return new Uri(scheme + ":" + ssp);
    }

    @Override
    public String toString() {
        return raw;
    }
}
