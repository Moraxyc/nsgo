package android.net;

public class Uri {
    private final String uri;

    public Uri(String uri) { this.uri = uri; }
    public String getScheme() { return uri.substring(0, uri.indexOf(':')); }
    @Override public String toString() { return uri; }
}
