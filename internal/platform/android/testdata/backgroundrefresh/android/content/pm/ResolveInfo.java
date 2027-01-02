package android.content.pm;

public class ResolveInfo {
    public ActivityInfo activityInfo = new ActivityInfo();
    public ResolveInfo(String packageName, String label, boolean exported) {
        activityInfo.packageName = packageName;
        activityInfo.exported = exported;
        activityInfo.applicationInfo.label = label;
    }
}
