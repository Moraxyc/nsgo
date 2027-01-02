package android.content;

import android.content.pm.ApplicationInfo;
import android.content.pm.PackageManager;

public class ContextWrapper extends Context {
    protected Context base;
    public ContextWrapper(Context base) { this.base = base; }
    public Context getBaseContext() { return base; }
    @Override public Context getApplicationContext() { return base.getApplicationContext(); }
    @Override public String getPackageName() { return base.getPackageName(); }
    @Override public PackageManager getPackageManager() { return base.getPackageManager(); }
    @Override public ApplicationInfo getApplicationInfo() { return base.getApplicationInfo(); }
    @Override public <T> T getSystemService(Class<T> type) { return base.getSystemService(type); }
}
