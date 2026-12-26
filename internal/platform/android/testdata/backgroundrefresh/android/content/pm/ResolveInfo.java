package android.content.pm;

public class ResolveInfo {
    public final String packageName;
    public final String label;
    public final boolean exported;
    public ResolveInfo(String packageName, String label, boolean exported) {
        this.packageName = packageName;
        this.label = label;
        this.exported = exported;
    }
}
