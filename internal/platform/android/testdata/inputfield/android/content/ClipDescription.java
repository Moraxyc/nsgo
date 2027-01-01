package android.content;

public class ClipDescription {
    private final String[] types;

    public ClipDescription(String... types) { this.types = types; }
    public int getMimeTypeCount() { return types.length; }
    public String getMimeType(int i) { return types[i]; }
}
