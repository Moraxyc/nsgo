package android.net;

import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;

public final class Uri {
    private final String value;
    private Uri(String value) { this.value = value; }
    public static Uri fromParts(String scheme, String ssp, String fragment) {
        return new Uri(scheme + ":" + ssp);
    }
    public static String encode(String s) { return URLEncoder.encode(s, StandardCharsets.UTF_8).replace("+", "%20"); }
    @Override public String toString() { return value; }
}
