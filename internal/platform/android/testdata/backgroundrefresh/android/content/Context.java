package android.content;

import android.app.job.JobScheduler;
import android.content.pm.PackageManager;
import java.util.ArrayList;
import java.util.List;

public class Context {
    public static final List<Intent> startedActivities = new ArrayList<>();
    public static final java.util.Set<String> failStart = new java.util.HashSet<>();
    public Context getApplicationContext() { return this; }
    public int checkSelfPermission(String name) { return PackageManager.PERMISSION_GRANTED; }
    public PackageManager getPackageManager() { return new PackageManager(); }
    public String getPackageName() { return "dev.oneo.nsgo.test"; }
    public void startActivity(Intent intent) {
        String key = intent.getComponent() != null ? intent.getComponent().toString() : intent.getAction();
        if (failStart.contains(key)) throw new SecurityException("denied: " + key);
        startedActivities.add(intent);
    }
    public <T> T getSystemService(Class<T> type) {
        if (type == JobScheduler.class) return type.cast(JobScheduler.app());
        if (type == android.os.PowerManager.class) return type.cast(new android.os.PowerManager());
        if (type == android.app.ActivityManager.class) return type.cast(new android.app.ActivityManager());
        if (type == android.app.usage.UsageStatsManager.class) return type.cast(new android.app.usage.UsageStatsManager());
        return null;
    }
}
