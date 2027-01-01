package android.content.pm;

import android.content.ComponentName;
import android.content.Intent;
import android.os.Bundle;
import java.util.ArrayList;
import java.util.List;

public class PackageManager {
    public static final int PERMISSION_GRANTED = 0;
    public static final int GET_META_DATA = 128;
    public static boolean declared = true;
    public static Bundle metaData = null;
    public static final List<ResolveInfo> receivers = new ArrayList<>();
    /** The packages whose services resolve, the app's application meta-data and other apps' labels. */
    public static final java.util.Set<String> services = new java.util.HashSet<>();
    public static Bundle applicationMetaData = null;
    public static final java.util.Map<String, String> labels = new java.util.HashMap<>();
    public ResolveInfo resolveService(Intent intent, int flags) {
        return services.contains(intent.getPackage()) ? new ResolveInfo(intent.getPackage(), "Service", true) : null;
    }
    public ApplicationInfo getApplicationInfo(String pkg, int flags) throws NameNotFoundException {
        ApplicationInfo info = new ApplicationInfo();
        if (pkg.equals("dev.oneo.nsgo.test")) {
            info.metaData = applicationMetaData;
            return info;
        }
        if (!labels.containsKey(pkg)) throw new NameNotFoundException();
        info.label = labels.get(pkg);
        return info;
    }
    public List<ResolveInfo> queryBroadcastReceivers(Intent intent, int flags) { return receivers; }
    public PackageInfo getPackageInfo(String pkg, int flags) throws NameNotFoundException { return new PackageInfo(); }
    public static class NameNotFoundException extends Exception {}
    public ServiceInfo getServiceInfo(ComponentName c, int flags) throws NameNotFoundException {
        if (!declared) throw new NameNotFoundException();
        ServiceInfo info = new ServiceInfo();
        info.metaData = metaData;
        return info;
    }
}
