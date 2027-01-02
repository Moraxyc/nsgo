package android.content.pm;

import android.FakeSystem;
import android.content.Intent;
import java.util.Collections;
import java.util.List;

public class PackageManager {
    public static final int GET_PERMISSIONS = 1, MATCH_DEFAULT_ONLY = 2;
    public static class NameNotFoundException extends Exception {}

    public PackageInfo getPackageInfo(String name, int flags) throws NameNotFoundException {
        PackageInfo info = new PackageInfo();
        if (FakeSystem.declared) info.requestedPermissions = new String[] {"android.permission.SYSTEM_ALERT_WINDOW"};
        return info;
    }
    public Intent getLaunchIntentForPackage(String name) { return new Intent(Intent.ACTION_MAIN); }
    public List<ResolveInfo> queryIntentActivities(Intent intent, int flags) { return Collections.emptyList(); }
}
